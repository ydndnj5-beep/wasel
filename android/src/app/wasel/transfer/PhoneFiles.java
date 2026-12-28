package app.wasel.transfer;

import android.Manifest;
import android.content.ContentResolver;
import android.content.ContentUris;
import android.content.Context;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.net.Uri;
import android.os.Build;
import android.os.Environment;
import android.provider.DocumentsContract;
import android.provider.MediaStore;
import android.provider.OpenableColumns;
import android.util.Base64;
import android.util.Size;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;

/**
 * Phone file browsing for the paired PC (v1.5.0), consent-gated by the
 * «السماح للكمبيوتر بتصفح ملفاتي» toggle — only called when it is ON.
 *
 * MediaStore least-privilege by default; full-storage tree only with
 * explicit All Files Access the user grants for «كل مجلدات التلفون».
 *  - MediaStore collections behind the normal runtime media permissions.
 *  - The Downloads folder: Android 13+ hides other apps' downloads from
 *    MediaStore.Downloads/Files queries, which is why the category used
 *    to open empty/refuse in v1.4. v1.5 merges every source the system
 *    does expose (Downloads collection, Files by relative path, media
 *    in Download/) and, for the rest, a one-time Storage Access
 *    Framework grant of the Download folder the user picks himself.
 *  - One optional SAF folder browsable as a real folder tree.
 *
 * Speed: single projected queries (no N+1), in-memory page cache with
 * short TTL (refresh bypasses), pagination, phone-side search across
 * categories, and disk-cached JPEG thumbnails/previews keyed by
 * id+modified+size so repeat views are instant.
 *
 * The PC only ever sees opaque ids minted here, never filesystem
 * paths, so path traversal is impossible by construction.
 */
public final class PhoneFiles {

    public static final class Opened {
        public Uri uri;
        public String name;
        public long size;
    }

    private static final class Entry {
        String id, name, kind;
        boolean isDir;
        long size, at;
        boolean thumb;
    }

    private static final int MAX_SCAN = 20000;
    private static final long CACHE_TTL_MS = 20000;
    private static final ConcurrentHashMap<String, Object[]> LIST_CACHE =
            new ConcurrentHashMap<>(); // key -> {expiresAt, List<Entry>, hint}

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

    /** All-files access (MANAGE_EXTERNAL_STORAGE), user-granted in Settings. */
    public static boolean hasAllFilesAccess(Context ctx) {
        if (Build.VERSION.SDK_INT >= 30) return Environment.isExternalStorageManager();
        return ctx.checkSelfPermission(Manifest.permission.READ_EXTERNAL_STORAGE)
                == PackageManager.PERMISSION_GRANTED;
    }

    public static File storageRoot() {
        return Environment.getExternalStorageDirectory();
    }

    public static boolean hasMediaPermission(Context ctx) {
        for (String p : neededPermissions()) {
            if (ctx.checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED) return true;
        }
        return false;
    }

    // ---------------------------------------------------------------- listing

