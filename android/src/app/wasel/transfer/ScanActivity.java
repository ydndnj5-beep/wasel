package app.wasel.transfer;

import android.app.Activity;
import android.content.Intent;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.graphics.RectF;
import android.hardware.Camera;
import android.os.Bundle;
import android.view.Gravity;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.TextView;

import com.google.zxing.BinaryBitmap;
import com.google.zxing.DecodeHintType;
import com.google.zxing.MultiFormatReader;
import com.google.zxing.PlanarYUVLuminanceSource;
import com.google.zxing.Result;
import com.google.zxing.common.HybridBinarizer;

import java.util.EnumMap;
import java.util.List;
import java.util.Map;

/**
 * QR scanner screen: full-screen camera, signal-frame overlay, decode on
 * preview frames with ZXing. Only accepts Wasel payloads — anything else
 * keeps scanning with a hint.
 */
@SuppressWarnings("deprecation") // legacy Camera API: no AndroidX dependency, works everywhere
public class ScanActivity extends Activity implements SurfaceHolder.Callback, Camera.PreviewCallback {

    public static final String EXTRA_PAYLOAD = "payload";

    private Camera camera;
    private boolean decoding;
    private boolean finished;
    private TextView hint;
    private final MultiFormatReader reader = new MultiFormatReader();

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Map<DecodeHintType, Object> hints = new EnumMap<>(DecodeHintType.class);
        hints.put(DecodeHintType.POSSIBLE_FORMATS,
                java.util.Collections.singletonList(com.google.zxing.BarcodeFormat.QR_CODE));
        hints.put(DecodeHintType.TRY_HARDER, Boolean.TRUE);
        reader.setHints(hints);

        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(Color.BLACK);

