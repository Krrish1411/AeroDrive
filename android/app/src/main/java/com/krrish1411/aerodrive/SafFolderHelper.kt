package com.krrish1411.aerodrive

import android.content.Context
import android.net.Uri
import org.json.JSONObject
import java.io.DataOutputStream
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.util.UUID

object SafFolderHelper {
    private const val STREAM_CHUNK = 64 * 1024
    private const val PROGRESS_INTERVAL_MS = 200L

    fun scanTree(context: Context, treeUri: Uri): FolderScanResult = SafTreeScanner.scanTree(context, treeUri)

    fun uploadFolderTree(
        context: Context,
        endpointUrl: String,
        token: String,
        treeUri: Uri,
        drive: String,
        parentId: String,
        mode: String,
        jobId: String,
        isCancelled: () -> Boolean = { false },
        onConn: (HttpURLConnection?) -> Unit = {},
        onProgress: UploadProgressFn? = null
    ) {
        val scan = scanTree(context, treeUri)
        val emptyDirs = scan.dirs.filter { d -> scan.entries.none { e -> e.relativePath.startsWith("$d/") } }
        if (scan.entries.isEmpty() && emptyDirs.isEmpty()) throw IllegalStateException("folder_empty")
        val effMode = when {
            mode == "individual" -> "individual"
            mode == "zip" || mode == "zip_folder" -> "zip_folder"
            scan.entries.size > 20 -> "zip_folder"
            else -> "individual"
        }
        if (effMode == "zip_folder" && (scan.entries.isNotEmpty() || emptyDirs.isNotEmpty())) {
            SafUploadRetryHelper.retryTransientUpload(isCancelled = isCancelled) {
                uploadAsZipBundle(context, endpointUrl, token, scan, emptyDirs, drive, parentId, jobId, isCancelled, onConn, onProgress)
            }
        } else {
            uploadIndividually(context, endpointUrl, token, scan, drive, parentId, jobId, isCancelled, onConn, onProgress)
        }
    }

    private fun uploadAsZipBundle(
        context: Context,
        endpointUrl: String,
        token: String,
        scan: FolderScanResult,
        emptyDirs: List<String>,
        drive: String,
        parentId: String,
        jobId: String,
        isCancelled: () -> Boolean,
        onConn: (HttpURLConnection?) -> Unit,
        onProgress: UploadProgressFn?
    ) {
        val qs = buildString {
            append("?drive=").append(Uri.encode(drive))
            if (parentId.isNotEmpty()) append("&parent_id=").append(Uri.encode(parentId))
            append("&bundle_name=").append(Uri.encode(scan.rootName))
            append("&client_job_id=").append(Uri.encode(jobId))
        }
        val boundary = "----AeroDriveZip${UUID.randomUUID()}"
        val conn = (URL("$endpointUrl/api/v1/transfers/upload-zip$qs").openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"; doOutput = true; setChunkedStreamingMode(STREAM_CHUNK)
            setRequestProperty("Authorization", "Bearer $token")
            setRequestProperty("Content-Type", "multipart/form-data; boundary=$boundary")
            connectTimeout = 10_000; readTimeout = 60_000
        }
        onConn(conn)
        try {
            val buf = ByteArray(STREAM_CHUNK)
            var totalSent = 0L
            var lastEmit = 0L
            DataOutputStream(conn.outputStream).use { out ->
                for ((idx, entry) in scan.entries.withIndex()) {
                    if (isCancelled()) throw IOException("cancelled")
                    val input = context.contentResolver.openInputStream(entry.uri)
                        ?: throw IOException("unreadable_file:${entry.relativePath}")
                    writeFormField(out, boundary, "rel_path", entry.relativePath)
                    val baseName = entry.relativePath.substringAfterLast('/')
                    out.writeBytes("--$boundary\r\n")
                    out.write("Content-Disposition: form-data; name=\"file\"; filename=\"${sanitizeName(baseName)}\"\r\n".toByteArray(Charsets.UTF_8))
                    out.write("Content-Type: ${SafUploadRetryHelper.sanitizeMimeType(entry.mimeType)}\r\n\r\n".toByteArray(Charsets.UTF_8))
                    input.use { stream ->
                        while (true) {
                            if (isCancelled()) throw IOException("cancelled")
                            val n = stream.read(buf)
                            if (n <= 0) break
                            out.write(buf, 0, n)
                            totalSent += n
                            val now = System.currentTimeMillis()
                            if (onProgress != null && now - lastEmit >= PROGRESS_INTERVAL_MS) {
                                lastEmit = now
                                val capped = if (scan.totalBytes > 0L) minOf(totalSent, scan.totalBytes - 1L) else totalSent
                                onProgress(capped, scan.totalBytes, idx, scan.entries.size, scan.rootName)
                            }
                        }
                    }
                    out.writeBytes("\r\n")
                }
                for (dir in emptyDirs) {
                    writeFormField(out, boundary, "empty_dir", dir)
                }
                out.writeBytes("--$boundary--\r\n")
                out.flush()
            }
            val code = conn.responseCode
            if (code !in 200..299) {
                if (SafUploadRetryHelper.isRetryableHttpStatus(code)) throw IOException("zip_upload_http_$code")
                throw IllegalStateException("zip_upload_http_$code")
            }
            if (isCancelled()) throw IOException("cancelled")
            onProgress?.invoke(scan.totalBytes, scan.totalBytes, scan.entries.size, scan.entries.size, scan.rootName)
        } finally {
            onConn(null)
            conn.disconnect()
        }
    }

