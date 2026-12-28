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

import org.json.JSONObject;

import java.util.UUID;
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
    private static final String CHANNEL = "wasel_connection";
    private static final int NOTIF_ID = 47821;

    private final ExecutorService loopIo = Executors.newSingleThreadExecutor();
    private final ExecutorService workIo = Executors.newFixedThreadPool(4);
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

    /** Starts the service if paired and the user wants the connection kept. */
    public static void ensureRunning(Context ctx) {
        if (!keepConnected(ctx)) return;
        if (prefs(ctx).getString("pairing", null) == null) return;
        try {
            Intent i = new Intent(ctx, ConnectionService.class);
            if (Build.VERSION.SDK_INT >= 26) ctx.startForegroundService(i);
            else ctx.startService(i);
        } catch (Exception ignored) {
            // Background-start restrictions: the activity retries on resume.
        }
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
        loopIo.execute(this::sessionLoop);
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        if (intent != null && ACTION_STOP.equals(intent.getAction())) {
            prefs(this).edit().putBoolean("keep_connected", false).apply();
            stopSelf();
            return START_NOT_STICKY;
        }
        return START_STICKY;
    }

    @Override
    public void onTimeout(int startId) {
        // Android 15 dataSync time budget exhausted: stop cleanly; the
        // app restarts the service next time it is opened.
        stopSelf();
    }

    @Override
    public void onDestroy() {
        running = false;
        releaseLocks();
        loopIo.shutdownNow();
        workIo.shutdownNow();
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
        while (running) {
            try {
                if (!keepConnected(this)) {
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
                                + " — النقل محلي ومشفّر");
                    } else if (r == null && now - lastDiscoveryAt > 15000) {
                        lastDiscoveryAt = now;
                        rediscover(pairing);
                    }
                }
                // Long-poll: returns instantly when the PC queues work,
                // otherwise holds ~20s — screen off included, because
                // this service + wake/wifi locks keep the CPU/network up.
                org.json.JSONArray cmds = client.pollCommands(pairing, browseEnabled());
                if (cmds != null) {
                    for (int i = 0; i < cmds.length(); i++) {
                        JSONObject cmd = cmds.optJSONObject(i);
                        if (cmd == null) continue;
                        final WaselClient.Pairing p = pairing;
                        workIo.execute(() -> handleCommand(p, cmd));
                    }
                }
            } catch (Exception e) {
                sleep(3000);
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
                    setStatus("واصل متصل بـ " + pairing.name + " — النقل محلي ومشفّر");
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
            if (!browseEnabled()) {
                if ("list".equals(type) || "search".equals(type)) {
                    JSONObject res = new JSONObject();
                    res.put("ok", false);
                    res.put("error", "browse_disabled");
                    res.put("path", cmd.optString("path", "root"));
                    client.postBrowseResult(pairing, id, res);
                } else if ("thumb".equals(type)) {
                    client.postBlob(pairing, id, null, "browse_disabled");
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
                case "download": {
                    PhoneFiles.Opened opened = PhoneFiles.open(
                            this, cmd.optString("fileId"), saf, dlSaf);
                    setStatus("الكمبيوتر بينزّل: " + opened.name);
                    String transferId = "pull-" + UUID.randomUUID().toString();
                    final long[] lastNotif = {0};
                    client.upload(pairing, transferId, opened.name, opened.size,
                            () -> getContentResolver().openInputStream(opened.uri),
                            (sent, size, speed) -> {
                                long t = System.currentTimeMillis();
                                if (t - lastNotif[0] > 1500) {
                                    lastNotif[0] = t;
                                    setStatus("الكمبيوتر بينزّل: " + opened.name
                                            + " · " + Ui.fmtSize(sent) + " / "
                                            + Ui.fmtSize(size));
                                }
                            });
                    setStatus("وصل للكمبيوتر: " + opened.name);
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
        return b.setSmallIcon(R.drawable.ic_logo)
                .setContentTitle("واصل")
                .setContentText(text)
                .setContentIntent(openPi)
                .setOngoing(true)
                .setOnlyAlertOnce(true)
                .addAction(0, "إيقاف الاتصال", stopPi)
                .build();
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
