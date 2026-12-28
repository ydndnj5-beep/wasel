package app.wasel.transfer;

import android.Manifest;
import android.content.ContentResolver;
import android.content.Context;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.net.Uri;
import android.os.Build;
import android.provider.DocumentsContract;
import android.provider.MediaStore;
import android.provider.OpenableColumns;
import android.util.Base64;

import org.json.JSONArray;
import org.json.JSONObject;

import java.nio.charset.StandardCharsets;

/**
 * Phone file browsing for the paired PC (v1.4.0), consent-gated by the
 * «السماح للكمبيوتر بتصفح ملفاتي» toggle in MainActivity — this class
 * is only called when that toggle is ON.
 *
 * Least-privilege access, no MANAGE_EXTERNAL_STORAGE:
 *  - MediaStore collections (photos / videos / audio / downloads /
 *    documents) behind the normal runtime media permissions.
 *  - One optional Storage Access Framework folder the user picks
 *    himself (persistable grant), browsable as a real folder tree.
 *
 * The PC only ever sees opaque ids minted here (media:images:123,
 * saf:<base64 documentId>), never filesystem paths, so path traversal
 * is impossible by construction: an id that does not match the strict
 * shapes below is refused.
 */
public final class PhoneFiles {

    public static final class Opened {
        public Uri uri;
        public String name;
        public long size;
    }

    private static final int MAX_ENTRIES = 500;

    private PhoneFiles() {
    }

    // ------------------------------------------------------------ permissions

    public static String[] neededPermissions() {
        if (Build.VERSION.SDK_INT >= 33) {
            return new String[]{
                    Manifest.permission.READ_MEDIA_IMAGES,
                    Manifest.permission.READ_MEDIA_VIDEO,
                    Manifest.permission.READ_MEDIA_AUDIO,
            };
        }
        return new String[]{Manifest.permission.READ_EXTERNAL_STORAGE};
    }

    public static boolean hasMediaPermission(Context ctx) {
        for (String p : neededPermissions()) {
            if (ctx.checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED) return true;
        }
        return false;
    }

    // ---------------------------------------------------------------- listing

    /**
     * Lists one folder id. Returns {ok,path,entries[]} or throws with a
     * machine-readable message (browse_disabled is handled by caller,
     * permission_needed here).
     */
    public static JSONObject list(Context ctx, String path, String safTreeUri) throws Exception {
        if (path == null || path.isEmpty()) path = "root";
        JSONArray entries = new JSONArray();
        if ("root".equals(path)) {
            entries.put(dir("media:images", "الصور"));
            entries.put(dir("media:video", "الفيديو"));
            entries.put(dir("media:audio", "الصوت"));
            entries.put(dir("media:downloads", "التنزيلات"));
            entries.put(dir("media:docs", "المستندات"));
            if (safTreeUri != null && !safTreeUri.isEmpty()) {
                String rootDoc = DocumentsContract.getTreeDocumentId(Uri.parse(safTreeUri));
                entries.put(dir("saf:" + b64(rootDoc), "المجلد اللي اخترته"));
            }
        } else if (path.startsWith("media:")) {
            if (!hasMediaPermission(ctx)) throw new Exception("permission_needed");
            listMedia(ctx, path.substring("media:".length()), entries);
        } else if (path.startsWith("saf:")) {
            if (safTreeUri == null || safTreeUri.isEmpty()) throw new Exception("permission_needed");
            listSaf(ctx, Uri.parse(safTreeUri), unb64(path.substring(4)), entries);
        } else {
            throw new Exception("bad_path");
        }
        JSONObject out = new JSONObject();
        out.put("ok", true);
        out.put("path", path);
        out.put("entries", entries);
        return out;
    }

    private static JSONObject dir(String id, String name) throws Exception {
        JSONObject e = new JSONObject();
        e.put("id", id);
        e.put("name", name);
        e.put("isDir", true);
        e.put("size", 0);
        e.put("at", 0);
        e.put("kind", "folder");
        return e;
    }

    private static JSONObject file(String id, String name, long size, long atSec, String kind)
            throws Exception {
        JSONObject e = new JSONObject();
        e.put("id", id);
        e.put("name", name == null || name.isEmpty() ? "ملف" : name);
        e.put("isDir", false);
        e.put("size", Math.max(0, size));
        e.put("at", Math.max(0, atSec));
        e.put("kind", kind);
        return e;
    }

