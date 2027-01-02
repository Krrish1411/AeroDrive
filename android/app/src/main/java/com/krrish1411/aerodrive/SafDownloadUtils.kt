package com.krrish1411.aerodrive

import android.content.ContentValues
import android.content.Context
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.util.Base64
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.net.HttpURLConnection

internal object SafDownloadUtils {
    private const val MAX_SAVE_BYTES_DECODED = 8 * 1024 * 1024 // 8 MiB
    private const val MAX_RETRY_AFTER_MS = 30_000L

    fun isRetryableDownloadHttpStatus(code: Int): Boolean =
        code == 408 || code == 429 || code in 500..599

    fun parseRetryAfterMs(headerVal: String?, fallbackMs: Long): Long {
        val sec = headerVal?.trim()?.toLongOrNull() ?: return fallbackMs
        val maxSec = MAX_RETRY_AFTER_MS / 1000L
        return when {
            sec >= maxSec -> MAX_RETRY_AFTER_MS
            sec > 0L -> sec * 1000L
            else -> fallbackMs
        }
    }

    fun resolveLegacyDownloadFile(@Suppress("UNUSED_PARAMETER") context: Context, fileName: String): File {
        @Suppress("DEPRECATION")
        val dir = File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS), "AeroDrive")
        if (!dir.exists() && !dir.mkdirs()) {
            throw IOException("storage_permission_denied")
        }
        val safeName = SafFolderHelper.sanitizeName(fileName)
        var target = File(dir, safeName)
        var idx = 1
        while (target.exists()) {
            val candidate = appendDuplicateSuffix(safeName, idx)
            target = File(dir, candidate)
            idx++
        }
        return target
    }

    fun appendDuplicateSuffix(safeName: String, idx: Int): String {
        val suffix = "_$idx"
        val maxTotalBytes = 220
        val dot = safeName.lastIndexOf('.')
        return if (dot > 0) {
            val ext = safeName.substring(dot)
            val extBytes = ext.toByteArray(Charsets.UTF_8).size
            if (extBytes < maxTotalBytes - suffix.length - 1) {
                val base = truncateUtf8(safeName.substring(0, dot), maxTotalBytes - suffix.length - extBytes)
                "$base$suffix$ext"
            } else {
                val base = truncateUtf8(safeName, maxTotalBytes - suffix.length)
                "$base$suffix"
            }
        } else {
            val base = truncateUtf8(safeName, maxTotalBytes - suffix.length)
            "$base$suffix"
        }
    }

    fun truncateUtf8(input: String, maxBytes: Int): String {
        if (maxBytes <= 0) return ""
        val bytes = input.toByteArray(Charsets.UTF_8)
        if (bytes.size <= maxBytes) return input
        var end = maxBytes
        while (end > 0 && (bytes[end].toInt() and 0xC0) == 0x80) end--
        return String(bytes, 0, end, Charsets.UTF_8)
    }

    fun parseRangeHeaders(conn: HttpURLConnection, offset: Long, statusCode: Int): Pair<Long, Long> {
        val contentRange = conn.getHeaderField("Content-Range")
        val len = conn.contentLengthLong
        val aeroSize = conn.getHeaderField("X-AeroDrive-Size")?.trim()?.toLongOrNull() ?: -1L
        return parseRangeHeaderValues(contentRange, len, aeroSize, offset, statusCode)
    }

    // Pure helper for JVM unit testing (M3-M26, M-H10).
    fun parseRangeHeaderValues(
        contentRange: String?,
        contentLength: Long,
        aeroSizeHeader: Long,
        offset: Long,
        statusCode: Int
    ): Pair<Long, Long> {
        var chunkExpected = -1L
        var total = if (aeroSizeHeader > 0L) aeroSizeHeader else -1L
        if (!contentRange.isNullOrBlank()) {
            val slash = contentRange.lastIndexOf('/')
            if (slash >= 0 && slash + 1 < contentRange.length) {
                val parsedTotal = contentRange.substring(slash + 1).trim().toLongOrNull()
                if (parsedTotal != null && parsedTotal > 0L) total = parsedTotal
            }
            val rangePart = contentRange.substringAfter("bytes ", "").substringBefore('/').trim()
            val dash = rangePart.indexOf('-')
            if (dash > 0 && dash + 1 < rangePart.length) {
                val start = rangePart.substring(0, dash).toLongOrNull()
                val end = rangePart.substring(dash + 1).toLongOrNull()
                if (start != null && end != null && end >= start) {
                    if (statusCode == 206 && start != offset) {
                        throw IOException("range_start_mismatch:$start!=$offset")
                    }
                    chunkExpected = end - start + 1L
                }
            }
        }
        if (chunkExpected <= 0L && contentLength > 0L) chunkExpected = contentLength
        if (total <= 0L && statusCode == 200 && contentLength > 0L) {
            total = if (contentLength <= Long.MAX_VALUE - offset) offset + contentLength else -1L
        }
        return chunkExpected to total
    }

    fun isTruncatedUnknownSize(isZip: Boolean, chunkExpected: Long, expectedTotal: Long): Boolean =
        !isZip && chunkExpected <= 0L && expectedTotal <= 0L

    fun decodeBoundedBase64(base64Data: String, maxDecodedBytes: Int = MAX_SAVE_BYTES_DECODED): ByteArray {
        val maxB64Len = ((maxDecodedBytes.toLong() + 2L) / 3L) * 4L + 1024L
        if (base64Data.length.toLong() > maxB64Len) {
            throw IOException("payload_too_large_use_download")
        }
        val bytes = try {
            Base64.decode(base64Data, Base64.DEFAULT)
        } catch (e: IllegalArgumentException) {
            throw IOException("invalid_base64_payload", e)
        }
        if (bytes.size > maxDecodedBytes) {
            throw IOException("payload_too_large_use_download")
        }
        return bytes
    }

    fun saveBytesToDownloads(
        context: Context,
        base64Data: String,
        fileName: String,
        mimeType: String
    ): String {
        val bytes = decodeBoundedBase64(base64Data)
        val safeName = SafFolderHelper.sanitizeName(fileName)
        val safeMime = SafUploadRetryHelper.sanitizeMimeType(mimeType)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            val resolver = context.contentResolver
            val values = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, safeName)
                put(MediaStore.Downloads.MIME_TYPE, safeMime)
                put(MediaStore.Downloads.RELATIVE_PATH, "${Environment.DIRECTORY_DOWNLOADS}/AeroDrive")
                put(MediaStore.Downloads.IS_PENDING, 1)
            }
            val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
                ?: throw IllegalStateException("mediastore_insert_failed")
            try {
                resolver.openOutputStream(uri)?.use { it.write(bytes) }
                    ?: throw IllegalStateException("mediastore_open_failed")
                val done = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
                val updated = resolver.update(uri, done, null, null)
                if (updated <= 0) {
                    throw IOException("mediastore_finalize_failed")
                }
            } catch (e: Exception) {
                try { resolver.delete(uri, null, null) } catch (_: Exception) {}
                throw e
            }
            return safeName
        }
        val outFile = resolveLegacyDownloadFile(context, safeName)
        try {
            FileOutputStream(outFile).use { it.write(bytes) }
            SafZipValidator.scanLegacyDownload(context, outFile)
        } catch (e: Exception) {
            outFile.delete()
            throw e
        }
        return outFile.name
    }
}
