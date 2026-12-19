package com.krrish1411.aerodrive

import android.app.Activity
import android.content.ContentValues
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.provider.OpenableColumns
import androidx.activity.result.ActivityResult
import com.getcapacitor.JSObject
import com.getcapacitor.Plugin
import com.getcapacitor.PluginCall
import com.getcapacitor.PluginMethod
import com.getcapacitor.annotation.ActivityCallback
import com.getcapacitor.annotation.CapacitorPlugin
import java.io.DataOutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.util.UUID
import java.util.concurrent.Executors

@CapacitorPlugin(name = "SafTransfer")
class SafTransferPlugin : Plugin() {

    companion object {
        private const val CHUNK_SIZE = 512 * 1024
        private const val DEFAULT_UPLOAD_PATH = "/api/v1/transfers/upload"
    }

    private val ioPool = Executors.newCachedThreadPool()

    override fun handleOnDestroy() {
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

    @ActivityCallback
    private fun onFilePicked(call: PluginCall?, result: ActivityResult) {
        if (call == null) return
        if (result.resultCode != Activity.RESULT_OK) {
            call.reject("cancelled")
            return
        }
        val uri = result.data?.data
        if (uri == null) {
            call.reject("no_file_selected")
            return
        }
        val endpoint = AeroDriveService.currentEndpoint()
        if (endpoint == null) {
            call.reject("engine_not_ready")
            return
        }
        val drive = call.getString("drive") ?: "normal"
        val parentId = call.getString("parentId") ?: ""
        val uploadPath = call.getString("uploadPath") ?: DEFAULT_UPLOAD_PATH

        ioPool.execute {
            try {
                val (fileName, fileSize) = queryMeta(uri)
                val qs = buildString {
                    append("?drive=").append(Uri.encode(drive))
                    if (parentId.isNotEmpty()) append("&parent_id=").append(Uri.encode(parentId))
                    append("&name=").append(Uri.encode(fileName))
                    append("&size_bytes=").append(fileSize)
                }
                val status = streamUploadMultipart(
                    urlStr = "${endpoint.url}$uploadPath$qs",
                    token = endpoint.token,
                    uri = uri,
                    fileName = fileName,
                    drive = drive,
                    parentId = parentId
                )
                if (status !in 200..299) {
                    call.reject("upload_failed_http_$status")
                    return@execute
                }
                call.resolve(JSObject().apply {
                    put("name", fileName)
                    put("sizeBytes", fileSize)
                    put("status", status)
                })
            } catch (e: Exception) {
                call.reject("upload_error: ${e.message}", e)
            }
        }
    }

    @ActivityCallback
    private fun onFolderPicked(call: PluginCall?, result: ActivityResult) {
        if (call == null) return
        if (result.resultCode != Activity.RESULT_OK) {
            call.reject("cancelled")
            return
        }
        val uri = result.data?.data
        if (uri == null) {
            call.reject("no_folder_selected")
            return
        }
        try {
            val flags = result.data?.flags ?: 0
            context.contentResolver.takePersistableUriPermission(
                uri,
                flags and Intent.FLAG_GRANT_READ_URI_PERMISSION
            )
        } catch (_: Exception) {
            // Non-fatal on providers that omit persistable grants.
        }
        call.resolve(JSObject().apply {
            put("uri", uri.toString())
        })
    }

    @PluginMethod
    fun downloadToMediaStore(call: PluginCall) {
        val streamPath = call.getString("streamPath")
        val fileName = call.getString("fileName")
        val mimeType = call.getString("mimeType") ?: "application/octet-stream"
        if (streamPath.isNullOrBlank() || fileName.isNullOrBlank()) {
            call.reject("streamPath_and_fileName_required")
            return
        }
        val endpoint = AeroDriveService.currentEndpoint()
        if (endpoint == null) {
            call.reject("engine_not_ready")
            return
        }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            call.reject("mediastore_requires_android_10_plus")
            return
        }

        ioPool.execute {
            val resolver = context.contentResolver
            val values = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, fileName)
                put(MediaStore.Downloads.MIME_TYPE, mimeType)
                put(MediaStore.Downloads.RELATIVE_PATH, "${Environment.DIRECTORY_DOWNLOADS}/AeroDrive")
                put(MediaStore.Downloads.IS_PENDING, 1)
            }
            val itemUri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
            if (itemUri == null) {
                call.reject("mediastore_insert_failed")
                return@execute
            }
            var conn: HttpURLConnection? = null
            try {
                conn = (URL("${endpoint.url}$streamPath").openConnection() as HttpURLConnection).apply {
                    requestMethod = "GET"
                    setRequestProperty("Authorization", "Bearer ${endpoint.token}")
                    connectTimeout = 10_000
                    readTimeout = 30_000
                }
                if (conn.responseCode !in 200..299) {
                    resolver.delete(itemUri, null, null)
                    call.reject("download_failed_http_${conn.responseCode}")
                    return@execute
                }
                val buf = ByteArray(CHUNK_SIZE)
                var total = 0L
                conn.inputStream.use { input ->
                    resolver.openOutputStream(itemUri)?.use { output ->
                        while (true) {
                            val n = input.read(buf)
                            if (n <= 0) break
                            output.write(buf, 0, n)
                            total += n
                        }
                        output.flush()
                    } ?: throw IllegalStateException("mediastore_output_stream_null")
                }
                val doneValues = ContentValues().apply {
                    put(MediaStore.Downloads.IS_PENDING, 0)
                }
                resolver.update(itemUri, doneValues, null, null)
                call.resolve(JSObject().apply {
                    put("uri", itemUri.toString())
                    put("bytesWritten", total)
                })
            } catch (e: Exception) {
                resolver.delete(itemUri, null, null)
                call.reject("download_error: ${e.message}", e)
            } finally {
                conn?.disconnect()
            }
        }
    }

    private fun streamUploadMultipart(
        urlStr: String,
        token: String,
        uri: Uri,
        fileName: String,
        drive: String,
        parentId: String
    ): Int {
        val boundary = "----AeroDrive${UUID.randomUUID()}"
        val conn = (URL(urlStr).openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"
            doOutput = true
            setChunkedStreamingMode(CHUNK_SIZE)
            setRequestProperty("Authorization", "Bearer $token")
            setRequestProperty("Content-Type", "multipart/form-data; boundary=$boundary")
            connectTimeout = 10_000
            readTimeout = 60_000
        }
        try {
            DataOutputStream(conn.outputStream).use { out ->
                writeFormField(out, boundary, "drive", drive)
                if (parentId.isNotEmpty()) {
                    writeFormField(out, boundary, "parent_id", parentId)
                }
                out.writeBytes("--$boundary\r\n")
                out.writeBytes("Content-Disposition: form-data; name=\"file\"; filename=\"${sanitizeName(fileName)}\"\r\n")
                out.writeBytes("Content-Type: application/octet-stream\r\n\r\n")
                val buf = ByteArray(CHUNK_SIZE)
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

    private fun writeFormField(out: DataOutputStream, boundary: String, name: String, value: String) {
        out.writeBytes("--$boundary\r\n")
        out.writeBytes("Content-Disposition: form-data; name=\"$name\"\r\n\r\n")
        out.write(value.toByteArray(Charsets.UTF_8))
        out.writeBytes("\r\n")
    }

    private fun queryMeta(uri: Uri): Pair<String, Long> {
        var name = "upload.bin"
        var size = 0L
        context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                val nameIdx = c.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                val sizeIdx = c.getColumnIndex(OpenableColumns.SIZE)
                if (nameIdx >= 0 && !c.isNull(nameIdx)) name = c.getString(nameIdx)
                if (sizeIdx >= 0 && !c.isNull(sizeIdx)) size = c.getLong(sizeIdx)
            }
        }
        return name to size
    }

    private fun sanitizeName(raw: String): String = raw.replace("\"", "_").replace("\r", "").replace("\n", "")
}
