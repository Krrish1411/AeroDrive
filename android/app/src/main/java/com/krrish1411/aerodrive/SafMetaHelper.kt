package com.krrish1411.aerodrive

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import org.json.JSONObject
import java.io.DataOutputStream
import java.net.HttpURLConnection
import java.net.URL

internal object SafMetaHelper {
    fun resolveUnknownSize(context: Context, uri: Uri, cursorSize: Long?): Long {
        if (cursorSize != null && cursorSize >= 0L) return cursorSize
        return try {
            context.contentResolver.openFileDescriptor(uri, "r")?.use { pfd ->
                val stat = pfd.statSize
                if (stat >= 0L) stat else -1L
            } ?: -1L
        } catch (_: Exception) {
            -1L
        }
    }

    fun queryMeta(context: Context, uri: Uri): Pair<String, Long> {
        var name = "upload.bin"
        var cursorSize: Long? = null
        val cols = arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE)
        context.contentResolver.query(uri, cols, null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                val nIdx = c.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                val sIdx = c.getColumnIndex(OpenableColumns.SIZE)
                if (nIdx >= 0 && !c.isNull(nIdx)) name = c.getString(nIdx)
                if (sIdx >= 0 && !c.isNull(sIdx)) cursorSize = c.getLong(sIdx)
            }
        }
        return name to resolveUnknownSize(context, uri, cursorSize)
    }

    fun ensureFolder(
        endpointUrl: String,
        token: String,
        drive: String,
        parentId: String,
        name: String,
        onConn: (HttpURLConnection?) -> Unit = {}
    ): String? {
        val conn = (URL("$endpointUrl/api/v1/nodes/folder").openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"; doOutput = true
            setRequestProperty("Authorization", "Bearer $token")
            setRequestProperty("Content-Type", "application/json")
            connectTimeout = 10_000; readTimeout = 20_000
        }
        onConn(conn)
        return try {
            val body = JSONObject().put("drive", drive).put("parent_id", parentId).put("name", name).toString()
            conn.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
            val code = conn.responseCode
            if (code in 200..299) {
                val obj = JSONObject(conn.inputStream.bufferedReader().use { it.readText() })
                (obj.optJSONObject("node")?.optString("id") ?: obj.optString("id")).ifEmpty { null }
            } else {
                throw java.io.IOException("create_folder_http_$code:$name")
            }
        } finally {
            onConn(null)
            conn.disconnect()
        }
    }

    fun writeFormField(out: DataOutputStream, boundary: String, name: String, value: String) {
        out.writeBytes("--$boundary\r\n")
        out.writeBytes("Content-Disposition: form-data; name=\"$name\"\r\n\r\n")
        out.write(value.toByteArray(Charsets.UTF_8))
        out.writeBytes("\r\n")
    }
}
