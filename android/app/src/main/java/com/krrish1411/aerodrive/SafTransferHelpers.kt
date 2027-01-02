package com.krrish1411.aerodrive

import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import com.getcapacitor.JSObject
import java.io.File

internal object SafTransferHelpers {
    fun buildSingleUploadQuery(
        drive: String,
        parentId: String,
        fileName: String,
        fileSize: Long,
        jobId: String,
    ): String = buildString {
        append("?drive=").append(Uri.encode(drive))
        if (parentId.isNotEmpty()) append("&parent_id=").append(Uri.encode(parentId))
        append("&name=").append(Uri.encode(fileName))
        append("&size_bytes=").append(fileSize)
        append("&client_job_id=").append(Uri.encode(jobId))
    }

    fun folderUploadProgress(
        jobId: String,
        bytesDone: Long,
        bytesTotal: Long,
        partsDone: Int,
        partsTotal: Int,
        activeName: String,
    ): JSObject = JSObject().apply {
        put("job_id", jobId)
        put("bytes_done", bytesDone)
        put("bytes_total", bytesTotal)
        put("parts_done", partsDone)
        put("parts_total", partsTotal)
        put("name", activeName)
        put("status", "running")
    }

    fun fileUploadProgress(jobId: String, done: Long, total: Long, fileName: String): JSObject =
        JSObject().apply {
            put("job_id", jobId)
            put("bytes_done", done)
            put("bytes_total", total)
            put("name", fileName)
            put("status", "running")
        }

    fun downloadProgress(
        jobId: String,
        done: Long,
        totalBytes: Long,
        speedBps: Long,
        phase: String,
    ): JSObject = JSObject().apply {
        put("jobId", jobId)
        put("bytesDone", done)
        put("bytesTotal", totalBytes)
        put("speedBps", speedBps)
        put("phase", phase)
    }

    fun takePersistableRead(context: Context, uri: Uri, flags: Int) {
        try {
            context.contentResolver.takePersistableUriPermission(
                uri,
                flags and Intent.FLAG_GRANT_READ_URI_PERMISSION,
            )
        } catch (_: Exception) {}
    }

    fun releasePersistableRead(context: Context, uri: Uri) {
        try {
            context.contentResolver.releasePersistableUriPermission(
                uri,
                Intent.FLAG_GRANT_READ_URI_PERMISSION,
            )
        } catch (_: Exception) {}
    }

