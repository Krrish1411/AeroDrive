package com.krrish1411.aerodrive

import android.app.Activity
import android.content.ContentValues
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import androidx.activity.result.ActivityResult
import com.getcapacitor.JSObject
import com.getcapacitor.Plugin
import com.getcapacitor.PluginCall
import com.getcapacitor.PluginMethod
import com.getcapacitor.annotation.ActivityCallback
import com.getcapacitor.annotation.CapacitorPlugin
import java.net.HttpURLConnection
import java.net.URL
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors

@CapacitorPlugin(name = "SafTransfer")
class SafTransferPlugin : Plugin() {

    companion object {
        private const val CHUNK_SIZE = 512 * 1024
        private const val DEFAULT_UPLOAD_PATH = "/api/v1/transfers/upload"
    }

    private data class ActiveDownload(
        @Volatile var conn: HttpURLConnection? = null,
        @Volatile var itemUri: Uri? = null,
        @Volatile var cancelled: Boolean = false
    )

    private val ioPool = Executors.newCachedThreadPool()
    private val activeDownloads = ConcurrentHashMap<String, ActiveDownload>()

    override fun handleOnDestroy() {
        activeDownloads.values.forEach { entry ->
            entry.cancelled = true
            try { entry.conn?.disconnect() } catch (_: Exception) {}
        }
        activeDownloads.clear()
        ioPool.shutdownNow()
        super.handleOnDestroy()
    }