    /**
     * One page of a folder. offset/limit paginate; refresh bypasses the
     * short-lived cache. Returns {ok,path,entries,total,offset,hint}.
     */
    public static JSONObject list(Context ctx, String path, String safTreeUri,
                                  String downloadsTreeUri, int offset, int limit,
                                  boolean refresh) throws Exception {
        if (path == null || path.isEmpty()) path = "root";
        String key = path + "|" + safTreeUri + "|" + downloadsTreeUri;
        List<Entry> all;
        String hint = null;
        Object[] cached = refresh ? null : LIST_CACHE.get(key);
        if (cached != null && (Long) cached[0] > System.currentTimeMillis()) {
            @SuppressWarnings("unchecked")
            List<Entry> c = (List<Entry>) cached[1];
            all = c;
            hint = (String) cached[2];
        } else {
            all = new ArrayList<>();
            if ("root".equals(path)) {
                if (hasAllFilesAccess(ctx)) {
                    all.add(dir("fs:", "كل مجلدات التلفون"));
                } else {
                    all.add(dir("fs:", "كل مجلدات التلفون (فعّل إظهار كل المجلدات من التطبيق)"));
                }
                all.add(dir("media:images", "الصور"));
                all.add(dir("media:video", "الفيديو"));
                all.add(dir("media:audio", "الصوت"));
                all.add(dir("media:downloads", "التنزيلات"));
                all.add(dir("media:docs", "المستندات"));
                if (safTreeUri != null && !safTreeUri.isEmpty()) {
                    String rootDoc = DocumentsContract.getTreeDocumentId(Uri.parse(safTreeUri));
                    all.add(dir("saf:" + b64(rootDoc), "المجلد اللي اخترته"));
                }
            } else if (path.startsWith("media:")) {
                String kind = path.substring("media:".length());
                if ("downloads".equals(kind)) {
                    hint = listDownloads(ctx, downloadsTreeUri, all);
                } else {
                    if (!hasMediaPermission(ctx)) throw new Exception("permission_needed");
                    listMedia(ctx, kind, null, all);
                }
            } else if (path.equals("fs:") || path.startsWith("fs:")) {
                listFs(ctx, path.substring(3), all);
            } else if (path.startsWith("saf:")) {
                if (safTreeUri == null || safTreeUri.isEmpty())
                    throw new Exception("permission_needed");
                listSaf(ctx, Uri.parse(safTreeUri), unb64(path.substring(4)), all);
            } else if (path.startsWith("dl:")) {
                if (downloadsTreeUri == null || downloadsTreeUri.isEmpty())
                    throw new Exception("downloads_folder");
                listSaf(ctx, Uri.parse(downloadsTreeUri), unb64(path.substring(3)), all,
                        "dl:", "dl-file:");
            } else {
                throw new Exception("bad_path");
            }
            sortEntries(all);
            LIST_CACHE.put(key, new Object[]{
                    System.currentTimeMillis() + CACHE_TTL_MS, all, hint});
            if (LIST_CACHE.size() > 32) LIST_CACHE.clear();
        }
        return page(path, all, offset, limit, hint);
    }

    /** Phone-side search across every category (name contains, folded). */
    public static JSONObject search(Context ctx, String query, String safTreeUri,
                                    String downloadsTreeUri, int offset, int limit)
            throws Exception {
        if (!hasAllFilesAccess(ctx) && !hasMediaPermission(ctx) && (safTreeUri == null || safTreeUri.isEmpty())
                && (downloadsTreeUri == null || downloadsTreeUri.isEmpty())) {
            throw new Exception("permission_needed");
        }
        String q = query == null ? "" : query.trim();
        List<Entry> all = new ArrayList<>();
        if (hasMediaPermission(ctx)) {
            for (String kind : new String[]{"images", "video", "audio", "docs"}) {
                try {
                    listMedia(ctx, kind, q, all);
                } catch (Exception ignored) {
                }
            }
            try {
                listDownloads(ctx, downloadsTreeUri, all, q);
            } catch (Exception ignored) {
            }
        }
        if (hasAllFilesAccess(ctx) && q != null && !q.isEmpty()) {
            try { searchFs(storageRoot(), q.toLowerCase(Locale.US), all, new int[]{0}); }
            catch (Exception ignored) { }
        }
        // De-duplicate the same file seen via two collections.
        Set<String> seen = new HashSet<>();
        List<Entry> dedup = new ArrayList<>();
        for (Entry e : all) {
            String k = e.name.toLowerCase(Locale.US) + "|" + e.size + "|" + e.at;
            if (seen.add(k)) dedup.add(e);
        }
        sortEntries(dedup);
        return page("search", dedup, offset, limit, null);
    }

