package app.wasel.transfer;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.ServiceInfo;
import android.net.wifi.WifiManager;
import android.os.Build;
import android.os.IBinder;
import android.os.PowerManager;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Foreground connection service (v1.5.0): keeps Wasel connected to the
 * paired PC even when the screen turns off or the app is backgrounded —
 * the v1.4 bug where locking the phone killed browsing/transfers.
 *
 * It owns the session loop: hello heartbeat, long-poll for browse /
 * search / thumbnail / download commands (executed in parallel), and
 * pull-download uploads. A partial wake lock + low-latency Wi-Fi lock
 * are held only while this service runs. It runs only while a pairing
 * exists AND the user left «إبقاء الاتصال» on (default on, toggle in
 * the app, stop action in the notification) — clear, user-controlled,
 * and it stops itself when unpaired or switched off.
 *
 * Android 14+ rules honored: declared foregroundServiceType=dataSync
 * with the matching FOREGROUND_SERVICE_DATA_SYNC permission, started
 * only from the foreground app, notification permission requested by
 * the activity. onTimeout (Android 15 dataSync budget) stops cleanly.
 */
public class ConnectionService extends Service {

    static final String ACTION_STOP = "app.wasel.transfer.STOP_CONNECTION";
    static final String ACTION_TRANSFER = "app.wasel.transfer.TRANSFER";
    static final String ACTION_PAUSE = "app.wasel.transfer.PAUSE_TRANSFER";
    static final String ACTION_RESUME = "app.wasel.transfer.RESUME_TRANSFER";
    static final String ACTION_CANCEL = "app.wasel.transfer.CANCEL_TRANSFER";

    // Live service state for the UI: the v1.5.1 failure was silent —
    // the user could not tell whether the service ever started.
    public static volatile boolean isRunning;
    public static volatile String lastStartError = "";
    public static volatile long lastPollOkAt;

    /** One queued phone->PC upload, owned by this service (not the UI). */
    public static final class UploadItem {
        public String uri, name, transferId, state = "waiting", error = "";
        public String relPath, groupId;
        public long size = -1, sent;
    }

    /** One PC-initiated pull download (file or folder child). */
    public static final class PullItem {
        public String fileId, name, transferId, state = "active", relPath, groupId;
        public long size, sent;
    }

    public static final class ItemInfo {
        public String id, name, state;
        public long size, sent;
    }

    public static final class TransferSnapshot {
        public boolean active;
        public long totalBytes, sentBytes, speedBps;
        public int totalFiles, doneFiles, failedFiles;
        public String currentName = "";
        public int pausedFiles, cancelledFiles;
        public final Map<String, String> states = new ConcurrentHashMap<>();
        public final java.util.List<ItemInfo> items =
                java.util.Collections.synchronizedList(new ArrayList<>());
    }

    private static final TransferSnapshot SNAPSHOT = new TransferSnapshot();
    private static final Map<String, UploadItem> QUEUE = new ConcurrentHashMap<>();
    private static final Map<String, PullItem> PULLS = new ConcurrentHashMap<>();
    // Pause/cancel flags by transferId, checked by every upload stream.
    private static final Map<String, String> CONTROLS = new ConcurrentHashMap<>();
    private static final java.util.Set<String> ACTIVE_IDS =
            ConcurrentHashMap.newKeySet();
    public static volatile Runnable transferListener;

    public static TransferSnapshot snapshot() { return SNAPSHOT; }

    private static void notifyTransfer() {
        Runnable r = transferListener;
        if (r != null) r.run();
    }
    private static final String CHANNEL = "wasel_connection";
    private static final int NOTIF_ID = 47821;

    private final ExecutorService loopIo = Executors.newSingleThreadExecutor();
    private final ExecutorService workIo = Executors.newFixedThreadPool(4);
    private final ExecutorService transferIo = Executors.newFixedThreadPool(3);
    private volatile boolean running;
    private WaselClient client;
    private PowerManager.WakeLock wakeLock;
    private WifiManager.WifiLock wifiLock;
    private volatile String statusText = "واصل متصل بالكمبيوتر";
    private long lastHelloAt;
    private long lastDiscoveryAt;

    public static boolean keepConnected(Context ctx) {
        return prefs(ctx).getBoolean("keep_connected", true);
    }

    static SharedPreferences prefs(Context ctx) {
        return ctx.getSharedPreferences("wasel", MODE_PRIVATE);
    }

    /**
     * Starts the service if paired and the user wants the connection
     * kept (or transfers are queued). Returns "" on success or an
     * Arabic reason it could not start — never silent anymore.
     */
    public static String ensureRunning(Context ctx) {
        if (isRunning) return "";
        if (!keepConnected(ctx) && QUEUE.isEmpty()
                && prefs(ctx).getString("pending_uploads", null) == null) {
            lastStartError = "إبقاء الاتصال مقفول";
            return lastStartError;
        }
        if (prefs(ctx).getString("pairing", null) == null) {
            lastStartError = "لسه ما فيش اقتران بالكمبيوتر";
            return lastStartError;
        }
        try {
            Intent i = new Intent(ctx, ConnectionService.class);
            if (Build.VERSION.SDK_INT >= 26) ctx.startForegroundService(i);
            else ctx.startService(i);
            lastStartError = "";
            return "";
        } catch (Exception e) {
            lastStartError = "أندرويد منع تشغيل خدمة الاتصال: "
                    + e.getClass().getSimpleName();
            return lastStartError;
        }
    }

