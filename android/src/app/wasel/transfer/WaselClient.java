package app.wasel.transfer;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.BufferedInputStream;
import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.net.DatagramPacket;
import java.security.MessageDigest;
import java.security.SecureRandom;
import java.security.cert.CertificateException;
import java.security.cert.X509Certificate;
import java.util.Locale;

import javax.net.ssl.HttpsURLConnection;
import javax.net.ssl.SSLContext;
import javax.net.ssl.SSLSocketFactory;
import javax.net.ssl.TrustManager;
import javax.net.ssl.X509TrustManager;
import java.net.DatagramSocket;
import java.net.HttpURLConnection;
import java.net.InetAddress;
import java.net.URL;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;

/**
 * Wasel Protocol client. Pure local-network: pairing payload comes from
 * the QR code on the PC screen, discovery is UDP broadcast, and file data
 * is a raw stream over TLS to the PC. The QR code carries the PC
 * certificate's SHA-256 fingerprint; this client pins it in the TLS
 * handshake, so the pairing token and file bytes are only ever sent to
 * the exact PC whose screen was scanned. No cloud endpoint exists here.
 */
public final class WaselClient {

    public static final int DISCOVERY_PORT = 47822;
    private static final String DISCOVER_MAGIC = "WASEL_DISCOVER_V1";

    /**
     * Hard local-only guarantee: transfers may ONLY ever go to a private
     * or link-local LAN address (10/8, 172.16/12, 192.168/16,
     * 169.254/16) or loopback (never leaves the device). A public IP or
     * a hostname is refused before any socket is opened, so file data
     * physically cannot route over the internet or a mobile-data plan.
     */
    public static boolean isPrivateLanHost(String host) {
        if (host == null) return false;
        String[] parts = host.trim().split("\\.");
        if (parts.length != 4) return false;
        int[] o = new int[4];
        for (int i = 0; i < 4; i++) {
            if (parts[i].isEmpty() || parts[i].length() > 3) return false;
            for (char c : parts[i].toCharArray()) if (!Character.isDigit(c)) return false;
            o[i] = Integer.parseInt(parts[i]);
            if (o[i] > 255) return false;
        }
        if (o[0] == 10) return true;                              // 10/8
        if (o[0] == 172 && o[1] >= 16 && o[1] <= 31) return true; // 172.16/12
        if (o[0] == 192 && o[1] == 168) return true;              // 192.168/16
        if (o[0] == 169 && o[1] == 254) return true;              // link-local
        if (o[0] == 127) return true;                             // loopback
        return false;
    }

    /** Keeps only private/link-local LAN hosts, de-duplicated. */
    public static List<String> filterLanHosts(List<String> candidates) {
        List<String> out = new ArrayList<>();
        if (candidates != null) {
            for (String h : candidates) {
                if (isPrivateLanHost(h) && !out.contains(h)) out.add(h);
            }
        }
        return out;
    }

    static final String NON_LAN_ERROR =
            "العنوان ده مش عنوان شبكة محلية، وواصل بيرفض يتصل بأي عنوان "
            + "بره الشبكة المحلية عشان النقل ما يسحبش من الباقة أبدًا. "
            + "امسح رمز QR اللي على شاشة الكمبيوتر من جديد.";

    public static final class Pairing {
        public String name;
        public int port;
        public List<String> hosts = new ArrayList<>();
        public String token;
        /** SHA-256 fingerprint (hex) of the PC's TLS certificate, from QR. */
        public String fingerprint;
        /** Host that last answered hello(); tried first next time. */
        public String activeHost;

        public boolean hasFingerprint() {
            return fingerprint != null && fingerprint.matches("[0-9a-f]{64}");
        }

        public JSONObject toJson() throws Exception {
            JSONObject o = new JSONObject();
            o.put("v", 2);
            o.put("app", "wasel");
            o.put("name", name);
            o.put("port", port);
            o.put("hosts", new JSONArray(hosts));
            o.put("token", token);
            if (fingerprint != null) o.put("fp", fingerprint);
            o.put("tls", true);
            if (activeHost != null) o.put("activeHost", activeHost);
            return o;
        }