    private static JSONObject page(String path, List<Entry> all, int offset,
                                   int limit, String hint) throws Exception {
        if (limit <= 0 || limit > 300) limit = 120;
        if (offset < 0) offset = 0;
        JSONArray entries = new JSONArray();
        for (int i = offset; i < Math.min(all.size(), offset + limit); i++) {
            Entry e = all.get(i);
            JSONObject o = new JSONObject();
            o.put("id", e.id);
            o.put("name", e.name);
            o.put("isDir", e.isDir);
            o.put("size", e.size);
            o.put("at", e.at);
            o.put("kind", e.kind);
            if (e.thumb) o.put("thumb", true);
            entries.put(o);
        }
        JSONObject out = new JSONObject();
        out.put("ok", true);
        out.put("path", path);
        out.put("entries", entries);
        out.put("total", all.size());
        out.put("offset", offset);
        if (hint != null) out.put("hint", hint);
        return out;
    }

    private static void sortEntries(List<Entry> all) {
        all.sort(Comparator
                .comparing((Entry e) -> !e.isDir)
                .thenComparing(Comparator.comparingLong((Entry e) -> e.at).reversed())
                .thenComparing(e -> e.name.toLowerCase(Locale.US)));
    }

    private static Entry dir(String id, String name) {
        Entry e = new Entry();
        e.id = id;
        e.name = name == null || name.isEmpty() ? "مجلد" : name;
        e.isDir = true;
        e.kind = "folder";
        return e;
    }

    private static Entry file(String id, String name, long size, long atSec, String kind) {
        Entry e = new Entry();
        e.id = id;
        e.name = name == null || name.isEmpty() ? "ملف" : name;
        e.size = Math.max(0, size);
        e.at = Math.max(0, atSec);
        e.kind = kind;
        e.thumb = "image".equals(kind) || "video".equals(kind);
        return e;
    }

    private static Uri collectionFor(String kind) throws Exception {
        switch (kind) {
            case "images":
                return MediaStore.Images.Media.EXTERNAL_CONTENT_URI;
            case "video":
                return MediaStore.Video.Media.EXTERNAL_CONTENT_URI;
            case "audio":
                return MediaStore.Audio.Media.EXTERNAL_CONTENT_URI;
            case "downloads":
                return Build.VERSION.SDK_INT >= 29
                        ? MediaStore.Downloads.EXTERNAL_CONTENT_URI
                        : MediaStore.Files.getContentUri("external");
            case "docs":
                return MediaStore.Files.getContentUri("external");
            default:
                throw new Exception("bad_path");
        }
    }

    private static void listMedia(Context ctx, String kind, String query,
                                  List<Entry> out) throws Exception {
        String selection = null;
        List<String> args = new ArrayList<>();
        if ("docs".equals(kind)) {
            selection = MediaStore.MediaColumns.MIME_TYPE + " IN (?,?,?,?,?,?,?,?)";
            args.addAll(java.util.Arrays.asList(
                    "application/pdf", "text/plain",
                    "application/msword",
                    "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
                    "application/vnd.ms-excel",
                    "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
                    "application/zip", "application/vnd.android.package-archive"));
        }
        if (query != null && !query.isEmpty()) {
            selection = (selection == null ? "" : selection + " AND ")
                    + MediaStore.MediaColumns.DISPLAY_NAME + " LIKE ?";
            args.add("%" + query + "%");
        }
        queryCollection(ctx, collectionFor(kind), kind, selection,
                args.isEmpty() ? null : args.toArray(new String[0]), out);
    }