    fun buildMediaStoreDownloadValues(safeName: String, mimeType: String): ContentValues =
        ContentValues().apply {
            put(MediaStore.Downloads.DISPLAY_NAME, safeName)
            put(MediaStore.Downloads.MIME_TYPE, SafUploadRetryHelper.sanitizeMimeType(mimeType))
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                put(MediaStore.Downloads.RELATIVE_PATH, "${Environment.DIRECTORY_DOWNLOADS}/AeroDrive")
                put(MediaStore.Downloads.IS_PENDING, 1)
            }
        }

    fun downloadResult(uri: String, fileName: String, bytesWritten: Long): JSObject =
        JSObject().apply {
            put("uri", uri)
            put("file_name", fileName)
            put("bytesWritten", bytesWritten)
        }

    fun executeLegacyDownload(
        appCtx: Context,
        endpoint: AeroDriveService.Endpoint,
        streamPath: String,
        fileName: String,
        jobId: String,
        chunkSize: Int,
        entry: SafTransferRegistry.ActiveDownload,
        onProgress: (JSObject) -> Unit,
        onSuccess: (JSObject) -> Unit,
        onError: (String, Exception?) -> Unit,
    ) {
        var target: File? = null
        try {
            val f = SafDownloadHelper.resolveLegacyDownloadFile(appCtx, fileName)
            target = f
            val total = SafDownloadHelper.downloadResumableToFile(
                f, endpoint.url, streamPath, endpoint.token, chunkSize,
                { entry.cancelled }, { entry.conn = it }, appCtx,
            ) { done, totalBytes, speedBps, phase ->
                onProgress(downloadProgress(jobId, done, totalBytes, speedBps, phase))
            }
            onSuccess(downloadResult(Uri.fromFile(f).toString(), f.name, total))
        } catch (e: Exception) {
            target?.delete()
            if (entry.cancelled) onError("cancelled", null)
            else onError("download_error: ${e.message}", e)
        } finally {
            SafTransferRegistry.removeDownload(jobId, entry)
            try { entry.conn?.disconnect() } catch (_: Exception) {}
        }
    }

    fun executeMediaStoreDownload(
        appCtx: Context,
        endpoint: AeroDriveService.Endpoint,
        streamPath: String,
        fileName: String,
        mimeType: String,
        jobId: String,
        chunkSize: Int,
        entry: SafTransferRegistry.ActiveDownload,
        onProgress: (JSObject) -> Unit,
        onSuccess: (JSObject) -> Unit,
        onError: (String, Exception?) -> Unit,
    ) {
        val resolver = appCtx.contentResolver
        val safeName = SafFolderHelper.sanitizeName(fileName)
        val values = buildMediaStoreDownloadValues(safeName, mimeType)
        val itemUri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values) ?: run {
            SafTransferRegistry.removeDownload(jobId, entry)
            onError("mediastore_insert_failed", null)
            return
        }
        entry.itemUri = itemUri
        try {
            val total = SafDownloadHelper.downloadResumableToMediaStore(
                resolver, itemUri, endpoint.url, streamPath, endpoint.token, chunkSize,
                { entry.cancelled }, { entry.conn = it },
                fileName = safeName,
                onBeforeFinalize = { SafTransferRegistry.removeDownload(jobId, entry); entry.itemUri = null },
            ) { done, totalBytes, speedBps, phase ->
                onProgress(downloadProgress(jobId, done, totalBytes, speedBps, phase))
            }
            onSuccess(downloadResult(itemUri.toString(), safeName, total))
        } catch (e: Exception) {
            entry.itemUri?.let { u -> try { resolver.delete(u, null, null) } catch (_: Exception) {} }
            if (entry.cancelled) onError("cancelled", null)
            else onError("download_error: ${e.message}", e)
        } finally {
            SafTransferRegistry.removeDownload(jobId, entry)
            try { entry.conn?.disconnect() } catch (_: Exception) {}
        }
    }

    fun executeSingleFileUpload(
        appCtx: Context,
        endpoint: AeroDriveService.Endpoint,
        uploadPath: String,
        uri: Uri,
        drive: String,
        parentId: String,
        jobId: String,
        chunkSize: Int,
        uploadEntry: SafTransferRegistry.ActiveUpload,
        onProgress: (JSObject) -> Unit,
        onSuccess: (JSObject) -> Unit,
        onError: (String, Exception?) -> Unit,
    ) {
        try {
            val (fileName, fileSize) = SafFolderHelper.queryMeta(appCtx, uri)
            val qs = buildSingleUploadQuery(drive, parentId, fileName, fileSize, jobId)
            val status = SafUploadRetryHelper.retryTransientHttpUpload(isCancelled = { uploadEntry.cancelled }) {
                SafFolderHelper.streamSingleMultipart(
                    context = appCtx, urlStr = "${endpoint.url}$uploadPath$qs", token = endpoint.token, uri = uri,
                    fileName = fileName, drive = drive, parentId = parentId, chunkSize = chunkSize,
                    totalBytes = fileSize.coerceAtLeast(0L),
                    isCancelled = { uploadEntry.cancelled }, onConn = { uploadEntry.conn = it },
                    onProgress = { done, total -> onProgress(fileUploadProgress(jobId, done, total, fileName)) },
                )
            }
            if (status !in 200..299) {
                onError("upload_failed_http_$status", null)
                return
            }
            if (uploadEntry.cancelled) {
                onError("cancelled", null)
                return
            }
            onSuccess(JSObject().apply { put("name", fileName); put("sizeBytes", fileSize); put("status", status) })
        } catch (e: Exception) {
            onError("upload_error: ${e.message}", e)
        } finally {
            SafTransferRegistry.removeUpload(jobId, uploadEntry)
            try { uploadEntry.conn?.disconnect() } catch (_: Exception) {}
            releasePersistableRead(appCtx, uri)
        }
    }
}