    private static void listMedia(Context ctx, String kind, JSONArray entries) throws Exception {
        Uri collection;
        String selection = null;
        String[] args = null;
        switch (kind) {
            case "images":
                collection = MediaStore.Images.Media.EXTERNAL_CONTENT_URI;
                break;
            case "video":
                collection = MediaStore.Video.Media.EXTERNAL_CONTENT_URI;
                break;
            case "audio":
                collection = MediaStore.Audio.Media.EXTERNAL_CONTENT_URI;
                break;
            case "downloads":
                if (Build.VERSION.SDK_INT >= 29) {
                    collection = MediaStore.Downloads.EXTERNAL_CONTENT_URI;
                } else {
                    collection = MediaStore.Files.getContentUri("external");
                    selection = MediaStore.MediaColumns.DATA + " LIKE ?";
                    args = new String[]{"%/Download/%"};
                }
                break;
            case "docs":
                collection = MediaStore.Files.getContentUri("external");
                selection = MediaStore.MediaColumns.MIME_TYPE + " IN (?,?,?,?,?,?,?,?)";
                args = new String[]{
                        "application/pdf", "text/plain",
                        "application/msword",
                        "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
                        "application/vnd.ms-excel",
                        "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
                        "application/zip", "application/vnd.android.package-archive",
                };
                break;
            default:
                throw new Exception("bad_path");
        }
        String[] projection = {
                MediaStore.MediaColumns._ID,
                MediaStore.MediaColumns.DISPLAY_NAME,
                MediaStore.MediaColumns.SIZE,
                MediaStore.MediaColumns.DATE_MODIFIED,
        };
        ContentResolver cr = ctx.getContentResolver();
        try (Cursor c = cr.query(collection, projection, selection, args,
                MediaStore.MediaColumns.DATE_MODIFIED + " DESC")) {
            if (c == null) return;
            int idI = c.getColumnIndexOrThrow(projection[0]);
            int nameI = c.getColumnIndexOrThrow(projection[1]);
            int sizeI = c.getColumnIndexOrThrow(projection[2]);
            int dateI = c.getColumnIndexOrThrow(projection[3]);
            while (c.moveToNext() && entries.length() < MAX_ENTRIES) {
                long id = c.getLong(idI);
                entries.put(file("media:" + kind + ":" + id,
                        c.getString(nameI), c.getLong(sizeI), c.getLong(dateI),
                        kindFor(kind, c.getString(nameI))));
            }
        } catch (SecurityException se) {
            throw new Exception("permission_needed");
        }
    }

    private static void listSaf(Context ctx, Uri treeUri, String docId, JSONArray entries)
            throws Exception {
        Uri children = DocumentsContract.buildChildDocumentsUriUsingTree(treeUri, docId);
        String[] projection = {
                DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                DocumentsContract.Document.COLUMN_DISPLAY_NAME,
                DocumentsContract.Document.COLUMN_MIME_TYPE,
                DocumentsContract.Document.COLUMN_SIZE,
                DocumentsContract.Document.COLUMN_LAST_MODIFIED,
        };
        ContentResolver cr = ctx.getContentResolver();
        try (Cursor c = cr.query(children, projection, null, null, null)) {
            if (c == null) return;
            while (c.moveToNext() && entries.length() < MAX_ENTRIES) {
                String childId = c.getString(0);
                String name = c.getString(1);
                String mime = c.getString(2);
                long size = c.isNull(3) ? 0 : c.getLong(3);
                long atMs = c.isNull(4) ? 0 : c.getLong(4);
                if (DocumentsContract.Document.MIME_TYPE_DIR.equals(mime)) {
                    entries.put(dir("saf:" + b64(childId), name));
                } else {
                    entries.put(file("saf-file:" + b64(childId), name, size, atMs / 1000,
                            kindForMime(mime, name)));
                }
            }
        } catch (SecurityException se) {
            throw new Exception("permission_needed");
        }
    }

    // ---------------------------------------------------------------- opening

