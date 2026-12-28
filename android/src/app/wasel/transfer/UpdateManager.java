package app.wasel.transfer;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;

/**
 * In-app updates for Android.
 *
 * Android outside Google Play cannot install updates silently: the app
 * downloads the new APK itself, verifies its SHA-256 against the update
 * manifest, then hands it to the system installer for ONE confirmation
 * tap. App data and the QR pairing survive — no uninstall, no manual
 * reinstall. The new APK must be signed with the same key as the
 * installed one, which the release process guarantees.
 *
 * Manifest format is shared with Windows; see PROTOCOL.md.
 */
final class UpdateManager {

    static final int CURRENT_VERSION_CODE = 10;
    static final String CURRENT_VERSION_NAME = "1.4.0";

    /** Embedded update source (GitHub Releases). Hidden from the user:
     *  the updates card is one button, no link handling at all. */
    static final String DEFAULT_MANIFEST_URL =
            "https://github.com/ydndnj5-beep/wasel/releases/latest/download/update-manifest.json";

    static final class Manifest {
        String version;
        int versionCode;
        String notes;
        String androidUrl;
        String androidSha256;
        long androidSize;
    }

    interface Progress {
        void onProgress(long downloaded, long total);
    }

    private UpdateManager() {}

    // ------------------------------------------------------------ URL rules

    /** HTTPS required for anything remote; http only for localhost tests. */
    static String validateUrl(String raw) {
        if (raw == null || raw.trim().isEmpty()) return "الرابط فاضي";
        try {
            URL u = new URL(raw.trim());
            if ("https".equals(u.getProtocol())) return null;
            if ("http".equals(u.getProtocol())) {
                String host = u.getHost();
                if ("localhost".equals(host) || "127.0.0.1".equals(host) || "::1".equals(host)) {
                    return null;
                }
                return "لازم رابط التحديث يكون HTTPS عشان التحديث يوصل بأمان";
            }
            return "لازم رابط التحديث يبدأ بـ https://";
        } catch (Exception e) {
            return "الرابط غير صالح";
        }
    }

    /**
     * Appends a unique t=<millis> query parameter so no cache (CDN, proxy,
     * HttpURLConnection) can serve a stale manifest or APK. Validation runs
     * on the result too, so this can never weaken the URL rules.
     */
    static String cacheBust(String raw) throws Exception {
        String error = validateUrl(raw);
        if (error != null) throw new Exception(error);
        String url = raw.trim();
        String sep = url.contains("?") ? "&" : "?";
        String busted = url + sep + "t=" + System.currentTimeMillis();
        error = validateUrl(busted);
        if (error != null) throw new Exception(error);
        return busted;
    }

    static boolean isNewer(Manifest m) {
        if (m.versionCode > 0) return m.versionCode > CURRENT_VERSION_CODE;
        return compareVersions(m.version, CURRENT_VERSION_NAME) > 0;
    }

    static int compareVersions(String a, String b) {
        String[] pa = (a == null ? "" : a).split("\\.");
        String[] pb = (b == null ? "" : b).split("\\.");
        for (int i = 0; i < Math.max(pa.length, pb.length); i++) {
            int na = i < pa.length ? leadingInt(pa[i]) : 0;
            int nb = i < pb.length ? leadingInt(pb[i]) : 0;
            if (na != nb) return na < nb ? -1 : 1;
        }
        return 0;
    }

    private static int leadingInt(String s) {
        int end = 0;
        while (end < s.length() && Character.isDigit(s.charAt(end))) end++;
        if (end == 0) return 0;
        try {
            return Integer.parseInt(s.substring(0, end));
        } catch (NumberFormatException e) {
            return 0;
        }
    }

    // ------------------------------------------------------------- manifest

    static Manifest parseManifest(String json) throws Exception {
        JSONObject o = new JSONObject(json);
        String app = o.optString("app", "wasel");
        if (!"wasel".equals(app)) throw new Exception("ملف التحديثات ده مش بتاع «واصل»");
        Manifest m = new Manifest();
        m.version = o.optString("version", "");
        m.versionCode = o.optInt("versionCode", 0);
        m.notes = o.optString("notes", "");
        if (m.version.isEmpty()) throw new Exception("ملف التحديثات ناقص رقم الإصدار");
        JSONObject android = o.optJSONObject("android");
        if (android != null) {
            m.androidUrl = android.optString("url", "");
            m.androidSha256 = android.optString("sha256", "").trim().toLowerCase(java.util.Locale.US);
            m.androidSize = android.optLong("size", 0);
        }
        return m;
    }

