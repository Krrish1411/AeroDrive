package com.krrish1411.aerodrive

import android.content.Context
import android.net.Uri
import android.provider.DocumentsContract
import org.json.JSONObject
import java.io.DataOutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.util.UUID

data class FolderFileEntry(val uri: Uri, val relativePath: String, val sizeBytes: Long, val mimeType: String)
data class FolderScanResult(val rootName: String, val entries: List<FolderFileEntry>, val dirs: List<String>, val totalBytes: Long)
typealias UploadProgressFn = (bytesDone: Long, bytesTotal: Long, partsDone: Int, partsTotal: Int, activeName: String) -> Unit

object SafFolderHelper {
    private const val STREAM_CHUNK = 64 * 1024
    private const val PROGRESS_INTERVAL_MS = 200L

    fun scanTree(context: Context, treeUri: Uri): FolderScanResult {
        val resolver = context.contentResolver
        val rootDocId = DocumentsContract.getTreeDocumentId(treeUri)
        val rootDocUri = DocumentsContract.buildDocumentUriUsingTree(treeUri, rootDocId)
        var rootName = "Folder"
        resolver.query(rootDocUri, arrayOf(DocumentsContract.Document.COLUMN_DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst() && !c.isNull(0)) rootName = c.getString(0)
        }
        val entries = mutableListOf<FolderFileEntry>()
        val dirs = mutableListOf<String>()
        var totalBytes = 0L

        fun walk(docId: String, prefix: String) {
            val childrenUri = DocumentsContract.buildChildDocumentsUriUsingTree(treeUri, docId)
            val cols = arrayOf(
                DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                DocumentsContract.Document.COLUMN_DISPLAY_NAME,
                DocumentsContract.Document.COLUMN_MIME_TYPE,
                DocumentsContract.Document.COLUMN_SIZE
            )
            resolver.query(childrenUri, cols, null, null, null)?.use { c ->
                while (c.moveToNext()) {
                    val childId = c.getString(0) ?: continue
                    val name = c.getString(1) ?: continue
                    val mime = c.getString(2) ?: "application/octet-stream"
                    val size = if (c.isNull(3)) 0L else c.getLong(3)
                    if (name == ".DS_Store" || name == "Thumbs.db") continue
                    val rel = if (prefix.isEmpty()) name else "$prefix/$name"
                    if (mime == DocumentsContract.Document.MIME_TYPE_DIR) {
                        dirs.add(rel)
                        walk(childId, rel)
                    } else {
                        entries.add(FolderFileEntry(DocumentsContract.buildDocumentUriUsingTree(treeUri, childId), rel, size, mime))
                        totalBytes += size
                    }
                }
            }
        }
        walk(rootDocId, "")
        return FolderScanResult(rootName, entries, dirs, totalBytes)
    }