    private fun uploadIndividually(
        context: Context,
        endpointUrl: String,
        token: String,
        scan: FolderScanResult,
        drive: String,
        rootParentId: String,
        baseJobId: String,
        isCancelled: () -> Boolean,
        onConn: (HttpURLConnection?) -> Unit,
        onProgress: UploadProgressFn?
    ) {
        val folderCache = mutableMapOf<String, String>()
        val topId = SafUploadRetryHelper.retryTransientUpload(isCancelled = isCancelled) {
            SafMetaHelper.ensureFolder(endpointUrl, token, drive, rootParentId, scan.rootName, onConn)
                ?: throw IOException("create_folder_failed:${scan.rootName}")
        }
        folderCache[""] = topId

        // Create every directory (including empty nested subfolders) before uploading files.
        for (dirRel in scan.dirs.sortedBy { it.count { ch -> ch == '/' } }) {
            if (isCancelled()) throw IOException("cancelled")
            val segs = dirRel.split('/').filter { it.isNotEmpty() }
            var curParent = topId
            var acc = ""
            for (seg in segs) {
                acc = if (acc.isEmpty()) seg else "$acc/$seg"
                curParent = folderCache[acc] ?: SafUploadRetryHelper.retryTransientUpload(isCancelled = isCancelled) {
                    SafMetaHelper.ensureFolder(endpointUrl, token, drive, curParent, seg, onConn)
                        ?: throw IOException("create_folder_failed:$seg")
                }.also { folderCache[acc] = it }
            }
        }

        var totalSent = 0L
        var lastEmit = 0L
        for ((idx, entry) in scan.entries.withIndex()) {
            if (isCancelled()) throw IOException("cancelled")
            val dirPart = entry.relativePath.substringBeforeLast('/', "")
            val curParent = if (dirPart.isEmpty()) topId else (folderCache[dirPart] ?: topId)
            val fileName = entry.relativePath.substringAfterLast('/')
            val jobId = "$baseJobId-$idx"
            val qs = buildString {
                append("?drive=").append(Uri.encode(drive))
                if (curParent.isNotEmpty()) append("&parent_id=").append(Uri.encode(curParent))
                append("&mode=individual&name=").append(Uri.encode(fileName))
                if (entry.sizeBytes >= 0L) append("&size_bytes=").append(entry.sizeBytes) else append("&size_bytes=-1")
                append("&job_id=").append(Uri.encode(jobId))
                append("&client_job_id=").append(Uri.encode(jobId))
            }
            var lastFileStreamed = 0L
            val status = SafUploadRetryHelper.retryTransientHttpUpload(isCancelled = isCancelled) {
                lastFileStreamed = 0L
                streamSingleMultipart(
                    context, "$endpointUrl/api/v1/transfers/upload$qs", token, entry.uri, fileName, drive, curParent,
                    STREAM_CHUNK, totalBytes = entry.sizeBytes.coerceAtLeast(0L), mimeType = entry.mimeType,
                    isCancelled = isCancelled, onConn = onConn,
                    onProgress = { fileDone, _ ->
                        val now = System.currentTimeMillis()
                        if (onProgress != null && now - lastEmit >= PROGRESS_INTERVAL_MS) {
                            lastEmit = now
                            val capped = if (scan.totalBytes > 0L) minOf(totalSent + fileDone, scan.totalBytes - 1L) else totalSent + fileDone
                            onProgress(capped, scan.totalBytes, idx, scan.entries.size, fileName)
                        }
                    },
                    onChunk = { n -> lastFileStreamed += n }
                )
            }
            if (status !in 200..299) throw IllegalStateException("file_upload_http_$status")
            totalSent += if (lastFileStreamed > 0L) lastFileStreamed else entry.sizeBytes.coerceAtLeast(0L)
        }
        if (isCancelled()) throw IOException("cancelled")
        onProgress?.invoke(scan.totalBytes, scan.totalBytes, scan.entries.size, scan.entries.size, scan.rootName)
    }

