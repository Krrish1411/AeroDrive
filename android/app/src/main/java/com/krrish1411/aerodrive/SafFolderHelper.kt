package com.krrish1411.aerodrive

import android.content.Context
import android.net.Uri
import android.provider.DocumentsContract
import org.json.JSONObject
import java.io.DataOutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.util.UUID

data class FolderFileEntry(
    val uri: Uri,
    val relativePath: String,
    val sizeBytes: Long,
    val mimeType: String
)

object SafFolderHelper {
    private const val STREAM_CHUNK = 64 * 1024

    fun scanTree(context: Context, treeUri: Uri): Triple<String, List<FolderFileEntry>, Long> {
        val resolver = context.contentResolver
        val rootDocId = DocumentsContract.getTreeDocumentId(treeUri)
        val rootDocUri = DocumentsContract.buildDocumentUriUsingTree(treeUri, rootDocId)
        var rootName = "Folder"
        resolver.query(rootDocUri, arrayOf(DocumentsContract.Document.COLUMN_DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst() && !c.isNull(0)) rootName = c.getString(0)
        }
        val entries = mutableListOf<FolderFileEntry>()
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
                        walk(childId, rel)
                    } else {
                        val fileUri = DocumentsContract.buildDocumentUriUsingTree(treeUri, childId)
                        entries.add(FolderFileEntry(fileUri, rel, size, mime))
                        totalBytes += size
                    }
                }
            }
        }
        walk(rootDocId, "")
        return Triple(rootName, entries, totalBytes)
    }

    fun uploadFolderTree(
        context: Context,
        endpointUrl: String,
        token: String,
        treeUri: Uri,
        drive: String,
        parentId: String,
        mode: String,
        jobId: String
    ) {
        val (rootName, entries, _) = scanTree(context, treeUri)
        if (entries.isEmpty()) throw IllegalStateException("folder_empty")
        val effMode = if (mode == "zip" || mode == "zip_folder" || entries.size > 20) "zip_folder" else "individual"
        if (effMode == "zip_folder") {
            uploadAsZipBundle(context, endpointUrl, token, rootName, entries, drive, parentId, jobId)
        } else {
            uploadIndividually(context, endpointUrl, token, rootName, entries, drive, parentId, jobId)
        }
    }

    private fun uploadAsZipBundle(
        context: Context,
        endpointUrl: String,
        token: String,
        bundleName: String,
        entries: List<FolderFileEntry>,
        drive: String,
        parentId: String,
        jobId: String
    ) {
        val qs = buildString {
            append("?drive=").append(Uri.encode(drive))
            if (parentId.isNotEmpty()) append("&parent_id=").append(Uri.encode(parentId))
            append("&bundle_name=").append(Uri.encode(bundleName))
            append("&client_job_id=").append(Uri.encode(jobId))
        }
        val boundary = "----AeroDriveZip${UUID.randomUUID()}"
        val conn = (URL("$endpointUrl/api/v1/transfers/upload-zip$qs").openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"
            doOutput = true
            setChunkedStreamingMode(STREAM_CHUNK)
            setRequestProperty("Authorization", "Bearer $token")
            setRequestProperty("Content-Type", "multipart/form-data; boundary=$boundary")
            connectTimeout = 10_000
            readTimeout = 300_000
        }
        try {
            val buf = ByteArray(STREAM_CHUNK)
            DataOutputStream(conn.outputStream).use { out ->
                for (entry in entries) {
                    writeFormField(out, boundary, "rel_path", entry.relativePath)
                    val baseName = entry.relativePath.substringAfterLast('/')
                    out.writeBytes("--$boundary\r\n")
                    out.writeBytes("Content-Disposition: form-data; name=\"file\"; filename=\"${sanitizeName(baseName)}\"\r\n")
                    out.writeBytes("Content-Type: ${entry.mimeType}\r\n\r\n")
                    context.contentResolver.openInputStream(entry.uri)?.use { input ->
                        while (true) {
                            val n = input.read(buf)
                            if (n <= 0) break
                            out.write(buf, 0, n)
                        }
                    } ?: continue
                    out.writeBytes("\r\n")
                }
                out.writeBytes("--$boundary--\r\n")
                out.flush()
            }
            if (conn.responseCode !in 200..299) {
                throw IllegalStateException("zip_upload_http_${conn.responseCode}")
            }
        } finally {
            conn.disconnect()
        }
    }

    private fun uploadIndividually(
        context: Context,
        endpointUrl: String,
        token: String,
        rootName: String,
        entries: List<FolderFileEntry>,
        drive: String,
        rootParentId: String,
        baseJobId: String
    ) {
        val folderCache = mutableMapOf<String, String>()
        val topId = ensureFolder(endpointUrl, token, drive, rootParentId, rootName) ?: rootParentId
        folderCache[""] = topId

        for ((idx, entry) in entries.withIndex()) {
            val dirPart = entry.relativePath.substringBeforeLast('/', "")
            var curParent = topId
            if (dirPart.isNotEmpty()) {
                var acc = ""
                for (seg in dirPart.split('/').filter { it.isNotEmpty() }) {
                    acc = if (acc.isEmpty()) seg else "$acc/$seg"
                    curParent = folderCache[acc] ?: (ensureFolder(endpointUrl, token, drive, curParent, seg) ?: curParent).also {
                        folderCache[acc] = it
                    }
                }
            }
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
            val status = streamSingleMultipart(context, "$endpointUrl/api/v1/transfers/upload$qs", token, entry.uri, fileName, drive, curParent, STREAM_CHUNK)
            if (status !in 200..299) throw IllegalStateException("file_upload_http_$status")
        }
    }

    private fun ensureFolder(endpointUrl: String, token: String, drive: String, parentId: String, name: String): String? {
        val conn = (URL("$endpointUrl/api/v1/nodes/folder").openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"
            doOutput = true
            setRequestProperty("Authorization", "Bearer $token")
            setRequestProperty("Content-Type", "application/json")
            connectTimeout = 10_000
            readTimeout = 20_000
        }
        return try {
            val body = JSONObject().put("drive", drive).put("parent_id", parentId).put("name", name).toString()
            conn.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
            if (conn.responseCode in 200..299) {
                val txt = conn.inputStream.bufferedReader().use { it.readText() }
                val obj = JSONObject(txt)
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
        chunkSize: Int
    ): Int {
        val boundary = "----AeroDrive${UUID.randomUUID()}"
        val conn = (URL(urlStr).openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"
            doOutput = true
            setChunkedStreamingMode(chunkSize)
            setRequestProperty("Authorization", "Bearer $token")
            setRequestProperty("Content-Type", "multipart/form-data; boundary=$boundary")
            connectTimeout = 10_000
            readTimeout = 60_000
        }
        try {
            DataOutputStream(conn.outputStream).use { out ->
                writeFormField(out, boundary, "drive", drive)
                if (parentId.isNotEmpty()) writeFormField(out, boundary, "parent_id", parentId)
                out.writeBytes("--$boundary\r\n")
                out.writeBytes("Content-Disposition: form-data; name=\"file\"; filename=\"${sanitizeName(fileName)}\"\r\n")
                out.writeBytes("Content-Type: application/octet-stream\r\n\r\n")
                val buf = ByteArray(chunkSize)
                context.contentResolver.openInputStream(uri)?.use { input ->
                    while (true) {
                        val n = input.read(buf)
                        if (n <= 0) break
                        out.write(buf, 0, n)
                    }
                } ?: throw IllegalStateException("content_stream_null")
                out.writeBytes("\r\n--$boundary--\r\n")
                out.flush()
            }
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
