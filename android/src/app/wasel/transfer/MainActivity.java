package app.wasel.transfer;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.ClipData;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.graphics.Color;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.NetworkRequest;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.PowerManager;
import android.provider.Settings;
import android.provider.OpenableColumns;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.widget.Switch;
import android.widget.TextView;
import android.widget.Toast;

import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicLong;

/**
 * Wasel — واصل. The whole product in one screen:
 * scan QR once → choose files → tap إرسال → files land on the PC.
 * Everything after the one-time scan is automatic (reconnect, discovery
 * fallback, resume after interruption).
 */
public class MainActivity extends Activity {

    private static final int REQ_SCAN = 10;
    private static final int REQ_PICK = 11;
    private static final int REQ_CAMERA = 12;
    private static final int REQ_BROWSE_FOLDER = 13;
    private static final int REQ_MEDIA_PERM = 14;
    private static final int REQ_DOWNLOADS_FOLDER = 15;
    private static final int REQ_NOTIF_PERM = 16;

    private static final class Picked {
        Uri uri;
        String name;
        long size;
        final String transferId = UUID.randomUUID().toString();
        String state = "waiting"; // waiting | sending | done | failed
        long sent;
        String error;
    }

    private final ExecutorService io = Executors.newSingleThreadExecutor();
    private final ExecutorService updateIo = Executors.newSingleThreadExecutor();
    private final ExecutorService browseIo = Executors.newSingleThreadExecutor();
    private final Handler heartbeat = new Handler(Looper.getMainLooper());
    private final List<Picked> files = new ArrayList<>();
    private WaselClient client;
    private WaselClient.Pairing pairing;
    private boolean connected;
    private boolean sending;
    private boolean authFailed;
    private boolean fingerprintFailed;
    private boolean heartbeatInFlight;
    private int reconnectAttempts;
    private ConnectivityManager.NetworkCallback networkCallback;
    private long lastDiscoveryAt;
    private long lastHelloOkAt;
    private UpdateManager.Manifest pendingUpdate;
    private boolean updateBusy;
    private boolean pendingInstall;
    private boolean updateDownloaded;
    private boolean browsePolling;
    private boolean foreground;