    fun uploadFolderTree(
        context: Context,
        endpointUrl: String,
        token: String,
        treeUri: Uri,
        drive: String,
        parentId: String,
        mode: String,
        jobId: String,
        onProgress: UploadProgressFn? = null
    ) {
        val scan = scanTree(context, treeUri)
        val emptyDirs = scan.dirs.filter { d -> scan.entries.none { e -> e.relativePath.startsWith("$d/") } }
        if (scan.entries.isEmpty() && emptyDirs.isEmpty()) throw IllegalStateException("folder_empty")
        val effMode = if (mode == "zip" || mode == "zip_folder" || scan.entries.size > 20) "zip_folder" else "individual"
        if (effMode == "zip_folder" && (scan.entries.isNotEmpty() || emptyDirs.isNotEmpty())) {
            uploadAsZipBundle(context, endpointUrl, token, scan, emptyDirs, drive, parentId, jobId, onProgress)
        } else {
            uploadIndividually(context, endpointUrl, token, scan, drive, parentId, jobId, onProgress)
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
            connectTimeout = 10_000; readTimeout = 0
        }
        try {
            val buf = ByteArray(STREAM_CHUNK)
            var totalSent = 0L
            var lastEmit = 0L
            DataOutputStream(conn.outputStream).use { out ->
                for ((idx, entry) in scan.entries.withIndex()) {
                    val input = context.contentResolver.openInputStream(entry.uri) ?: continue
                    writeFormField(out, boundary, "rel_path", entry.relativePath)
                    val baseName = entry.relativePath.substringAfterLast('/')
                    out.writeBytes("--$boundary\r\n")
                    out.write("Content-Disposition: form-data; name=\"file\"; filename=\"${sanitizeName(baseName)}\"\r\n".toByteArray(Charsets.UTF_8))
                    out.writeBytes("Content-Type: ${entry.mimeType}\r\n\r\n")
                    input.use { stream ->
                        while (true) {
                            val n = stream.read(buf)
                            if (n <= 0) break
                            out.write(buf, 0, n)
                            totalSent += n
                            val now = System.currentTimeMillis()
                            if (onProgress != null && now - lastEmit >= PROGRESS_INTERVAL_MS) {
                                lastEmit = now
                                onProgress(totalSent, scan.totalBytes, idx, scan.entries.size, scan.rootName)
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
            onProgress?.invoke(scan.totalBytes, scan.totalBytes, scan.entries.size, scan.entries.size, scan.rootName)
            if (conn.responseCode !in 200..299) throw IllegalStateException("zip_upload_http_${conn.responseCode}")
        } finally {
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
        onProgress: UploadProgressFn?
    ) {
        val folderCache = mutableMapOf<String, String>()
        val topId = ensureFolder(endpointUrl, token, drive, rootParentId, scan.rootName) ?: rootParentId
        folderCache[""] = topId

        // Create every directory (including empty nested subfolders) before uploading files.
        for (dirRel in scan.dirs.sortedBy { it.count { ch -> ch == '/' } }) {
            val segs = dirRel.split('/').filter { it.isNotEmpty() }
            var curParent = topId
            var acc = ""
            for (seg in segs) {
                acc = if (acc.isEmpty()) seg else "$acc/$seg"
                curParent = folderCache[acc] ?: (ensureFolder(endpointUrl, token, drive, curParent, seg) ?: curParent).also { folderCache[acc] = it }
            }
        }

        var totalSent = 0L
        var lastEmit = 0L
        for ((idx, entry) in scan.entries.withIndex()) {
            val dirPart = entry.relativePath.substringBeforeLast('/', "")
            val curParent = if (dirPart.isEmpty()) topId else (folderCache[dirPart] ?: topId)
            val fileName = entry.relativePath.substringAfterLast('/')
            val jobId = "$baseJobId-$idx"
            val qs = buildString {
                append("?drive=").append(Uri.encode(drive))
                if (curParent.isNotEmpty()) append("&parent_id=").append(Uri.encode(curParent))
                append("&mode=individual&name=").append(Uri.encode(fileName))
                append("&size_bytes=").append(entry.sizeBytes)
                append("&job_id=").append(Uri.encode(jobId))
                append("&client_job_id=").append(Uri.encode(jobId))
            }
            val status = streamSingleMultipart(context, "$endpointUrl/api/v1/transfers/upload$qs", token, entry.uri, fileName, drive, curParent, STREAM_CHUNK) { n ->
                totalSent += n
                val now = System.currentTimeMillis()
                if (onProgress != null && now - lastEmit >= PROGRESS_INTERVAL_MS) {
                    lastEmit = now
                    onProgress(totalSent, scan.totalBytes, idx, scan.entries.size, fileName)
                }
            }
            if (status !in 200..299) throw IllegalStateException("file_upload_http_$status")
        }
        onProgress?.invoke(scan.totalBytes, scan.totalBytes, scan.entries.size, scan.entries.size, scan.rootName)
    }

    private fun ensureFolder(endpointUrl: String, token: String, drive: String, parentId: String, name: String): String? {
        val conn = (URL("$endpointUrl/api/v1/nodes/folder").openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"; doOutput = true
            setRequestProperty("Authorization", "Bearer $token")
            setRequestProperty("Content-Type", "application/json")
            connectTimeout = 10_000; readTimeout = 20_000
        }
        return try {
            val body = JSONObject().put("drive", drive).put("parent_id", parentId).put("name", name).toString()
            conn.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
            if (conn.responseCode in 200..299) {
                val obj = JSONObject(conn.inputStream.bufferedReader().use { it.readText() })
                (obj.optJSONObject("node")?.optString("id") ?: obj.optString("id")).ifEmpty { null }
            } else null
        } finally {
            conn.disconnect()
        }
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
        onProgress: ((bytesDone: Long, bytesTotal: Long) -> Unit)? = null,
        onChunk: ((Int) -> Unit)? = null
    ): Int {
        val boundary = "----AeroDrive${UUID.randomUUID()}"
        val conn = (URL(urlStr).openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"; doOutput = true; setChunkedStreamingMode(chunkSize)
            setRequestProperty("Authorization", "Bearer $token")
            setRequestProperty("Content-Type", "multipart/form-data; boundary=$boundary")
            connectTimeout = 10_000; readTimeout = 0
        }
        try {
            var sent = 0L
            var lastEmit = 0L
            DataOutputStream(conn.outputStream).use { out ->
                writeFormField(out, boundary, "drive", drive)
                if (parentId.isNotEmpty()) writeFormField(out, boundary, "parent_id", parentId)
                out.writeBytes("--$boundary\r\n")
                out.write("Content-Disposition: form-data; name=\"file\"; filename=\"${sanitizeName(fileName)}\"\r\n".toByteArray(Charsets.UTF_8))
                out.writeBytes("Content-Type: application/octet-stream\r\n\r\n")
                val buf = ByteArray(chunkSize)
                context.contentResolver.openInputStream(uri)?.use { input ->
                    while (true) {
                        val n = input.read(buf)
                        if (n <= 0) break
                        out.write(buf, 0, n)
                        sent += n
                        onChunk?.invoke(n)
                        val now = System.currentTimeMillis()
                        if (onProgress != null && now - lastEmit >= PROGRESS_INTERVAL_MS) {
                            lastEmit = now
                            onProgress(sent, totalBytes)
                        }
                    }
                } ?: throw IllegalStateException("content_stream_null")
                out.writeBytes("\r\n--$boundary--\r\n")
                out.flush()
            }
            onProgress?.invoke(sent, if (totalBytes > 0L) totalBytes else sent)
            return conn.responseCode
        } finally {
            conn.disconnect()
        }
    }

    fun writeFormField(out: DataOutputStream, boundary: String, name: String, value: String) {
        out.writeBytes("--$boundary\r\n")
        out.writeBytes("Content-Disposition: form-data; name=\"$name\"\r\n\r\n")
        out.write(value.toByteArray(Charsets.UTF_8))
        out.writeBytes("\r\n")
    }

    fun sanitizeName(raw: String): String = raw.replace("\"", "_").replace("\r", "").replace("\n", "")

    fun queryMeta(context: Context, uri: Uri): Pair<String, Long> {
        var name = "upload.bin"
        var size = 0L
        val cols = arrayOf(android.provider.OpenableColumns.DISPLAY_NAME, android.provider.OpenableColumns.SIZE)
        context.contentResolver.query(uri, cols, null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                val nIdx = c.getColumnIndex(android.provider.OpenableColumns.DISPLAY_NAME)
                val sIdx = c.getColumnIndex(android.provider.OpenableColumns.SIZE)
                if (nIdx >= 0 && !c.isNull(nIdx)) name = c.getString(nIdx)
                if (sIdx >= 0 && !c.isNull(sIdx)) size = c.getLong(sIdx)
            }
        }
        return name to size
    }
}