    private static void queryCollection(Context ctx, Uri collection, String kind,
                                        String selection, String[] args,
                                        List<Entry> out) throws Exception {
        String[] projection = {
                MediaStore.MediaColumns._ID,
                MediaStore.MediaColumns.DISPLAY_NAME,
                MediaStore.MediaColumns.SIZE,
                MediaStore.MediaColumns.DATE_MODIFIED,
        };
        try (Cursor c = ctx.getContentResolver().query(collection, projection,
                selection, args, MediaStore.MediaColumns.DATE_MODIFIED + " DESC")) {
            if (c == null) return;
            int idI = c.getColumnIndexOrThrow(projection[0]);
            int nameI = c.getColumnIndexOrThrow(projection[1]);
            int sizeI = c.getColumnIndexOrThrow(projection[2]);
            int dateI = c.getColumnIndexOrThrow(projection[3]);
            while (c.moveToNext() && out.size() < MAX_SCAN) {
                String name = c.getString(nameI);
                out.add(file("media:" + kind + ":" + c.getLong(idI), name,
                        c.getLong(sizeI), c.getLong(dateI), kindFor(kind, name)));
            }
        } catch (SecurityException se) {
            throw new Exception("permission_needed");
        }
    }

    /**
     * Downloads, fixed: merge every source Android exposes, de-dupe, and
     * only ask for the one-time Download-folder grant when the system
     * hides everything (the v1.4 failure). Returns a hint when the
     * folder grant would reveal more.
     */
    private static String listDownloads(Context ctx, String downloadsTreeUri,
                                        List<Entry> out) throws Exception {
        return listDownloads(ctx, downloadsTreeUri, out, null);
    }

    private static String listDownloads(Context ctx, String downloadsTreeUri,
                                        List<Entry> out, String query) throws Exception {
        List<Entry> found = new ArrayList<>();
        String nameSel = query == null || query.isEmpty() ? null
                : MediaStore.MediaColumns.DISPLAY_NAME + " LIKE ?";
        String[] nameArgs = nameSel == null ? null : new String[]{"%" + query + "%"};

        // 1) Downloads collection (own + some shared files).
        try {
            queryCollection(ctx, collectionFor("downloads"), "downloads",
                    nameSel, nameArgs, found);
        } catch (Exception ignored) {
        }
        // 2) Files collection filtered to the Download folder.
        try {
            String sel;
            List<String> args = new ArrayList<>();
            if (Build.VERSION.SDK_INT >= 29) {
                sel = MediaStore.MediaColumns.RELATIVE_PATH + " LIKE ?";
                args.add("Download/%");
            } else {
                sel = MediaStore.MediaColumns.DATA + " LIKE ?";
                args.add("%/Download/%");
            }
            if (nameSel != null) {
                sel += " AND " + nameSel;
                args.add(nameArgs[0]);
            }
            queryCollection(ctx, MediaStore.Files.getContentUri("external"),
                    "downloads", sel, args.toArray(new String[0]), found);
        } catch (Exception ignored) {
        }
        // 3) The user-granted Download folder tree (sees everything).
        boolean hasTree = downloadsTreeUri != null && !downloadsTreeUri.isEmpty();
        if (hasTree) {
            try {
                String rootDoc = DocumentsContract.getTreeDocumentId(
                        Uri.parse(downloadsTreeUri));
                List<Entry> tree = new ArrayList<>();
                listSaf(ctx, Uri.parse(downloadsTreeUri), rootDoc, tree,
                        "dl:", "dl-file:");
                for (Entry e : tree) {
                    if (query == null || query.isEmpty()
                            || e.name.toLowerCase(Locale.US)
                                    .contains(query.toLowerCase(Locale.US))) {
                        found.add(e);
                    }
                }
            } catch (Exception ignored) {
            }
        }
        Set<String> seen = new HashSet<>();
        for (Entry e : found) {
            String k = e.name.toLowerCase(Locale.US) + "|" + e.size;
            if (seen.add(k)) out.add(e);
        }
        if (!hasTree && out.isEmpty() && (query == null || query.isEmpty())) {
            throw new Exception("downloads_folder");
        }
        return hasTree ? null : "downloads_hint";
    }

    private static void listSaf(Context ctx, Uri treeUri, String docId,
                                List<Entry> out) throws Exception {
        listSaf(ctx, treeUri, docId, out, "saf:", "saf-file:");
    }