        public static Pairing fromJson(String text) throws Exception {
            JSONObject o = new JSONObject(text.trim());
            int v = o.optInt("v");
            // v1 = pre-TLS pairing (no fingerprint): parsed so the UI can
            // guide one fresh QR scan instead of failing obscurely.
            if (!"wasel".equals(o.optString("app")) || (v != 1 && v != 2)) {
                throw new IllegalArgumentException("not a wasel payload");
            }
            Pairing p = new Pairing();
            p.name = o.optString("name", "الكمبيوتر");
            p.port = o.getInt("port");
            p.token = o.getString("token");
            p.fingerprint = normalizeFingerprint(o.optString("fp", null));
            if (v == 2 && !p.hasFingerprint()) {
                throw new IllegalArgumentException("payload missing fingerprint");
            }
            JSONArray hosts = o.getJSONArray("hosts");
            List<String> raw = new ArrayList<>();
            for (int i = 0; i < hosts.length(); i++) raw.add(hosts.getString(i));
            // Local-only guard: drop any non-LAN address a QR payload
            // might carry; never connect to it.
            p.hosts = filterLanHosts(raw);
            String active = o.optString("activeHost", null);
            p.activeHost = isPrivateLanHost(active) ? active : null;
            if (p.hosts.isEmpty()) {
                throw new IllegalArgumentException(NON_LAN_ERROR);
            }
            if (p.token.isEmpty()) {
                throw new IllegalArgumentException("incomplete payload");
            }
            return p;
        }

        static String normalizeFingerprint(String fp) {
            if (fp == null) return null;
            String cleaned = fp.replace(":", "").replace(" ", "").trim().toLowerCase(Locale.US);
            return cleaned.isEmpty() ? null : cleaned;
        }

        List<String> orderedHosts() {
            List<String> out = new ArrayList<>();
            if (activeHost != null && hosts.contains(activeHost)
                    && isPrivateLanHost(activeHost)) out.add(activeHost);
            for (String h : hosts) {
                if (isPrivateLanHost(h) && !out.contains(h)) out.add(h);
            }
            return out;
        }
    }

    public interface Progress {
        void onProgress(long sentBytes, long totalBytes, long speedBps);
    }

    private final String deviceName;
    private android.content.Context appContext;

    public WaselClient(String deviceName) {
        this.deviceName = deviceName;
    }

    /** Enables the Wi-Fi multicast lock during UDP discovery. */
    public void setContext(android.content.Context context) {
        this.appContext = context != null ? context.getApplicationContext() : null;
    }

    /** Thrown when the PC presents a certificate that is not the pinned one. */
    public static final class FingerprintMismatchException extends IOException {
        FingerprintMismatchException() {
            super("بصمة شهادة الكمبيوتر مش مطابقة للبصمة اللي مسحناها من QR. "
                    + "ممكن يكون رمز الاتصال اتجدد على الكمبيوتر، أو في جهاز تاني بيحاول ينتحل صفته. "
                    + "ما بعتنا أي حاجة — امسح رمز QR اللي على شاشة كمبيوترك من جديد.");
        }
    }

    // Cached per fingerprint so TLS sessions are reused across
    // connections (keep-alive + session resumption) instead of a fresh
    // handshake setup for every request.
    private static volatile String cachedFingerprint;
    private static volatile SSLSocketFactory cachedFactory;

    private SSLSocketFactory pinnedFactory(String fingerprint) throws IOException {
        SSLSocketFactory hit = cachedFactory;
        if (hit != null && fingerprint.equals(cachedFingerprint)) return hit;
        SSLSocketFactory made = makePinnedFactory(fingerprint);
        cachedFingerprint = fingerprint;
        cachedFactory = made;
        return made;
    }

