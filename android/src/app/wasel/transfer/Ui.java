package app.wasel.transfer;

import android.content.Context;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

/**
 * Wasel design system — one place for the visual identity shared with the
 * Windows dashboard: deep-ink background, teal→cyan signal gradient,
 * lime for "connected / done", generous rounded cards, Arabic RTL first.
 */
final class Ui {
    static final int INK = Color.parseColor("#070D1A");
    static final int PANEL = Color.parseColor("#0D1628");
    static final int PANEL2 = Color.parseColor("#111E36");
    static final int LINE = Color.parseColor("#1E2C47");
    static final int TEXT = Color.parseColor("#EEF3FF");
    static final int MUTED = Color.parseColor("#93A4C4");
    static final int TEAL = Color.parseColor("#2DD4BF");
    static final int CYAN = Color.parseColor("#38BDF8");
    static final int LIME = Color.parseColor("#A3E635");
    static final int DANGER = Color.parseColor("#FB7185");
    static final int ON_GRADIENT = Color.parseColor("#04222B");
    static final int AMBER = Color.parseColor("#F59E0B");
    static final int SLATE = Color.parseColor("#64748B");

    // Design tokens (shared with the Windows dashboard CSS variables):
    // 4pt spacing scale, one radius family, 48dp+ touch targets,
    // content capped at 680dp so tablets/foldables stay readable.
    static final int SPACE_XS = 4, SPACE_S = 8, SPACE_M = 12, SPACE_L = 16,
            SPACE_XL = 20, SPACE_XXL = 28;
    static final int RADIUS_CARD = 24, RADIUS_CONTROL = 16, RADIUS_PILL = 999;
    static final int TOUCH_MIN_DP = 52;
    static final int MAX_CONTENT_DP = 680;

    /** Current window width in dp — the basis for every responsive choice. */
    static int widthDp(Context c) {
        return c.getResources().getConfiguration().screenWidthDp;
    }

    static boolean isWide(Context c) { return widthDp(c) >= 600; }
    static boolean isNarrow(Context c) { return widthDp(c) < 360; }

    private Ui() {}

    static int dp(Context c, float v) {
        return Math.round(v * c.getResources().getDisplayMetrics().density);
    }

    static GradientDrawable rounded(int fill, float radiusDp, Context c) {
        GradientDrawable d = new GradientDrawable();
        d.setColor(fill);
        d.setCornerRadius(dp(c, radiusDp));
        return d;
    }

    static GradientDrawable card(Context c) {
        GradientDrawable d = new GradientDrawable(
                GradientDrawable.Orientation.TOP_BOTTOM,
                new int[]{PANEL2, PANEL});
        d.setCornerRadius(dp(c, 24));
        d.setStroke(dp(c, 1), LINE);
        return d;
    }

    /** Card whose border color signals connection state at a glance. */
    static GradientDrawable cardAccent(Context c, int accent) {
        GradientDrawable d = new GradientDrawable(
                GradientDrawable.Orientation.TOP_BOTTOM,
                new int[]{PANEL2, PANEL});
        d.setCornerRadius(dp(c, RADIUS_CARD));
        d.setStroke(dp(c, 2), accent);
        return d;
    }

    static GradientDrawable signalGradient(Context c, float radiusDp) {
        GradientDrawable d = new GradientDrawable(
                GradientDrawable.Orientation.TL_BR,
                new int[]{TEAL, CYAN});
        d.setCornerRadius(dp(c, radiusDp));
        return d;
    }

    static GradientDrawable outline(Context c, int stroke, float radiusDp) {
        GradientDrawable d = new GradientDrawable();
        d.setColor(Color.TRANSPARENT);
        d.setCornerRadius(dp(c, radiusDp));
        d.setStroke(dp(c, 1.5f), stroke);
        return d;
    }