    /** Queue uploads into the service; they survive screen-off/UI death. */
    public static void enqueueUploads(Context ctx, List<UploadItem> items) {
        for (UploadItem it : items) {
            CONTROLS.remove(it.transferId);
            it.state = "waiting";
            QUEUE.put(it.transferId, it);
            SNAPSHOT.states.put(it.transferId, "waiting");
        }
        persistQueue(ctx);
        recomputeSnapshot();
        notifyTransfer();
        try {
            Intent i = new Intent(ctx, ConnectionService.class)
                    .setAction(ACTION_TRANSFER);
            if (Build.VERSION.SDK_INT >= 26) ctx.startForegroundService(i);
            else ctx.startService(i);
        } catch (Exception e) {
            lastStartError = "تعذر تشغيل خدمة النقل: "
                    + e.getClass().getSimpleName();
        }
    }

    private static synchronized void persistQueue(Context ctx) {
        try {
            JSONArray arr = new JSONArray();
            for (UploadItem it : QUEUE.values()) {
                if ("done".equals(it.state) || "cancelled".equals(it.state)) continue;
                JSONObject o = new JSONObject();
                o.put("uri", it.uri); o.put("name", it.name);
                o.put("size", it.size); o.put("transferId", it.transferId);
                o.put("state", it.state);
                if (it.relPath != null) o.put("relPath", it.relPath);
                if (it.groupId != null) o.put("groupId", it.groupId);
                arr.put(o);
            }
            if (arr.length() == 0) {
                prefs(ctx).edit().remove("pending_uploads").apply();
            } else {
                prefs(ctx).edit().putString("pending_uploads", arr.toString()).apply();
            }
        } catch (Exception ignored) {
        }
    }

    private static void recomputeSnapshot() {
        long total = 0, sent = 0;
        int done = 0, failed = 0, paused = 0, cancelled = 0, totalFiles = 0;
        String current = "";
        java.util.List<ItemInfo> items = new ArrayList<>();
        for (UploadItem it : QUEUE.values()) {
            totalFiles++;
            total += Math.max(0, it.size);
            sent += Math.min(Math.max(0, it.sent), Math.max(0, it.size));
            if ("done".equals(it.state)) done++;
            else if ("failed".equals(it.state)) failed++;
            else if ("paused".equals(it.state)) paused++;
            else if ("cancelled".equals(it.state)) cancelled++;
            else if ("sending".equals(it.state) && current.isEmpty()) current = it.name;
            SNAPSHOT.states.put(it.transferId, it.state);
            ItemInfo info = new ItemInfo();
            info.id = it.transferId; info.name = it.name; info.state = it.state;
            info.size = it.size; info.sent = it.sent;
            items.add(info);
        }
        for (PullItem it : PULLS.values()) {
            if ("done".equals(it.state)) continue;
            totalFiles++;
            total += Math.max(0, it.size);
            sent += Math.min(Math.max(0, it.sent), Math.max(0, it.size));
            if ("failed".equals(it.state)) failed++;
            else if ("paused".equals(it.state)) paused++;
            else if ("cancelled".equals(it.state)) cancelled++;
            else if (current.isEmpty()) current = it.name;
            SNAPSHOT.states.put(it.transferId, it.state);
            ItemInfo info = new ItemInfo();
            info.id = it.transferId; info.name = it.name; info.state = it.state;
            info.size = it.size; info.sent = it.sent;
            items.add(info);
        }
        SNAPSHOT.totalBytes = total;
        SNAPSHOT.sentBytes = sent;
        SNAPSHOT.totalFiles = totalFiles;
        SNAPSHOT.doneFiles = done;
        SNAPSHOT.failedFiles = failed;
        SNAPSHOT.pausedFiles = paused;
        SNAPSHOT.cancelledFiles = cancelled;
        SNAPSHOT.currentName = current;
        SNAPSHOT.active = done + failed + paused + cancelled < totalFiles;
        if (!SNAPSHOT.active) SNAPSHOT.speedBps = 0;
        synchronized (SNAPSHOT.items) {
            SNAPSHOT.items.clear();
            SNAPSHOT.items.addAll(items);
        }
    }

    private WaselClient.Control controlFor(String transferId) {
        return () -> {
            String c = CONTROLS.get(transferId);
            if ("pause".equals(c)) return WaselClient.Control.PAUSE;
            if ("cancel".equals(c)) return WaselClient.Control.CANCEL;
            return WaselClient.Control.CONTINUE;
        };
    }