    private SSLSocketFactory makePinnedFactory(String fingerprint) throws IOException {
        try {
            TrustManager[] trustManagers = {new X509TrustManager() {
                @Override
                public void checkClientTrusted(X509Certificate[] chain, String authType) throws CertificateException {
                    throw new CertificateException("WASEL_FP_MISMATCH");
                }

                @Override
                public void checkServerTrusted(X509Certificate[] chain, String authType) throws CertificateException {
                    // Runs during the handshake, before any HTTP bytes (and
                    // therefore before the token or file data) are sent.
                    if (chain == null || chain.length == 0) {
                        throw new CertificateException("WASEL_FP_MISMATCH");
                    }
                    chain[0].checkValidity();
                    String presented = sha256Hex(chain[0].getEncoded());
                    boolean match = MessageDigest.isEqual(
                            presented.getBytes(StandardCharsets.UTF_8),
                            fingerprint.getBytes(StandardCharsets.UTF_8));
                    if (!match) throw new CertificateException("WASEL_FP_MISMATCH");
                }

                @Override
                public X509Certificate[] getAcceptedIssuers() {
                    return new X509Certificate[0];
                }
            }};
            SSLContext context = SSLContext.getInstance("TLS");
            context.init(null, trustManagers, new SecureRandom());
            return context.getSocketFactory();
        } catch (Exception e) {
            throw new IOException("تعذر تجهيز الاتصال المشفّر: " + e.getMessage());
        }
    }

    private static String sha256Hex(byte[] data) throws CertificateException {
        try {
            byte[] digest = MessageDigest.getInstance("SHA-256").digest(data);
            StringBuilder sb = new StringBuilder(digest.length * 2);
            for (byte b : digest) sb.append(String.format(Locale.US, "%02x", b));
            return sb.toString();
        } catch (Exception e) {
            throw new CertificateException("WASEL_FP_MISMATCH");
        }
    }

    static boolean isFingerprintMismatch(Throwable t) {
        while (t != null) {
            if (t instanceof FingerprintMismatchException) return true;
            String msg = t.getMessage();
            if (msg != null && msg.contains("WASEL_FP_MISMATCH")) return true;
            t = t.getCause();
        }
        return false;
    }

    private HttpURLConnection open(Pairing p, String host, String path, String method) throws IOException {
        if (!isPrivateLanHost(host)) {
            // Refused before any connection: no token, no file bytes,
            // nothing can leave the local network.
            throw new IOException(NON_LAN_ERROR);
        }
        if (!p.hasFingerprint()) {
            throw new IOException("WASEL_NEEDS_RESCAN");
        }
        URL url = new URL("https://" + host + ":" + p.port + path);
        HttpsURLConnection c = (HttpsURLConnection) url.openConnection();
        c.setSSLSocketFactory(pinnedFactory(p.fingerprint));
        // Identity is the pinned fingerprint verified above, not a DNS
        // name — the PC is reached by LAN IP, so hostname checks add
        // nothing once the fingerprint matches.
        c.setHostnameVerifier((hostname, session) -> true);
        c.setRequestMethod(method);
        c.setConnectTimeout(4000);
        c.setReadTimeout(30000);
        c.setRequestProperty("Authorization", "Bearer " + p.token);
        c.setRequestProperty("X-Device-Name", URLEncoder.encode(deviceName, "UTF-8"));
        return c;
    }

    /**
     * Verifies the pairing against each candidate host over pinned TLS.
     * Returns the working host, "unauthorized" (token rotated),
     * "fingerprint-mismatch" (PC identity changed / impersonation attempt),
     * "needs-rescan" (pre-TLS pairing without a fingerprint), or null.
     */
    public String hello(Pairing p) {
        if (!p.hasFingerprint()) return "needs-rescan";
        for (String host : p.orderedHosts()) {
            try {
                HttpURLConnection c = open(p, host, "/v1/hello", "POST");
                c.setDoOutput(true);
                c.setFixedLengthStreamingMode(0);
                c.getOutputStream().close();
                int code = c.getResponseCode();
                if (code == 200) {
                    p.activeHost = host;
                    return host;
                }
                if (code == 401) return "unauthorized";
            } catch (IOException e) {
                if (isFingerprintMismatch(e)) return "fingerprint-mismatch";
                // try next host
            }
        }
        return null;
    }