    static GradientDrawable background(Context c) {
        GradientDrawable d = new GradientDrawable(
                GradientDrawable.Orientation.TL_BR,
                new int[]{Color.parseColor("#0B2B33"), INK, Color.parseColor("#101E4A"), Color.parseColor("#07131F")});
        return d;
    }

    static TextView text(Context c, String s, float sizeSp, int color, boolean bold) {
        TextView t = new TextView(c);
        t.setText(s);
        t.setTextSize(sizeSp);
        t.setTextColor(color);
        t.setTypeface(Typeface.create("sans-serif", bold ? Typeface.BOLD : Typeface.NORMAL));
        t.setLineSpacing(0, 1.18f);
        t.setIncludeFontPadding(false);
        return t;
    }

    static Button primaryButton(Context c, String label) {
        Button b = new Button(c);
        b.setText(label);
        b.setTextSize(17);
        b.setTypeface(Typeface.create("sans-serif", Typeface.BOLD));
        b.setTextColor(ON_GRADIENT);
        b.setBackground(signalGradient(c, 18));
        b.setAllCaps(false);
        b.setPadding(dp(c, 20), dp(c, 14), dp(c, 20), dp(c, 14));
        b.setMinHeight(dp(c, TOUCH_MIN_DP));
        b.setStateListAnimator(null);
        return b;
    }

    static Button ghostButton(Context c, String label) {
        Button b = new Button(c);
        b.setText(label);
        b.setTextSize(15);
        b.setTextColor(TEXT);
        b.setBackground(outline(c, LINE, 16));
        b.setAllCaps(false);
        b.setPadding(dp(c, 16), dp(c, 11), dp(c, 16), dp(c, 11));
        b.setMinHeight(dp(c, 48));
        b.setStateListAnimator(null);
        return b;
    }

    static LinearLayout column(Context c) {
        LinearLayout l = new LinearLayout(c);
        l.setOrientation(LinearLayout.VERTICAL);
        return l;
    }

    static LinearLayout row(Context c) {
        LinearLayout l = new LinearLayout(c);
        l.setOrientation(LinearLayout.HORIZONTAL);
        l.setGravity(Gravity.CENTER_VERTICAL);
        return l;
    }

    static LinearLayout.LayoutParams matchWrap() {
        return new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
    }

    static LinearLayout.LayoutParams wrapWrap() {
        return new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
    }

    static void margins(View v, Context c, int start, int top, int end, int bottom) {
        ViewGroup.LayoutParams lp = v.getLayoutParams();
        if (lp instanceof ViewGroup.MarginLayoutParams) {
            ViewGroup.MarginLayoutParams m = (ViewGroup.MarginLayoutParams) lp;
            m.setMarginStart(dp(c, start));
            m.topMargin = dp(c, top);
            m.setMarginEnd(dp(c, end));
            m.bottomMargin = dp(c, bottom);
            v.setLayoutParams(m);
        }
    }

    static String fmtSize(long n) {
        String[] u = {"B", "KB", "MB", "GB", "TB"};
        double f = n;
        int i = 0;
        while (f >= 1024 && i < u.length - 1) { f /= 1024; i++; }
        return i == 0 ? n + " B" : String.format(java.util.Locale.US, "%.1f %s", f, u[i]);
    }

    /** Short Arabic kind label shown in a chip instead of an emoji. */
    static String fileKind(String name) {
        String lower = name.toLowerCase(java.util.Locale.US);
        if (lower.matches(".*\\.(jpg|jpeg|png|gif|webp|heic|bmp)$")) return "صورة";
        if (lower.matches(".*\\.(mp4|mkv|mov|avi|webm)$")) return "فيديو";
        if (lower.matches(".*\\.(mp3|wav|m4a|ogg|flac)$")) return "صوت";
        if (lower.endsWith(".pdf")) return "PDF";
        if (lower.matches(".*\\.(zip|rar|7z|tar|gz)$")) return "أرشيف";
        if (lower.endsWith(".apk")) return "تطبيق";
        if (lower.matches(".*\\.(doc|docx|txt|md)$")) return "مستند";
        return "ملف";
    }