    /** Pause one transfer (UI, notification, or PC control command).
     *  The partial file stays on the PC; resume continues from it. */
    public static void pauseTransfer(Context ctx, String transferId) {
        CONTROLS.put(transferId, "pause");
        UploadItem up = QUEUE.get(transferId);
        if (up != null && !"done".equals(up.state)) up.state = "paused";
        PullItem pull = PULLS.get(transferId);
        if (pull != null && !"done".equals(pull.state)) pull.state = "paused";
        persistQueue(ctx);
        recomputeSnapshot();
        notifyTransfer();
        reportStateAsync(ctx, transferId, "paused");
    }

    public static void resumeTransfer(Context ctx, String transferId) {
        CONTROLS.remove(transferId);
        UploadItem up = QUEUE.get(transferId);
        if (up != null && ("paused".equals(up.state) || "failed".equals(up.state))) {
            up.state = "waiting";
            persistQueue(ctx);
            recomputeSnapshot();
            notifyTransfer();
            ensureRunning(ctx);
            // Nudge the running service to schedule it now.
            try {
                Intent i = new Intent(ctx, ConnectionService.class)
                        .setAction(ACTION_TRANSFER);
                if (Build.VERSION.SDK_INT >= 26) ctx.startForegroundService(i);
                else ctx.startService(i);
            } catch (Exception ignored) {
            }
        }
        PullItem pull = PULLS.get(transferId);
        if (pull != null && "paused".equals(pull.state)) {
            // The PC re-queues the download command on resume; just
            // clear the local pause so it runs when it arrives.
            pull.state = "active";
            recomputeSnapshot();
            notifyTransfer();
        }
        reportStateAsync(ctx, transferId, "active");
    }

    /** Cancel one transfer: streams stop, the PC deletes its partial. */
    public static void cancelTransfer(Context ctx, String transferId) {
        CONTROLS.put(transferId, "cancel");
        UploadItem up = QUEUE.get(transferId);
        if (up != null && !"done".equals(up.state)) up.state = "cancelled";
        PullItem pull = PULLS.get(transferId);
        if (pull != null && !"done".equals(pull.state)) pull.state = "cancelled";
        persistQueue(ctx);
        recomputeSnapshot();
        notifyTransfer();
        reportStateAsync(ctx, transferId, "cancelled");
    }

    private static void reportStateAsync(Context ctx, String transferId, String state) {
        new Thread(() -> {
            try {
                String saved = prefs(ctx).getString("pairing", null);
                if (saved == null) return;
                WaselClient.Pairing pairing = WaselClient.Pairing.fromJson(saved);
                UploadItem up = QUEUE.get(transferId);
                PullItem pull = PULLS.get(transferId);
                String name = up != null ? up.name : pull != null ? pull.name : null;
                long total = up != null ? up.size : pull != null ? pull.size : 0;
                String group = up != null ? up.groupId : pull != null ? pull.groupId : null;
                String rel = up != null ? up.relPath : pull != null ? pull.relPath : null;
                WaselClient c = new WaselClient(
                        Build.MODEL != null ? Build.MODEL : "Android");
                c.setContext(ctx.getApplicationContext());
                c.postTransferState(pairing, transferId, state, name, total, group, rel);
            } catch (Exception ignored) {
            }
        }).start();
    }

    /** Wi-Fi band/link/signal for the speed diagnostic (best effort:
     *  some OEMs hide frequency without location permission). */
    public static JSONObject wifiInfo(Context ctx) {
        try {
            WifiManager wifi = (WifiManager) ctx.getApplicationContext()
                    .getSystemService(WIFI_SERVICE);
            if (wifi == null) return null;
            android.net.wifi.WifiInfo info = wifi.getConnectionInfo();
            if (info == null) return null;
            JSONObject o = new JSONObject();
            o.put("freqMHz", Build.VERSION.SDK_INT >= 21 ? info.getFrequency() : -1);
            o.put("linkMbps", info.getLinkSpeed());
            o.put("rssi", info.getRssi());
            return o;
        } catch (Exception e) {
            return null;
        }
    }

    /** Cable link state (v1.6.1): USB tethering interface present?
     *  Mobile data on? Reported to the PC with every poll so both
     *  UIs can show «متصل بالكابل ⚡» and warn about the data plan. */
    public static JSONObject linkInfo(Context ctx) {
        JSONObject o = new JSONObject();
        try {
            o.put("cable", cableTetheringActive());
            o.put("mobileDataOn", mobileDataOn(ctx));
        } catch (Exception ignored) {
        }
        return o;
    }