    /**
     * UDP broadcast discovery fallback. Returns found PCs (address only —
     * never a token or fingerprint; trust comes from the QR code alone, so
     * discovery can only update where a paired PC lives, not who it is).
     */
    public List<Pairing> discover(int timeoutMs) {
        List<Pairing> found = new ArrayList<>();
        DatagramSocket socket = null;
        android.net.wifi.WifiManager.MulticastLock lock = null;
        try {
            // Many Android devices filter broadcast/multicast replies
            // unless a multicast lock is held; hold one only for the
            // short discovery window.
            if (appContext != null) {
                android.net.wifi.WifiManager wifi = (android.net.wifi.WifiManager)
                        appContext.getSystemService(android.content.Context.WIFI_SERVICE);
                if (wifi != null) {
                    lock = wifi.createMulticastLock("wasel-discovery");
                    lock.setReferenceCounted(false);
                    lock.acquire();
                }
            }
            socket = new DatagramSocket();
            socket.setBroadcast(true);
            socket.setSoTimeout(400);
            byte[] data = DISCOVER_MAGIC.getBytes(StandardCharsets.UTF_8);
            List<InetAddress> targets = new ArrayList<>();
            targets.add(InetAddress.getByName("255.255.255.255"));
            // Hotspot subnet broadcast (phone is gateway 192.168.43.1).
            targets.add(InetAddress.getByName("192.168.43.255"));
            for (InetAddress t : targets) {
                try {
                    socket.send(new DatagramPacket(data, data.length, t, DISCOVERY_PORT));
                } catch (IOException ignored) {
                }
            }
            long deadline = System.currentTimeMillis() + timeoutMs;
            byte[] buf = new byte[2048];
            while (System.currentTimeMillis() < deadline) {
                DatagramPacket packet = new DatagramPacket(buf, buf.length);
                try {
                    socket.receive(packet);
                } catch (IOException e) {
                    continue;
                }
                try {
                    JSONObject o = new JSONObject(new String(packet.getData(), 0, packet.getLength(), StandardCharsets.UTF_8));
                    if (!"wasel".equals(o.optString("app"))) continue;
                    Pairing p = new Pairing();
                    p.name = o.optString("name", "الكمبيوتر");
                    p.port = o.optInt("port", 47821);
                    JSONArray hosts = o.optJSONArray("hosts");
                    if (hosts != null) {
                        List<String> raw = new ArrayList<>();
                        for (int i = 0; i < hosts.length(); i++) raw.add(hosts.getString(i));
                        p.hosts = filterLanHosts(raw);
                    }
                    String from = packet.getAddress().getHostAddress();
                    if (!isPrivateLanHost(from)) continue;
                    if (!p.hosts.contains(from)) p.hosts.add(0, from);
                    p.activeHost = from;
                    boolean dup = false;
                    for (Pairing q : found) if (q.name.equals(p.name) && q.port == p.port) dup = true;
                    if (!dup) found.add(p);
                } catch (Exception ignored) {
                }
            }
        } catch (IOException ignored) {
        } finally {
            if (socket != null) socket.close();
            if (lock != null && lock.isHeld()) lock.release();
        }
        return found;
    }

    public long uploadState(Pairing p, String transferId) throws Exception {
        HttpURLConnection c = open(p, p.activeHost,
                "/v1/upload-state?transferId=" + URLEncoder.encode(transferId, "UTF-8"), "GET");
        int code;
        try {
            code = c.getResponseCode();
        } catch (IOException e) {
            if (isFingerprintMismatch(e)) throw new FingerprintMismatchException();
            throw e;
        }
        if (code != 200) throw new IOException("upload-state HTTP " + code);
        JSONObject o = new JSONObject(readAll(c.getInputStream()));
        return o.optLong("received", 0);
    }

