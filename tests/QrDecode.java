import com.google.zxing.BinaryBitmap;
import com.google.zxing.LuminanceSource;
import com.google.zxing.MultiFormatReader;
import com.google.zxing.Result;
import com.google.zxing.common.HybridBinarizer;

import javax.imageio.ImageIO;
import java.awt.image.BufferedImage;
import java.io.File;

/** Test helper: decode a QR PNG the same way the Android app decodes frames. */
public class QrDecode {
    static final class ImageSource extends LuminanceSource {
        private final byte[] luminances;

        ImageSource(BufferedImage image) {
            super(image.getWidth(), image.getHeight());
            luminances = new byte[getWidth() * getHeight()];
            for (int y = 0; y < getHeight(); y++) {
                for (int x = 0; x < getWidth(); x++) {
                    int rgb = image.getRGB(x, y);
                    int r = (rgb >> 16) & 0xFF, g = (rgb >> 8) & 0xFF, b = rgb & 0xFF;
                    luminances[y * getWidth() + x] = (byte) ((r + g + b) / 3);
                }
            }
        }

        @Override public byte[] getRow(int y, byte[] row) {
            if (row == null || row.length < getWidth()) row = new byte[getWidth()];
            System.arraycopy(luminances, y * getWidth(), row, 0, getWidth());
            return row;
        }

        @Override public byte[] getMatrix() { return luminances; }
    }

    public static void main(String[] args) throws Exception {
        BufferedImage image = ImageIO.read(new File(args[0]));
        BinaryBitmap bitmap = new BinaryBitmap(new HybridBinarizer(new ImageSource(image)));
        Result result = new MultiFormatReader().decode(bitmap);
        System.out.println(result.getText());
    }
}