    private static void listSaf(Context ctx, Uri treeUri, String docId,
                                List<Entry> out, String dirPrefix,
                                String filePrefix) throws Exception {
        Uri children = DocumentsContract.buildChildDocumentsUriUsingTree(treeUri, docId);
        String[] projection = {
                DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                DocumentsContract.Document.COLUMN_DISPLAY_NAME,
                DocumentsContract.Document.COLUMN_MIME_TYPE,
                DocumentsContract.Document.COLUMN_SIZE,
                DocumentsContract.Document.COLUMN_LAST_MODIFIED,
        };
        try (Cursor c = ctx.getContentResolver().query(children, projection,
                null, null, null)) {
            if (c == null) return;
            while (c.moveToNext() && out.size() < MAX_SCAN) {
                String childId = c.getString(0);
                String name = c.getString(1);
                String mime = c.getString(2);
                long size = c.isNull(3) ? 0 : c.getLong(3);
                long atMs = c.isNull(4) ? 0 : c.getLong(4);
                if (DocumentsContract.Document.MIME_TYPE_DIR.equals(mime)) {
                    out.add(dir(dirPrefix + b64(childId), name));
                } else {
                    out.add(file(filePrefix + b64(childId), name, size,
                            atMs / 1000, kindForMime(mime, name)));
                }
            }
        } catch (SecurityException se) {
            throw new Exception("permission_needed");
        }
    }

    // ---------------------------------------------------------------- opening

    // ------------------------------------------------------- full storage tree

    /** Resolve a base64 relative path strictly inside the storage root. */
    static File resolveFs(String relB64) throws Exception {
        String rel = relB64 == null || relB64.isEmpty() ? "" : unb64(relB64);
        File root = storageRoot().getCanonicalFile();
        File target = rel.isEmpty() ? root : new File(root, rel).getCanonicalFile();
        String rp = root.getPath(), tp = target.getPath();
        if (!tp.equals(rp) && !tp.startsWith(rp + File.separator)) {
            throw new Exception("bad_id"); // root escape blocked
        }
        return target;
    }

    private static String relOf(File root, File f) {
        String rp = root.getPath(), tp = f.getPath();
        return tp.length() <= rp.length() ? "" : tp.substring(rp.length() + 1);
    }

    private static void listFs(Context ctx, String relB64, List<Entry> out) throws Exception {
        if (!hasAllFilesAccess(ctx)) throw new Exception("all_files_needed");
        File dirF = resolveFs(relB64);
        if (!dirF.isDirectory()) throw new Exception("bad_path");
        File root = storageRoot().getCanonicalFile();
        File[] kids = dirF.listFiles();
        if (kids == null) return; // Android-restricted folder: shows empty
        for (File k : kids) {
            if (out.size() >= MAX_SCAN) break;
            String rel = relOf(root, k.getCanonicalFile());
            if (k.isDirectory()) out.add(dir("fs:" + b64(rel), k.getName()));
            else out.add(file("fs-file:" + b64(rel), k.getName(), k.length(),
                    k.lastModified() / 1000, kindForMime(null, k.getName())));
        }
    }

    private static void searchFs(File dirF, String q, List<Entry> out, int[] visited) {
        if (visited[0] > 30000 || out.size() >= MAX_SCAN) return;
        File[] kids = dirF.listFiles();
        if (kids == null) return;
        File root;
        try { root = storageRoot().getCanonicalFile(); } catch (Exception e) { return; }
        for (File k : kids) {
            visited[0]++;
            if (k.isDirectory()) {
                // Skip other apps' private sandboxes: Android blocks them
                // even with all-files access on newer versions.
                String p = k.getPath().replace('\\', '/');
                if (p.endsWith("/Android/data") || p.endsWith("/Android/obb")) continue;
                // Folders match search too, so they can be selected and
                // transferred whole from search results (v1.6.0).
                if (k.getName().toLowerCase(Locale.US).contains(q)) {
                    try {
                        String rel = relOf(root, k.getCanonicalFile());
                        out.add(dir("fs:" + b64(rel), k.getName()));
                    } catch (Exception ignored) { }
                }
                searchFs(k, q, out, visited);
            } else if (k.getName().toLowerCase(Locale.US).contains(q)) {
                try {
                    String rel = relOf(root, k.getCanonicalFile());
                    out.add(file("fs-file:" + b64(rel), k.getName(), k.length(),
                            k.lastModified() / 1000, kindForMime(null, k.getName())));
                } catch (Exception ignored) { }
            }
            if (out.size() >= MAX_SCAN) return;
        }
    }

