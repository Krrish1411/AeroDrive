package com.krrish1411.aerodrive

import android.content.ContentResolver
import android.content.Context
import android.media.MediaScannerConnection
import android.net.Uri
import java.io.File
import java.io.FileInputStream
import java.io.RandomAccessFile

object SafZipValidator {
    private const val MAX_EOCD_SCAN_BYTES = 65_557 // 22-byte EOCD + max 65,535-byte comment
    private const val SPEED_WINDOW_MS = 1_500L

    private val ALLOWED_UPLOAD_PATHS = setOf("/api/v1/transfers/upload", "/api/v1/transfers/upload-zip")
    private val ALLOWED_STREAM_QUERY_KEYS = setOf("job_id", "drive", "ids", "name")
    private const val EXACT_BATCH_ZIP_PATH = "/api/v1/transfers/download-batch-zip"

    fun isSafeStreamPath(path: String?): Boolean {
        if (path.isNullOrBlank()) return false
        if (path.any { it.code < 0x20 || it.code == 0x7F }) return false
        if (path.contains("#") || path.contains("\\") || path.contains("://")) return false
        val qIdx = path.indexOf('?')
        val pathPart = if (qIdx >= 0) path.substring(0, qIdx) else path
        val queryPart = if (qIdx >= 0) path.substring(qIdx + 1) else null
        val pathAllowed =
            pathPart.startsWith("/api/v1/stream/") ||
                pathPart.startsWith("/api/v1/download/") ||
                pathPart == EXACT_BATCH_ZIP_PATH
        if (!pathAllowed) return false
        val lowerPath = pathPart.lowercase()
        if (pathPart.contains("..") || lowerPath.contains("%2e") || lowerPath.contains("%2f") || lowerPath.contains("%5c")) {
            return false
        }
        if (queryPart != null) {
            if (queryPart.contains("?")) return false
            if (queryPart.isEmpty()) return false
            for (pair in queryPart.split('&')) {
                if (pair.isEmpty()) return false
                val eqIdx = pair.indexOf('=')
                val rawKey = if (eqIdx >= 0) pair.substring(0, eqIdx) else pair
                if (rawKey !in ALLOWED_STREAM_QUERY_KEYS) return false
                val lowerPair = pair.lowercase()
                if (lowerPair.contains("%00") || lowerPair.contains("%0d") || lowerPair.contains("%0a")) return false
            }
        }
        return true
    }

    fun isSafeUploadPath(path: String?): Boolean = path != null && path in ALLOWED_UPLOAD_PATHS

    fun isSafeApiPath(path: String?): Boolean = isSafeStreamPath(path) || isSafeUploadPath(path)

    fun isZipFileName(name: String): Boolean = name.trim().lowercase().endsWith(".zip")

    private fun readU32LE(buf: ByteArray, off: Int): Long =
        (buf[off].toLong() and 0xFFL) or
            ((buf[off + 1].toLong() and 0xFFL) shl 8) or
            ((buf[off + 2].toLong() and 0xFFL) shl 16) or
            ((buf[off + 3].toLong() and 0xFFL) shl 24)

    fun hasZipEocdSignature(tail: ByteArray, fileSize: Long = tail.size.toLong()): Boolean {
        if (tail.size < 22 || fileSize < 22L) return false
        for (i in tail.size - 22 downTo 0) {
            if (tail[i] == 0x50.toByte() &&
                tail[i + 1] == 0x4B.toByte() &&
                tail[i + 2] == 0x05.toByte() &&
                tail[i + 3] == 0x06.toByte()
            ) {
                val commentLen = (tail[i + 20].toInt() and 0xFF) or ((tail[i + 21].toInt() and 0xFF) shl 8)
                if (i + 22 + commentLen != tail.size) continue
                val eocdFileOffset = fileSize - (tail.size - i)
                val cdSize = readU32LE(tail, i + 12)
                val cdOffset = readU32LE(tail, i + 16)
                // Accept ZIP64 locator immediately before EOCD.
                if (i >= 20 &&
                    tail[i - 20] == 0x50.toByte() &&
                    tail[i - 19] == 0x4B.toByte() &&
                    tail[i - 18] == 0x06.toByte() &&
                    tail[i - 17] == 0x07.toByte()
                ) return true
                if (cdSize == 0xFFFFFFFFL || cdOffset == 0xFFFFFFFFL) continue
                if (cdOffset <= eocdFileOffset && cdSize <= eocdFileOffset - cdOffset) {
                    // Reject fabricated empty 22-byte dummy EOCD unless CD offset/size match cleanly with entries > 0 or explicit empty archive header.
                    val totalEntries = (tail[i + 10].toInt() and 0xFF) or ((tail[i + 11].toInt() and 0xFF) shl 8)
                    if (totalEntries == 0 && cdSize == 0L && cdOffset == 0L && fileSize == 22L) return false
                    return true
                }
            }
        }
        return false
    }

    fun validateZipMediaStore(resolver: ContentResolver, uri: Uri): Boolean {
        return try {
            resolver.openFileDescriptor(uri, "r")?.use { pfd ->
                FileInputStream(pfd.fileDescriptor).use { fis ->
                    val ch = fis.channel
                    val size = if (pfd.statSize >= 0L) pfd.statSize else ch.size()
                    if (size < 22L) return false
                    val toRead = minOf(size, MAX_EOCD_SCAN_BYTES.toLong()).toInt()
                    ch.position(size - toRead)
                    val buf = ByteArray(toRead)
                    var readTotal = 0
                    while (readTotal < toRead) {
                        val n = fis.read(buf, readTotal, toRead - readTotal)
                        if (n <= 0) break
                        readTotal += n
                    }
                    hasZipEocdSignature(if (readTotal == buf.size) buf else buf.copyOf(readTotal), size)
                }
            } ?: false
        } catch (_: Exception) {
            false
        }
    }

    fun validateZipFile(file: File): Boolean {
        return try {
            if (!file.exists() || file.length() < 22L) return false
            RandomAccessFile(file, "r").use { raf ->
                val size = raf.length()
                val toRead = minOf(size, MAX_EOCD_SCAN_BYTES.toLong()).toInt()
                raf.seek(size - toRead)
                val buf = ByteArray(toRead)
                raf.readFully(buf)
                hasZipEocdSignature(buf, size)
            }
        } catch (_: Exception) {
            false
        }
    }

    fun scanLegacyDownload(context: Context, file: File) {
        try {
            MediaScannerConnection.scanFile(context, arrayOf(file.absolutePath), null, null)
        } catch (_: Exception) {
            // Non-fatal if media scanner is unavailable.
        }
    }

    class RollingSpeedTracker(private val windowMs: Long = SPEED_WINDOW_MS) {
        private var windowStartMs = System.currentTimeMillis()
        private var windowStartBytes = 0L
        private var lastSpeedBps = 0L

        fun reset(bytesDone: Long, nowMs: Long = System.currentTimeMillis()) {
            windowStartMs = nowMs
            windowStartBytes = bytesDone
            lastSpeedBps = 0L
        }

        fun sample(bytesDone: Long, nowMs: Long = System.currentTimeMillis()): Long {
            val elapsedMs = nowMs - windowStartMs
            if (elapsedMs >= windowMs) {
                val deltaBytes = (bytesDone - windowStartBytes).coerceAtLeast(0L)
                lastSpeedBps = if (elapsedMs > 0L) (deltaBytes * 1000L) / elapsedMs else 0L
                windowStartMs = nowMs
                windowStartBytes = bytesDone
            }
            return lastSpeedBps
        }
    }
}