    // ---- Light motion -------------------------------------------------
    // Transform/alpha only, short durations, no layout thrash. Entrance
    // runs once per screen build; the status pulse is a gentle scale on
    // a 12dp dot. Nothing animates continuously at full frame rate.

    /** Staggered fade+rise for the top-level blocks of a screen. */
    static void animateEntrance(android.view.ViewGroup parent, Context c) {
        for (int i = 0; i < parent.getChildCount(); i++) {
            android.view.View child = parent.getChildAt(i);
            child.setAlpha(0f);
            child.setTranslationY(dp(c, 18));
            child.animate().alpha(1f).translationY(0f)
                    .setStartDelay(60L * i)
                    .setDuration(420)
                    .setInterpolator(new android.view.animation.DecelerateInterpolator(1.6f))
                    .start();
        }
    }

    /** Subtle press feedback: quick scale down/up on touch. */
    static void pressFeedback(android.view.View v) {
        v.setOnTouchListener((view, event) -> {
            switch (event.getActionMasked()) {
                case android.view.MotionEvent.ACTION_DOWN:
                    view.animate().scaleX(0.97f).scaleY(0.97f).setDuration(90).start();
                    break;
                case android.view.MotionEvent.ACTION_UP:
                case android.view.MotionEvent.ACTION_CANCEL:
                    view.animate().scaleX(1f).scaleY(1f).setDuration(160)
                            .setInterpolator(new android.view.animation.DecelerateInterpolator())
                            .start();
                    break;
                default:
                    break;
            }
            return false; // keep normal click handling
        });
    }

    private static android.animation.ObjectAnimator statusPulse;

    /** Gentle breathing pulse on the connected dot; stopped otherwise. */
    static void pulseDot(android.view.View dot, boolean on) {
        if (statusPulse != null) { statusPulse.cancel(); statusPulse = null; }
        dot.setScaleX(1f);
        dot.setScaleY(1f);
        if (!on) return;
        android.animation.PropertyValuesHolder sx =
                android.animation.PropertyValuesHolder.ofFloat("scaleX", 1f, 1.35f, 1f);
        android.animation.PropertyValuesHolder sy =
                android.animation.PropertyValuesHolder.ofFloat("scaleY", 1f, 1.35f, 1f);
        statusPulse = android.animation.ObjectAnimator.ofPropertyValuesHolder(dot, sx, sy);
        statusPulse.setDuration(1800);
        statusPulse.setRepeatCount(android.animation.ValueAnimator.INFINITE);
        statusPulse.setInterpolator(new android.view.animation.AccelerateDecelerateInterpolator());
        statusPulse.start();
    }

    /** Smooth progress instead of jumpy steps (API 24+ animated setter). */
    static void smoothProgress(android.widget.ProgressBar bar, int value) {
        bar.setProgress(value, true);
    }

    /** Gentle idle float for the logo — alive, but never distracting. */
    static void floatView(android.view.View v) {
        android.animation.ObjectAnimator a = android.animation.ObjectAnimator.ofFloat(
                v, "translationY", 0f, -dp(v.getContext(), 4), 0f);
        a.setDuration(4200);
        a.setRepeatCount(android.animation.ValueAnimator.INFINITE);
        a.setInterpolator(new android.view.animation.AccelerateDecelerateInterpolator());
        a.start();
    }

    /** Small success pop for result text. */
    static void popIn(android.view.View v) {
        v.setAlpha(0f);
        v.setScaleX(0.96f);
        v.setScaleY(0.96f);
        v.animate().alpha(1f).scaleX(1f).scaleY(1f).setDuration(320)
                .setInterpolator(new android.view.animation.OvershootInterpolator(1.4f))
                .start();
    }
}