    /**
     * Streams one file, resuming from whatever the PC already has.
     * Returns the final name on the PC.
     */
    public String upload(Pairing p, String transferId, String fileName, long size,
                         InputStreamFactory streams, Progress progress) throws Exception {
        long offset = 0;
        try {
            offset = uploadState(p, transferId);
            if (offset > size) offset = 0;
        } catch (FingerprintMismatchException e) {
            throw e; // never fall through to sending bytes to an unpinned PC
        } catch (Exception ignored) {
            offset = 0;
        }

        HttpURLConnection c = open(p, p.activeHost, "/v1/upload", "POST");
        c.setDoOutput(true);
        c.setReadTimeout(60000);
        c.setRequestProperty("Content-Type", "application/octet-stream");
        c.setRequestProperty("X-Transfer-Id", transferId);
        c.setRequestProperty("X-File-Name", URLEncoder.encode(fileName, "UTF-8"));
        c.setRequestProperty("X-File-Size", String.valueOf(size));
        c.setRequestProperty("X-Offset", String.valueOf(offset));
        c.setFixedLengthStreamingMode(size - offset);

        long sent = offset;
        long windowStart = System.nanoTime();
        long windowBytes = sent;
        long speed = 0;
        // 1 MiB buffered streaming; progress callbacks throttled to
        // ~5/sec so UI work can never throttle the byte stream.
        try (InputStream in = new BufferedInputStream(streams.open(), 1 << 20);
             OutputStream out = c.getOutputStream()) {
            skipFully(in, offset);
            byte[] buf = new byte[1 << 20];
            int n;
            long lastReport = 0;
            while ((n = in.read(buf)) != -1) {
                out.write(buf, 0, n);
                sent += n;
                long now = System.nanoTime();
                double elapsed = (now - windowStart) / 1e9;
                if (elapsed >= 0.4) {
                    long inst = (long) ((sent - windowBytes) / elapsed);
                    speed = speed == 0 ? inst : (speed * 3 + inst) / 4;
                    windowStart = now;
                    windowBytes = sent;
                }
                if (progress != null && (sent >= size || now - lastReport >= 200_000_000L)) {
                    lastReport = now;
                    progress.onProgress(sent, size, speed);
                }
            }
            out.flush();
        } catch (IOException e) {
            if (isFingerprintMismatch(e)) throw new FingerprintMismatchException();
            throw e;
        }
        int code;
        try {
            code = c.getResponseCode();
        } catch (IOException e) {
            if (isFingerprintMismatch(e)) throw new FingerprintMismatchException();
            throw e;
        }
        String body = readAll(code >= 200 && code < 300 ? c.getInputStream() : c.getErrorStream());
        if (code != 200) {
            throw new IOException("HTTP " + code + " " + body);
        }
        JSONObject o = new JSONObject(body);
        return o.optString("name", fileName);
    }

    /** POSTs JSON to a token endpoint on the paired PC, returns parsed reply. */
    public JSONObject postJson(Pairing p, String path, JSONObject body) throws Exception {
        HttpURLConnection c = open(p, p.activeHost, path, "POST");
        c.setDoOutput(true);
        c.setRequestProperty("Content-Type", "application/json; charset=utf-8");
        byte[] data = body.toString().getBytes(StandardCharsets.UTF_8);
        c.setFixedLengthStreamingMode(data.length);
        try (OutputStream out = c.getOutputStream()) {
            out.write(data);
        } catch (IOException e) {
            if (isFingerprintMismatch(e)) throw new FingerprintMismatchException();
            throw e;
        }
        int code;
        try {
            code = c.getResponseCode();
        } catch (IOException e) {
            if (isFingerprintMismatch(e)) throw new FingerprintMismatchException();
            throw e;
        }
        String text = readAll(code >= 200 && code < 300 ? c.getInputStream() : c.getErrorStream());
        if (code != 200) throw new IOException("HTTP " + code + " " + text);
        return new JSONObject(text);
    }