    fun streamSingleMultipart(
        context: Context,
        urlStr: String,
        token: String,
        uri: Uri,
        fileName: String,
        drive: String,
        parentId: String,
        chunkSize: Int,
        totalBytes: Long = 0L,
        mimeType: String = "application/octet-stream",
        isCancelled: () -> Boolean = { false },
        onConn: (HttpURLConnection?) -> Unit = {},
        onProgress: ((bytesDone: Long, bytesTotal: Long) -> Unit)? = null,
        onChunk: ((Int) -> Unit)? = null
    ): Int {
        val boundary = "----AeroDrive${UUID.randomUUID()}"
        val conn = (URL(urlStr).openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"; doOutput = true; setChunkedStreamingMode(chunkSize)
            setRequestProperty("Authorization", "Bearer $token")
            setRequestProperty("Content-Type", "multipart/form-data; boundary=$boundary")
            connectTimeout = 10_000; readTimeout = 60_000
        }
        onConn(conn)
        try {
            var sent = 0L
            var lastEmit = 0L
            DataOutputStream(conn.outputStream).use { out ->
                writeFormField(out, boundary, "drive", drive)
                if (parentId.isNotEmpty()) writeFormField(out, boundary, "parent_id", parentId)
                out.writeBytes("--$boundary\r\n")
                out.write("Content-Disposition: form-data; name=\"file\"; filename=\"${sanitizeName(fileName)}\"\r\n".toByteArray(Charsets.UTF_8))
                out.writeBytes("Content-Type: ${SafUploadRetryHelper.sanitizeMimeType(mimeType)}\r\n\r\n")
                val buf = ByteArray(chunkSize)
                context.contentResolver.openInputStream(uri)?.use { input ->
                    while (true) {
                        if (isCancelled()) throw IOException("cancelled")
                        val n = input.read(buf)
                        if (n <= 0) break
                        out.write(buf, 0, n)
                        sent += n
                        onChunk?.invoke(n)
                        val now = System.currentTimeMillis()
                        if (onProgress != null && now - lastEmit >= PROGRESS_INTERVAL_MS) {
                            lastEmit = now
                            val capped = if (totalBytes > 0L) minOf(sent, totalBytes - 1L) else sent
                            onProgress(capped, totalBytes)
                        }
                    }
                } ?: throw IllegalStateException("content_stream_null")
                out.writeBytes("\r\n--$boundary--\r\n")
                out.flush()
            }
            val code = conn.responseCode
            if (code in 200..299) onProgress?.invoke(sent, if (totalBytes > 0L) totalBytes else sent)
            return code
        } finally {
            onConn(null)
            conn.disconnect()
        }
    }

    fun writeFormField(out: DataOutputStream, boundary: String, name: String, value: String) =
        SafMetaHelper.writeFormField(out, boundary, name, value)

    private val RESERVED_WIN_NAMES = setOf(
        "CON", "PRN", "AUX", "NUL",
        "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
        "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9"
    )

    fun sanitizeName(raw: String): String {
        val sb = StringBuilder(raw.length)
        for (ch in raw) {
            when {
                ch.code in 0x00..0x1F || ch.code == 0x7F -> {}
                ch == '/' || ch == '\\' || ch == '"' || ch == '<' || ch == '>' || ch == ':' || ch == '|' || ch == '?' || ch == '*' -> sb.append('_')
                else -> sb.append(ch)
            }
        }
        var cleaned = sb.toString().trim().trimEnd('.', ' ')
        if (cleaned.isEmpty() || cleaned == "." || cleaned == "..") return "file"
        val stem = cleaned.substringBefore('.').uppercase()
        if (stem in RESERVED_WIN_NAMES) cleaned = "_$cleaned"
        val dot = cleaned.lastIndexOf('.')
        return if (dot > 0 && dot < cleaned.length - 1) {
            val ext = cleaned.substring(dot)
            val extBytes = ext.toByteArray(Charsets.UTF_8).size
            if (extBytes < 200) {
                SafDownloadUtils.truncateUtf8(cleaned.substring(0, dot), 220 - extBytes) + ext
            } else {
                SafDownloadUtils.truncateUtf8(cleaned, 220)
            }
        } else {
            SafDownloadUtils.truncateUtf8(cleaned, 220)
        }
    }

    fun queryMeta(context: Context, uri: Uri): Pair<String, Long> = SafMetaHelper.queryMeta(context, uri)
}