        SurfaceView preview = new SurfaceView(this);
        preview.getHolder().addCallback(this);
        root.addView(preview, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));

        root.addView(new OverlayView(this), new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));

        hint = Ui.text(this, "وجّه الكاميرا نحو رمز QR اللي على شاشة الكمبيوتر", 16, Ui.TEXT, true);
        hint.setGravity(Gravity.CENTER);
        hint.setPadding(Ui.dp(this, 24), Ui.dp(this, 14), Ui.dp(this, 24), Ui.dp(this, 14));
        hint.setBackground(Ui.rounded(Color.parseColor("#CC0D1628"), 18, this));
        FrameLayout.LayoutParams hp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.WRAP_CONTENT, FrameLayout.LayoutParams.WRAP_CONTENT);
        hp.gravity = Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL;
        hp.bottomMargin = Ui.dp(this, 36);
        hp.leftMargin = Ui.dp(this, 20);
        hp.rightMargin = Ui.dp(this, 20);
        hint.setMaxWidth(Ui.dp(this, Math.min(Ui.widthDp(this) - 40, 560)));
        hint.setContentDescription("وجّه الكاميرا نحو رمز الاتصال على شاشة الكمبيوتر");
        root.addView(hint, hp);

        setContentView(root);
    }

    @Override
    public void surfaceCreated(SurfaceHolder holder) {
        try {
            camera = Camera.open();
            camera.setPreviewDisplay(holder);
        } catch (Exception e) {
            hint.setText("تعذر فتح الكاميرا. اتأكد من إذن الكاميرا وحاول تاني.");
        }
    }

    @Override
    public void surfaceChanged(SurfaceHolder holder, int format, int width, int height) {
        if (camera == null) return;
        try {
            camera.stopPreview();
        } catch (Exception ignored) {
        }
        Camera.Parameters params = camera.getParameters();
        List<String> focusModes = params.getSupportedFocusModes();
        if (focusModes.contains(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE)) {
            params.setFocusMode(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE);
        }
        // Pick a preview size near 1280x720 for fast, reliable decoding.
        Camera.Size best = null;
        for (Camera.Size s : params.getSupportedPreviewSizes()) {
            if (best == null || Math.abs(s.width - 1280) < Math.abs(best.width - 1280)) best = s;
        }
        if (best != null) params.setPreviewSize(best.width, best.height);
        camera.setParameters(params);
        // Adapt to portrait, landscape and foldable postures.
        int rotation = getWindowManager().getDefaultDisplay().getRotation();
        int degrees = rotation == android.view.Surface.ROTATION_90 ? 0
                : rotation == android.view.Surface.ROTATION_180 ? 270
                : rotation == android.view.Surface.ROTATION_270 ? 180 : 90;
        camera.setDisplayOrientation(degrees);
        camera.setPreviewCallback(this);
        camera.startPreview();
    }

    @Override
    public void surfaceDestroyed(SurfaceHolder holder) {
        releaseCamera();
    }

    @Override
    public void onPreviewFrame(byte[] data, Camera cam) {
        if (decoding || finished || data == null) return;
        decoding = true;
        Camera.Size size = cam.getParameters().getPreviewSize();
        final int w = size.width;
        final int h = size.height;
        new Thread(() -> {
            try {
                // Center square crop: faster and matches the on-screen frame.
                int side = Math.min(w, h) * 3 / 4;
                PlanarYUVLuminanceSource source = new PlanarYUVLuminanceSource(
                        data, w, h, (w - side) / 2, (h - side) / 2, side, side, false);
                BinaryBitmap bitmap = new BinaryBitmap(new HybridBinarizer(source));
                Result result = reader.decodeWithState(bitmap);
                String text = result.getText();
                if (text != null && text.contains("\"wasel\"")) {
                    finished = true;
                    runOnUiThread(() -> {
                        Intent out = new Intent();
                        out.putExtra(EXTRA_PAYLOAD, text);
                        setResult(RESULT_OK, out);
                        finish();
                    });
                } else {
                    runOnUiThread(() -> hint.setText("الرمز ده مش رمز «واصل» — امسح الرمز اللي على شاشة الكمبيوتر"));
                }
            } catch (Exception ignored) {
                // no QR in this frame; keep scanning
            } finally {
                reader.reset();
                decoding = false;
            }
        }).start();
    }

    private void releaseCamera() {
        if (camera != null) {
            try {
                camera.setPreviewCallback(null);
                camera.stopPreview();
            } catch (Exception ignored) {
            }
            camera.release();
            camera = null;
        }
    }

    @Override
    protected void onPause() {
        releaseCamera();
        super.onPause();
    }

    /** Dimmed surround + teal corner brackets + scanning line. */
    private final class OverlayView extends View {
        private final Paint dim = new Paint();
        private final Paint corner = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final Paint line = new Paint(Paint.ANTI_ALIAS_FLAG);
        private long start = System.currentTimeMillis();

        OverlayView(android.content.Context c) {
            super(c);
            dim.setColor(Color.parseColor("#99070D1A"));
            corner.setColor(Ui.TEAL);
            corner.setStyle(Paint.Style.STROKE);
            corner.setStrokeWidth(Ui.dp(c, 5));
            corner.setStrokeCap(Paint.Cap.ROUND);
            line.setColor(Ui.LIME);
            line.setStrokeWidth(Ui.dp(c, 3));
        }

        @Override
        protected void onDraw(Canvas canvas) {
            super.onDraw(canvas);
            float w = getWidth();
            float h = getHeight();
            // Frame scales with the smaller dimension, capped on tablets,
            // and stays clear of the hint bar in landscape.
            float side = Math.min(Math.min(w, h) * 0.72f, Ui.dp(getContext(), 420));
            float left = (w - side) / 2f;
            float top = Math.max(Ui.dp(getContext(), 24), (h - side) / 2f - Ui.dp(getContext(), 36));
            float right = left + side;
            float bottom = top + side;
            float r = Ui.dp(getContext(), 28);
            float arm = side * 0.18f;

            // dim outside the frame
            canvas.drawRect(0, 0, w, top, dim);
            canvas.drawRect(0, bottom, w, h, dim);
            canvas.drawRect(0, top, left, bottom, dim);
            canvas.drawRect(right, top, w, bottom, dim);

            // corners
            canvas.drawArc(new RectF(left, top, left + 2 * r, top + 2 * r), 180, 90, false, corner);
            canvas.drawLine(left + r, top, left + arm, top, corner);
            canvas.drawLine(left, top + r, left, top + arm, corner);
            canvas.drawArc(new RectF(right - 2 * r, top, right, top + 2 * r), 270, 90, false, corner);
            canvas.drawLine(right - arm, top, right - r, top, corner);
            canvas.drawLine(right, top + r, right, top + arm, corner);
            canvas.drawArc(new RectF(left, bottom - 2 * r, left + 2 * r, bottom), 90, 90, false, corner);
            canvas.drawLine(left + r, bottom, left + arm, bottom, corner);
            canvas.drawLine(left, bottom - r, left, bottom - arm, corner);
            canvas.drawArc(new RectF(right - 2 * r, bottom - 2 * r, right, bottom), 0, 90, false, corner);
            canvas.drawLine(right - arm, bottom, right - r, bottom, corner);
            canvas.drawLine(right, bottom - r, right, bottom - arm, corner);

            // scanning line sweeping the frame
            float phase = ((System.currentTimeMillis() - start) % 2200) / 2200f;
            float y = top + side * (phase < 0.5f ? phase * 2 : (1 - phase) * 2);
            canvas.drawLine(left + r, y, right - r, y, line);
            postInvalidateDelayed(40);
        }
    }
}
