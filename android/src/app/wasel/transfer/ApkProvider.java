package app.wasel.transfer;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.database.Cursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;

import java.io.File;
import java.io.FileNotFoundException;

/**
 * Minimal FileProvider equivalent (no AndroidX in this app): serves exactly
 * one file — the downloaded update APK in internal storage — to the system
 * installer through a content:// URI with a read grant.
 */
public class ApkProvider extends ContentProvider {

    static final String AUTHORITY = "app.wasel.transfer.apkprovider";
    static final String UPDATE_APK_NAME = "Wasel-update.apk";

    static File updateApkFile(android.content.Context context) {
        return new File(new File(context.getFilesDir(), "updates"), UPDATE_APK_NAME);
    }

    static Uri updateApkUri() {
        return Uri.parse("content://" + AUTHORITY + "/" + UPDATE_APK_NAME);
    }

    @Override
    public boolean onCreate() {
        return true;
    }

    @Override
    public ParcelFileDescriptor openFile(Uri uri, String mode) throws FileNotFoundException {
        if (!UPDATE_APK_NAME.equals(uri.getLastPathSegment())) {
            throw new FileNotFoundException("unknown file");
        }
        File file = updateApkFile(getContext());
        if (!file.isFile()) throw new FileNotFoundException("update apk missing");
        return ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY);
    }

    @Override
    public String getType(Uri uri) {
        return "application/vnd.android.package-archive";
    }

    @Override
    public Cursor query(Uri uri, String[] projection, String selection,
                        String[] selectionArgs, String sortOrder) {
        return null;
    }

    @Override
    public Uri insert(Uri uri, ContentValues values) {
        return null;
    }

    @Override
    public int delete(Uri uri, String selection, String[] selectionArgs) {
        return 0;
    }

    @Override
    public int update(Uri uri, ContentValues values, String selection, String[] selectionArgs) {
        return 0;
    }
}
