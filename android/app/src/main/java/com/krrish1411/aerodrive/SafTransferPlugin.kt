package com.krrish1411.aerodrive

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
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
import java.util.UUID
import java.util.concurrent.Executors

@CapacitorPlugin(name = "SafTransfer", permissions = [Permission(alias = "storage", strings = [Manifest.permission.WRITE_EXTERNAL_STORAGE])])
class SafTransferPlugin : Plugin() {

    companion object {
        private const val CHUNK_SIZE = 512 * 1024
        private const val DEFAULT_UPLOAD_PATH = "/api/v1/transfers/upload"
    }

    private val interactivePool = Executors.newFixedThreadPool(2)

    override fun load() {
        super.load()
        SafTransferRegistry.sweepStalePendingDownloads(context.applicationContext)
    }

    override fun handleOnDestroy() {
        // Active uploads/downloads live in process-scoped SafTransferRegistry so they
        // survive Activity finish/recreation while AeroDriveService foreground service is active.
        interactivePool.shutdownNow()
        super.handleOnDestroy()
    }

    @PluginMethod
    fun pickAndUploadFile(call: PluginCall) {
        val intent = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
            addCategory(Intent.CATEGORY_OPENABLE)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION)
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

        val appCtx = context.applicationContext
        val uploadEntry = SafTransferRegistry.ActiveUpload()
        if (!SafTransferRegistry.tryRegisterUpload(jobId, uploadEntry)) {
            call.reject("transfer_already_active")
            return
        }
        SafTransferRegistry.transferPool.execute {
            if (uploadEntry.cancelled) { SafTransferRegistry.removeUpload(jobId, uploadEntry); call.reject("cancelled", "CANCELLED"); return@execute }
            val treeUri = Uri.parse(treeUriStr)
            var completed = false
            try {
                SafFolderHelper.uploadFolderTree(
                    context = appCtx, endpointUrl = endpoint.url, token = endpoint.token,
                    treeUri = treeUri, drive = drive, parentId = parentId, mode = mode, jobId = jobId,
                    isCancelled = { uploadEntry.cancelled }, onConn = { uploadEntry.conn = it }
                ) { bytesDone, bytesTotal, partsDone, partsTotal, activeName ->
                    notifyListeners("safUploadProgress", SafTransferHelpers.folderUploadProgress(jobId, bytesDone, bytesTotal, partsDone, partsTotal, activeName))
                }
                if (uploadEntry.cancelled) {
                    call.reject("cancelled", "CANCELLED")
                    return@execute
                }
                completed = true
                call.resolve(JSObject().apply { put("ok", true) })
            } catch (e: Exception) { call.reject("folder_upload_error: ${e.message}", e) } finally {
                SafTransferRegistry.removeUpload(jobId, uploadEntry)
                try { uploadEntry.conn?.disconnect() } catch (_: Exception) {}
                if (completed) SafTransferHelpers.releasePersistableRead(appCtx, treeUri)
            }
        }
    }

    @PluginMethod
    fun cancelUpload(call: PluginCall) {
        val cancelled = SafTransferRegistry.cancelUpload(call.getString("jobId"))
        call.resolve(JSObject().apply { put("cancelled", cancelled) })
    }

    @PluginMethod
    fun cancelDownload(call: PluginCall) {
        val cancelled = SafTransferRegistry.cancelDownload(call.getString("jobId"))
        call.resolve(JSObject().apply { put("cancelled", cancelled) })
    }

    @ActivityCallback
    private fun onFilePicked(call: PluginCall?, result: ActivityResult) {
        if (call == null) return
        if (result.resultCode != Activity.RESULT_OK) { call.reject("cancelled"); return }
        val uri = result.data?.data ?: run { call.reject("no_file_selected"); return }
        val appCtx = context.applicationContext
        SafTransferHelpers.takePersistableRead(appCtx, uri, result.data?.flags ?: 0)
        val endpoint = AeroDriveService.currentEndpoint() ?: run { call.reject("engine_not_ready"); return }
        val drive = call.getString("drive") ?: "normal"
        val parentId = call.getString("parentId") ?: ""
        val uploadPath = call.getString("uploadPath") ?: DEFAULT_UPLOAD_PATH
        if (!SafZipValidator.isSafeUploadPath(uploadPath)) { call.reject("invalid_upload_path"); return }
        val jobId = call.getString("jobId") ?: "saf-file-${UUID.randomUUID()}"
        val uploadEntry = SafTransferRegistry.ActiveUpload()
        if (!SafTransferRegistry.tryRegisterUpload(jobId, uploadEntry)) {
            call.reject("transfer_already_active")
            return
        }
        SafTransferRegistry.transferPool.execute {
            if (uploadEntry.cancelled) { SafTransferRegistry.removeUpload(jobId, uploadEntry); call.reject("cancelled", "CANCELLED"); return@execute }
            SafTransferHelpers.executeSingleFileUpload(
                appCtx = appCtx, endpoint = endpoint, uploadPath = uploadPath, uri = uri,
                drive = drive, parentId = parentId, jobId = jobId, chunkSize = CHUNK_SIZE, uploadEntry = uploadEntry,
                onProgress = { notifyListeners("safUploadProgress", it) },
                onSuccess = { call.resolve(it) },
                onError = { msg, e -> if (e == null && msg == "cancelled") call.reject(msg, "CANCELLED") else if (e == null) call.reject(msg) else call.reject(msg, e) },
            )
        }
    }

    @ActivityCallback
    private fun onFolderPicked(call: PluginCall?, result: ActivityResult) {
        if (call == null) return
        if (result.resultCode != Activity.RESULT_OK) { call.reject("cancelled"); return }
        val uri = result.data?.data ?: run { call.reject("no_folder_selected"); return }
        SafTransferHelpers.takePersistableRead(context, uri, result.data?.flags ?: 0)
        call.resolve(JSObject().apply { put("uri", uri.toString()) })
    }

    @ActivityCallback
    private fun handlePickFolderSummary(call: PluginCall?, result: ActivityResult) {
        if (call == null) return
        if (result.resultCode != Activity.RESULT_OK) { call.reject("cancelled"); return }
        val uri = result.data?.data ?: run { call.reject("no_folder_selected"); return }
        val appCtx = context.applicationContext
        SafTransferHelpers.takePersistableRead(appCtx, uri, result.data?.flags ?: 0)
        interactivePool.execute {
            try {
                val scan = SafFolderHelper.scanTree(appCtx, uri)
                call.resolve(JSObject().apply {
                    put("treeUri", uri.toString())
                    put("name", scan.rootName)
                    put("fileCount", scan.entries.size)
                    put("totalBytes", scan.totalBytes)
                })
            } catch (e: Exception) {
                SafTransferHelpers.releasePersistableRead(appCtx, uri)
                call.reject("folder_scan_error: ${e.message}", e)
            }
        }
    }

    @PluginMethod
    fun releaseTreeUri(call: PluginCall) {
        val raw = call.getString("treeUri")
        if (!raw.isNullOrBlank()) SafTransferHelpers.releasePersistableRead(context, Uri.parse(raw))
        call.resolve(JSObject().apply { put("released", true) })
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
        if (!SafZipValidator.isSafeStreamPath(streamPath)) { call.reject("invalid_stream_path"); return }
        val endpoint = AeroDriveService.currentEndpoint() ?: run { call.reject("engine_not_ready"); return }
        val appCtx = context.applicationContext
        val entry = SafTransferRegistry.ActiveDownload()
        if (!SafTransferRegistry.tryRegisterDownload(jobId, entry)) {
            call.reject("transfer_already_active")
            return
        }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            if (ContextCompat.checkSelfPermission(context, Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED) {
                SafTransferRegistry.removeDownload(jobId, entry)
                requestPermissionForAlias("storage", call, "onStoragePermissionResult"); return
            }
            SafTransferRegistry.transferPool.execute {
                if (entry.cancelled) { SafTransferRegistry.removeDownload(jobId, entry); call.reject("cancelled", "CANCELLED"); return@execute }
                SafTransferHelpers.executeLegacyDownload(
                    appCtx = appCtx, endpoint = endpoint, streamPath = streamPath, fileName = fileName,
                    jobId = jobId, chunkSize = CHUNK_SIZE, entry = entry,
                    onProgress = { notifyListeners("safDownloadProgress", it) },
                    onSuccess = { call.resolve(it) },
                    onError = { msg, e -> if (e == null) call.reject(msg, "CANCELLED") else call.reject(msg, e) },
                )
            }
            return
        }
        SafTransferRegistry.transferPool.execute {
            if (entry.cancelled) { SafTransferRegistry.removeDownload(jobId, entry); call.reject("cancelled", "CANCELLED"); return@execute }
            SafTransferHelpers.executeMediaStoreDownload(
                appCtx = appCtx, endpoint = endpoint, streamPath = streamPath, fileName = fileName,
                mimeType = mimeType, jobId = jobId, chunkSize = CHUNK_SIZE, entry = entry,
                onProgress = { notifyListeners("safDownloadProgress", it) },
                onSuccess = { call.resolve(it) },
                onError = { msg, e -> if (e == null && msg == "cancelled") call.reject(msg, "CANCELLED") else if (e == null) call.reject(msg) else call.reject(msg, e) },
            )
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
        val appCtx = context.applicationContext
        interactivePool.execute {
            try {
                call.resolve(JSObject().apply { put("file_name", SafDownloadHelper.saveBytesToDownloads(appCtx, b64, name, mime)) })
            } catch (e: Exception) { call.reject("save_failed: ${e.message}", e) }
        }
    }
}
