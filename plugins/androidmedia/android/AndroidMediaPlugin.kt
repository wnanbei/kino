package dev.mygo

import android.Manifest
import android.app.Activity
import android.app.RecoverableSecurityException
import android.content.ContentUris
import android.content.Context
import android.content.Intent
import android.content.IntentSender
import android.content.pm.ActivityInfo
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageFormat
import android.graphics.Matrix
import android.media.Image
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaCodecList
import android.media.MediaExtractor
import android.media.MediaFormat
import android.media.MediaMetadataRetriever
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.provider.DocumentsContract
import android.provider.MediaStore
import android.util.Log
import android.util.Size
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.IntentSenderRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream
import java.text.SimpleDateFormat
import java.time.Instant
import java.time.OffsetDateTime
import java.util.ArrayDeque
import java.util.Locale
import java.util.TimeZone
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicInteger

private const val MIN_VALID_TIMESTAMP_MS = 315_532_800_000L // 1980-01-01T00:00:00Z

class AndroidMediaPlugin : MyGoPlugin {
    private val ioPool = Executors.newFixedThreadPool(3)
    private val mainHandler = Handler(Looper.getMainLooper())
    private val deleteReqSeq = AtomicInteger(0)
    private val codecDecodeLock = Any()

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "pickFolder" -> pickFolder(reply)
            "listFolderVideos" -> listFolderVideos(args, reply)
            "requestVideoPermission" -> requestVideoPermission(reply)
            "listPhotoAlbums" -> listPhotoAlbums(reply)
            "listAlbumVideos" -> listAlbumVideos(args, reply)
            "getThumbnail" -> getThumbnail(args, reply)
            "extractMetadata" -> extractMetadata(args, reply)
            "deleteVideo" -> deleteVideo(args, reply)
            "deleteVideos" -> deleteVideos(args, reply)
            "moveTaskToBack" -> moveTaskToBack(reply)
            "setOrientation" -> setOrientation(args, reply)
            "setKeepScreenOn" -> setKeepScreenOn(args, reply)
            "setImmersive" -> setImmersive(args, reply)
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }

    private fun pickFolder(reply: PluginReply) {
        val intent = Intent(Intent.ACTION_OPEN_DOCUMENT_TREE).apply {
            addFlags(
                Intent.FLAG_GRANT_READ_URI_PERMISSION or
                    Intent.FLAG_GRANT_WRITE_URI_PERMISSION or
                    Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION or
                    Intent.FLAG_GRANT_PREFIX_URI_PERMISSION
            )
        }
        try {
            PluginHost.startForResult(intent) { resultCode, data ->
                val treeUri = data?.data
                if (resultCode != Activity.RESULT_OK || treeUri == null) {
                    reply.success(JSONObject().put("cancelled", true))
                    return@startForResult
                }
                ioPool.execute {
                    try {
                        val ctx = PluginHost.context
                        val rwMask = Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION
                        val takeFlags = (data.flags and rwMask).takeIf { it != 0 } ?: Intent.FLAG_GRANT_READ_URI_PERMISSION
                        ctx.contentResolver.takePersistableUriPermission(treeUri, takeFlags)
                        val name = resolveTreeDisplayName(ctx, treeUri)
                        reply.success(
                            JSONObject()
                                .put("cancelled", false)
                                .put("treeUri", treeUri.toString())
                                .put("displayName", name)
                        )
                    } catch (e: Exception) {
                        reply.failure(PluginFailure("PickFolderFailed", e.message ?: e.toString()))
                    }
                }
            }
        } catch (e: Exception) {
            reply.failure(PluginFailure("NoFolderPicker", e.message ?: e.toString()))
        }
    }

    private fun listFolderVideos(args: JSONObject, reply: PluginReply) {
        val rawUri = args.optString("treeUri")
        val includeSubfolders = args.optBoolean("includeSubfolders", false)
        if (rawUri.isEmpty()) {
            reply.failure(PluginFailure("InvalidArgs", "missing treeUri"))
            return
        }
        ioPool.execute {
            val ctx = PluginHost.context
            val treeUri = Uri.parse(rawUri)
            val hasGrant = ctx.contentResolver.persistedUriPermissions.any {
                it.uri == treeUri && it.isReadPermission
            }
            if (!hasGrant) {
                reply.success(JSONObject().put("revoked", true).put("videos", JSONArray()))
                return@execute
            }

            try {
                val rootDocId = DocumentsContract.getTreeDocumentId(treeUri)
                val queue = ArrayDeque<String>()
                val visited = HashSet<String>()
                queue.add(rootDocId)
                visited.add(rootDocId)

                val videos = JSONArray()
                val projection = arrayOf(
                    DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                    DocumentsContract.Document.COLUMN_DISPLAY_NAME,
                    DocumentsContract.Document.COLUMN_MIME_TYPE,
                    DocumentsContract.Document.COLUMN_SIZE,
                    DocumentsContract.Document.COLUMN_LAST_MODIFIED
                )

                while (queue.isNotEmpty()) {
                    val parentId = queue.removeFirst()
                    val childrenUri = DocumentsContract.buildChildDocumentsUriUsingTree(treeUri, parentId)
                    ctx.contentResolver.query(childrenUri, projection, null, null, null)?.use { cursor ->
                        val idIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_DOCUMENT_ID)
                        val nameIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_DISPLAY_NAME)
                        val mimeIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_MIME_TYPE)
                        val sizeIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_SIZE)
                        val modIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_LAST_MODIFIED)

                        while (cursor.moveToNext()) {
                            val docId = if (idIdx >= 0) cursor.getString(idIdx) ?: "" else ""
                            val name = if (nameIdx >= 0) cursor.getString(nameIdx) ?: "" else ""
                            val mime = if (mimeIdx >= 0) cursor.getString(mimeIdx) ?: "" else ""
                            val size = if (sizeIdx >= 0 && !cursor.isNull(sizeIdx)) cursor.getLong(sizeIdx) else 0L
                            val mod = if (modIdx >= 0 && !cursor.isNull(modIdx)) cursor.getLong(modIdx) else 0L
                            if (docId.isEmpty()) continue

                            if (mime == DocumentsContract.Document.MIME_TYPE_DIR) {
                                if (includeSubfolders && visited.add(docId)) {
                                    queue.add(docId)
                                }
                            } else if (isVideoFile(mime, name)) {
                                val docUri = DocumentsContract.buildDocumentUriUsingTree(treeUri, docId)
                                videos.put(
                                    JSONObject()
                                        .put("contentUri", docUri.toString())
                                        .put("title", name.ifEmpty { "Video" })
                                        .put("durationMs", 0L)
                                        .put("width", 0)
                                        .put("height", 0)
                                        .put("sizeBytes", size)
                                        .put("modifiedAt", mod)
                                        .put("capturedAt", 0L)
                                )
                            }
                        }
                    } ?: run {
                        reply.success(JSONObject().put("revoked", true).put("videos", JSONArray()))
                        return@execute
                    }
                }
                reply.success(JSONObject().put("revoked", false).put("videos", videos))
            } catch (_: SecurityException) {
                reply.success(JSONObject().put("revoked", true).put("videos", JSONArray()))
            } catch (e: Exception) {
                reply.failure(PluginFailure("ScanFailed", e.message ?: e.toString()))
            }
        }
    }

    private fun requestVideoPermission(reply: PluginReply) {
        val ctx = PluginHost.context
        val current = currentVideoPermission(ctx)
        if (current == "granted" || current == "partial") {
            reply.success(JSONObject().put("status", current))
            return
        }
        val perms = if (Build.VERSION.SDK_INT >= 34) {
            arrayOf(
                Manifest.permission.READ_MEDIA_VIDEO,
                Manifest.permission.READ_MEDIA_VISUAL_USER_SELECTED
            )
        } else if (Build.VERSION.SDK_INT >= 33) {
            arrayOf(Manifest.permission.READ_MEDIA_VIDEO)
        } else {
            arrayOf(Manifest.permission.READ_EXTERNAL_STORAGE)
        }
        PluginHost.requestPermissions(perms) { _ ->
            val updated = currentVideoPermission(ctx)
            reply.success(JSONObject().put("status", updated))
        }
    }

    private fun currentVideoPermission(ctx: Context): String {
        return if (Build.VERSION.SDK_INT >= 33) {
            val full = ctx.checkSelfPermission(Manifest.permission.READ_MEDIA_VIDEO) == PackageManager.PERMISSION_GRANTED
            if (full) {
                "granted"
            } else if (Build.VERSION.SDK_INT >= 34 &&
                ctx.checkSelfPermission(Manifest.permission.READ_MEDIA_VISUAL_USER_SELECTED) == PackageManager.PERMISSION_GRANTED
            ) {
                "partial"
            } else {
                "denied"
            }
        } else {
            if (ctx.checkSelfPermission(Manifest.permission.READ_EXTERNAL_STORAGE) == PackageManager.PERMISSION_GRANTED) {
                "granted"
            } else {
                "denied"
            }
        }
    }

    private fun listPhotoAlbums(reply: PluginReply) {
        ioPool.execute {
            val ctx = PluginHost.context
            if (currentVideoPermission(ctx) == "denied") {
                reply.failure(PluginFailure("PermissionRevoked", "video permission denied"))
                return@execute
            }
            try {
                val albums = LinkedHashMap<String, AlbumAgg>()
                val projection = arrayOf(
                    MediaStore.Video.Media._ID,
                    "bucket_id",
                    "bucket_display_name",
                    MediaStore.Video.Media.DATE_MODIFIED
                )
                ctx.contentResolver.query(
                    MediaStore.Video.Media.EXTERNAL_CONTENT_URI,
                    projection,
                    null,
                    null,
                    "${MediaStore.Video.Media.DATE_MODIFIED} DESC"
                )?.use { cursor ->
                    val idIdx = cursor.getColumnIndexOrThrow(MediaStore.Video.Media._ID)
                    val bucketIdIdx = cursor.getColumnIndex("bucket_id")
                    val bucketNameIdx = cursor.getColumnIndex("bucket_display_name")
                    val modIdx = cursor.getColumnIndex(MediaStore.Video.Media.DATE_MODIFIED)

                    while (cursor.moveToNext()) {
                        val id = cursor.getLong(idIdx)
                        val bucketId = if (bucketIdIdx >= 0) cursor.getString(bucketIdIdx) ?: "default" else "default"
                        val bucketName = if (bucketNameIdx >= 0) cursor.getString(bucketNameIdx) ?: "Videos" else "Videos"
                        val modMs = if (modIdx >= 0 && !cursor.isNull(modIdx)) cursor.getLong(modIdx) * 1000L else 0L
                        val coverUri = ContentUris.withAppendedId(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, id).toString()

                        val existing = albums[bucketId]
                        if (existing == null) {
                            albums[bucketId] = AlbumAgg(
                                bucketId = bucketId,
                                displayName = bucketName.ifEmpty { "Videos" },
                                count = 1,
                                latestModifiedAt = modMs,
                                coverUri = coverUri
                            )
                        } else {
                            existing.count += 1
                            if (modMs > existing.latestModifiedAt) {
                                existing.latestModifiedAt = modMs
                            }
                        }
                    }
                }
                val arr = JSONArray()
                for (a in albums.values) {
                    arr.put(
                        JSONObject()
                            .put("bucketId", a.bucketId)
                            .put("displayName", a.displayName)
                            .put("videoCount", a.count)
                            .put("latestModifiedAt", a.latestModifiedAt)
                            .put("coverUri", a.coverUri)
                    )
                }
                reply.success(JSONObject().put("albums", arr))
            } catch (_: SecurityException) {
                reply.failure(PluginFailure("PermissionRevoked", "cannot read MediaStore"))
            } catch (e: Exception) {
                reply.failure(PluginFailure("AlbumListFailed", e.message ?: e.toString()))
            }
        }
    }

    private fun listAlbumVideos(args: JSONObject, reply: PluginReply) {
        val bucketId = args.optString("bucketId")
        if (bucketId.isEmpty()) {
            reply.failure(PluginFailure("InvalidArgs", "missing bucketId"))
            return
        }
        ioPool.execute {
            val ctx = PluginHost.context
            if (currentVideoPermission(ctx) == "denied") {
                reply.failure(PluginFailure("PermissionRevoked", "video permission denied"))
                return@execute
            }
            try {
                val videos = JSONArray()
                val projection = arrayOf(
                    MediaStore.Video.Media._ID,
                    MediaStore.Video.Media.DISPLAY_NAME,
                    MediaStore.Video.Media.TITLE,
                    MediaStore.Video.Media.DURATION,
                    MediaStore.Video.Media.WIDTH,
                    MediaStore.Video.Media.HEIGHT,
                    MediaStore.Video.Media.SIZE,
                    MediaStore.Video.Media.DATE_MODIFIED,
                    MediaStore.Video.Media.DATE_TAKEN
                )
                ctx.contentResolver.query(
                    MediaStore.Video.Media.EXTERNAL_CONTENT_URI,
                    projection,
                    "bucket_id = ?",
                    arrayOf(bucketId),
                    "${MediaStore.Video.Media.DATE_MODIFIED} DESC"
                )?.use { cursor ->
                    val idIdx = cursor.getColumnIndexOrThrow(MediaStore.Video.Media._ID)
                    val nameIdx = cursor.getColumnIndex(MediaStore.Video.Media.DISPLAY_NAME)
                    val titleIdx = cursor.getColumnIndex(MediaStore.Video.Media.TITLE)
                    val durIdx = cursor.getColumnIndex(MediaStore.Video.Media.DURATION)
                    val wIdx = cursor.getColumnIndex(MediaStore.Video.Media.WIDTH)
                    val hIdx = cursor.getColumnIndex(MediaStore.Video.Media.HEIGHT)
                    val sizeIdx = cursor.getColumnIndex(MediaStore.Video.Media.SIZE)
                    val modIdx = cursor.getColumnIndex(MediaStore.Video.Media.DATE_MODIFIED)
                    val takenIdx = cursor.getColumnIndex(MediaStore.Video.Media.DATE_TAKEN)

                    while (cursor.moveToNext()) {
                        val id = cursor.getLong(idIdx)
                        val contentUri = ContentUris.withAppendedId(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, id)
                        val displayName = if (nameIdx >= 0) cursor.getString(nameIdx) ?: "" else ""
                        val title = if (titleIdx >= 0) cursor.getString(titleIdx) ?: "" else ""
                        val dur = if (durIdx >= 0 && !cursor.isNull(durIdx)) cursor.getLong(durIdx) else 0L
                        val w = if (wIdx >= 0 && !cursor.isNull(wIdx)) cursor.getInt(wIdx) else 0
                        val h = if (hIdx >= 0 && !cursor.isNull(hIdx)) cursor.getInt(hIdx) else 0
                        val size = if (sizeIdx >= 0 && !cursor.isNull(sizeIdx)) cursor.getLong(sizeIdx) else 0L
                        val modMs = if (modIdx >= 0 && !cursor.isNull(modIdx)) cursor.getLong(modIdx) * 1000L else 0L
                        val rawTaken = if (takenIdx >= 0 && !cursor.isNull(takenIdx)) cursor.getLong(takenIdx) else 0L
                        val capturedAt = if (rawTaken >= MIN_VALID_TIMESTAMP_MS) rawTaken else 0L

                        videos.put(
                            JSONObject()
                                .put("contentUri", contentUri.toString())
                                .put("title", displayName.ifEmpty { title.ifEmpty { "Video" } })
                                .put("durationMs", dur)
                                .put("width", w)
                                .put("height", h)
                                .put("sizeBytes", size)
                                .put("modifiedAt", modMs)
                                .put("capturedAt", capturedAt)
                        )
                    }
                }
                reply.success(JSONObject().put("videos", videos))
            } catch (_: SecurityException) {
                reply.failure(PluginFailure("PermissionRevoked", "cannot read MediaStore album"))
            } catch (e: Exception) {
                reply.failure(PluginFailure("AlbumScanFailed", e.message ?: e.toString()))
            }
        }
    }

    private fun getThumbnail(args: JSONObject, reply: PluginReply) {
        val rawUri = args.optString("contentUri")
        val cacheKey = args.optString("cacheKey").replace(Regex("[^A-Za-z0-9_-]"), "_")
        if (rawUri.isEmpty() || cacheKey.isEmpty()) {
            reply.failure(PluginFailure("InvalidArgs", "missing contentUri or cacheKey"))
            return
        }
        ioPool.execute {
            val ctx = PluginHost.context
            val dir = File(ctx.cacheDir, "thumbs").apply { mkdirs() }
            val outFile = File(dir, "$cacheKey.jpg")
            if (outFile.exists() && outFile.length() > 0L) {
                reply.success(JSONObject().put("path", outFile.absolutePath))
                return@execute
            }
            try {
                val uri = Uri.parse(rawUri)
                var bmp: Bitmap? = null
                if (Build.VERSION.SDK_INT >= 29) {
                    bmp = runCatching {
                        ctx.contentResolver.loadThumbnail(uri, Size(480, 270), null)
                    }.getOrNull()
                }
                if (bmp == null) {
                    bmp = extractFrameBitmap(ctx, uri)
                }
                if (bmp == null) {
                    bmp = extractFrameViaMediaCodec(ctx, uri, 480, 270)
                }
                if (bmp == null) {
                    Log.w("AndroidMediaPlugin", "getThumbnail returned null for $rawUri")
                    reply.success(JSONObject().put("path", ""))
                    return@execute
                }
                val tmp = File(dir, "$cacheKey.jpg.tmp")
                FileOutputStream(tmp).use { fos ->
                    bmp.compress(Bitmap.CompressFormat.JPEG, 82, fos)
                }
                bmp.recycle()
                if (!tmp.renameTo(outFile)) {
                    tmp.copyTo(outFile, overwrite = true)
                    tmp.delete()
                }
                reply.success(JSONObject().put("path", outFile.absolutePath))
            } catch (e: Exception) {
                reply.failure(PluginFailure("ThumbFailed", e.message ?: e.toString()))
            }
        }
    }

    private fun extractMetadata(args: JSONObject, reply: PluginReply) {
        val rawUri = args.optString("contentUri")
        if (rawUri.isEmpty()) {
            reply.failure(PluginFailure("InvalidArgs", "missing contentUri"))
            return
        }
        ioPool.execute {
            val ctx = PluginHost.context
            val mmr = MediaMetadataRetriever()
            try {
                mmr.setDataSource(ctx, Uri.parse(rawUri))
                val dur = mmr.extractMetadata(MediaMetadataRetriever.METADATA_KEY_DURATION)?.toLongOrNull() ?: 0L
                val w = mmr.extractMetadata(MediaMetadataRetriever.METADATA_KEY_VIDEO_WIDTH)?.toIntOrNull() ?: 0
                val h = mmr.extractMetadata(MediaMetadataRetriever.METADATA_KEY_VIDEO_HEIGHT)?.toIntOrNull() ?: 0
                val rawDate = mmr.extractMetadata(MediaMetadataRetriever.METADATA_KEY_DATE)
                val capturedAt = parseMediaDateMs(rawDate)
                reply.success(
                    JSONObject()
                        .put("durationMs", dur)
                        .put("width", w)
                        .put("height", h)
                        .put("capturedAt", capturedAt)
                )
            } catch (_: Exception) {
                reply.success(JSONObject().put("durationMs", 0L).put("width", 0).put("height", 0).put("capturedAt", 0L))
            } finally {
                runCatching { mmr.release() }
            }
        }
    }

    private fun parseMediaDateMs(raw: String?): Long {
        val text = raw?.trim().orEmpty()
        if (text.isEmpty()) return 0L
        val utc = TimeZone.getTimeZone("UTC")
        val patterns = arrayOf(
            "yyyyMMdd'T'HHmmss.SSS'Z'",
            "yyyyMMdd'T'HHmmss'Z'",
            "yyyyMMdd'T'HHmmss",
            "yyyy-MM-dd'T'HH:mm:ss.SSS'Z'",
            "yyyy-MM-dd'T'HH:mm:ss'Z'",
            "yyyy-MM-dd'T'HH:mm:ss",
            "yyyy-MM-dd HH:mm:ss",
            "yyyy MM dd"
        )
        for (pattern in patterns) {
            val ms = runCatching {
                SimpleDateFormat(pattern, Locale.US).apply {
                    timeZone = utc
                    isLenient = false
                }.parse(text)?.time ?: 0L
            }.getOrDefault(0L)
            if (ms >= MIN_VALID_TIMESTAMP_MS) return ms
        }
        val isoMs = runCatching { OffsetDateTime.parse(text).toInstant().toEpochMilli() }.getOrNull()
            ?: runCatching { Instant.parse(text).toEpochMilli() }.getOrNull()
            ?: 0L
        return if (isoMs >= MIN_VALID_TIMESTAMP_MS) isoMs else 0L
    }

    private fun deleteVideo(args: JSONObject, reply: PluginReply) {
        val rawUri = args.optString("contentUri")
        if (rawUri.isEmpty()) {
            reply.failure(PluginFailure("InvalidArgs", "missing contentUri"))
            return
        }
        val ctx = PluginHost.context
        val uri = Uri.parse(rawUri)

        if (DocumentsContract.isDocumentUri(ctx, uri)) {
            ioPool.execute {
                try {
                    if (DocumentsContract.deleteDocument(ctx.contentResolver, uri)) {
                        reply.success(JSONObject().put("deleted", true))
                    } else {
                        reply.failure(PluginFailure("DeleteFailed", "deleteDocument returned false"))
                    }
                } catch (_: SecurityException) {
                    reply.failure(PluginFailure("WritePermissionRequired", "missing SAF write permission"))
                } catch (e: Exception) {
                    reply.failure(PluginFailure("DeleteFailed", e.message ?: e.toString()))
                }
            }
            return
        }

        if (uri.authority == MediaStore.AUTHORITY) {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                try {
                    val pi = MediaStore.createDeleteRequest(ctx.contentResolver, listOf(uri))
                    launchIntentSender(pi.intentSender) { resultCode ->
                        reply.success(JSONObject().put("deleted", resultCode == Activity.RESULT_OK))
                    }
                } catch (_: IllegalArgumentException) {
                    // Item already absent from MediaStore.
                    reply.success(JSONObject().put("deleted", true))
                } catch (e: Exception) {
                    reply.failure(PluginFailure("DeleteFailed", e.message ?: e.toString()))
                }
                return
            }

            ioPool.execute {
                try {
                    val rows = ctx.contentResolver.delete(uri, null, null)
                    if (rows > 0) {
                        reply.success(JSONObject().put("deleted", true))
                    } else {
                        reply.failure(PluginFailure("DeleteFailed", "delete returned 0 rows"))
                    }
                } catch (e: SecurityException) {
                    if (Build.VERSION.SDK_INT == Build.VERSION_CODES.Q && e is RecoverableSecurityException) {
                        launchIntentSender(e.userAction.actionIntent.intentSender) { resultCode ->
                            if (resultCode != Activity.RESULT_OK) {
                                reply.success(JSONObject().put("deleted", false))
                                return@launchIntentSender
                            }
                            ioPool.execute {
                                try {
                                    val rows = ctx.contentResolver.delete(uri, null, null)
                                    reply.success(JSONObject().put("deleted", rows > 0))
                                } catch (ex: Exception) {
                                    reply.failure(PluginFailure("DeleteFailed", ex.message ?: ex.toString()))
                                }
                            }
                        }
                    } else {
                        reply.failure(PluginFailure("WritePermissionRequired", e.message ?: e.toString()))
                    }
                } catch (e: Exception) {
                    reply.failure(PluginFailure("DeleteFailed", e.message ?: e.toString()))
                }
            }
            return
        }

        ioPool.execute {
            try {
                val rows = ctx.contentResolver.delete(uri, null, null)
                if (rows > 0) {
                    reply.success(JSONObject().put("deleted", true))
                } else {
                    reply.failure(PluginFailure("DeleteFailed", "delete returned 0 rows"))
                }
            } catch (_: SecurityException) {
                reply.failure(PluginFailure("WritePermissionRequired", "missing write permission"))
            } catch (e: Exception) {
                reply.failure(PluginFailure("DeleteFailed", e.message ?: e.toString()))
            }
        }
    }

    private fun deleteVideos(args: JSONObject, reply: PluginReply) {
        val rawArr = args.optJSONArray("contentUris")
        val uniqueUris = LinkedHashSet<String>()
        if (rawArr != null) {
            for (i in 0 until rawArr.length()) {
                val u = rawArr.optString(i).trim()
                if (u.isNotEmpty()) uniqueUris.add(u)
            }
        }
        if (uniqueUris.isEmpty()) {
            reply.success(
                JSONObject()
                    .put("deletedUris", JSONArray())
                    .put("cancelled", false)
                    .put("writePermissionRequired", false)
            )
            return
        }

        val ctx = PluginHost.context
        val safUris = ArrayList<String>()
        val mediaUris = ArrayList<String>()
        val otherUris = ArrayList<String>()
        for (rawUri in uniqueUris) {
            val uri = Uri.parse(rawUri)
            when {
                DocumentsContract.isDocumentUri(ctx, uri) -> safUris.add(rawUri)
                uri.authority == MediaStore.AUTHORITY -> mediaUris.add(rawUri)
                else -> otherUris.add(rawUri)
            }
        }

        ioPool.execute {
            val deletedUris = ArrayList<String>()
            var writePermRequired = false

            for (rawUri in safUris) {
                try {
                    if (DocumentsContract.deleteDocument(ctx.contentResolver, Uri.parse(rawUri))) {
                        deletedUris.add(rawUri)
                    }
                } catch (_: SecurityException) {
                    writePermRequired = true
                } catch (_: Exception) {
                }
            }

            for (rawUri in otherUris) {
                try {
                    val rows = ctx.contentResolver.delete(Uri.parse(rawUri), null, null)
                    if (rows > 0) {
                        deletedUris.add(rawUri)
                    }
                } catch (_: SecurityException) {
                    writePermRequired = true
                } catch (_: Exception) {
                }
            }

            fun finishReply(cancelled: Boolean) {
                val arr = JSONArray()
                for (u in deletedUris) arr.put(u)
                reply.success(
                    JSONObject()
                        .put("deletedUris", arr)
                        .put("cancelled", cancelled)
                        .put("writePermissionRequired", writePermRequired)
                )
            }

            if (mediaUris.isEmpty()) {
                finishReply(false)
                return@execute
            }

            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                val existing = ArrayList<String>()
                for (rawUri in mediaUris) {
                    val exists = runCatching {
                        ctx.contentResolver.query(
                            Uri.parse(rawUri),
                            arrayOf(MediaStore.MediaColumns._ID),
                            null,
                            null,
                            null
                        )?.use { c -> c.moveToFirst() } ?: false
                    }.getOrDefault(false)
                    if (exists) {
                        existing.add(rawUri)
                    } else {
                        deletedUris.add(rawUri)
                    }
                }
                if (existing.isEmpty()) {
                    finishReply(false)
                    return@execute
                }
                try {
                    val pi = MediaStore.createDeleteRequest(ctx.contentResolver, existing.map { Uri.parse(it) })
                    launchIntentSender(pi.intentSender) { resultCode ->
                        if (resultCode == Activity.RESULT_OK) {
                            deletedUris.addAll(existing)
                            finishReply(false)
                        } else {
                            finishReply(true)
                        }
                    }
                } catch (e: Exception) {
                    reply.failure(PluginFailure("DeleteFailed", e.message ?: e.toString()))
                }
                return@execute
            }

            fun processLegacyMedia(idx: Int) {
                if (idx >= mediaUris.size) {
                    finishReply(false)
                    return
                }
                val rawUri = mediaUris[idx]
                val uri = Uri.parse(rawUri)
                ioPool.execute {
                    try {
                        val rows = ctx.contentResolver.delete(uri, null, null)
                        if (rows > 0) {
                            deletedUris.add(rawUri)
                        }
                        processLegacyMedia(idx + 1)
                    } catch (e: SecurityException) {
                        if (Build.VERSION.SDK_INT == Build.VERSION_CODES.Q && e is RecoverableSecurityException) {
                            launchIntentSender(e.userAction.actionIntent.intentSender) { resultCode ->
                                if (resultCode != Activity.RESULT_OK) {
                                    finishReply(true)
                                    return@launchIntentSender
                                }
                                ioPool.execute {
                                    try {
                                        val rows = ctx.contentResolver.delete(uri, null, null)
                                        if (rows > 0) {
                                            deletedUris.add(rawUri)
                                        }
                                    } catch (_: Exception) {
                                    }
                                    processLegacyMedia(idx + 1)
                                }
                            }
                        } else {
                            writePermRequired = true
                            processLegacyMedia(idx + 1)
                        }
                    } catch (_: Exception) {
                        processLegacyMedia(idx + 1)
                    }
                }
            }
            processLegacyMedia(0)
        }
    }

    private fun launchIntentSender(intentSender: IntentSender, onResult: (Int) -> Unit) {
        mainHandler.post {
            val act = PluginHost.activity as? ComponentActivity
            if (act == null) {
                onResult(Activity.RESULT_CANCELED)
                return@post
            }
            val key = "kino_delete_${deleteReqSeq.incrementAndGet()}"
            var launcher: ActivityResultLauncher<IntentSenderRequest>? = null
            launcher = act.activityResultRegistry.register(
                key,
                ActivityResultContracts.StartIntentSenderForResult()
            ) { res ->
                launcher?.unregister()
                onResult(res.resultCode)
            }
            try {
                launcher.launch(IntentSenderRequest.Builder(intentSender).build())
            } catch (_: Exception) {
                launcher.unregister()
                onResult(Activity.RESULT_CANCELED)
            }
        }
    }

    private fun moveTaskToBack(reply: PluginReply) {
        PluginHost.activity?.moveTaskToBack(true)
        reply.success(null)
    }

    private fun setOrientation(args: JSONObject, reply: PluginReply) {
        val act = PluginHost.activity
        if (act != null) {
            act.requestedOrientation = when (args.optString("mode")) {
                "landscape" -> ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
                "portrait" -> ActivityInfo.SCREEN_ORIENTATION_PORTRAIT
                else -> ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
            }
        }
        reply.success(null)
    }

    private fun setKeepScreenOn(args: JSONObject, reply: PluginReply) {
        val act = PluginHost.activity
        val on = args.optBoolean("on", false)
        if (act != null) {
            if (on) {
                act.window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            } else {
                act.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            }
        }
        reply.success(null)
    }

    private fun setImmersive(args: JSONObject, reply: PluginReply) {
        val act = PluginHost.activity
        val on = args.optBoolean("on", false)
        if (act != null) {
            val controller = WindowCompat.getInsetsController(act.window, act.window.decorView)
            controller.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            if (on) {
                controller.hide(WindowInsetsCompat.Type.systemBars())
            } else {
                controller.show(WindowInsetsCompat.Type.systemBars())
            }
        }
        reply.success(null)
    }

    private fun extractFrameBitmap(ctx: Context, uri: Uri): Bitmap? {
        val mmr = MediaMetadataRetriever()
        return try {
            mmr.setDataSource(ctx, uri)
            mmr.embeddedPicture?.let { art ->
                decodeScaledEmbeddedBitmap(art, 480, 270)?.let { return it }
            }
            if (Build.VERSION.SDK_INT >= 27) {
                mmr.getScaledFrameAtTime(-1L, MediaMetadataRetriever.OPTION_CLOSEST_SYNC, 480, 270)
                    ?: mmr.frameAtTime
            } else {
                mmr.frameAtTime
            }
        } catch (_: Exception) {
            null
        } finally {
            runCatching { mmr.release() }
        }
    }

    private fun decodeScaledEmbeddedBitmap(data: ByteArray, maxW: Int, maxH: Int): Bitmap? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(data, 0, data.size, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null
        var sample = 1
        while (bounds.outWidth / (sample * 2) >= maxW && bounds.outHeight / (sample * 2) >= maxH) {
            sample *= 2
        }
        val opts = BitmapFactory.Options().apply { inSampleSize = sample }
        val bmp = BitmapFactory.decodeByteArray(data, 0, data.size, opts) ?: return null
        if (bmp.width <= maxW && bmp.height <= maxH) return bmp
        val scale = minOf(maxW.toFloat() / bmp.width.toFloat(), maxH.toFloat() / bmp.height.toFloat())
        val w = maxOf(1, (bmp.width * scale).toInt())
        val h = maxOf(1, (bmp.height * scale).toInt())
        val scaled = Bitmap.createScaledBitmap(bmp, w, h, true)
        if (scaled !== bmp) bmp.recycle()
        return scaled
    }

    private fun extractFrameViaMediaCodec(ctx: Context, uri: Uri, maxW: Int, maxH: Int): Bitmap? = synchronized(codecDecodeLock) {
        val extractor = MediaExtractor()
        try {
            extractor.setDataSource(ctx, uri, null)
            var videoTrack = -1
            var trackFormat: MediaFormat? = null
            for (i in 0 until extractor.trackCount) {
                val fmt = extractor.getTrackFormat(i)
                val mime = fmt.getString(MediaFormat.KEY_MIME) ?: ""
                if (mime.startsWith("video/", ignoreCase = true)) {
                    videoTrack = i
                    trackFormat = fmt
                    break
                }
            }
            if (videoTrack < 0 || trackFormat == null) return null

            val mime = trackFormat.getString(MediaFormat.KEY_MIME) ?: return null
            val rotation = if (trackFormat.containsKey(MediaFormat.KEY_ROTATION)) {
                trackFormat.getInteger(MediaFormat.KEY_ROTATION)
            } else {
                0
            }
            val durationUs = if (trackFormat.containsKey(MediaFormat.KEY_DURATION)) {
                trackFormat.getLong(MediaFormat.KEY_DURATION)
            } else {
                0L
            }
            val seekUs = if (durationUs > 2_000_000L) minOf(durationUs / 10L, 5_000_000L) else 0L

            extractor.selectTrack(videoTrack)
            trackFormat.setInteger(
                MediaFormat.KEY_COLOR_FORMAT,
                MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Flexible
            )

            val candidates = ArrayList<String>()
            val dav1d = ArrayList<String>()
            for (info in MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos) {
                if (info.isEncoder) continue
                if (info.supportedTypes.any { it.equals(mime, ignoreCase = true) }) {
                    if (info.name.contains("dav1d", ignoreCase = true)) {
                        dav1d.add(info.name)
                    } else {
                        candidates.add(info.name)
                    }
                }
            }
            val orderedNames = ArrayList<String?>(dav1d.size + candidates.size + 1)
            orderedNames.addAll(dav1d)
            orderedNames.addAll(candidates)
            if (orderedNames.isEmpty()) orderedNames.add(null)

            for (codecName in orderedNames) {
                if (seekUs > 0L) {
                    extractor.seekTo(seekUs, MediaExtractor.SEEK_TO_CLOSEST_SYNC)
                    if (extractor.sampleTime < 0L) {
                        extractor.seekTo(0L, MediaExtractor.SEEK_TO_CLOSEST_SYNC)
                    }
                } else {
                    extractor.seekTo(0L, MediaExtractor.SEEK_TO_CLOSEST_SYNC)
                }
                val bmp = decodeOneFrameWithCodec(extractor, trackFormat, mime, codecName, maxW, maxH, rotation)
                if (bmp != null) return bmp
            }
            null
        } catch (e: Exception) {
            Log.w("AndroidMediaPlugin", "extractFrameViaMediaCodec failed for $uri: ${e.message}")
            null
        } finally {
            runCatching { extractor.release() }
        }
    }

    private fun decodeOneFrameWithCodec(
        extractor: MediaExtractor,
        format: MediaFormat,
        mime: String,
        codecName: String?,
        maxW: Int,
        maxH: Int,
        rotation: Int
    ): Bitmap? {
        var codec: MediaCodec? = null
        return try {
            codec = if (codecName != null) MediaCodec.createByCodecName(codecName) else MediaCodec.createDecoderByType(mime)
            codec.configure(format, null, null, 0)
            codec.start()

            val info = MediaCodec.BufferInfo()
            val deadlineMs = System.currentTimeMillis() + 4000L
            var inputDone = false
            var inputCount = 0

            while (System.currentTimeMillis() < deadlineMs) {
                if (!inputDone) {
                    val inIdx = codec.dequeueInputBuffer(50_000L)
                    if (inIdx >= 0) {
                        val inBuf = codec.getInputBuffer(inIdx)
                        if (inBuf == null) {
                            codec.queueInputBuffer(inIdx, 0, 0, 0L, MediaCodec.BUFFER_FLAG_END_OF_STREAM)
                            inputDone = true
                        } else if (inputCount >= 60) {
                            codec.queueInputBuffer(inIdx, 0, 0, 0L, MediaCodec.BUFFER_FLAG_END_OF_STREAM)
                            inputDone = true
                        } else {
                            val size = extractor.readSampleData(inBuf, 0)
                            if (size < 0) {
                                codec.queueInputBuffer(inIdx, 0, 0, 0L, MediaCodec.BUFFER_FLAG_END_OF_STREAM)
                                inputDone = true
                            } else {
                                val pts = maxOf(0L, extractor.sampleTime)
                                codec.queueInputBuffer(inIdx, 0, size, pts, 0)
                                extractor.advance()
                                inputCount++
                            }
                        }
                    }
                }

                val outIdx = codec.dequeueOutputBuffer(info, 50_000L)
                if (outIdx >= 0) {
                    var result: Bitmap? = null
                    try {
                        if ((info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG) == 0 && info.size > 0) {
                            val img = codec.getOutputImage(outIdx)
                            if (img != null) {
                                try {
                                    result = imageToScaledBitmap(img, maxW, maxH, rotation)
                                } finally {
                                    img.close()
                                }
                            }
                        }
                    } finally {
                        codec.releaseOutputBuffer(outIdx, false)
                    }
                    if (result != null) return result
                    if ((info.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0) break
                } else if (inputDone && outIdx == MediaCodec.INFO_TRY_AGAIN_LATER && inputCount == 0) {
                    break
                }
            }
            null
        } catch (_: Exception) {
            null
        } finally {
            runCatching { codec?.stop() }
            runCatching { codec?.release() }
        }
    }

    private fun imageToScaledBitmap(image: Image, maxW: Int, maxH: Int, rotation: Int): Bitmap? {
        val planes = image.planes
        if (planes.size < 3) return null
        val crop = image.cropRect
        val cropLeft = if (crop.width() > 0) crop.left else 0
        val cropTop = if (crop.height() > 0) crop.top else 0
        val cropW = if (crop.width() > 0) crop.width() else image.width
        val cropH = if (crop.height() > 0) crop.height() else image.height
        if (cropW <= 0 || cropH <= 0) return null

        var dstW = cropW
        var dstH = cropH
        if (dstW > maxW || dstH > maxH) {
            val scale = minOf(maxW.toFloat() / dstW.toFloat(), maxH.toFloat() / dstH.toFloat())
            dstW = maxOf(1, (dstW * scale).toInt())
            dstH = maxOf(1, (dstH * scale).toInt())
        }

        val yPlane = planes[0]
        val uPlane = planes[1]
        val vPlane = planes[2]
        val yBuf = yPlane.buffer
        val uBuf = uPlane.buffer
        val vBuf = vPlane.buffer
        val yLimit = yBuf.limit()
        val uLimit = uBuf.limit()
        val vLimit = vBuf.limit()
        val yRowStride = yPlane.rowStride
        val uRowStride = uPlane.rowStride
        val vRowStride = vPlane.rowStride
        val yPixStride = yPlane.pixelStride
        val uPixStride = uPlane.pixelStride
        val vPixStride = vPlane.pixelStride

        val isP010 = image.format == 54 && yPixStride == 2
        val byteOffset = if (isP010) 1 else 0
        if (image.format != ImageFormat.YUV_420_888 && !isP010) return null

        val pixels = IntArray(dstW * dstH)
        for (dy in 0 until dstH) {
            val sy = cropTop + (dy * cropH) / dstH
            val yRow = sy * yRowStride
            val uvy = sy ushr 1
            val uRow = uvy * uRowStride
            val vRow = uvy * vRowStride
            val outRow = dy * dstW
            for (dx in 0 until dstW) {
                val sx = cropLeft + (dx * cropW) / dstW
                val uvx = sx ushr 1
                val yi = yRow + sx * yPixStride + byteOffset
                val ui = uRow + uvx * uPixStride + byteOffset
                val vi = vRow + uvx * vPixStride + byteOffset
                if (yi < 0 || yi >= yLimit || ui < 0 || ui >= uLimit || vi < 0 || vi >= vLimit) continue

                val y = yBuf.get(yi).toInt() and 0xFF
                val u = uBuf.get(ui).toInt() and 0xFF
                val v = vBuf.get(vi).toInt() and 0xFF

                val c = maxOf(0, y - 16)
                val d = u - 128
                val e = v - 128
                val r = ((298 * c + 459 * e + 128) shr 8).coerceIn(0, 255)
                val g = ((298 * c - 55 * d - 136 * e + 128) shr 8).coerceIn(0, 255)
                val b = ((298 * c + 541 * d + 128) shr 8).coerceIn(0, 255)
                pixels[outRow + dx] = -0x1000000 or (r shl 16) or (g shl 8) or b
            }
        }

        val rawBmp = Bitmap.createBitmap(pixels, dstW, dstH, Bitmap.Config.ARGB_8888)
        val rot = ((rotation % 360) + 360) % 360
        if (rot == 0) return rawBmp
        val matrix = Matrix().apply { postRotate(rot.toFloat()) }
        val rotated = Bitmap.createBitmap(rawBmp, 0, 0, rawBmp.width, rawBmp.height, matrix, true)
        if (rotated !== rawBmp) rawBmp.recycle()
        return rotated
    }

    private fun resolveTreeDisplayName(ctx: Context, treeUri: Uri): String {
        val docId = runCatching { DocumentsContract.getTreeDocumentId(treeUri) }.getOrNull().orEmpty()
        if (docId.isNotEmpty()) {
            val docUri = DocumentsContract.buildDocumentUriUsingTree(treeUri, docId)
            runCatching {
                ctx.contentResolver.query(
                    docUri,
                    arrayOf(DocumentsContract.Document.COLUMN_DISPLAY_NAME),
                    null,
                    null,
                    null
                )?.use { c ->
                    if (c.moveToFirst()) {
                        val name = c.getString(0)
                        if (!name.isNullOrBlank()) return name
                    }
                }
            }
            val tail = docId.substringAfterLast(':').substringAfterLast('/').trim()
            if (tail.isNotEmpty()) return tail
        }
        return "文件夹"
    }

    private fun isVideoFile(mime: String, name: String): Boolean {
        if (mime.startsWith("video/", ignoreCase = true)) return true
        val lower = name.lowercase()
        return lower.endsWith(".mp4") ||
            lower.endsWith(".mov") ||
            lower.endsWith(".m4v") ||
            lower.endsWith(".3gp") ||
            lower.endsWith(".webm")
    }

    private class AlbumAgg(
        val bucketId: String,
        val displayName: String,
        var count: Int,
        var latestModifiedAt: Long,
        val coverUri: String
    )
}
