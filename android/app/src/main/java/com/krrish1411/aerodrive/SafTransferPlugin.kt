package com.krrish1411.aerodrive

import android.Manifest
import android.app.Activity
import android.content.ContentValues
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import androidx.activity.result.ActivityResult
import androidx.core.content.ContextCompat
import com.getcapacitor.JSObject
import com.getcapacitor.PermissionState
import com.getcapacitor.Plugin
import com.getcapacitor.PluginCall
import com.getcapacitor.PluginMethod
import com.getcapacitor.annotation.ActivityCallback
import com.getcapacitor.annotation.CapacitorPlugin
import com.getcapacitor.annotation.Permission
import com.getcapacitor.annotation.PermissionCallback
import java.net.HttpURLConnection
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors

@CapacitorPlugin(name = "SafTransfer", permissions = [Permission(alias = "storage", strings = [Manifest.permission.WRITE_EXTERNAL_STORAGE])])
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

    private data class ActiveUpload(
        @Volatile var conn: HttpURLConnection? = null,
        @Volatile var cancelled: Boolean = false
    )

    private val transferPool = Executors.newFixedThreadPool(3)
    private val interactivePool = Executors.newFixedThreadPool(2)
    private val activeDownloads = ConcurrentHashMap<String, ActiveDownload>()
    private val activeUploads = ConcurrentHashMap<String, ActiveUpload>()

    override fun handleOnDestroy() {
        val urisToDelete = mutableListOf<Uri>()
        activeDownloads.values.forEach { entry ->
            entry.cancelled = true
            try { entry.conn?.disconnect() } catch (_: Exception) {}
            entry.itemUri?.let { urisToDelete.add(it); entry.itemUri = null }
        }
        activeDownloads.clear()
        if (urisToDelete.isNotEmpty()) {
            val resolver = context.contentResolver
            Thread({ urisToDelete.forEach { u -> try { resolver.delete(u, null, null) } catch (_: Exception) {} } }, "saf-cleanup").start()
        }
        activeUploads.values.forEach { entry -> entry.cancelled = true; try { entry.conn?.disconnect() } catch (_: Exception) {} }
        activeUploads.clear()
        transferPool.shutdownNow(); interactivePool.shutdownNow()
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

        transferPool.execute {
            val treeUri = Uri.parse(treeUriStr)
            val uploadEntry = ActiveUpload(); activeUploads[jobId] = uploadEntry
            try {
                SafFolderHelper.uploadFolderTree(
                    context = context, endpointUrl = endpoint.url, token = endpoint.token,
                    treeUri = treeUri, drive = drive, parentId = parentId, mode = mode, jobId = jobId,
                    isCancelled = { uploadEntry.cancelled }, onConn = { uploadEntry.conn = it }
                ) { bytesDone, bytesTotal, partsDone, partsTotal, activeName ->
                    notifyListeners("safUploadProgress", JSObject().apply {
                        put("job_id", jobId); put("bytes_done", bytesDone); put("bytes_total", bytesTotal)
                        put("parts_done", partsDone); put("parts_total", partsTotal); put("name", activeName); put("status", "running")
                    })
                }
                call.resolve(JSObject().apply { put("ok", true) })
            } catch (e: Exception) { call.reject("folder_upload_error: ${e.message}", e) } finally {
                activeUploads.remove(jobId); try { uploadEntry.conn?.disconnect() } catch (_: Exception) {}
                try { context.contentResolver.releasePersistableUriPermission(treeUri, Intent.FLAG_GRANT_READ_URI_PERMISSION) } catch (_: Exception) {}
            }
        }
    }

    @PluginMethod
    fun cancelUpload(call: PluginCall) {
        val entry = call.getString("jobId")?.takeIf { it.isNotBlank() }?.let { activeUploads[it] }
        if (entry != null) { entry.cancelled = true; try { entry.conn?.disconnect() } catch (_: Exception) {} }
        call.resolve(JSObject().apply { put("cancelled", entry != null) })
    }

    @PluginMethod
    fun cancelDownload(call: PluginCall) {
        val entry = call.getString("jobId")?.takeIf { it.isNotBlank() }?.let { activeDownloads[it] }
        if (entry != null) { entry.cancelled = true; try { entry.conn?.disconnect() } catch (_: Exception) {} }
        call.resolve(JSObject().apply { put("cancelled", entry != null) })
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
        if (!SafZipValidator.isSafeApiPath(uploadPath)) { call.reject("invalid_upload_path"); return }
        val jobId = call.getString("jobId") ?: "saf-file-${UUID.randomUUID()}"
        transferPool.execute {
            val uploadEntry = ActiveUpload(); activeUploads[jobId] = uploadEntry
            try {
                val (fileName, fileSize) = SafFolderHelper.queryMeta(context, uri)
                val qs = buildString {
                    append("?drive=").append(Uri.encode(drive))
                    if (parentId.isNotEmpty()) append("&parent_id=").append(Uri.encode(parentId))
                    append("&name=").append(Uri.encode(fileName)).append("&size_bytes=").append(fileSize).append("&client_job_id=").append(Uri.encode(jobId))
                }
                val status = SafUploadRetryHelper.retryTransientHttpUpload(isCancelled = { uploadEntry.cancelled }) {
                    SafFolderHelper.streamSingleMultipart(
                        context = context, urlStr = "${endpoint.url}$uploadPath$qs", token = endpoint.token, uri = uri,
                        fileName = fileName, drive = drive, parentId = parentId, chunkSize = CHUNK_SIZE, totalBytes = fileSize,
                        isCancelled = { uploadEntry.cancelled }, onConn = { uploadEntry.conn = it },
                        onProgress = { done, total -> notifyListeners("safUploadProgress", JSObject().apply { put("job_id", jobId); put("bytes_done", done); put("bytes_total", total); put("name", fileName); put("status", "running") }) }
                    )
                }
                if (status !in 200..299) { call.reject("upload_failed_http_$status"); return@execute }
                call.resolve(JSObject().apply { put("name", fileName); put("sizeBytes", fileSize); put("status", status) })
            } catch (e: Exception) { call.reject("upload_error: ${e.message}", e) } finally { activeUploads.remove(jobId); try { uploadEntry.conn?.disconnect() } catch (_: Exception) {} }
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
        interactivePool.execute {
            try {
                val scan = SafFolderHelper.scanTree(context, uri)
                call.resolve(JSObject().apply {
                    put("treeUri", uri.toString())
                    put("name", scan.rootName)
                    put("fileCount", scan.entries.size)
                    put("totalBytes", scan.totalBytes)
                })
            } catch (e: Exception) {
                try { context.contentResolver.releasePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION) } catch (_: Exception) {}
                call.reject("folder_scan_error: ${e.message}", e)
            }
        }
    }

    @PluginMethod
    fun releaseTreeUri(call: PluginCall) {
        val raw = call.getString("treeUri")
        if (!raw.isNullOrBlank()) {
            try { context.contentResolver.releasePersistableUriPermission(Uri.parse(raw), Intent.FLAG_GRANT_READ_URI_PERMISSION) } catch (_: Exception) {}
        }
        call.resolve(JSObject().apply { put("released", true) })
    }

    private fun takePersistableRead(uri: Uri, flags: Int) {
        try { context.contentResolver.takePersistableUriPermission(uri, flags and Intent.FLAG_GRANT_READ_URI_PERMISSION) } catch (_: Exception) {}
    }

    @PermissionCallback
    private fun onStoragePermissionResult(call: PluginCall) {
        if (getPermissionState("storage") == PermissionState.GRANTED) {
            if (call.methodName == "saveBytesToDownloads") saveBytesToDownloads(call) else downloadToMediaStore(call)
        } else call.reject("storage_permission_denied", "STORAGE_PERMISSION_DENIED")
    }

    @PluginMethod
    fun downloadToMediaStore(call: PluginCall) {
        val streamPath = call.getString("streamPath")
        val fileName = call.getString("fileName")
        val mimeType = call.getString("mimeType") ?: "application/octet-stream"
        val jobId = call.getString("jobId") ?: UUID.randomUUID().toString()
        if (streamPath.isNullOrBlank() || fileName.isNullOrBlank()) { call.reject("streamPath_and_fileName_required"); return }
        if (!SafZipValidator.isSafeApiPath(streamPath)) { call.reject("invalid_stream_path"); return }
        val endpoint = AeroDriveService.currentEndpoint() ?: run { call.reject("engine_not_ready"); return }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            if (ContextCompat.checkSelfPermission(context, Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED) {
                requestPermissionForAlias("storage", call, "onStoragePermissionResult"); return
            }
            transferPool.execute {
                val entry = ActiveDownload(); activeDownloads[jobId] = entry; var target: java.io.File? = null
                try {
                    val f = SafDownloadHelper.resolveLegacyDownloadFile(context, fileName); target = f
                    val total = SafDownloadHelper.downloadResumableToFile(f, endpoint.url, streamPath, endpoint.token, CHUNK_SIZE, { entry.cancelled }, { entry.conn = it }, context) { done, totalBytes, speedBps, phase ->
                        notifyListeners("safDownloadProgress", JSObject().apply { put("jobId", jobId); put("bytesDone", done); put("bytesTotal", totalBytes); put("speedBps", speedBps); put("phase", phase) })
                    }
                    call.resolve(JSObject().apply { put("uri", Uri.fromFile(f).toString()); put("file_name", f.name); put("bytesWritten", total) })
                } catch (e: Exception) {
                    target?.delete()
                    if (entry.cancelled) call.reject("cancelled", "CANCELLED") else call.reject("download_error: ${e.message}", e)
                } finally { activeDownloads.remove(jobId); try { entry.conn?.disconnect() } catch (_: Exception) {} }
            }
            return
        }
        transferPool.execute {
            val resolver = context.contentResolver; val entry = ActiveDownload(); activeDownloads[jobId] = entry
            val safeName = SafFolderHelper.sanitizeName(fileName)
            val values = ContentValues().apply { put(MediaStore.Downloads.DISPLAY_NAME, safeName); put(MediaStore.Downloads.MIME_TYPE, mimeType); put(MediaStore.Downloads.RELATIVE_PATH, "${Environment.DIRECTORY_DOWNLOADS}/AeroDrive"); put(MediaStore.Downloads.IS_PENDING, 1) }
            val itemUri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values) ?: run { activeDownloads.remove(jobId); call.reject("mediastore_insert_failed"); return@execute }
            entry.itemUri = itemUri
            try {
                val total = SafDownloadHelper.downloadResumableToMediaStore(
                    resolver, itemUri, endpoint.url, streamPath, endpoint.token, CHUNK_SIZE, { entry.cancelled }, { entry.conn = it },
                    fileName = safeName, onBeforeFinalize = { activeDownloads.remove(jobId); entry.itemUri = null }
                ) { done, totalBytes, speedBps, phase ->
                    notifyListeners("safDownloadProgress", JSObject().apply { put("jobId", jobId); put("bytesDone", done); put("bytesTotal", totalBytes); put("speedBps", speedBps); put("phase", phase) })
                }
                call.resolve(JSObject().apply { put("uri", itemUri.toString()); put("file_name", safeName); put("bytesWritten", total) })
            } catch (e: Exception) {
                entry.itemUri?.let { u -> try { resolver.delete(u, null, null) } catch (_: Exception) {} }
                if (entry.cancelled) call.reject("cancelled", "CANCELLED") else call.reject("download_error: ${e.message}", e)
            } finally { activeDownloads.remove(jobId); try { entry.conn?.disconnect() } catch (_: Exception) {} }
        }
    }

    @PluginMethod
    fun saveBytesToDownloads(call: PluginCall) {
        val b64 = call.getString("base64Data") ?: return call.reject("missing_base64")
        val name = call.getString("fileName") ?: "aerodrive.aeroconfig"
        val mime = call.getString("mimeType") ?: "application/octet-stream"
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q && ContextCompat.checkSelfPermission(context, Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED) {
            requestPermissionForAlias("storage", call, "onStoragePermissionResult"); return
        }
        interactivePool.execute {
            try {
                call.resolve(JSObject().apply { put("file_name", SafDownloadHelper.saveBytesToDownloads(context, b64, name, mime)) })
            } catch (e: Exception) { call.reject("save_failed: ${e.message}", e) }
        }
    }
}