    /**
     * Picks up the next browse/download command queued by the paired PC
     * (or null). Also reports the user's browsing consent state so the
     * PC UI can show the right message. Same pinned-TLS + token channel
     * as everything else; no other device can queue commands.
     */
    public JSONObject pollCommand(Pairing p, boolean browseEnabled) throws Exception {
        org.json.JSONArray cmds = pollCommands(p, browseEnabled);
        return cmds != null && cmds.length() > 0 ? cmds.optJSONObject(0) : null;
    }

    /**
     * Long-poll batch: the PC holds the request until commands exist
     * (up to ~20s), then returns up to 24 at once so thumbnails and
     * listings are delivered instantly and executed in parallel.
     */
    public org.json.JSONArray pollCommands(Pairing p, boolean browseEnabled)
            throws Exception {
        JSONObject body = new JSONObject();
        body.put("browseEnabled", browseEnabled);
        HttpURLConnection c = open(p, p.activeHost, "/v1/phone/poll", "POST");
        c.setReadTimeout(30000); // long-poll window + margin
        c.setDoOutput(true);
        c.setRequestProperty("Content-Type", "application/json; charset=utf-8");
        byte[] data = body.toString().getBytes(StandardCharsets.UTF_8);
        c.setFixedLengthStreamingMode(data.length);
        try (OutputStream out = c.getOutputStream()) {
            out.write(data);
        } catch (IOException e) {
            if (isFingerprintMismatch(e)) throw new FingerprintMismatchException();
            throw e;
        }
        int code = c.getResponseCode();
        String text = readAll(code >= 200 && code < 300
                ? c.getInputStream() : c.getErrorStream());
        if (code != 200) throw new IOException("HTTP " + code + " " + text);
        JSONObject reply = new JSONObject(text);
        org.json.JSONArray cmds = reply.optJSONArray("commands");
        if (cmds == null) {
            cmds = new org.json.JSONArray();
            JSONObject one = reply.optJSONObject("command");
            if (one != null) cmds.put(one);
        }
        return cmds;
    }

    /** Posts thumbnail/preview JPEG bytes (or an error) for a thumb command. */
    public void postBlob(Pairing p, String commandId, byte[] jpeg, String error)
            throws Exception {
        HttpURLConnection c = open(p, p.activeHost,
                "/v1/phone/blob?id=" + URLEncoder.encode(commandId, "UTF-8"), "POST");
        c.setDoOutput(true);
        c.setRequestProperty("Content-Type", "image/jpeg");
        if (error != null) c.setRequestProperty("X-Wasel-Error", error);
        byte[] data = jpeg == null ? new byte[0] : jpeg;
        c.setFixedLengthStreamingMode(data.length);
        try (OutputStream out = c.getOutputStream()) {
            out.write(data);
        } catch (IOException e) {
            if (isFingerprintMismatch(e)) throw new FingerprintMismatchException();
            throw e;
        }
        int code = c.getResponseCode();
        readAll(code >= 200 && code < 300 ? c.getInputStream() : c.getErrorStream());
        if (code != 200) throw new IOException("blob HTTP " + code);
    }

    /** Posts a folder listing (or error) back for a list command. */
    public void postBrowseResult(Pairing p, String commandId, JSONObject result) throws Exception {
        result.put("id", commandId);
        postJson(p, "/v1/phone/result", result);
    }

    public interface InputStreamFactory {
        InputStream open() throws IOException;
    }

    private static void skipFully(InputStream in, long bytes) throws IOException {
        long remaining = bytes;
        while (remaining > 0) {
            long skipped = in.skip(remaining);
            if (skipped <= 0) {
                if (in.read() == -1) throw new IOException("unexpected EOF while resuming");
                skipped = 1;
            }
            remaining -= skipped;
        }
    }

    private static String readAll(InputStream in) {
        if (in == null) return "";
        StringBuilder sb = new StringBuilder();
        try (BufferedReader r = new BufferedReader(new InputStreamReader(in, StandardCharsets.UTF_8))) {
            String line;
            while ((line = r.readLine()) != null) sb.append(line);
        } catch (IOException ignored) {
        }
        return sb.toString();
    }
}