    public static boolean cableTetheringActive() {
        try {
            java.util.Enumeration<java.net.NetworkInterface> ifs =
                    java.net.NetworkInterface.getNetworkInterfaces();
            while (ifs != null && ifs.hasMoreElements()) {
                java.net.NetworkInterface ni = ifs.nextElement();
                if (!ni.isUp() || ni.isLoopback()) continue;
                String name = ni.getName() == null ? ""
                        : ni.getName().toLowerCase(java.util.Locale.US);
                boolean named = name.contains("rndis") || name.contains("usb")
                        || name.contains("ncm") || name.startsWith("tether");
                java.util.Enumeration<java.net.InetAddress> addrs =
                        ni.getInetAddresses();
                while (addrs.hasMoreElements()) {
                    String ip = addrs.nextElement().getHostAddress();
                    if (ip != null && ip.startsWith("192.168.42.")) return true;
                    if (named && ip != null && ip.contains(".")) return true;
                }
            }
        } catch (Exception ignored) {
        }
        return false;
    }

    public static boolean mobileDataOn(Context ctx) {
        try {
            android.telephony.TelephonyManager tm =
                    (android.telephony.TelephonyManager) ctx.getApplicationContext()
                            .getSystemService(Context.TELEPHONY_SERVICE);
            if (tm != null && Build.VERSION.SDK_INT >= 26) {
                return tm.isDataEnabled();
            }
        } catch (Exception ignored) {
        }
        return false;
    }

    public static void stop(Context ctx) {
        try {
            ctx.stopService(new Intent(ctx, ConnectionService.class));
        } catch (Exception ignored) {
        }
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }

    @Override
    public void onCreate() {
        super.onCreate();
        client = new WaselClient(Build.MODEL != null ? Build.MODEL : "Android");
        client.setContext(getApplicationContext());
        createChannel();
        Notification n = buildNotification(statusText);
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(NOTIF_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
        } else if (Build.VERSION.SDK_INT >= 29) {
            startForeground(NOTIF_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
        } else {
            startForeground(NOTIF_ID, n);
        }
        acquireLocks();
        running = true;
        isRunning = true;
        lastStartError = "";
        loadPendingUploads();
        loopIo.execute(this::sessionLoop);
        scheduleQueuedUploads();
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        if (intent != null && intent.getAction() != null
                && intent.getAction().startsWith("app.wasel.transfer.")
                && intent.hasExtra("transferId")) {
            String id = intent.getStringExtra("transferId");
            if (ACTION_PAUSE.equals(intent.getAction())) pauseTransfer(this, id);
            else if (ACTION_RESUME.equals(intent.getAction())) resumeTransfer(this, id);
            else if (ACTION_CANCEL.equals(intent.getAction())) cancelTransfer(this, id);
            scheduleQueuedUploads();
            return START_STICKY;
        }
        if (intent != null && ACTION_STOP.equals(intent.getAction())) {
            prefs(this).edit().putBoolean("keep_connected", false).apply();
            if (SNAPSHOT.active) {
                // A transfer in flight keeps the service (and locks)
                // until it finishes — screen off or not.
                setStatus("بنكمّل نقل الملفات حتى والشاشة مقفولة…");
                return START_STICKY;
            }
            stopSelf();
            return START_NOT_STICKY;
        }
        scheduleQueuedUploads();
        return START_STICKY;
    }

    @Override
    public void onTaskRemoved(Intent rootIntent) {
        // Swiping the app away must not kill an active transfer/session.
        if (keepConnected(this) || SNAPSHOT.active) ensureRunning(this);
        super.onTaskRemoved(rootIntent);
    }

    @Override
    public void onTimeout(int startId) {
        // Android 15 dataSync time budget exhausted: record why, stop
        // cleanly; pending uploads stay persisted and resume next start.
        lastStartError = "أندرويد وقّف خدمة الاتصال مؤقتًا (حد وقت النظام) — "
                + "افتح التطبيق وهيكمل لوحده";
        stopSelf();
    }

    @Override
    public void onDestroy() {
        running = false;
        isRunning = false;
        releaseLocks();
        loopIo.shutdownNow();
        workIo.shutdownNow();
        transferIo.shutdownNow();
        super.onDestroy();
    }

    // ------------------------------------------------------------ session loop

    private WaselClient.Pairing loadPairing() {
        String saved = prefs(this).getString("pairing", null);
        if (saved == null) return null;
        try {
            return WaselClient.Pairing.fromJson(saved);
        } catch (Exception e) {
            return null;
        }
    }

    private void savePairing(WaselClient.Pairing p) {
        try {
            prefs(this).edit().putString("pairing", p.toJson().toString()).apply();
        } catch (Exception ignored) {
        }
    }

    private boolean browseEnabled() {
        return prefs(this).getBoolean("browse_enabled", false);
    }

    private void sessionLoop() {
        long backoffMs = 1000;
        while (running) {
            try {
                if (!keepConnected(this) && !SNAPSHOT.active && QUEUE.isEmpty()) {
                    stopSelf();
                    return;
                }
                WaselClient.Pairing pairing = loadPairing();
                if (pairing == null || !pairing.hasFingerprint()) {
                    stopSelf();
                    return;
                }
                long now = System.currentTimeMillis();
                if (now - lastHelloAt > 10000) {
                    lastHelloAt = now;
                    String r = client.hello(pairing);
                    if (r != null && !"unauthorized".equals(r)
                            && !"fingerprint-mismatch".equals(r)
                            && !"needs-rescan".equals(r)) {
                        savePairing(pairing);
                        setStatus("واصل متصل بـ " + pairing.name
                                + (WaselClient.isCableHost(pairing.activeHost)
                                        ? " — بالكابل ⚡ أسرع حاجة"
                                        : " — النقل محلي ومشفّر"));
                    } else if (r == null && now - lastDiscoveryAt > 15000) {
                        lastDiscoveryAt = now;
                        rediscover(pairing);
                    }
                }
                // Long-poll: returns instantly when the PC queues work,
                // otherwise holds ~20s — screen off included, because
                // this service + wake/wifi locks keep the CPU/network up.
                org.json.JSONArray cmds = client.pollCommands(pairing, browseEnabled(), wifiInfo(this), linkInfo(this));
                lastPollOkAt = System.currentTimeMillis();
                backoffMs = 1000;
                if (cmds != null) {
                    for (int i = 0; i < cmds.length(); i++) {
                        JSONObject cmd = cmds.optJSONObject(i);
                        if (cmd == null) continue;
                        final WaselClient.Pairing p = pairing;
                        workIo.execute(() -> handleCommand(p, cmd));
                    }
                }
            } catch (Exception e) {
                // Doze/network blip: resilient reconnect with backoff;
                // queued commands and transfers resume on their own.
                sleep(backoffMs);
                backoffMs = Math.min(backoffMs * 2, 15000);
            }
        }
    }

    private void rediscover(WaselClient.Pairing pairing) {
        try {
            for (WaselClient.Pairing found : client.discover(1800)) {
                java.util.List<String> oldHosts = pairing.hosts;
                int oldPort = pairing.port;
                String oldActive = pairing.activeHost;
                pairing.hosts = found.hosts;
                pairing.port = found.port;
                pairing.activeHost = found.activeHost;
                String r = client.hello(pairing);
                if (r != null && !"unauthorized".equals(r)
                        && !"fingerprint-mismatch".equals(r)
                        && !"needs-rescan".equals(r)) {
                    if (!found.name.equals(pairing.name)) pairing.name = found.name;
                    savePairing(pairing);
                    setStatus("واصل متصل بـ " + pairing.name
                            + (WaselClient.isCableHost(pairing.activeHost)
                                    ? " — بالكابل ⚡ أسرع حاجة"
                                    : " — النقل محلي ومشفّر"));
                    return;
                }
                pairing.hosts = oldHosts;
                pairing.port = oldPort;
                pairing.activeHost = oldActive;
                if ("fingerprint-mismatch".equals(r)) return;
            }
        } catch (Exception ignored) {
        }
    }

    private void handleCommand(WaselClient.Pairing pairing, JSONObject cmd) {
        String id = cmd.optString("id");
        String type = cmd.optString("type");
        SharedPreferences prefs = prefs(this);
        String saf = prefs.getString("saf_tree_uri", null);
        String dlSaf = prefs.getString("downloads_tree_uri", null);
        try {
            // Control commands are always honored (they stop work, they
            // never expose files), even with browsing consent OFF.
            if ("control".equals(type)) {
                String transferId = cmd.optString("transferId");
                String action = cmd.optString("action");
                if ("pause".equals(action)) pauseTransfer(this, transferId);
                else if ("resume".equals(action)) resumeTransfer(this, transferId);
                else if ("cancel".equals(action)) cancelTransfer(this, transferId);
                return;
            }
            if (!browseEnabled()) {
                if ("list".equals(type) || "search".equals(type)) {
                    JSONObject res = new JSONObject();
                    res.put("ok", false);
                    res.put("error", "browse_disabled");
                    res.put("path", cmd.optString("path", "root"));
                    client.postBrowseResult(pairing, id, res);
                } else if ("thumb".equals(type)) {
                    client.postBlob(pairing, id, null, "browse_disabled");
                } else if ("fetch".equals(type)) {
                    client.postFetchError(pairing, cmd.optString("fetchId"),
                            "browse_disabled");
                }
                return;
            }
            switch (type) {
                case "list": {
                    JSONObject res;
                    try {
                        res = PhoneFiles.list(this, cmd.optString("path", "root"),
                                saf, dlSaf, cmd.optInt("offset", 0),
                                cmd.optInt("limit", 120), cmd.optBoolean("refresh"));
                    } catch (Exception e) {
                        res = errorResult(e, cmd.optString("path", "root"));
                    }
                    client.postBrowseResult(pairing, id, res);
                    break;
                }
                case "search": {
                    JSONObject res;
                    try {
                        res = PhoneFiles.search(this, cmd.optString("query"),
                                saf, dlSaf, cmd.optInt("offset", 0),
                                cmd.optInt("limit", 120));
                    } catch (Exception e) {
                        res = errorResult(e, "search");
                    }
                    client.postBrowseResult(pairing, id, res);
                    break;
                }
                case "thumb": {
                    if (SNAPSHOT.active) {
                        // Yield the link to the transfer; the PC UI
                        // retries and the tile fills in after.
                        client.postBlob(pairing, id, null, "busy_transfer");
                        break;
                    }
                    try {
                        byte[] jpeg = PhoneFiles.thumbnail(this,
                                cmd.optString("fileId"), saf, dlSaf,
                                "preview".equals(cmd.optString("variant")));
                        client.postBlob(pairing, id, jpeg, null);
                    } catch (Exception e) {
                        client.postBlob(pairing, id, null,
                                String.valueOf(e.getMessage()));
                    }
                    break;
                }
                case "fetch": {
                    // Explorer (WebDAV) read: stream the requested range.
                    try {
                        PhoneFiles.Opened opened = PhoneFiles.open(
                                this, cmd.optString("fileId"), saf, dlSaf);
                        long offset = cmd.optLong("fetchOffset", 0);
                        long length = cmd.optLong("fetchLength", opened.size);
                        if (offset < 0) offset = 0;
                        if (offset + length > opened.size) {
                            length = Math.max(0, opened.size - offset);
                        }
                        client.postFetchStream(pairing, cmd.optString("fetchId"),
                                opened.uri, offset, length);
                    } catch (Exception e) {
                        try {
                            client.postFetchError(pairing,
                                    cmd.optString("fetchId"),
                                    String.valueOf(e.getMessage()));
                        } catch (Exception ignored) {
                        }
                    }
                    break;
                }
                case "download": {
                    String transferId = cmd.optString("transferId");
                    if (transferId.isEmpty()) {
                        transferId = "pull-" + UUID.randomUUID().toString();
                    }
                    PullItem pull = new PullItem();
                    pull.fileId = cmd.optString("fileId");
                    pull.name = cmd.optString("name", "ملف");
                    pull.size = cmd.optLong("size", 0);
                    pull.transferId = transferId;
                    pull.relPath = cmd.optString("relPath", null);
                    pull.groupId = cmd.optString("groupId", null);
                    if (pull.relPath != null && pull.relPath.isEmpty()) pull.relPath = null;
                    if (pull.groupId != null && pull.groupId.isEmpty()) pull.groupId = null;
                    PULLS.put(transferId, pull);
                    String ctl = CONTROLS.get(transferId);
                    if ("cancel".equals(ctl)) {
                        pull.state = "cancelled";
                        recomputeSnapshot(); notifyTransfer();
                        break;
                    }
                    if ("pause".equals(ctl)) {
                        pull.state = "paused";
                        recomputeSnapshot(); notifyTransfer();
                        break;
                    }
                    PhoneFiles.Opened opened = PhoneFiles.open(
                            this, pull.fileId, saf, dlSaf);
                    pull.name = opened.name;
                    pull.size = opened.size;
                    pull.state = "active";
                    recomputeSnapshot(); notifyTransfer();
                    setStatus("الكمبيوتر بينزّل: " + opened.name);
                    final String tid = transferId;
                    try {
                        uploadWithRetry(pairing, transferId, opened.name, opened.size,
                                opened.uri, pull.relPath, pull.groupId,
                                (sent, size, speed) -> {
                                    pull.sent = sent;
                                    SNAPSHOT.speedBps = speed;
                                    recomputeSnapshot();
                                    notifyTransfer();
                                    setTransferStatus("الكمبيوتر بينزّل: " + opened.name,
                                            sent, size, tid);
                                });
                        pull.state = "done";
                        pull.sent = pull.size;
                        setStatus("وصل للكمبيوتر: " + opened.name);
                    } catch (WaselClient.PausedException e) {
                        pull.state = "paused";
                        setStatus("النقل موقوف مؤقتًا: " + opened.name);
                    } catch (WaselClient.CancelledException e) {
                        pull.state = "cancelled";
                        setStatus("اتلغى نقل: " + opened.name);
                    }
                    recomputeSnapshot(); notifyTransfer();
                    break;
                }
                default:
                    break;
            }
        } catch (Exception e) {
            setStatus("واصل متصل — حصلت مشكلة في طلب من الكمبيوتر");
        }
    }

    private JSONObject errorResult(Exception e, String path) throws Exception {
        JSONObject res = new JSONObject();
        res.put("ok", false);
        res.put("error", String.valueOf(e.getMessage()));
        res.put("path", path);
        return res;
    }

    private void sleep(long ms) {
        try {
            Thread.sleep(ms);
        } catch (InterruptedException ignored) {
        }
    }

    // ------------------------------------------------------ upload engine
    // Phone->PC uploads are owned HERE, not by the Activity: locking
    // the screen, backgrounding, or swiping the app away cannot stop
    // them. The queue is persisted, so even process death resumes.

    private void loadPendingUploads() {
        String saved = prefs(this).getString("pending_uploads", null);
        if (saved == null) return;
        try {
            JSONArray arr = new JSONArray(saved);
            for (int i = 0; i < arr.length(); i++) {
                JSONObject o = arr.optJSONObject(i);
                if (o == null) continue;
                UploadItem it = new UploadItem();
                it.uri = o.optString("uri");
                it.name = o.optString("name", "ملف");
                it.size = o.optLong("size", -1);
                it.transferId = o.optString("transferId");
                it.relPath = o.optString("relPath", null);
                it.groupId = o.optString("groupId", null);
                if ("paused".equals(o.optString("state"))) {
                    it.state = "paused";
                    CONTROLS.put(it.transferId, "pause");
                }
                if (!it.uri.isEmpty() && !it.transferId.isEmpty()) {
                    QUEUE.put(it.transferId, it);
                }
            }
            recomputeSnapshot();
        } catch (Exception ignored) {
        }
    }

    private void scheduleQueuedUploads() {
        for (UploadItem it : new ArrayList<>(QUEUE.values())) {
            if ("done".equals(it.state) || "failed".equals(it.state)
                    || "paused".equals(it.state) || "cancelled".equals(it.state)) continue;
            if (!ACTIVE_IDS.add(it.transferId)) continue;
            transferIo.execute(() -> runUpload(it));
        }
    }

    private void runUpload(UploadItem it) {
        try {
            WaselClient.Pairing pairing = loadPairing();
            if (pairing == null) throw new Exception("لسه ما فيش اقتران");
            android.net.Uri uri = android.net.Uri.parse(it.uri);
            if (it.size < 0) {
                it.size = materialize(it, uri);
                uri = android.net.Uri.parse(it.uri);
            }
            it.state = "sending";
            recomputeSnapshot(); notifyTransfer();
            uploadWithRetry(pairing, it.transferId, it.name, it.size,
                    uri, it.relPath, it.groupId,
                    (sent, size, speed) -> {
                        it.sent = sent;
                        SNAPSHOT.speedBps = speed;
                        recomputeSnapshot();
                        notifyTransfer();
                        setTransferStatus("بيتنقل للكمبيوتر: " + it.name,
                                sent, size, it.transferId);
                    });
            it.state = "done";
            it.sent = it.size;
            setStatus("وصل للكمبيوتر: " + it.name);
        } catch (WaselClient.PausedException e) {
            it.state = "paused";
            setStatus("النقل موقوف مؤقتًا: " + it.name + " — هيكمّل من حيث وقف");
        } catch (WaselClient.CancelledException e) {
            it.state = "cancelled";
            setStatus("اتلغى نقل: " + it.name);
        } catch (Exception e) {
            it.state = "failed";
            it.error = String.valueOf(e.getMessage());
            setStatus("ما وصلش: " + it.name + " — افتح التطبيق ودوس إرسال وهيكمّل");
        } finally {
            ACTIVE_IDS.remove(it.transferId);
            recomputeSnapshot();
            persistQueue(this);
            notifyTransfer();
            if (!SNAPSHOT.active && !keepConnected(this)) stopSelf();
        }
    }

    private long materialize(UploadItem it, android.net.Uri uri) throws Exception {
        File tmp = new File(getCacheDir(), "wasel-" + it.transferId);
        try (InputStream in = getContentResolver().openInputStream(uri);
             OutputStream out = new FileOutputStream(tmp)) {
            byte[] buf = new byte[256 * 1024];
            int n;
            while ((n = in.read(buf)) != -1) out.write(buf, 0, n);
        }
        it.uri = android.net.Uri.fromFile(tmp).toString();
        persistQueue(this);
        return tmp.length();
    }

    /**
     * Upload with automatic resume/reconnect: a doze/network blip
     * mid-transfer retries with backoff and resumes from the ranges
     * the PC already has, instead of failing. Large files use parallel
     * range streams; pause/cancel stop immediately and never retry.
     */
    private void uploadWithRetry(WaselClient.Pairing pairing, String transferId,
                                 String name, long size, android.net.Uri uri,
                                 String relPath, String groupId,
                                 WaselClient.Progress progress) throws Exception {
        Exception last = null;
        long[] delays = {0, 2000, 5000, 10000, 20000, 30000};
        for (long delay : delays) {
            String ctl = CONTROLS.get(transferId);
            if ("pause".equals(ctl)) throw new WaselClient.PausedException();
            if ("cancel".equals(ctl)) throw new WaselClient.CancelledException();
            if (delay > 0) {
                sleep(delay);
                String r = client.hello(pairing);
                if (r == null) rediscover(pairing);
                savePairing(pairing);
            }
            try {
                if (WaselClient.shouldParallel(size)) {
                    client.uploadParallel(pairing, transferId, name, size, uri,
                            progress, controlFor(transferId), relPath, groupId);
                } else {
                    client.upload(pairing, transferId, name, size,
                            () -> getContentResolver().openInputStream(uri),
                            progress, controlFor(transferId), relPath, groupId);
                }
                return;
            } catch (WaselClient.PausedException | WaselClient.CancelledException e) {
                throw e;
            } catch (Exception e) {
                if (WaselClient.isFingerprintMismatch(e)) throw e;
                last = e;
            }
        }
        throw last != null ? last : new Exception("upload failed");
    }

    private long lastTransferNotifAt;
    private void setTransferStatus(String text, long sent, long size, String transferId) {
        long now = System.currentTimeMillis();
        if (now - lastTransferNotifAt < 1200 && sent < size) return;
        lastTransferNotifAt = now;
        statusText = text + " · " + Ui.fmtSize(sent) + " / " + Ui.fmtSize(size)
                + " — هيكمّل حتى والشاشة مقفولة";
        NotificationManager nm = getSystemService(NotificationManager.class);
        if (nm != null) {
            Notification.Builder b = notificationBuilder(statusText, transferId);
            if (size > 0) b.setProgress(1000,
                    (int) Math.min(1000, sent * 1000 / size), false);
            nm.notify(NOTIF_ID, b.build());
        }
    }

    // ------------------------------------------------------------ notification

    private void createChannel() {
        if (Build.VERSION.SDK_INT < 26) return;
        NotificationManager nm = getSystemService(NotificationManager.class);
        if (nm == null) return;
        NotificationChannel ch = new NotificationChannel(CHANNEL,
                "اتصال واصل بالكمبيوتر", NotificationManager.IMPORTANCE_LOW);
        ch.setDescription("بيفضل الاتصال شغال حتى والشاشة مقفولة عشان النقل ما يفصلش");
        nm.createNotificationChannel(ch);
    }

    private Notification buildNotification(String text) {
        return notificationBuilder(text).build();
    }

    private Notification.Builder notificationBuilder(String text) {
        return notificationBuilder(text, null);
    }

    private Notification.Builder notificationBuilder(String text, String transferId) {
        Intent open = new Intent(this, MainActivity.class);
        PendingIntent openPi = PendingIntent.getActivity(this, 0, open,
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        Intent stop = new Intent(this, ConnectionService.class)
                .setAction(ACTION_STOP);
        PendingIntent stopPi = PendingIntent.getService(this, 1, stop,
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        Notification.Builder b = Build.VERSION.SDK_INT >= 26
                ? new Notification.Builder(this, CHANNEL)
                : new Notification.Builder(this);
        b.setSmallIcon(R.drawable.ic_logo)
                .setContentTitle("واصل")
                .setContentText(text)
                .setStyle(new Notification.BigTextStyle().bigText(text))
                .setContentIntent(openPi)
                .setOngoing(true)
                .setOnlyAlertOnce(true);
        if (transferId != null) {
            boolean paused = "pause".equals(CONTROLS.get(transferId));
            b.addAction(0, paused ? "استئناف" : "إيقاف مؤقت",
                    transferAction(paused ? ACTION_RESUME : ACTION_PAUSE, transferId, 2));
            b.addAction(0, "إلغاء النقل",
                    transferAction(ACTION_CANCEL, transferId, 3));
        }
        b.addAction(0, "إيقاف الاتصال", stopPi);
        return b;
    }

    private PendingIntent transferAction(String action, String transferId, int code) {
        Intent i = new Intent(this, ConnectionService.class)
                .setAction(action)
                .putExtra("transferId", transferId);
        return PendingIntent.getService(this, code, i,
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
    }

    private void setStatus(String text) {
        if (text.equals(statusText)) return;
        statusText = text;
        NotificationManager nm = getSystemService(NotificationManager.class);
        if (nm != null) nm.notify(NOTIF_ID, buildNotification(text));
    }

    // ------------------------------------------------------------------ locks

    private void acquireLocks() {
        try {
            PowerManager pm = (PowerManager) getSystemService(POWER_SERVICE);
            if (pm != null) {
                wakeLock = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK,
                        "wasel:connection");
                wakeLock.setReferenceCounted(false);
                wakeLock.acquire();
            }
        } catch (Exception ignored) {
        }
        try {
            WifiManager wifi = (WifiManager) getApplicationContext()
                    .getSystemService(WIFI_SERVICE);
            if (wifi != null) {
                int mode = Build.VERSION.SDK_INT >= 29
                        ? WifiManager.WIFI_MODE_FULL_LOW_LATENCY
                        : WifiManager.WIFI_MODE_FULL_HIGH_PERF;
                wifiLock = wifi.createWifiLock(mode, "wasel:connection");
                wifiLock.setReferenceCounted(false);
                wifiLock.acquire();
            }
        } catch (Exception ignored) {
        }
    }

    private void releaseLocks() {
        try {
            if (wakeLock != null && wakeLock.isHeld()) wakeLock.release();
        } catch (Exception ignored) {
        }
        try {
            if (wifiLock != null && wifiLock.isHeld()) wifiLock.release();
        } catch (Exception ignored) {
        }
    }
}