    private LinearLayout deviceCard;
    private TextView statusBadge;
    private TextView statusTitle;
    private TextView statusSub;
    private View statusDot;
    private Button scanButton;
    private Button discoverButton;
    private Button forgetButton;
    private Button reconnectButton;
    private TextView updateStatus;
    private TextView updateNotes;
    private ProgressBar updateProgressBar;
    private TextView updateProgressText;
    private Button updateButton;
    private LinearLayout fileListBox;
    private TextView wifiText;
    private TextView cableStatus;
    // Keyed file rows (v1.6.0 flicker fix): created once per file and
    // updated in place, never rebuilt on progress ticks.
    private static final class FileRow {
        LinearLayout container;
        TextView sub;
        TextView remove;
        Button pauseBtn, resumeBtn, cancelBtn;
    }
    private final java.util.Map<String, FileRow> fileRows = new java.util.HashMap<>();
    private TextView filesHint;
    private Button pickButton;
    private Button sendButton;
    private LinearLayout progressBox;
    private ProgressBar progressBar;
    private TextView progressText;
    private TextView resultText;
    private Button refreshButton;
    private Switch browseSwitch;
    private Switch keepSwitch;
    private Button downloadsFolderButton;
    private TextView browseStatus;
    private Button browseFolderButton;
    private TextView keepStatus;
    private Button notifButton;
    private Button batteryButton;
    private Button allFilesButton;
    private TextView allFilesStatus;
    private final Handler transferWatch = new Handler(Looper.getMainLooper());

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        client = new WaselClient(Build.MODEL != null ? Build.MODEL : "Android");
        client.setContext(getApplicationContext());
        pairing = loadPairing();
        buildUi();
        refreshStatusUi();
        refreshFilesUi();
        registerNetworkWatcher();
        if (pairing != null) reconnect(false);
        ConnectionService.ensureRunning(this);
        checkForUpdate(false);
    }

    // ------------------------------------------------------------------ UI

    private void buildUi() {
        fileRows.clear();
        ScrollView scroll = new ScrollView(this);
        scroll.setBackground(Ui.background(this));
        scroll.setFillViewport(true);

        LinearLayout root = Ui.column(this);
        root.setLayoutDirection(View.LAYOUT_DIRECTION_RTL);
        int sidePad = Ui.isWide(this) ? 32 : (Ui.isNarrow(this) ? 14 : 20);
        root.setPadding(Ui.dp(this, sidePad), Ui.dp(this, 26),
                Ui.dp(this, sidePad), Ui.dp(this, 30));
        // Cap the column at 680dp and center it: tablets, foldables and
        // landscape phones get a readable column instead of stretched cards.
        FrameLayout centerWrap = new FrameLayout(this);
        int contentWidth = Math.min(Ui.widthDp(this), Ui.MAX_CONTENT_DP);
        FrameLayout.LayoutParams rootLp = new FrameLayout.LayoutParams(
                Ui.dp(this, contentWidth), ViewGroup.LayoutParams.WRAP_CONTENT);
        rootLp.gravity = Gravity.CENTER_HORIZONTAL;
        centerWrap.addView(root, rootLp);
        scroll.addView(centerWrap, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        // Header: logo + wordmark. The mark is the letter «و» drawn as a
        // connection path between a monitor and a phone (ic_logo).
        LinearLayout header = Ui.row(this);
        ImageView logo = new ImageView(this);
        logo.setImageResource(R.drawable.ic_logo);
        logo.setContentDescription("شعار واصل");
        Ui.floatView(logo);
        header.addView(logo, new LinearLayout.LayoutParams(Ui.dp(this, 58), Ui.dp(this, 58)));

        LinearLayout titles = Ui.column(this);
        TextView title = Ui.text(this, "واصل.", 32, Ui.TEXT, true);
        TextView tag = Ui.text(this, "ملفاتك توصل للكمبيوتر… من غير ما تسحب من الباقة", 14, Ui.MUTED, false);
        titles.addView(title);
        titles.addView(tag);
        LinearLayout.LayoutParams tp = new LinearLayout.LayoutParams(
                0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
        tp.setMarginStart(Ui.dp(this, 14));
        header.addView(titles, tp);
        root.addView(header, Ui.matchWrap());

        // Device card
        deviceCard = card(root, 22);
        LinearLayout statusRow = Ui.row(this);
        statusDot = new View(this);
        statusDot.setBackground(Ui.rounded(Color.parseColor("#64748B"), 99, this));
        statusRow.addView(statusDot, new LinearLayout.LayoutParams(Ui.dp(this, 12), Ui.dp(this, 12)));
        LinearLayout statusTexts = Ui.column(this);
        statusTitle = Ui.text(this, "", 18, Ui.TEXT, true);
        statusSub = Ui.text(this, "", 13.5f, Ui.MUTED, false);
        statusTexts.addView(statusTitle);
        statusTexts.addView(statusSub);
        LinearLayout.LayoutParams sp = new LinearLayout.LayoutParams(
                0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
        sp.setMarginStart(Ui.dp(this, 10));
        statusRow.addView(statusTexts, sp);
        deviceCard.addView(statusRow, Ui.matchWrap());

        // Unmistakable connection badge: green "connected now" pill with
        // the encryption state, amber/red when not connected.
        statusBadge = Ui.text(this, "", 14, Ui.MUTED, true);
        statusBadge.setGravity(Gravity.CENTER);
        statusBadge.setPadding(Ui.dp(this, 16), Ui.dp(this, 9),
                Ui.dp(this, 16), Ui.dp(this, 9));
        statusBadge.setMinHeight(Ui.dp(this, 44));
        deviceCard.addView(statusBadge, Ui.matchWrap());
        Ui.margins(statusBadge, this, 0, 14, 0, 0);

        // Local-only guarantee badge: the client refuses any non-LAN
        // address before connecting, so this is enforced, not a slogan.
        TextView localBadge = Ui.text(this,
                "نقل محلي 100% · بدون إنترنت · مش بيسحب من الباقة",
                13.5f, Ui.LIME, true);
        localBadge.setGravity(Gravity.CENTER);
        localBadge.setPadding(Ui.dp(this, 14), Ui.dp(this, 8),
                Ui.dp(this, 14), Ui.dp(this, 8));
        localBadge.setBackground(Ui.outline(this, Ui.LIME, 999));
        deviceCard.addView(localBadge, Ui.matchWrap());
        Ui.margins(localBadge, this, 0, 10, 0, 0);

        wifiText = Ui.text(this, "", 13, Ui.MUTED, false);
        wifiText.setGravity(Gravity.CENTER);
        deviceCard.addView(wifiText, Ui.matchWrap());
        Ui.margins(wifiText, this, 0, 10, 0, 0);

        scanButton = Ui.primaryButton(this, "امسح رمز QR من الكمبيوتر");
        scanButton.setOnClickListener(v -> startScan());
        deviceCard.addView(scanButton, Ui.matchWrap());
        Ui.margins(scanButton, this, 0, 16, 0, 0);

        LinearLayout secondaryRow = Ui.isNarrow(this) ? Ui.column(this) : Ui.row(this);
        discoverButton = Ui.ghostButton(this, "بحث يدوي (احتياطي)");
        discoverButton.setOnClickListener(v -> discover());
        forgetButton = Ui.ghostButton(this, "نسيان الكمبيوتر");
        forgetButton.setOnClickListener(v -> forgetPairing());
        if (Ui.isNarrow(this)) {
            secondaryRow.addView(discoverButton, Ui.matchWrap());
            secondaryRow.addView(forgetButton, Ui.matchWrap());
            Ui.margins(forgetButton, this, 0, 10, 0, 0);
        } else {
            secondaryRow.addView(discoverButton,
                    new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f));
            LinearLayout.LayoutParams half2 = new LinearLayout.LayoutParams(
                    0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
            half2.setMarginStart(Ui.dp(this, 10));
            secondaryRow.addView(forgetButton, half2);
        }
        deviceCard.addView(secondaryRow, Ui.matchWrap());
        Ui.margins(secondaryRow, this, 0, 10, 0, 0);

        reconnectButton = Ui.primaryButton(this, "إعادة الاتصال بالكمبيوتر");
        reconnectButton.setOnClickListener(v -> {
            toast("بنحاول نوصل لـ " + (pairing != null ? pairing.name : "الكمبيوتر") + "…");
            reconnect(true);
        });
        reconnectButton.setVisibility(View.GONE);
        deviceCard.addView(reconnectButton, Ui.matchWrap());
        Ui.margins(reconnectButton, this, 0, 10, 0, 0);

        // Refresh: re-run discovery/reconnect right now and refresh
        // status, without waiting for the automatic loop.
        refreshButton = Ui.ghostButton(this, "⟳ تحديث الاتصال");
        refreshButton.setOnClickListener(v -> refreshNow());
        deviceCard.addView(refreshButton, Ui.matchWrap());
        Ui.margins(refreshButton, this, 0, 10, 0, 0);

        // Keep-connected (v1.5.0): a foreground service holds the
        // session so locking the screen no longer disconnects
        // browsing/transfers. User-controlled, stoppable from the
        // notification too.
        keepSwitch = new Switch(this);
        keepSwitch.setText("إبقاء الاتصال حتى والشاشة مقفولة");
        keepSwitch.setTextSize(15.5f);
        keepSwitch.setTextColor(Ui.TEXT);
        keepSwitch.setChecked(ConnectionService.keepConnected(this));
        keepSwitch.setMinHeight(Ui.dp(this, 52));
        keepSwitch.setOnCheckedChangeListener((v, checked) -> onKeepToggled(checked));
        deviceCard.addView(keepSwitch, Ui.matchWrap());
        Ui.margins(keepSwitch, this, 0, 6, 0, 0);
        TextView keepSub = Ui.text(this,
                "بيشغّل خدمة اتصال صغيرة بإشعار ثابت، فالنقل والتصفح يفضلوا شغالين "
                        + "حتى لو قفلت الشاشة. اقفله لو عايز توفر البطارية — الاتصال هيرجع "
                        + "لوحده أول ما تفتح التطبيق.",
                12.5f, Ui.MUTED, false);
        deviceCard.addView(keepSub, Ui.matchWrap());
        keepStatus = Ui.text(this, "", 13.5f, Ui.MUTED, true);
        deviceCard.addView(keepStatus, Ui.matchWrap());
        Ui.margins(keepStatus, this, 0, 10, 0, 0);
        notifButton = Ui.ghostButton(this, "السماح بإشعار الاتصال");
        notifButton.setOnClickListener(v -> requestNotificationPermission());
        deviceCard.addView(notifButton, Ui.matchWrap());
        Ui.margins(notifButton, this, 0, 8, 0, 0);
        batteryButton = Ui.ghostButton(this, "السماح لواصل بالعمل بدون قيود بطارية");
        batteryButton.setOnClickListener(v -> requestBatteryExemption());
        deviceCard.addView(batteryButton, Ui.matchWrap());
        Ui.margins(batteryButton, this, 0, 8, 0, 0);
        TextView batterySub = Ui.text(this,
                "بعض التلفونات بتقفل التطبيقات في الخلفية توفيرًا للبطارية، "
                        + "فالاتصال يفصل أول ما الشاشة تقفل. السماح ده بيخلي واصل "
                        + "يفضل متصل وينقل حتى والشاشة مقفولة.",
                12.5f, Ui.MUTED, false);
        deviceCard.addView(batterySub, Ui.matchWrap());
        Ui.margins(batterySub, this, 0, 6, 0, 0);

        // Files card
        LinearLayout filesCard = card(root, 16);
        filesCard.addView(Ui.text(this, "ملفاتك", 18, Ui.TEXT, true), Ui.matchWrap());
        filesHint = Ui.text(this, "", 13.5f, Ui.MUTED, false);
        filesCard.addView(filesHint, Ui.matchWrap());
        Ui.margins(filesHint, this, 0, 4, 0, 0);

        pickButton = Ui.ghostButton(this, "اختر ملفات من الموبايل");
        pickButton.setTextSize(16);
        pickButton.setBackground(Ui.outline(this, Ui.TEAL, 18));
        pickButton.setOnClickListener(v -> pickFiles());
        filesCard.addView(pickButton, Ui.matchWrap());
        Ui.margins(pickButton, this, 0, 14, 0, 0);

        fileListBox = Ui.column(this);
        filesCard.addView(fileListBox, Ui.matchWrap());

        // Progress + result
        progressBox = Ui.column(this);
        progressBar = new ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal);
        progressBar.setMax(1000);
        progressBar.setProgressTintList(android.content.res.ColorStateList.valueOf(Ui.TEAL));
        progressBar.setProgressBackgroundTintList(android.content.res.ColorStateList.valueOf(Ui.LINE));
        progressText = Ui.text(this, "", 14, Ui.MUTED, false);
        progressBox.addView(progressBar, Ui.matchWrap());
        progressBox.addView(progressText, Ui.matchWrap());
        Ui.margins(progressText, this, 0, 8, 0, 0);
        progressBox.setVisibility(View.GONE);
        filesCard.addView(progressBox, Ui.matchWrap());
        Ui.margins(progressBox, this, 0, 16, 0, 0);

        resultText = Ui.text(this, "", 15.5f, Ui.LIME, true);
        resultText.setVisibility(View.GONE);
        filesCard.addView(resultText, Ui.matchWrap());
        Ui.margins(resultText, this, 0, 14, 0, 0);

        // Big send button
        sendButton = Ui.primaryButton(this, "إرسال");
        sendButton.setTextSize(20);
        sendButton.setPadding(Ui.dp(this, 20), Ui.dp(this, 18), Ui.dp(this, 20), Ui.dp(this, 18));
        sendButton.setOnClickListener(v -> sendAll());
        root.addView(sendButton, Ui.matchWrap());
        Ui.margins(sendButton, this, 0, 18, 0, 0);

        // USB cable card (v1.6.1): fastest path when Wi-Fi is slow
        // (e.g. a 2.4GHz-only router). Guidance + live state; Wasel
        // switches to the cable by itself once tethering is on.
        LinearLayout cableCard = card(root, 16);
        cableCard.addView(Ui.text(this, "النقل بالكابل (أسرع حاجة) ⚡", 18, Ui.TEXT, true),
                Ui.matchWrap());
        TextView cableSub = Ui.text(this,
                "١) وصّل التلفون بالكمبيوتر بكابل USB (كابل الشحن نفسه).\n"
                        + "٢) دوس الزرار اللي تحت وفعّل «ربط USB / USB tethering».\n"
                        + "٣) اقفل بيانات الهاتف، عشان الكمبيوتر ما يسحبش من باقتك "
                        + "في أي حاجة تانية — واصل نفسه بينقل محليًا بس.\n"
                        + "٤) خلاص، واصل هيكتشف الكابل ويحوّل النقل عليه لوحده، "
                        + "ولو فصلته هيرجع للواي فاي ويكمّل من مكانه.",
                13.5f, Ui.MUTED, false);
        cableCard.addView(cableSub, Ui.matchWrap());
        Ui.margins(cableSub, this, 0, 6, 0, 0);
        Button tetherButton = Ui.primaryButton(this, "فتح إعدادات ربط USB");
        tetherButton.setOnClickListener(v -> openTetheringSettings());
        cableCard.addView(tetherButton, Ui.matchWrap());
        Ui.margins(tetherButton, this, 0, 12, 0, 0);
        cableStatus = Ui.text(this, "", 13.5f, Ui.MUTED, false);
        cableCard.addView(cableStatus, Ui.matchWrap());
        Ui.margins(cableStatus, this, 0, 10, 0, 0);

        // Phone browsing consent card (v1.4.0): OFF until the user
        // enables it. Only the paired computer can browse, over the
        // same pinned-TLS + token channel; turning this off revokes
        // browsing immediately.
        LinearLayout browseCard = card(root, 16);
        browseCard.addView(Ui.text(this, "ملفات الموبايل من الكمبيوتر", 18, Ui.TEXT, true),
                Ui.matchWrap());
        TextView browseSub = Ui.text(this,
                "لو فعّلت الاختيار ده، هتقدر من برنامج الكمبيوتر تشوف ملفات موبايلك "
                        + "(صور وفيديو وصوت وتنزيلات ومستندات) وتختار اللي عايزه وتنزّله. "
                        + "الكمبيوتر المقترن بس هو اللي يقدر يعمل كده، والنقل محلي ومشفّر. "
                        + "اقفله في أي وقت والتصفح هيقف فورًا.",
                13.5f, Ui.MUTED, false);
        browseCard.addView(browseSub, Ui.matchWrap());
        Ui.margins(browseSub, this, 0, 4, 0, 0);

        browseSwitch = new Switch(this);
        browseSwitch.setText("السماح للكمبيوتر بتصفح ملفاتي");
        browseSwitch.setTextSize(16);
        browseSwitch.setTextColor(Ui.TEXT);
        browseSwitch.setChecked(browseEnabled());
        browseSwitch.setMinHeight(Ui.dp(this, 52));
        browseSwitch.setOnCheckedChangeListener((v, checked) -> onBrowseToggled(checked));
        browseCard.addView(browseSwitch, Ui.matchWrap());
        Ui.margins(browseSwitch, this, 0, 10, 0, 0);

        browseFolderButton = Ui.ghostButton(this, "اختيار مجلد إضافي للتصفح (اختياري)");
        browseFolderButton.setOnClickListener(v -> pickBrowseFolder());
        browseCard.addView(browseFolderButton, Ui.matchWrap());
        Ui.margins(browseFolderButton, this, 0, 8, 0, 0);

        downloadsFolderButton = Ui.ghostButton(this, "اختيار مجلد التنزيلات (Download)");
        downloadsFolderButton.setOnClickListener(v -> pickDownloadsFolder());
        browseCard.addView(downloadsFolderButton, Ui.matchWrap());
        Ui.margins(downloadsFolderButton, this, 0, 8, 0, 0);
        TextView dlSub = Ui.text(this,
                "أندرويد بيحجب ملفات مجلد التنزيلات عن التطبيقات، فاختار مجلد "
                        + "Download مرة واحدة من هنا عشان يفتح كامل على الكمبيوتر.",
                12.5f, Ui.MUTED, false);
        browseCard.addView(dlSub, Ui.matchWrap());
        Ui.margins(dlSub, this, 0, 6, 0, 0);

        allFilesButton = Ui.primaryButton(this, "إظهار كل مجلدات التلفون");
        allFilesButton.setOnClickListener(v -> requestAllFilesAccess());
        browseCard.addView(allFilesButton, Ui.matchWrap());
        Ui.margins(allFilesButton, this, 0, 12, 0, 0);
        allFilesStatus = Ui.text(this, "", 13.5f, Ui.MUTED, false);
        browseCard.addView(allFilesStatus, Ui.matchWrap());
        Ui.margins(allFilesStatus, this, 0, 8, 0, 0);

        browseStatus = Ui.text(this, "", 13.5f, Ui.MUTED, false);
        browseCard.addView(browseStatus, Ui.matchWrap());
        Ui.margins(browseStatus, this, 0, 10, 0, 0);
        refreshBrowseUi();

        // Updates card
        LinearLayout updateCard = card(root, 16);
        updateCard.addView(Ui.text(this, "التحديثات", 18, Ui.TEXT, true), Ui.matchWrap());
        TextView updateSub = Ui.text(this,
                "أنت على إصدار " + UpdateManager.CURRENT_VERSION_NAME
                        + ". التطبيق بيتحقق من التحديثات لوحده عند الفتح. لو في نسخة جديدة دوس «حدّث النسخة» "
                        + "وهي هتنزّل وتتحقق من بصمتها، وبعدين أندرويد هيطلب منك دوسة تأكيد واحدة للتثبيت — "
                        + "بياناتك واتصالك بالكمبيوتر هيفضلوا زي ما هما.",
                13.5f, Ui.MUTED, false);
        updateCard.addView(updateSub, Ui.matchWrap());
        Ui.margins(updateSub, this, 0, 4, 0, 0);

        updateStatus = Ui.text(this, "لسه ما اتحققناش من التحديثات.", 14, Ui.MUTED, false);
        updateCard.addView(updateStatus, Ui.matchWrap());
        Ui.margins(updateStatus, this, 0, 12, 0, 0);

        updateNotes = Ui.text(this, "", 13.5f, Ui.MUTED, false);
        updateNotes.setVisibility(View.GONE);
        updateCard.addView(updateNotes, Ui.matchWrap());
        Ui.margins(updateNotes, this, 0, 6, 0, 0);

        updateProgressBar = new ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal);
        updateProgressBar.setMax(1000);
        updateProgressBar.setProgressTintList(android.content.res.ColorStateList.valueOf(Ui.TEAL));
        updateProgressBar.setProgressBackgroundTintList(android.content.res.ColorStateList.valueOf(Ui.LINE));
        updateProgressBar.setVisibility(View.GONE);
        updateCard.addView(updateProgressBar, Ui.matchWrap());
        Ui.margins(updateProgressBar, this, 0, 12, 0, 0);

        updateProgressText = Ui.text(this, "", 13.5f, Ui.MUTED, false);
        updateProgressText.setVisibility(View.GONE);
        updateCard.addView(updateProgressText, Ui.matchWrap());
        Ui.margins(updateProgressText, this, 0, 6, 0, 0);

        // One button only: checks when idle/up-to-date, installs the new
        // version when one is available. The update link is embedded and
        // never shown.
        updateButton = Ui.primaryButton(this, "حدّث النسخة");
        updateButton.setOnClickListener(v -> {
            if (updateDownloaded) installDownloadedUpdate();
            else if (pendingUpdate != null) downloadAndInstallUpdate();
            else checkForUpdate(true);
        });
        updateCard.addView(updateButton, Ui.matchWrap());
        Ui.margins(updateButton, this, 0, 14, 0, 0);
        Ui.pressFeedback(updateButton);

        TextView footer = Ui.text(this,
                "النقل بيتم داخل شبكتك المحلية مباشرة ومشفّر بـ TLS — لا إنترنت، لا خوادم خارجية، لا سحب من الباقة.\n"
                        + "لازم الموبايل والكمبيوتر يكونوا على نفس الواي فاي، أو الكمبيوتر متصل بهوت سبوت الموبايل مع إيقاف بيانات الهاتف.\n"
                        + "واصل إصدار " + UpdateManager.CURRENT_VERSION_NAME,
                12.5f, Ui.MUTED, false);
        footer.setGravity(Gravity.CENTER);
        root.addView(footer, Ui.matchWrap());
        Ui.margins(footer, this, 8, 20, 8, 0);

        setContentView(scroll);
        Ui.animateEntrance(root, this);
        Ui.pressFeedback(sendButton);
        Ui.pressFeedback(scanButton);
        Ui.pressFeedback(pickButton);
        Ui.pressFeedback(reconnectButton);
    }

    @Override
    public void onConfigurationChanged(android.content.res.Configuration newConfig) {
        super.onConfigurationChanged(newConfig);
        // Rotation, folding/unfolding, split-screen resize or a system
        // font-size change: rebuild the layout for the new dimensions
        // while keeping pairing, picked files and transfer state.
        buildUi();
        refreshStatusUi();
        refreshFilesUi();
        refreshBrowseUi();
    }

    private LinearLayout card(LinearLayout parent, int topMarginDp) {
        LinearLayout c = Ui.column(this);
        c.setBackground(Ui.card(this));
        int pad = Ui.isNarrow(this) ? 16 : 20;
        c.setPadding(Ui.dp(this, pad), Ui.dp(this, pad), Ui.dp(this, pad), Ui.dp(this, pad));
        parent.addView(c, Ui.matchWrap());
        Ui.margins(c, this, 0, topMarginDp, 0, 0);
        return c;
    }

    private void refreshStatusUi() {
        if (pairing == null) {
            statusTitle.setText("لسه ما اتصلناش بكمبيوتر");
            statusSub.setText("افتح برنامج «واصل» على الكمبيوتر وامسح رمز QR اللي هيظهر على شاشته — مرة واحدة بس، وبعد كده الاتصال بيتم لوحده.");
            statusDot.setBackground(Ui.rounded(Color.parseColor("#64748B"), 99, this));
            scanButton.setVisibility(View.VISIBLE);
            forgetButton.setVisibility(View.GONE);
            reconnectButton.setVisibility(View.GONE);
        } else if (!pairing.hasFingerprint()) {
            // Pairing saved by v1.1, before TLS: one fresh scan binds the
            // encryption fingerprint, then everything is automatic again.
            statusTitle.setText(pairing.name + " — مسح واحد جديد للتشفير");
            statusSub.setText("حدّثنا الاتصال عشان يبقى مشفّرًا بـ TLS. امسح رمز QR اللي على شاشة الكمبيوتر مرة واحدة بس "
                    + "عشان الموبايل يحفظ بصمة تشفيره، وبعد كده الاتصال والإرسال هيشتغلوا لوحدهم زي قبل كده.");
            statusDot.setBackground(Ui.rounded(Color.parseColor("#F59E0B"), 99, this));
            scanButton.setVisibility(View.VISIBLE);
            scanButton.setText("امسح رمز QR لتفعيل التشفير");
            forgetButton.setVisibility(View.VISIBLE);
            reconnectButton.setVisibility(View.GONE);
        } else if (fingerprintFailed) {
            statusTitle.setText(pairing.name + " — بصمة التشفير مش مطابقة");
            statusSub.setText("الجهاز اللي بيرد مش هو الكمبيوتر اللي مسحنا رمزه، أو رمز الاتصال اتجدد على الكمبيوتر. "
                    + "ما بعتنا أي ملفات حفاظًا على أمانك. امسح رمز QR اللي على شاشة كمبيوترك من جديد.");
            statusDot.setBackground(Ui.rounded(Ui.DANGER, 99, this));
            scanButton.setVisibility(View.VISIBLE);
            scanButton.setText("امسح رمز QR من جديد");
            forgetButton.setVisibility(View.VISIBLE);
            reconnectButton.setVisibility(View.GONE);
        } else if (connected) {
            statusTitle.setText("متصل بـ " + pairing.name + "");
            statusSub.setText("اتصال مشفّر بـ TLS، واتأكدنا من بصمة الكمبيوتر. اختر ملفاتك ودوس إرسال.");
            statusDot.setBackground(Ui.rounded(Ui.LIME, 99, this));
            scanButton.setVisibility(View.GONE);
            forgetButton.setVisibility(View.VISIBLE);
            reconnectButton.setVisibility(View.GONE);
        } else if (authFailed) {
            statusTitle.setText(pairing.name + " — محتاجين مسح جديد");
            statusSub.setText("رمز الاتصال اتغير على الكمبيوتر (غالبًا دوست «رمز QR جديد» هناك). امسح رمز QR اللي على شاشته وهترجعوا متصلين.");
            statusDot.setBackground(Ui.rounded(Ui.DANGER, 99, this));
            scanButton.setVisibility(View.VISIBLE);
            scanButton.setText("امسح رمز QR الجديد");
            forgetButton.setVisibility(View.VISIBLE);
            reconnectButton.setVisibility(View.GONE);
        } else {
            statusTitle.setText(pairing.name + " — مش متصل دلوقتي");
            statusSub.setText("بندور على الكمبيوتر تلقائيًا وهنتصل بيه لوحدنا أول ما يظهر على نفس الشبكة — "
                    + "من غير ما تدوس أي زرار ومن غير مسح QR تاني. اتأكد بس إن برنامج «واصل» شغال عليه.");
            statusDot.setBackground(Ui.rounded(Color.parseColor("#F59E0B"), 99, this));
            scanButton.setVisibility(View.VISIBLE);
            scanButton.setText("امسح رمز QR من جديد");
            forgetButton.setVisibility(View.VISIBLE);
            reconnectButton.setVisibility(View.VISIBLE);
        }
        // Badge + card border mirror the state so it reads instantly.
        if (connected) {
            statusBadge.setText(pairing != null
                    && WaselClient.isCableHost(pairing.activeHost)
                    ? "●  متصل بالكابل ⚡  ·  اتصال مشفّر"
                    : "●  متصل الآن بالكمبيوتر  ·  اتصال مشفّر");
            statusBadge.setTextColor(Ui.LIME);
            statusBadge.setBackground(Ui.outline(this, Ui.LIME, Ui.RADIUS_PILL));
            deviceCard.setBackground(Ui.cardAccent(this, Ui.LIME));
        } else if (pairing == null) {
            statusBadge.setText("○  لسه ما فيش اتصال — امسح رمز QR");
            statusBadge.setTextColor(Ui.MUTED);
            statusBadge.setBackground(Ui.outline(this, Ui.LINE, Ui.RADIUS_PILL));
            deviceCard.setBackground(Ui.card(this));
        } else if (fingerprintFailed || authFailed) {
            statusBadge.setText("●  الاتصال موقوف — محتاجين مسح QR جديد");
            statusBadge.setTextColor(Ui.DANGER);
            statusBadge.setBackground(Ui.outline(this, Ui.DANGER, Ui.RADIUS_PILL));
            deviceCard.setBackground(Ui.cardAccent(this, Ui.DANGER));
        } else {
            statusBadge.setText("●  غير متصل دلوقتي — بندور على الكمبيوتر");
            statusBadge.setTextColor(Ui.AMBER);
            statusBadge.setBackground(Ui.outline(this, Ui.AMBER, Ui.RADIUS_PILL));
            deviceCard.setBackground(Ui.cardAccent(this, Ui.AMBER));
        }
        statusBadge.setContentDescription(statusBadge.getText());
        Ui.pulseDot(statusDot, connected);
        refreshWifiUi();
        refreshSendEnabled();
    }

    private void refreshFilesUi() {
        long total = 0;
        for (Picked f : files) total += Math.max(0, f.size);
        filesHint.setText(files.isEmpty()
                ? "صور، فيديوهات، مستندات، أي ملفات — اختر اللي عايز تبعته."
                : files.size() + " ملف · الحجم الكلي " + Ui.fmtSize(total));

        java.util.Set<String> seen = new java.util.HashSet<>();
        for (Picked f : files) {
            seen.add(f.transferId);
            FileRow row = fileRows.get(f.transferId);
            if (row == null) {
                row = buildFileRow(f);
                fileRows.put(f.transferId, row);
            }
            String sub = Ui.fmtSize(Math.max(0, f.size));
            int subColor = Ui.MUTED;
            switch (f.state) {
                case "done": sub += " · وصل"; subColor = Ui.LIME; break;
                case "failed": sub += " · ما وصلش، دوس استئناف وهيكمّل"; subColor = Ui.DANGER; break;
                case "sending": sub += " · بيتنقل… " + Ui.fmtSize(f.sent); break;
                case "paused": sub += " · موقوف مؤقتًا عند " + Ui.fmtSize(f.sent); subColor = Ui.AMBER; break;
                case "cancelled": sub += " · اتلغى"; subColor = Ui.DANGER; break;
                default: break;
            }
            if (!sub.equals(row.sub.getText().toString())) row.sub.setText(sub);
            row.sub.setTextColor(subColor);
            boolean active = "sending".equals(f.state);
            boolean paused = "paused".equals(f.state) || "failed".equals(f.state);
            row.pauseBtn.setVisibility(active ? View.VISIBLE : View.GONE);
            row.resumeBtn.setVisibility(paused ? View.VISIBLE : View.GONE);
            row.cancelBtn.setVisibility(active || paused ? View.VISIBLE : View.GONE);
            row.remove.setVisibility(!sending && !active && !paused
                    ? View.VISIBLE : View.GONE);
            // Reorder without recreating: detach + re-add same view.
            if (row.container.getParent() != null) {
                fileListBox.removeView(row.container);
            }
            fileListBox.addView(row.container, Ui.matchWrap());
        }
        for (String id : new ArrayList<>(fileRows.keySet())) {
            if (!seen.contains(id)) {
                FileRow row = fileRows.remove(id);
                if (row != null && row.container.getParent() != null) {
                    fileListBox.removeView(row.container);
                }
            }
        }
        refreshSendEnabled();
    }

    private FileRow buildFileRow(Picked f) {
        FileRow row = new FileRow();
        row.container = Ui.column(this);
        LinearLayout line = Ui.row(this);
        line.setPadding(0, Ui.dp(this, 10), 0, Ui.dp(this, 6));

        TextView glyph = Ui.text(this, Ui.fileKind(f.name), 12.5f, Ui.TEAL, true);
        glyph.setGravity(Gravity.CENTER);
        glyph.setBackground(Ui.outline(this, Ui.LINE, 12));
        glyph.setContentDescription("نوع الملف: " + Ui.fileKind(f.name));
        line.addView(glyph, new LinearLayout.LayoutParams(
                Ui.dp(this, 56), Ui.dp(this, 40)));

        LinearLayout texts = Ui.column(this);
        TextView name = Ui.text(this, f.name, 15, Ui.TEXT, true);
        name.setMaxLines(1);
        name.setEllipsize(android.text.TextUtils.TruncateAt.MIDDLE);
        row.sub = Ui.text(this, "", 12.5f, Ui.MUTED, false);
        texts.addView(name);
        texts.addView(row.sub);
        LinearLayout.LayoutParams tp = new LinearLayout.LayoutParams(
                0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
        tp.setMarginStart(Ui.dp(this, 10));
        line.addView(texts, tp);

        row.remove = Ui.text(this, "✕", 17, Ui.MUTED, true);
        row.remove.setGravity(Gravity.CENTER);
        row.remove.setContentDescription("إزالة " + f.name);
        row.remove.setPadding(Ui.dp(this, 10), Ui.dp(this, 6),
                Ui.dp(this, 4), Ui.dp(this, 6));
        row.remove.setOnClickListener(v -> {
            files.remove(f);
            refreshFilesUi();
        });
        line.addView(row.remove, new LinearLayout.LayoutParams(
                Ui.dp(this, 48), Ui.dp(this, 48)));
        row.container.addView(line, Ui.matchWrap());

        // Pause / resume / cancel for this transfer (v1.6.0).
        LinearLayout btns = Ui.row(this);
        row.pauseBtn = Ui.ghostButton(this, "⏸ إيقاف مؤقت");
        row.pauseBtn.setOnClickListener(v -> {
            ConnectionService.pauseTransfer(this, f.transferId);
            f.state = "paused";
            refreshFilesUi();
        });
        row.resumeBtn = Ui.ghostButton(this, "▶ استئناف");
        row.resumeBtn.setOnClickListener(v -> {
            ConnectionService.resumeTransfer(this, f.transferId);
            f.state = "sending";
            sending = true;
            progressBox.setVisibility(View.VISIBLE);
            refreshFilesUi();
            watchTransfers();
        });
        row.cancelBtn = Ui.ghostButton(this, "✕ إلغاء النقل");
        row.cancelBtn.setOnClickListener(v -> {
            ConnectionService.cancelTransfer(this, f.transferId);
            f.state = "cancelled";
            refreshFilesUi();
        });
        for (Button b : new Button[]{row.pauseBtn, row.resumeBtn, row.cancelBtn}) {
            b.setTextSize(13.5f);
            b.setMinHeight(Ui.dp(this, 44));
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                    0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
            lp.setMarginStart(Ui.dp(this, 6));
            btns.addView(b, lp);
        }
        row.container.addView(btns, Ui.matchWrap());

        View divider = new View(this);
        divider.setBackgroundColor(Ui.LINE);
        row.container.addView(divider, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Math.max(1, Ui.dp(this, 1))));
        Ui.margins(divider, this, 0, 8, 0, 0);
        return row;
    }

    private void openTetheringSettings() {
        String[] actions = {"android.settings.TETHER_SETTINGS",
                Settings.ACTION_WIRELESS_SETTINGS, Settings.ACTION_SETTINGS};
        for (String action : actions) {
            try {
                startActivity(new Intent(action));
                return;
            } catch (Exception ignored) {
            }
        }
        Toast.makeText(this, "افتح الإعدادات وابحث عن «ربط USB»",
                Toast.LENGTH_LONG).show();
    }

    /** Cable card live state + mobile-data warning. */
    private void refreshCableUi() {
        if (cableStatus == null) return;
        boolean cable = ConnectionService.cableTetheringActive();
        boolean dataOn = ConnectionService.mobileDataOn(this);
        boolean onCable = pairing != null
                && WaselClient.isCableHost(pairing.activeHost);
        String txt;
        int color = Ui.MUTED;
        if (onCable && connected) {
            txt = "● متصل بالكابل ⚡ — النقل شغال بأعلى سرعة.";
            color = Ui.LIME;
        } else if (cable) {
            txt = "الكابل متوصل وربط USB شغال — بنحوّل الاتصال عليه…";
            color = Ui.TEAL;
        } else {
            txt = "الكابل مش متوصل دلوقتي — النقل شغال على الواي فاي.";
        }
        if (cable && dataOn) {
            txt += "\nتنبيه: بيانات الهاتف شغالة — اقفلها عشان الكمبيوتر "
                    + "ما يسحبش من باقتك في حاجة تانية.";
            color = Ui.AMBER;
        }
        if (!txt.equals(cableStatus.getText().toString())) {
            cableStatus.setText(txt);
        }
        cableStatus.setTextColor(color);
    }

    /** Speed diagnostic: Wi-Fi band/link/signal in plain Arabic. */
    private void refreshWifiUi() {
        refreshCableUi();
        if (wifiText == null) return;
        org.json.JSONObject wifi = ConnectionService.wifiInfo(this);
        if (wifi == null) {
            wifiText.setText("");
            return;
        }
        int freq = wifi.optInt("freqMHz", -1);
        int link = wifi.optInt("linkMbps", 0);
        int rssi = wifi.optInt("rssi", 0);
        String band = freq >= 4900 ? "5GHz"
                : freq >= 2400 && freq < 3000 ? "2.4GHz" : "";
        if (band.isEmpty() && link <= 0) {
            wifiText.setText("");
            return;
        }
        StringBuilder sb = new StringBuilder("سرعة الشبكة: ");
        if (!band.isEmpty()) sb.append("واي فاي ").append(band);
        if (link > 0) sb.append(" · رابط ").append(link).append(" Mbps");
        if (rssi != 0) sb.append(" · إشارة ").append(rssi).append(" dBm");
        if ("2.4GHz".equals(band)) {
            sb.append("\nدي شبكة 2.4GHz وسرعتها القصوى قليلة (غالبًا 3–6 ميجا/ثانية). "
                    + "أسرع حل: خانة «النقل بالكابل» تحت، أو شبكة 5GHz لو الراوتر بيدعمها.");
            wifiText.setTextColor(Ui.AMBER);
        } else {
            if (rssi != 0 && rssi < -75) {
                sb.append("\nالإشارة ضعيفة، قرّب من الراوتر لأسرع نقل.");
            }
            wifiText.setTextColor(Ui.MUTED);
        }
        wifiText.setText(sb.toString());
    }

    private void refreshSendEnabled() {
        boolean ready = !sending && pairing != null && connected && pairing.hasFingerprint() && !fingerprintFailed
                && files.stream().anyMatch(f -> !"done".equals(f.state));
        sendButton.setEnabled(ready);
        sendButton.setAlpha(ready ? 1f : 0.45f);
        if (sending) sendButton.setText("جارٍ الإرسال…");
        else if (pairing == null) sendButton.setText("امسح QR الأول");
        else if (!connected) sendButton.setText("مش متصل بالكمبيوتر — الإرسال هيشتغل أول ما نتصل");
        else if (files.isEmpty()) sendButton.setText("اختر ملفات الأول");
        else sendButton.setText("إرسال إلى " + pairing.name + "");
    }

    // ------------------------------------------------------------- pairing

    private SharedPreferences prefs() {
        return getSharedPreferences("wasel", MODE_PRIVATE);
    }

    private WaselClient.Pairing loadPairing() {
        String saved = prefs().getString("pairing", null);
        if (saved == null) return null;
        try {
            return WaselClient.Pairing.fromJson(saved);
        } catch (Exception e) {
            return null;
        }
    }

    private void savePairing() {
        try {
            if (pairing == null) prefs().edit().remove("pairing").apply();
            else prefs().edit().putString("pairing", pairing.toJson().toString()).apply();
        } catch (Exception ignored) {
        }
    }

    private void forgetPairing() {
        ConnectionService.stop(this);
        pairing = null;
        connected = false;
        authFailed = false;
        fingerprintFailed = false;
        savePairing();
        scanButton.setText("امسح رمز QR من الكمبيوتر");
        refreshStatusUi();
    }

    private void startScan() {
        if (checkSelfPermission(Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[]{Manifest.permission.CAMERA}, REQ_CAMERA);
            return;
        }
        startActivityForResult(new Intent(this, ScanActivity.class), REQ_SCAN);
    }

    @Override
    public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        if (requestCode == REQ_CAMERA
                && grantResults.length > 0 && grantResults[0] == PackageManager.PERMISSION_GRANTED) {
            startScan();
        } else if (requestCode == REQ_CAMERA) {
            toast("محتاجين إذن الكاميرا عشان نمسح رمز QR بس — مش بنصور أي حاجة تانية.");
        } else if (requestCode == REQ_NOTIF_PERM) {
            ConnectionService.ensureRunning(this);
            refreshKeepUi();
            if (!notificationsGranted()) {
                toast("من غير إذن الإشعارات، أندرويد ممكن يوقف الاتصال "
                        + "أول ما الشاشة تقفل. تقدر تسمح بيه من الزرار اللي في التطبيق.");
            }
        } else if (requestCode == REQ_MEDIA_PERM) {
            refreshBrowseUi();
            if (!PhoneFiles.hasMediaPermission(this) && browseEnabled()) {
                toast("من غير إذن الملفات الكمبيوتر مش هيشوف الصور والفيديو. "
                        + "تقدر تسمح بيه من إعدادات التطبيق في أي وقت.");
            }
        }
    }

    private void onScanned(String payload) {
        WaselClient.Pairing scanned;
        try {
            scanned = WaselClient.Pairing.fromJson(payload);
        } catch (Exception e) {
            toast("الرمز ده مش رمز «واصل». امسح الرمز اللي على شاشة الكمبيوتر.");
            return;
        }
        if (!scanned.hasFingerprint()) {
            toast("رمز QR ده من نسخة قديمة من برنامج الكمبيوتر من غير تشفير. "
                    + "حدّث برنامج الويندوز لأحدث إصدار الأول، وبعدين امسح الرمز الجديد.");
            return;
        }
        pairing = scanned;
        connected = false;
        authFailed = false;
        fingerprintFailed = false;
        savePairing();
        refreshStatusUi();
        ConnectionService.ensureRunning(this);
        reconnect(true);
    }

    /**
     * hello() heartbeat with discovery fallback if the PC's IP changed.
     * Runs on launch, on resume, every few seconds while the app is open,
     * and from the reconnect button — so reopening the Windows app or
     * returning to the same network reconnects without rescanning QR.
     */
    private void reconnect(boolean announce) {
        if (pairing == null || heartbeatInFlight || !pairing.hasFingerprint() || fingerprintFailed) return;
        heartbeatInFlight = true;
        io.execute(() -> {
            String result = client.hello(pairing);
            long now = System.currentTimeMillis();
            if (result == null && (announce || now - lastDiscoveryAt > 6000)) {
                // Automatic rediscovery: the PC may have a new IP (or a
                // new name). Discovery only supplies candidate addresses;
                // a candidate is adopted ONLY after hello() succeeds with
                // the pairing token and the QR-pinned fingerprint, so a
                // stranger on the LAN can never hijack the pairing.
                lastDiscoveryAt = now;
                java.util.List<WaselClient.Pairing> candidates = client.discover(1800);
                candidates.sort((a, b) -> Boolean.compare(
                        !a.name.equals(pairing.name), !b.name.equals(pairing.name)));
                for (WaselClient.Pairing found : candidates) {
                    java.util.List<String> oldHosts = pairing.hosts;
                    int oldPort = pairing.port;
                    String oldActive = pairing.activeHost;
                    pairing.hosts = found.hosts;
                    pairing.port = found.port;
                    pairing.activeHost = found.activeHost;
                    result = client.hello(pairing);
                    if (result != null && !"unauthorized".equals(result)
                            && !"fingerprint-mismatch".equals(result)) {
                        if (!found.name.equals(pairing.name)) pairing.name = found.name;
                        break;
                    }
                    pairing.hosts = oldHosts;
                    pairing.port = oldPort;
                    pairing.activeHost = oldActive;
                    if ("fingerprint-mismatch".equals(result)) break;
                    result = null;
                }
            }
            final String r = result;
            runOnUiThread(() -> {
                heartbeatInFlight = false;
                boolean wasConnected = connected;
                connected = r != null && !"unauthorized".equals(r)
                        && !"fingerprint-mismatch".equals(r) && !"needs-rescan".equals(r);
                authFailed = "unauthorized".equals(r);
                fingerprintFailed = "fingerprint-mismatch".equals(r);
                if (connected) {
                    reconnectAttempts = 0;
                    lastHelloOkAt = System.currentTimeMillis();
                    savePairing();
                    if (announce || !wasConnected) {
                        toast("اتصلنا بـ " + pairing.name + " اختر ملفاتك ودوس إرسال");
                        if (deviceCard != null) Ui.popIn(deviceCard);
                    }
                } else if (announce && fingerprintFailed) {
                    toast("بصمة تشفير الكمبيوتر مش مطابقة امسح رمز QR اللي على شاشته من جديد.");
                } else if (announce && !authFailed) {
                    toast("لسه مش عارفين نوصل لـ " + pairing.name
                            + ". اتأكد إن البرنامج شغال على الكمبيوتر وإنكم على نفس الشبكة.");
                }
                refreshStatusUi();
            });
        });
    }

    // Automatic reconnection loop: while disconnected it retries on its
    // own with gentle backoff (2.5s → 15s cap) and rediscovers the PC if
    // its address changed — the user never has to press a discover
    // button. While connected it is a light 10s heartbeat. It only runs
    // while the app is in the foreground (onPause stops it), so battery
    // use stays negligible.
    private final Runnable heartbeatTick = new Runnable() {
        @Override
        public void run() {
            refreshCableUi();
            if (pairing != null && !sending && !authFailed && !fingerprintFailed) reconnect(false);
            long delay;
            if (connected) {
                delay = 10000;
            } else {
                long[] backoff = {2500, 4000, 6000, 10000, 15000};
                delay = backoff[Math.min(reconnectAttempts, backoff.length - 1)];
                reconnectAttempts++;
            }
            heartbeat.postDelayed(this, delay);
        }
    };

    /** Reconnect the moment Wi-Fi/hotspot connectivity (re)appears. */
    private void registerNetworkWatcher() {
        try {
            ConnectivityManager cm = (ConnectivityManager)
                    getSystemService(CONNECTIVITY_SERVICE);
            if (cm == null) return;
            networkCallback = new ConnectivityManager.NetworkCallback() {
                @Override
                public void onAvailable(Network network) {
                    onNetworkBack();
                }

                @Override
                public void onCapabilitiesChanged(Network network,
                                                  NetworkCapabilities caps) {
                    onNetworkBack();
                }
            };
            cm.registerNetworkCallback(new NetworkRequest.Builder()
                    .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
                    .addTransportType(NetworkCapabilities.TRANSPORT_ETHERNET)
                    .build(), networkCallback);
        } catch (Exception ignored) {
            // The heartbeat loop still reconnects on its own.
        }
    }

    private void onNetworkBack() {
        runOnUiThread(() -> {
            reconnectAttempts = 0;
            lastDiscoveryAt = 0; // allow immediate rediscovery
            if (!connected) reconnect(false);
        });
    }

    private void discover() {
        toast("بندور على كمبيوتر «واصل» على الشبكة…");
        io.execute(() -> {
            List<WaselClient.Pairing> found = client.discover(3000);
            runOnUiThread(() -> {
                if (found.isEmpty()) {
                    toast("ما لقيناش كمبيوتر. اتأكد إن برنامج «واصل» شغال وإنكم على نفس الشبكة.");
                } else if (pairing != null) {
                    reconnect(true);
                } else {
                    toast("لقينا «" + found.get(0).name + "» على الشبكة امسح رمز QR اللي على شاشته عشان تتصل بيه بأمان.");
                }
            });
        });
    }

    // --------------------------------------------------------------- files

    private void pickFiles() {
        Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT);
        intent.addCategory(Intent.CATEGORY_OPENABLE);
        intent.setType("*/*");
        intent.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
        startActivityForResult(intent, REQ_PICK);
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (resultCode != RESULT_OK || data == null) return;
        if (requestCode == REQ_DOWNLOADS_FOLDER) {
            Uri tree = data.getData();
            if (tree != null) {
                try {
                    getContentResolver().takePersistableUriPermission(tree,
                            Intent.FLAG_GRANT_READ_URI_PERMISSION);
                } catch (Exception ignored) {
                }
                prefs().edit().putString("downloads_tree_uri", tree.toString()).apply();
                toast("تمام، مجلد التنزيلات بقى بيفتح كامل على الكمبيوتر");
                refreshBrowseUi();
            }
        } else if (requestCode == REQ_BROWSE_FOLDER) {
            Uri tree = data.getData();
            if (tree != null) {
                try {
                    getContentResolver().takePersistableUriPermission(tree,
                            Intent.FLAG_GRANT_READ_URI_PERMISSION);
                } catch (Exception ignored) {
                }
                prefs().edit().putString("saf_tree_uri", tree.toString()).apply();
                toast("تمام، المجلد ده بقى متاح للتصفح من الكمبيوتر");
                refreshBrowseUi();
            }
        } else if (requestCode == REQ_SCAN) {
            String payload = data.getStringExtra(ScanActivity.EXTRA_PAYLOAD);
            if (payload != null) onScanned(payload);
        } else if (requestCode == REQ_PICK) {
            List<Uri> uris = new ArrayList<>();
            ClipData clip = data.getClipData();
            if (clip != null) {
                for (int i = 0; i < clip.getItemCount(); i++) uris.add(clip.getItemAt(i).getUri());
            } else if (data.getData() != null) {
                uris.add(data.getData());
            }
            for (Uri uri : uris) addPicked(uri);
            resultText.setVisibility(View.GONE);
            refreshFilesUi();
        }
    }

    private void addPicked(Uri uri) {
        try {
            getContentResolver().takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION);
        } catch (Exception ignored) {
        }
        Picked f = new Picked();
        f.uri = uri;
        f.name = "ملف";
        f.size = -1;
        try (Cursor c = getContentResolver().query(uri,
                new String[]{OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE}, null, null, null)) {
            if (c != null && c.moveToFirst()) {
                int nameIdx = c.getColumnIndex(OpenableColumns.DISPLAY_NAME);
                int sizeIdx = c.getColumnIndex(OpenableColumns.SIZE);
                if (nameIdx >= 0 && !c.isNull(nameIdx)) f.name = c.getString(nameIdx);
                if (sizeIdx >= 0 && !c.isNull(sizeIdx)) f.size = c.getLong(sizeIdx);
            }
        } catch (Exception ignored) {
        }
        files.add(f);
    }

    /** Some providers don't report a size; materialize to cache so we can stream with a length. */
    private void ensureSize(Picked f) throws Exception {
        if (f.size >= 0) return;
        File tmp = new File(getCacheDir(), "wasel-" + f.transferId);
        try (InputStream in = getContentResolver().openInputStream(f.uri);
             OutputStream out = new FileOutputStream(tmp)) {
            byte[] buf = new byte[128 * 1024];
            int n;
            while ((n = in.read(buf)) != -1) out.write(buf, 0, n);
        }
        f.uri = Uri.fromFile(tmp);
        f.size = tmp.length();
    }

    private static String etaText(long secs) {
        if (secs < 60) return secs + " ثانية";
        if (secs < 3600) return (secs / 60) + " دقيقة و " + (secs % 60) + " ثانية";
        return (secs / 3600) + " ساعة و " + (secs % 3600 / 60) + " دقيقة";
    }

    private void sendAll() {
        if (pairing == null) return;
        // Uploads are owned by ConnectionService, not this screen:
        // locking the phone or leaving the app cannot stop them, and
        // the queue is persisted so even process death resumes.
        java.util.List<ConnectionService.UploadItem> items = new ArrayList<>();
        for (Picked f : files) {
            if ("done".equals(f.state) || "cancelled".equals(f.state)) continue;
            ConnectionService.UploadItem it = new ConnectionService.UploadItem();
            it.uri = f.uri.toString();
            it.name = f.name;
            it.size = f.size;
            it.transferId = f.transferId;
            items.add(it);
            f.state = "sending";
        }
        if (items.isEmpty()) return;
        sending = true;
        resultText.setVisibility(View.GONE);
        progressBox.setVisibility(View.VISIBLE);
        progressText.setText("بنبدأ الإرسال… هيكمّل حتى لو قفلت الشاشة");
        refreshFilesUi();
        refreshSendEnabled();
        ConnectionService.enqueueUploads(this, items);
        watchTransfers();
    }

    private final Runnable transferTick = new Runnable() {
        @Override public void run() {
            ConnectionService.TransferSnapshot snap = ConnectionService.snapshot();
            for (Picked f : files) {
                String st = snap.states.get(f.transferId);
                if (st != null) f.state = st;
            }
            synchronized (snap.items) {
                for (ConnectionService.ItemInfo info : snap.items) {
                    for (Picked f : files) {
                        if (f.transferId.equals(info.id)) f.sent = info.sent;
                    }
                }
            }
            if (snap.totalBytes > 0) {
                Ui.smoothProgress(progressBar,
                        (int) (snap.sentBytes * 1000 / snap.totalBytes));
                long eta = snap.speedBps > 0
                        ? (snap.totalBytes - snap.sentBytes) / snap.speedBps : 0;
                String verb = snap.active ? "بيتنقل"
                        : snap.pausedFiles > 0 ? "موقوف مؤقتًا" : "النقل";
                progressText.setText(verb + ": " + Ui.fmtSize(snap.sentBytes)
                        + " / " + Ui.fmtSize(snap.totalBytes)
                        + (snap.speedBps > 0 ? " · " + Ui.fmtSize(snap.speedBps)
                                + "/ث · فاضل " + etaText(eta) : "")
                        + (snap.pausedFiles > 0 && !snap.active
                                ? " — دوس «استئناف» وهيكمّل من حيث وقف"
                                : " — هيكمّل حتى والشاشة مقفولة"));
            }
            refreshFilesUi();
            if (snap.active || snap.pausedFiles > 0) {
                // Stay watching while paused so resume updates live.
                transferWatch.postDelayed(this, snap.active ? 600 : 1500);
            } else if (sending) {
                sending = false;
                progressBox.setVisibility(View.GONE);
                resultText.setVisibility(View.VISIBLE);
                if (snap.failedFiles == 0 && snap.cancelledFiles == 0
                        && snap.doneFiles > 0) {
                    resultText.setTextColor(Ui.LIME);
                    resultText.setText("وصلت كل الملفات إلى "
                            + (pairing != null ? pairing.name : "الكمبيوتر")
                            + " — هتلاقيها في مجلد Downloads\\Wasel");
                    files.clear();
                } else {
                    resultText.setTextColor(Ui.DANGER);
                    resultText.setText("وصل " + snap.doneFiles + " من "
                            + snap.totalFiles + " ملف"
                            + (snap.cancelledFiles > 0
                                    ? "، واتلغى " + snap.cancelledFiles : "")
                            + ". اللي ما وصلش لسه في القائمة — دوس «استئناف» "
                            + "وهيكمّل من حيث وقف.");
                    files.removeIf(f -> "done".equals(f.state));
                }
                refreshFilesUi();
                refreshSendEnabled();
            }
        }
    };

    private void watchTransfers() {
        transferWatch.removeCallbacks(transferTick);
        transferWatch.post(transferTick);
    }

    @Override
    protected void onResume() {
        super.onResume();
        foreground = true;
        if (keepSwitch != null) {
            keepSwitch.setChecked(ConnectionService.keepConnected(this));
        }
        ConnectionService.ensureRunning(this);
        refreshKeepUi();
        maybeAskNotificationPermission();
        if (ConnectionService.snapshot().active) {
            sending = true;
            progressBox.setVisibility(View.VISIBLE);
            watchTransfers();
        }
        // Returning to the app: recognize the paired computer again
        // automatically, including rediscovery if its IP changed.
        reconnectAttempts = 0;
        lastDiscoveryAt = 0;
        heartbeat.removeCallbacks(heartbeatTick);
        heartbeat.post(heartbeatTick);
        // Back from the "install unknown apps" settings screen?
        if (pendingInstall && getPackageManager().canRequestPackageInstalls()) {
            pendingInstall = false;
            launchInstaller();
        }
    }

    @Override
    protected void onPause() {
        foreground = false;
        heartbeat.removeCallbacks(heartbeatTick);
        transferWatch.removeCallbacks(transferTick);
        super.onPause();
    }

    @Override
    protected void onDestroy() {
        heartbeat.removeCallbacks(heartbeatTick);
        if (networkCallback != null) {
            try {
                ConnectivityManager cm = (ConnectivityManager)
                        getSystemService(CONNECTIVITY_SERVICE);
                if (cm != null) cm.unregisterNetworkCallback(networkCallback);
            } catch (Exception ignored) {
            }
            networkCallback = null;
        }
        io.shutdownNow();
        updateIo.shutdownNow();
        browseIo.shutdownNow();
        super.onDestroy();
    }

    // -------------------------------------------------------------- updates

    private String manifestUrl() {
        return UpdateManager.DEFAULT_MANIFEST_URL;
    }

    private void setUpdateStatus(String text, int color) {
        updateStatus.setText(text);
        updateStatus.setTextColor(color);
    }

    private void checkForUpdate(boolean manual) {
        if (updateBusy) return;
        String url = manifestUrl();
        pendingUpdate = null; // never present a stale result as current
        updateDownloaded = false;
        updateBusy = true;
        setUpdateStatus("بنتحقق من وجود تحديث…", Ui.MUTED);
        updateButton.setEnabled(false);
        updateButton.setText("بنتحقق من التحديثات…");
        updateNotes.setVisibility(View.GONE);
        updateIo.execute(() -> {
            try {
                UpdateManager.Manifest manifest = UpdateManager.fetchManifest(url);
                runOnUiThread(() -> {
                    updateBusy = false;
                    if (UpdateManager.isNewer(manifest)) {
                        pendingUpdate = manifest;
                        updateDownloaded = false;
                        setUpdateStatus("في تحديث جديد: إصدار " + manifest.version
                                + " (أنت على " + UpdateManager.CURRENT_VERSION_NAME + ")", Ui.LIME);
                        if (manifest.notes != null && !manifest.notes.isEmpty()) {
                            updateNotes.setText("الجديد في الإصدار ده:\n" + manifest.notes);
                            updateNotes.setVisibility(View.VISIBLE);
                        }
                        updateButton.setText("حدّث النسخة إلى " + manifest.version);
                        updateButton.setEnabled(true);
                        Ui.popIn(updateButton);
                    } else {
                        pendingUpdate = null;
                        setUpdateStatus("أنت على أحدث إصدار (" + UpdateManager.CURRENT_VERSION_NAME + ")", Ui.LIME);
                        updateButton.setText("حدّث النسخة");
                        updateButton.setEnabled(true);
                    }
                });
            } catch (Exception e) {
                runOnUiThread(() -> {
                    updateBusy = false;
                    pendingUpdate = null;
                    updateButton.setText("حدّث النسخة");
                    updateButton.setEnabled(true);
                    setUpdateStatus("" + e.getMessage(), Ui.DANGER);
                });
            }
        });
    }

    private void downloadAndInstallUpdate() {
        if (updateBusy || pendingUpdate == null) return;
        updateBusy = true;
        updateButton.setEnabled(false);
        updateProgressBar.setVisibility(View.VISIBLE);
        Ui.smoothProgress(updateProgressBar, 0);
        updateProgressText.setVisibility(View.VISIBLE);
        updateProgressText.setText("بننزّل التحديث…");
        setUpdateStatus("بننزّل إصدار " + pendingUpdate.version + "…", Ui.MUTED);
        final UpdateManager.Manifest manifest = pendingUpdate;
        updateIo.execute(() -> {
            try {
                File apk = ApkProvider.updateApkFile(this);
                UpdateManager.downloadApk(manifest, apk, (downloaded, total) ->
                        runOnUiThread(() -> {
                            if (total > 0) {
                                Ui.smoothProgress(updateProgressBar, (int) (downloaded * 1000 / total));
                                updateProgressText.setText(Ui.fmtSize(downloaded) + " / "
                                        + Ui.fmtSize(total) + " · " + (downloaded * 100 / total) + "٪");
                            } else {
                                updateProgressText.setText(Ui.fmtSize(downloaded));
                            }
                        }));
                runOnUiThread(() -> {
                    updateBusy = false;
                    updateProgressBar.setVisibility(View.GONE);
                    updateProgressText.setVisibility(View.GONE);
                    updateDownloaded = true;
                    setUpdateStatus("اتأكدنا من بصمة التحديث جاهز للتثبيت.", Ui.LIME);
                    updateButton.setText("تثبيت التحديث");
                    updateButton.setEnabled(true);
                    installDownloadedUpdate();
                });
            } catch (Exception e) {
                runOnUiThread(() -> {
                    updateBusy = false;
                    updateProgressBar.setVisibility(View.GONE);
                    updateProgressText.setVisibility(View.GONE);
                    updateButton.setEnabled(true);
                    setUpdateStatus("" + e.getMessage(), Ui.DANGER);
                });
            }
        });
    }

    /**
     * Android requires one user confirmation to install outside Google
     * Play, plus a one-time "install unknown apps" permission for Wasel.
     * Data and pairing are preserved either way.
     */
    private void installDownloadedUpdate() {
        if (!getPackageManager().canRequestPackageInstalls()) {
            new AlertDialog.Builder(this)
                    .setTitle("خطوة أخيرة للتثبيت")
                    .setMessage("أندرويد بيطلب إذن «تثبيت تطبيقات غير معروفة» لتطبيق واصل مرة واحدة بس، "
                            + "عشان يقدر يثبّت تحديثاته بنفسه. فعّل الإذن وارجع، والتثبيت هيكمل لوحده. "
                            + "بياناتك واتصالك بالكمبيوتر مش هيتأثروا.")
                    .setPositiveButton("فتح الإعدادات", (dialog, which) -> {
                        pendingInstall = true;
                        Intent intent = new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                Uri.parse("package:" + getPackageName()));
                        startActivity(intent);
                    })
                    .setNegativeButton("مش دلوقتي", null)
                    .show();
            return;
        }
        launchInstaller();
    }

    private void launchInstaller() {
        File apk = ApkProvider.updateApkFile(this);
        if (!apk.isFile()) {
            setUpdateStatus("ملف التحديث مش موجود. دوس «تحديث الآن» عشان ننزّله تاني.", Ui.DANGER);
            return;
        }
        Uri uri = ApkProvider.updateApkUri();
        grantUriPermission("com.android.packageinstaller", uri, Intent.FLAG_GRANT_READ_URI_PERMISSION);
        Intent intent = new Intent(Intent.ACTION_VIEW);
        intent.setDataAndType(uri, "application/vnd.android.package-archive");
        intent.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
        try {
            startActivity(intent);
            setUpdateStatus("دوس «تثبيت» في شاشة أندرويد، والتطبيق هيتحدث ويرجع زي ما كان باتصاله بالكمبيوتر.", Ui.LIME);
        } catch (Exception e) {
            setUpdateStatus("تعذر فتح مثبّت أندرويد: " + e.getMessage(), Ui.DANGER);
        }
    }

    // ------------------------------------------------- refresh + browsing

    /** Refresh button: rediscover/reconnect now and refresh status. */
    private void refreshNow() {
        if (refreshButton != null) {
            refreshButton.setEnabled(false);
            refreshButton.setText("⟳ بنحدّث الاتصال…");
        }
        reconnectAttempts = 0;
        lastDiscoveryAt = 0;
        heartbeat.removeCallbacks(heartbeatTick);
        heartbeat.post(heartbeatTick);
        reconnect(true);
        refreshStatusUi();
        refreshFilesUi();
        refreshBrowseUi();
        new Handler(Looper.getMainLooper()).postDelayed(() -> {
            if (refreshButton != null) {
                refreshButton.setEnabled(true);
                refreshButton.setText("⟳ تحديث الاتصال");
            }
            refreshStatusUi();
        }, 2500);
    }

    private boolean browseEnabled() {
        return prefs().getBoolean("browse_enabled", false);
    }

    private String safTreeUri() {
        return prefs().getString("saf_tree_uri", null);
    }

    private void onBrowseToggled(boolean checked) {
        prefs().edit().putBoolean("browse_enabled", checked).apply();
        if (checked && !PhoneFiles.hasMediaPermission(this)) {
            // Least-privilege runtime permission, asked only now that the
            // user explicitly enabled browsing.
            requestPermissions(PhoneFiles.neededPermissions(), REQ_MEDIA_PERM);
        }
        if (checked) ConnectionService.ensureRunning(this);
        refreshBrowseUi();
        refreshKeepUi();
        toast(checked
                ? "تمام، الكمبيوتر المقترن يقدر يتصفح ملفاتك دلوقتي"
                : "اتقفل تصفح الملفات، الكمبيوتر مش هيشوف ملفاتك");
    }

    private void pickBrowseFolder() {
        Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT_TREE);
        intent.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION
                | Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION);
        startActivityForResult(intent, REQ_BROWSE_FOLDER);
    }

    private void refreshBrowseUi() {
        refreshAllFilesUi();
        if (browseStatus == null) return;
        if (!browseEnabled()) {
            browseStatus.setText("التصفح مقفول. الكمبيوتر مش شايف أي ملفات على موبايلك.");
            browseStatus.setTextColor(Ui.MUTED);
        } else if (!PhoneFiles.hasMediaPermission(this) && safTreeUri() == null) {
            browseStatus.setText("التصفح مفعّل، بس لسه محتاج إذن الوصول للملفات "
                    + "أو اختيار مجلد عشان الكمبيوتر يشوف ملفاتك.");
            browseStatus.setTextColor(Ui.AMBER);
        } else {
            browseStatus.setText("التصفح مفعّل — افتح قسم «ملفات الموبايل» في برنامج الكمبيوتر "
                    + "واختار اللي عايز تنزّله."
                    + (prefs().getString("downloads_tree_uri", null) == null
                            ? " ولو مجلد التنزيلات ظهر ناقص، دوس «اختيار مجلد التنزيلات» مرة واحدة."
                            : " مجلد التنزيلات مربوط وبيفتح كامل."));
            browseStatus.setTextColor(Ui.LIME);
        }
        if (browseSwitch != null && browseSwitch.isChecked() != browseEnabled()) {
            browseSwitch.setChecked(browseEnabled());
        }
    }

    private void setBrowseActivity(String text) {
        runOnUiThread(() -> {
            if (browseStatus != null) {
                browseStatus.setText(text);
                browseStatus.setTextColor(Ui.TEAL);
            }
        });
    }

    // Browse/search/thumbnail/download commands are executed by
    // ConnectionService (foreground), so they keep working with the
    // screen off. Consent is still enforced there on the phone.

    private void onKeepToggled(boolean checked) {
        prefs().edit().putBoolean("keep_connected", checked).apply();
        if (checked) {
            if (!notificationsGranted()) requestNotificationPermission();
            String err = ConnectionService.ensureRunning(this);
            toast(err.isEmpty()
                    ? "تمام، الاتصال هيفضل شغال حتى والشاشة مقفولة"
                    : err);
        } else {
            if (!ConnectionService.snapshot().active) ConnectionService.stop(this);
            toast("اتقفل إبقاء الاتصال — هيشتغل وانت فاتح التطبيق بس، "
                    + "والنقل اللي شغال هيكمّل لحد ما يخلص");
        }
        refreshKeepUi();
    }

    private boolean notificationsGranted() {
        return Build.VERSION.SDK_INT < 33
                || checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)
                        == PackageManager.PERMISSION_GRANTED;
    }

    private void requestNotificationPermission() {
        if (Build.VERSION.SDK_INT >= 33 && !notificationsGranted()) {
            prefs().edit().putBoolean("notif_asked", true).apply();
            requestPermissions(
                    new String[]{Manifest.permission.POST_NOTIFICATIONS},
                    REQ_NOTIF_PERM);
        }
    }

    /**
     * The v1.5.1 silent failure: keep-connected defaults ON, so the
     * notification permission was never requested unless the user
     * toggled the switch. Ask once, with the reason, on app open.
     */
    private void maybeAskNotificationPermission() {
        if (pairing == null || !ConnectionService.keepConnected(this)) return;
        if (notificationsGranted() || prefs().getBoolean("notif_asked", false)) return;
        prefs().edit().putBoolean("notif_asked", true).apply();
        new AlertDialog.Builder(this)
                .setTitle("عشان الاتصال ما يفصلش والشاشة مقفولة")
                .setMessage("واصل بيحتاج إذن إشعارات عشان يعرض إشعار الاتصال "
                        + "الثابت، وده اللي بيخلي أندرويد يسيب الاتصال والنقل "
                        + "شغالين حتى لو قفلت الشاشة. من غيره ممكن الاتصال يقف "
                        + "أول ما الشاشة تقفل.")
                .setPositiveButton("السماح", (d, w) -> requestNotificationPermission())
                .setNegativeButton("مش دلوقتي", null)
                .show();
    }

    private boolean batteryExempt() {
        PowerManager pm = (PowerManager) getSystemService(POWER_SERVICE);
        return pm == null || pm.isIgnoringBatteryOptimizations(getPackageName());
    }

    private void requestBatteryExemption() {
        try {
            Intent i = new Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                    Uri.parse("package:" + getPackageName()));
            startActivity(i);
        } catch (Exception e) {
            try {
                startActivity(new Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS));
            } catch (Exception ignored) {
                toast("افتح إعدادات البطارية واسمح لواصل بالعمل بدون قيود");
            }
        }
    }

    /** Honest background-connection status: running or exactly why not. */
    private void refreshKeepUi() {
        if (keepStatus == null) return;
        boolean keep = ConnectionService.keepConnected(this);
        boolean running = ConnectionService.isRunning;
        if (!keep) {
            keepStatus.setText("الاتصال في الخلفية: مقفول — فعّل «إبقاء الاتصال» "
                    + "عشان يفضل شغال والشاشة مقفولة");
            keepStatus.setTextColor(Ui.AMBER);
        } else if (running) {
            keepStatus.setText("الاتصال في الخلفية: شغال ✅ — هيفضل متصل "
                    + "وينقل حتى والشاشة مقفولة");
            keepStatus.setTextColor(Ui.LIME);
        } else {
            String why = ConnectionService.lastStartError;
            keepStatus.setText("الاتصال في الخلفية: مش شغال"
                    + (why == null || why.isEmpty() ? "" : " — " + why));
            keepStatus.setTextColor(Ui.DANGER);
        }
        if (notifButton != null) {
            notifButton.setVisibility(keep && !notificationsGranted()
                    ? View.VISIBLE : View.GONE);
        }
        if (batteryButton != null) {
            batteryButton.setVisibility(keep && !batteryExempt()
                    ? View.VISIBLE : View.GONE);
        }
        refreshAllFilesUi();
    }

    private void requestAllFilesAccess() {
        if (PhoneFiles.hasAllFilesAccess(this)) {
            toast("كل مجلدات التلفون ظاهرة للكمبيوتر المقترن بالفعل");
            return;
        }
        new AlertDialog.Builder(this)
                .setTitle("إظهار كل مجلدات التلفون")
                .setMessage("عشان الكمبيوتر يشوف كل فولدرات التلفون وكل حاجة "
                        + "(Download وDCIM وPictures وWhatsApp وغيرها)، أندرويد "
                        + "بيطلب سماح «الوصول لكل الملفات». ده بيظهر للكمبيوتر "
                        + "المقترن بس، وبس وانت مفعّل «السماح للكمبيوتر بتصفح "
                        + "ملفاتي»، وتقدر تلغيه في أي وقت من الإعدادات.")
                .setPositiveButton("فتح الإعدادات والسماح", (d, w) -> {
                    try {
                        Intent i = new Intent(
                                Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
                                Uri.parse("package:" + getPackageName()));
                        startActivity(i);
                    } catch (Exception e) {
                        try {
                            startActivity(new Intent(
                                    Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION));
                        } catch (Exception ignored) {
                            toast("افتح الإعدادات واسمح لواصل بالوصول لكل الملفات");
                        }
                    }
                })
                .setNegativeButton("اختيار مجلد بدل كده", (d, w) -> pickBrowseFolder())
                .show();
    }

    private void refreshAllFilesUi() {
        if (allFilesStatus == null) return;
        if (PhoneFiles.hasAllFilesAccess(this)) {
            allFilesStatus.setText("كل مجلدات التلفون ظاهرة ✅ — افتح «ملفات "
                    + "الموبايل» على الكمبيوتر وادخل «كل مجلدات التلفون». "
                    + "ملحوظة: أندرويد بيحجب مجلدات التطبيقات الخاصة "
                    + "(Android/data وobb) حتى مع السماح ده.");
            allFilesStatus.setTextColor(Ui.LIME);
            if (allFilesButton != null) allFilesButton.setText("كل مجلدات التلفون مفعّلة ✅");
        } else {
            allFilesStatus.setText("لسه مش كل المجلدات ظاهرة. دوس «إظهار كل "
                    + "مجلدات التلفون» واسمح بالوصول لكل الملفات، أو اختار "
                    + "مجلد التخزين الرئيسي من «اختيار مجلد إضافي».");
            allFilesStatus.setTextColor(Ui.AMBER);
            if (allFilesButton != null) allFilesButton.setText("إظهار كل مجلدات التلفون");
        }
    }

    private void pickDownloadsFolder() {
        Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT_TREE);
        intent.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION
                | Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION);
        if (Build.VERSION.SDK_INT >= 26) {
            try {
                Uri initial = android.provider.DocumentsContract.buildDocumentUri(
                        "com.android.externalstorage.documents",
                        "primary:Download");
                intent.putExtra(android.provider.DocumentsContract.EXTRA_INITIAL_URI,
                        initial);
            } catch (Exception ignored) {
            }
        }
        startActivityForResult(intent, REQ_DOWNLOADS_FOLDER);
    }

    private void toast(String msg) {
        Toast.makeText(this, msg, Toast.LENGTH_LONG).show();
    }
}