    @PluginMethod
    fun pickAndUploadFile(call: PluginCall) {
        val intent = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
            addCategory(Intent.CATEGORY_OPENABLE)
            type = call.getString("mimeType") ?: "*/*"
            putExtra(Intent.EXTRA_ALLOW_MULTIPLE, false)
        }
        startActivityForResult(call, intent, "onFilePicked")
    }

    @PluginMethod
    fun pickFolder(call: PluginCall) {
        val intent = Intent(Intent.ACTION_OPEN_DOCUMENT_TREE).apply {
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION)
        }
        startActivityForResult(call, intent, "onFolderPicked")
    }

    @PluginMethod
    fun pickFolderWithSummary(call: PluginCall) {
        val intent = Intent(Intent.ACTION_OPEN_DOCUMENT_TREE).apply {
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION)
        }
        startActivityForResult(call, intent, "handlePickFolderSummary")
    }

    @PluginMethod
    fun uploadFolderFromTreeUri(call: PluginCall) {
        val treeUriStr = call.getString("treeUri")
        if (treeUriStr.isNullOrBlank()) {
            call.reject("treeUri_required")
            return
        }
        val endpoint = AeroDriveService.currentEndpoint()
        if (endpoint == null) {
            call.reject("engine_not_ready")
            return
        }
        val drive = call.getString("drive") ?: "normal"
        val parentId = call.getString("parentId") ?: ""
        val mode = call.getString("mode") ?: "zip_folder"
        val jobId = call.getString("jobId") ?: "saf-dir-${UUID.randomUUID()}"

        ioPool.execute {
            try {
                SafFolderHelper.uploadFolderTree(
                    context = context, endpointUrl = endpoint.url, token = endpoint.token,
                    treeUri = Uri.parse(treeUriStr), drive = drive, parentId = parentId, mode = mode, jobId = jobId
                ) { bytesDone, bytesTotal, partsDone, partsTotal, activeName ->
                    notifyListeners("safUploadProgress", JSObject().apply {
                        put("job_id", jobId); put("bytes_done", bytesDone); put("bytes_total", bytesTotal)
                        put("parts_done", partsDone); put("parts_total", partsTotal); put("name", activeName); put("status", "running")
                    })
                }
                call.resolve(JSObject().apply { put("ok", true) })
            } catch (e: Exception) {
                call.reject("folder_upload_error: ${e.message}", e)
            }
        }
    }

    @PluginMethod
    fun cancelDownload(call: PluginCall) {
        val jobId = call.getString("jobId")
        if (jobId.isNullOrBlank()) {
            call.resolve(JSObject().apply { put("cancelled", false) })
            return
        }
        val entry = activeDownloads[jobId]
        if (entry != null) {
            entry.cancelled = true
            try { entry.conn?.disconnect() } catch (_: Exception) {}
            val uri = entry.itemUri
            if (uri != null) {
                try { context.contentResolver.delete(uri, null, null) } catch (_: Exception) {}
            }
            call.resolve(JSObject().apply { put("cancelled", true) })
            return
        }
        call.resolve(JSObject().apply { put("cancelled", false) })
    }

    @ActivityCallback
    private fun onFilePicked(call: PluginCall?, result: ActivityResult) {
        if (call == null) return
        if (result.resultCode != Activity.RESULT_OK) { call.reject("cancelled"); return }
        val uri = result.data?.data ?: run { call.reject("no_file_selected"); return }
        val endpoint = AeroDriveService.currentEndpoint() ?: run { call.reject("engine_not_ready"); return }
        val drive = call.getString("drive") ?: "normal"
        val parentId = call.getString("parentId") ?: ""
        val uploadPath = call.getString("uploadPath") ?: DEFAULT_UPLOAD_PATH

        ioPool.execute {
            try {
                val (fileName, fileSize) = SafFolderHelper.queryMeta(context, uri)
                val qs = buildString {
                    append("?drive=").append(Uri.encode(drive))
                    if (parentId.isNotEmpty()) append("&parent_id=").append(Uri.encode(parentId))
                    append("&name=").append(Uri.encode(fileName))
                    append("&size_bytes=").append(fileSize)
                }
                val status = SafFolderHelper.streamSingleMultipart(
                    context, "${endpoint.url}$uploadPath$qs", endpoint.token, uri, fileName, drive, parentId, CHUNK_SIZE
                )
                if (status !in 200..299) { call.reject("upload_failed_http_$status"); return@execute }
                call.resolve(JSObject().apply {
                    put("name", fileName); put("sizeBytes", fileSize); put("status", status)
                })
            } catch (e: Exception) {
                call.reject("upload_error: ${e.message}", e)
            }
        }
    }

    @ActivityCallback
    private fun onFolderPicked(call: PluginCall?, result: ActivityResult) {
        if (call == null) return
        if (result.resultCode != Activity.RESULT_OK) { call.reject("cancelled"); return }
        val uri = result.data?.data ?: run { call.reject("no_folder_selected"); return }
        takePersistableRead(uri, result.data?.flags ?: 0)
        call.resolve(JSObject().apply { put("uri", uri.toString()) })
    }

    @ActivityCallback
    private fun handlePickFolderSummary(call: PluginCall?, result: ActivityResult) {
        if (call == null) return
        if (result.resultCode != Activity.RESULT_OK) { call.reject("cancelled"); return }
        val uri = result.data?.data ?: run { call.reject("no_folder_selected"); return }
        takePersistableRead(uri, result.data?.flags ?: 0)
        ioPool.execute {
            try {
                val scan = SafFolderHelper.scanTree(context, uri)
                call.resolve(JSObject().apply {
                    put("treeUri", uri.toString())
                    put("name", scan.rootName)
                    put("fileCount", scan.entries.size)
                    put("totalBytes", scan.totalBytes)
                })
            } catch (e: Exception) {
                call.reject("folder_scan_error: ${e.message}", e)
            }
        }
    }

    private fun takePersistableRead(uri: Uri, flags: Int) {
        try {
            context.contentResolver.takePersistableUriPermission(uri, flags and Intent.FLAG_GRANT_READ_URI_PERMISSION)
        } catch (_: Exception) {
            // Non-fatal on providers that omit persistable grants.
        }
    }

    @PluginMethod
    fun downloadToMediaStore(call: PluginCall) {
        val streamPath = call.getString("streamPath")
        val fileName = call.getString("fileName")
        val mimeType = call.getString("mimeType") ?: "application/octet-stream"
        val jobId = call.getString("jobId") ?: UUID.randomUUID().toString()
        if (streamPath.isNullOrBlank() || fileName.isNullOrBlank()) {
            call.reject("streamPath_and_fileName_required")
            return
        }
        val endpoint = AeroDriveService.currentEndpoint() ?: run { call.reject("engine_not_ready"); return }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            call.reject("mediastore_requires_android_10_plus")
            return
        }

        ioPool.execute {
            val resolver = context.contentResolver
            val entry = ActiveDownload()
            activeDownloads[jobId] = entry
            val values = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, fileName)
                put(MediaStore.Downloads.MIME_TYPE, mimeType)
                put(MediaStore.Downloads.RELATIVE_PATH, "${Environment.DIRECTORY_DOWNLOADS}/AeroDrive")
                put(MediaStore.Downloads.IS_PENDING, 1)
            }
            val itemUri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
            if (itemUri == null) {
                activeDownloads.remove(jobId)
                call.reject("mediastore_insert_failed")
                return@execute
            }
            entry.itemUri = itemUri
            var conn: HttpURLConnection? = null
            try {
                conn = (URL("${endpoint.url}$streamPath").openConnection() as HttpURLConnection).apply {
                    requestMethod = "GET"
                    setRequestProperty("Authorization", "Bearer ${endpoint.token}")
                    connectTimeout = 15_000
                    readTimeout = 0
                }
                entry.conn = conn
                if (entry.cancelled) {
                    resolver.delete(itemUri, null, null)
                    call.reject("cancelled", "CANCELLED")
                    return@execute
                }
                if (conn.responseCode !in 200..299) {
                    resolver.delete(itemUri, null, null)
                    call.reject("download_failed_http_${conn.responseCode}")
                    return@execute
                }
                val buf = ByteArray(CHUNK_SIZE)
                var total = 0L
                val bytesTotal = conn.contentLengthLong.coerceAtLeast(0L)
                val startMs = System.currentTimeMillis()
                var lastEmitMs = startMs
                notifyListeners("safDownloadProgress", JSObject().apply { put("jobId", jobId); put("bytesDone", 0L); put("bytesTotal", bytesTotal); put("speedBps", 0L) })
                conn.inputStream.use { input ->
                    resolver.openOutputStream(itemUri)?.use { output ->
                        while (!entry.cancelled) {
                            val n = input.read(buf)
                            if (n <= 0) break
                            output.write(buf, 0, n)
                            total += n
                            val now = System.currentTimeMillis()
                            if (now - lastEmitMs >= 150L) {
                                lastEmitMs = now
                                val speedBps = if (now > startMs) (total * 1000L) / (now - startMs) else 0L
                                notifyListeners("safDownloadProgress", JSObject().apply { put("jobId", jobId); put("bytesDone", total); put("bytesTotal", bytesTotal); put("speedBps", speedBps) })
                            }
                        }
                        if (!entry.cancelled) output.flush()
                    } ?: throw IllegalStateException("mediastore_output_stream_null")
                }
                if (entry.cancelled) {
                    resolver.delete(itemUri, null, null)
                    call.reject("cancelled", "CANCELLED")
                    return@execute
                }
                val doneValues = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
                resolver.update(itemUri, doneValues, null, null)
                call.resolve(JSObject().apply {
                    put("uri", itemUri.toString())
                    put("file_name", fileName)
                    put("bytesWritten", total)
                })
            } catch (e: Exception) {
                try { resolver.delete(itemUri, null, null) } catch (_: Exception) {}
                if (entry.cancelled) call.reject("cancelled", "CANCELLED")
                else call.reject("download_error: ${e.message}", e)
            } finally {
                activeDownloads.remove(jobId)
                try { conn?.disconnect() } catch (_: Exception) {}
            }
        }
    }
}
