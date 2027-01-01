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

    fun isSafeApiPath(path: String?): Boolean {
        if (path.isNullOrBlank()) return false
        if (!path.startsWith("/api/v1/")) return false
        if (path.contains("..") || path.contains("://")) return false
        return true
    }

    fun isZipFileName(name: String): Boolean = name.trim().lowercase().endsWith(".zip")

    fun hasZipEocdSignature(tail: ByteArray): Boolean {
        if (tail.size < 22) return false
        for (i in tail.size - 22 downTo 0) {
            if (tail[i] == 0x50.toByte() &&
                tail[i + 1] == 0x4B.toByte() &&
                tail[i + 2] == 0x05.toByte() &&
                tail[i + 3] == 0x06.toByte()
            ) {
                val commentLen = (tail[i + 20].toInt() and 0xFF) or ((tail[i + 21].toInt() and 0xFF) shl 8)
                if (i + 22 + commentLen == tail.size) return true
            }
        }
        return false
    }

    fun validateZipMediaStore(resolver: ContentResolver, uri: Uri): Boolean {
        return try {
            resolver.openFileDescriptor(uri, "r")?.use { pfd ->
                val size = pfd.statSize
                if (size < 22L) return false
                FileInputStream(pfd.fileDescriptor).use { fis ->
                    val ch = fis.channel
                    val toRead = minOf(size, MAX_EOCD_SCAN_BYTES.toLong()).toInt()
                    ch.position(size - toRead)
                    val buf = ByteArray(toRead)
                    var readTotal = 0
                    while (readTotal < toRead) {
                        val n = fis.read(buf, readTotal, toRead - readTotal)
                        if (n <= 0) break
                        readTotal += n
                    }
                    hasZipEocdSignature(if (readTotal == buf.size) buf else buf.copyOf(readTotal))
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
                hasZipEocdSignature(buf)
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