    /** Resolves an opaque file id minted by list() to a content Uri. */
    public static Opened open(Context ctx, String fileId, String safTreeUri,
                              String downloadsTreeUri) throws Exception {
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
            o.uri = ContentUris.withAppendedId(collectionFor(parts[1]), id);
        } else if (fileId.startsWith("fs-file:")) {
            if (!hasAllFilesAccess(ctx)) throw new Exception("all_files_needed");
            File target = resolveFs(fileId.substring("fs-file:".length()));
            if (!target.isFile()) throw new Exception("bad_id");
            o.uri = Uri.fromFile(target);
            o.name = target.getName();
            o.size = target.length();
            return o;
        } else if (fileId.startsWith("saf-file:") || fileId.startsWith("dl-file:")) {
            boolean dl = fileId.startsWith("dl-file:");
            String tree = dl ? downloadsTreeUri : safTreeUri;
            if (tree == null || tree.isEmpty()) throw new Exception("permission_needed");
            o.uri = DocumentsContract.buildDocumentUriUsingTree(Uri.parse(tree),
                    unb64(fileId.substring(dl ? "dl-file:".length()
                            : "saf-file:".length())));
        } else {
            throw new Exception("bad_id");
        }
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
            try (android.os.ParcelFileDescriptor fd = cr.openFileDescriptor(o.uri, "r")) {
                o.size = fd != null ? fd.getStatSize() : -1;
            }
        }
        if (o.size < 0) throw new Exception("size_unknown");
        return o;
    }

    // ------------------------------------------------------------- thumbnails

    /**
     * JPEG thumbnail (320px) or preview (1280px) for an image/video,
     * disk-cached by id+variant. Uses ContentResolver.loadThumbnail
     * (system thumbnail cache) with a sampled-decode fallback for SAF.
     */
    public static byte[] thumbnail(Context ctx, String fileId, String safTreeUri,
                                   String downloadsTreeUri, boolean preview)
            throws Exception {
        Opened o = open(ctx, fileId, safTreeUri, downloadsTreeUri);
        String kind = kindForMime(ctx.getContentResolver().getType(o.uri), o.name);
        if (!"image".equals(kind) && !"video".equals(kind)) {
            throw new Exception("no_thumb");
        }
        int target = preview ? 1280 : 320;
        File cacheDir = new File(ctx.getCacheDir(), "thumbs");
        //noinspection ResultOfMethodCallIgnored
        cacheDir.mkdirs();
        String key = sha1(fileId + "|" + o.size + "|" + target);
        File cached = new File(cacheDir, key + ".jpg");
        if (cached.isFile() && cached.length() > 0) {
            try (InputStream in = new java.io.FileInputStream(cached)) {
                return readAll(in);
            }
        }
        Bitmap bmp = null;
        if (Build.VERSION.SDK_INT >= 29) {
            try {
                bmp = ctx.getContentResolver().loadThumbnail(
                        o.uri, new Size(target, target), null);
            } catch (Exception ignored) {
            }
        }
        if (bmp == null && "image".equals(kind)) {
            bmp = decodeSampled(ctx, o.uri, target);
        }
        if (bmp == null && "video".equals(kind)) {
            try {
                android.media.MediaMetadataRetriever r =
                        new android.media.MediaMetadataRetriever();
                r.setDataSource(ctx, o.uri);
                bmp = r.getFrameAtTime(1_000_000,
                        android.media.MediaMetadataRetriever.OPTION_CLOSEST_SYNC);
                r.release();
                if (bmp != null && Math.max(bmp.getWidth(), bmp.getHeight()) > target) {
                    float scale = (float) target
                            / Math.max(bmp.getWidth(), bmp.getHeight());
                    Bitmap scaled = Bitmap.createScaledBitmap(bmp,
                            Math.max(1, (int) (bmp.getWidth() * scale)),
                            Math.max(1, (int) (bmp.getHeight() * scale)), true);
                    bmp.recycle();
                    bmp = scaled;
                }
            } catch (Exception ignored) {
            }
        }
        if (bmp == null) throw new Exception("no_thumb");
        ByteArrayOutputStream bos = new ByteArrayOutputStream();
        bmp.compress(Bitmap.CompressFormat.JPEG, preview ? 82 : 72, bos);
        bmp.recycle();
        byte[] jpeg = bos.toByteArray();
        try (FileOutputStream fos = new FileOutputStream(cached)) {
            fos.write(jpeg);
        } catch (Exception ignored) {
        }
        trimThumbCache(cacheDir);
        return jpeg;
    }

    private static Bitmap decodeSampled(Context ctx, Uri uri, int target)
            throws Exception {
        BitmapFactory.Options bounds = new BitmapFactory.Options();
        bounds.inJustDecodeBounds = true;
        try (InputStream in = ctx.getContentResolver().openInputStream(uri)) {
            BitmapFactory.decodeStream(in, null, bounds);
        }
        int sample = 1;
        while (Math.max(bounds.outWidth, bounds.outHeight) / (sample * 2) >= target) {
            sample *= 2;
        }
        BitmapFactory.Options opts = new BitmapFactory.Options();
        opts.inSampleSize = sample;
        try (InputStream in = ctx.getContentResolver().openInputStream(uri)) {
            return BitmapFactory.decodeStream(in, null, opts);
        }
    }

    private static void trimThumbCache(File dir) {
        File[] files = dir.listFiles();
        if (files == null || files.length <= 800) return;
        java.util.Arrays.sort(files,
                Comparator.comparingLong(File::lastModified));
        for (int i = 0; i < files.length - 600; i++) {
            //noinspection ResultOfMethodCallIgnored
            files[i].delete();
        }
    }

    private static byte[] readAll(InputStream in) throws Exception {
        ByteArrayOutputStream bos = new ByteArrayOutputStream();
        byte[] buf = new byte[64 * 1024];
        int n;
        while ((n = in.read(buf)) != -1) bos.write(buf, 0, n);
        return bos.toByteArray();
    }

    private static String sha1(String s) throws Exception {
        byte[] d = MessageDigest.getInstance("SHA-1")
                .digest(s.getBytes(StandardCharsets.UTF_8));
        StringBuilder sb = new StringBuilder();
        for (byte b : d) sb.append(String.format(Locale.US, "%02x", b));
        return sb.toString();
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
            if (mime.startsWith("text/") || mime.contains("pdf")
                    || mime.contains("document") || mime.contains("sheet")
                    || mime.contains("presentation")) return "doc";
        }
        String n = name == null ? "" : name.toLowerCase(Locale.US);
        if (n.matches(".*\\.(jpg|jpeg|png|gif|webp|heic|bmp)$")) return "image";
        if (n.matches(".*\\.(mp4|mkv|mov|webm|avi|3gp)$")) return "video";
        if (n.matches(".*\\.(mp3|wav|ogg|m4a|flac|aac)$")) return "audio";
        if (n.matches(".*\\.(pdf|doc|docx|xls|xlsx|ppt|pptx|txt|zip|rar|apk)$"))
            return "doc";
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