    /** Resolves an opaque file id minted by list() to a content Uri. */
    public static Opened open(Context ctx, String fileId, String safTreeUri) throws Exception {
        if (fileId == null) throw new Exception("bad_id");
        Opened o = new Opened();
        if (fileId.startsWith("media:")) {
            String[] parts = fileId.split(":");
            if (parts.length != 3) throw new Exception("bad_id");
            long id;
            try {
                id = Long.parseLong(parts[2]);
            } catch (NumberFormatException e) {
                throw new Exception("bad_id");
            }
            Uri collection;
            switch (parts[1]) {
                case "images":
                    collection = MediaStore.Images.Media.EXTERNAL_CONTENT_URI;
                    break;
                case "video":
                    collection = MediaStore.Video.Media.EXTERNAL_CONTENT_URI;
                    break;
                case "audio":
                    collection = MediaStore.Audio.Media.EXTERNAL_CONTENT_URI;
                    break;
                case "downloads":
                    collection = Build.VERSION.SDK_INT >= 29
                            ? MediaStore.Downloads.EXTERNAL_CONTENT_URI
                            : MediaStore.Files.getContentUri("external");
                    break;
                case "docs":
                    collection = MediaStore.Files.getContentUri("external");
                    break;
                default:
                    throw new Exception("bad_id");
            }
            o.uri = Uri.withAppendedPath(collection, String.valueOf(id));
        } else if (fileId.startsWith("saf-file:")) {
            if (safTreeUri == null || safTreeUri.isEmpty()) throw new Exception("permission_needed");
            o.uri = DocumentsContract.buildDocumentUriUsingTree(
                    Uri.parse(safTreeUri), unb64(fileId.substring("saf-file:".length())));
        } else {
            throw new Exception("bad_id");
        }
        // Name + size from the provider (never trust the PC's copy).
        ContentResolver cr = ctx.getContentResolver();
        try (Cursor c = cr.query(o.uri,
                new String[]{OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE},
                null, null, null)) {
            if (c != null && c.moveToFirst()) {
                o.name = c.getString(0);
                o.size = c.isNull(1) ? -1 : c.getLong(1);
            }
        } catch (SecurityException se) {
            throw new Exception("permission_needed");
        }
        if (o.name == null || o.name.isEmpty()) o.name = "ملف";
        if (o.size < 0) {
            // Provider did not report a size: materialize length via fd.
            try (android.os.ParcelFileDescriptor fd = cr.openFileDescriptor(o.uri, "r")) {
                o.size = fd != null ? fd.getStatSize() : -1;
            }
        }
        if (o.size < 0) throw new Exception("size_unknown");
        return o;
    }

    // ---------------------------------------------------------------- helpers

    private static String kindFor(String collection, String name) {
        switch (collection) {
            case "images":
                return "image";
            case "video":
                return "video";
            case "audio":
                return "audio";
            case "docs":
                return "doc";
            default:
                return kindForMime(null, name);
        }
    }

    private static String kindForMime(String mime, String name) {
        if (mime != null) {
            if (mime.startsWith("image/")) return "image";
            if (mime.startsWith("video/")) return "video";
            if (mime.startsWith("audio/")) return "audio";
            if (mime.startsWith("text/") || mime.contains("pdf") || mime.contains("document")
                    || mime.contains("sheet") || mime.contains("presentation")) return "doc";
        }
        String n = name == null ? "" : name.toLowerCase(java.util.Locale.US);
        if (n.matches(".*\\.(jpg|jpeg|png|gif|webp|heic)$")) return "image";
        if (n.matches(".*\\.(mp4|mkv|mov|webm|avi)$")) return "video";
        if (n.matches(".*\\.(mp3|wav|ogg|m4a|flac)$")) return "audio";
        if (n.matches(".*\\.(pdf|doc|docx|xls|xlsx|ppt|pptx|txt|zip|rar)$")) return "doc";
        return "file";
    }

    private static String b64(String s) {
        return Base64.encodeToString(s.getBytes(StandardCharsets.UTF_8),
                Base64.URL_SAFE | Base64.NO_WRAP | Base64.NO_PADDING);
    }

    private static String unb64(String s) throws Exception {
        if (s == null || !s.matches("[A-Za-z0-9_-]+")) throw new Exception("bad_id");
        return new String(Base64.decode(s, Base64.URL_SAFE | Base64.NO_WRAP),
                StandardCharsets.UTF_8);
    }
}