    static Manifest fetchManifest(String manifestUrl) throws Exception {
        String error = validateUrl(manifestUrl);
        if (error != null) throw new Exception(error);
        HttpURLConnection c = openFollowingRedirects(cacheBust(manifestUrl), 20000);
        try {
            if (c.getResponseCode() != 200) {
                throw new Exception("رابط التحديثات رد بخطأ (" + c.getResponseCode() + ")");
            }
            String body = readAll(c.getInputStream(), 1 << 20);
            return parseManifest(body);
        } finally {
            c.disconnect();
        }
    }

    // ------------------------------------------------------------- download

    /**
     * Downloads the APK to dest while hashing; keeps it only if size (when
     * known) and SHA-256 match the manifest. Throws Arabic errors.
     */
    static File downloadApk(Manifest m, File dest, Progress progress) throws Exception {
        String error = validateUrl(m.androidUrl);
        if (error != null) throw new Exception(error);
        if (m.androidSha256 == null || m.androidSha256.length() != 64) {
            throw new Exception("ملف التحديثات ناقص بصمة التحقق SHA-256 لنسخة الأندرويد");
        }
        HttpURLConnection c = openFollowingRedirects(cacheBust(m.androidUrl), 30000);
        try {
            if (c.getResponseCode() != 200) {
                throw new Exception("تنزيل التحديث فشل (" + c.getResponseCode() + ")");
            }
            long total = m.androidSize > 0 ? m.androidSize : c.getContentLengthLong();
            MessageDigest digest = MessageDigest.getInstance("SHA-256");
            long done = 0;
            File parent = dest.getParentFile();
            if (parent != null) parent.mkdirs();
            try (InputStream in = c.getInputStream();
                 FileOutputStream out = new FileOutputStream(dest)) {
                byte[] buf = new byte[128 * 1024];
                int n;
                while ((n = in.read(buf)) != -1) {
                    out.write(buf, 0, n);
                    digest.update(buf, 0, n);
                    done += n;
                    if (progress != null) progress.onProgress(done, total);
                }
            } catch (Exception e) {
                dest.delete();
                throw new Exception("انقطع تنزيل التحديث في النص — حاول تاني");
            }
            if (m.androidSize > 0 && done != m.androidSize) {
                dest.delete();
                throw new Exception("حجم التحديث اللي نزل مش مطابق للمتوقع، فرفضناه حفاظًا على أمانك");
            }
            String got = toHex(digest.digest());
            if (!got.equals(m.androidSha256)) {
                dest.delete();
                throw new Exception("بصمة التحقق SHA-256 مش مطابقة، فرفضنا التحديث حفاظًا على أمانك");
            }
            return dest;
        } finally {
            c.disconnect();
        }
    }

    /**
     * Manual redirect handling so every hop is re-validated with the URL
     * rules (GitHub Releases -> signed HTTPS URL is fine; downgrading to
     * plain HTTP is refused).
     */
    private static HttpURLConnection openFollowingRedirects(String url, int timeoutMs) throws Exception {
        String current = url;
        for (int hop = 0; hop <= 8; hop++) {
            String error = validateUrl(current);
            if (error != null) throw new Exception(error);
            HttpURLConnection c = (HttpURLConnection) new URL(current).openConnection();
            c.setInstanceFollowRedirects(false);
            c.setConnectTimeout(timeoutMs);
            c.setReadTimeout(60000);
            c.setUseCaches(false);
            c.setRequestProperty("Cache-Control", "no-cache, no-store, max-age=0");
            c.setRequestProperty("Pragma", "no-cache");
            c.setRequestProperty("User-Agent", "Wasel/" + CURRENT_VERSION_NAME + " (Android)");
            int code = c.getResponseCode();
            if (code == 301 || code == 302 || code == 303 || code == 307 || code == 308) {
                String location = c.getHeaderField("Location");
                c.disconnect();
                if (location == null || location.isEmpty()) {
                    throw new Exception("رابط التحديث بيحوّل لمكان مش معروف");
                }
                current = new URL(new URL(current), location).toString();
                continue;
            }
            return c;
        }
        throw new Exception("تحويلات كتير في رابط التحديث");
    }

    private static String readAll(InputStream in, int maxBytes) throws Exception {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        byte[] buf = new byte[8192];
        int n;
        while ((n = in.read(buf)) != -1) {
            out.write(buf, 0, n);
            if (out.size() > maxBytes) throw new Exception("ملف التحديثات كبير زيادة عن اللزوم");
        }
        return new String(out.toByteArray(), StandardCharsets.UTF_8);
    }

    private static String toHex(byte[] bytes) {
        StringBuilder sb = new StringBuilder(bytes.length * 2);
        for (byte b : bytes) sb.append(String.format(java.util.Locale.US, "%02x", b));
        return sb.toString();
    }
}
