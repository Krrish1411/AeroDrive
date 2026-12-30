package com.krrish1411.aerodrive

import android.content.ContentResolver
import android.content.ContentValues
import android.net.Uri
import android.provider.MediaStore
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

object SafDownloadHelper {
    private const val MAX_RETRIES = 8

    fun downloadResumableToMediaStore(
        resolver: ContentResolver,
        itemUri: Uri,
        endpointUrl: String,
        streamPath: String,
        token: String,
        chunkSize: Int,
        isCancelled: () -> Boolean,
        onConn: (HttpURLConnection?) -> Unit,
        onProgress: (bytesDone: Long, bytesTotal: Long, speedBps: Long, phase: String) -> Unit
    ): Long {
        var totalWritten = 0L
        var expectedTotal = -1L
        var retries = 0
        val startMs = System.currentTimeMillis()
        var lastEmitMs = startMs
        val buf = ByteArray(chunkSize)

        resolver.openOutputStream(itemUri)?.use { output ->
            while (!isCancelled()) {
                var conn: HttpURLConnection? = null
                try {
                    conn = (URL("$endpointUrl$streamPath").openConnection() as HttpURLConnection).apply {
                        requestMethod = "GET"
                        setRequestProperty("Authorization", "Bearer $token")
                        if (totalWritten > 0L) {
                            setRequestProperty("Range", "bytes=$totalWritten-")
                        }
                        connectTimeout = 15_000
                        readTimeout = 0
                    }
                    onConn(conn)
                    if (isCancelled()) throw IOException("cancelled")

                    val code = conn.responseCode
                    val okCode = if (totalWritten == 0L) code == 200 else (code == 206)
                    if (!okCode) {
                        throw IOException("download_failed_http_$code")
                    }

                    if (expectedTotal <= 0L) {
                        expectedTotal = parseExpectedTotal(conn, totalWritten)
                        onProgress(totalWritten, expectedTotal.coerceAtLeast(0L), 0L, "downloading")
                    }

                    conn.inputStream.use { input ->
                        while (!isCancelled()) {
                            val n = input.read(buf)
                            if (n <= 0) break
                            output.write(buf, 0, n)
                            totalWritten += n
                            val now = System.currentTimeMillis()
                            if (now - lastEmitMs >= 150L) {
                                lastEmitMs = now
                                val speedBps = if (now > startMs) (totalWritten * 1000L) / (now - startMs) else 0L
                                onProgress(totalWritten, expectedTotal.coerceAtLeast(0L), speedBps, "downloading")
                            }
                        }
                    }

                    if (isCancelled()) throw IOException("cancelled")
                    if (expectedTotal > 0L && totalWritten < expectedTotal) {
                        throw IOException("unexpected end of stream ($totalWritten/$expectedTotal)")
                    }
                    output.flush()
                    break
                } catch (e: IOException) {
                    if (isCancelled()) throw e
                    val msg = e.message ?: ""
                    if (msg.startsWith("download_failed_http_4") || retries >= MAX_RETRIES) {
                        throw e
                    }
                    retries++
                    onProgress(totalWritten, expectedTotal.coerceAtLeast(0L), 0L, "waiting_network")
                    val waitMs = (retries * 2000L).coerceAtMost(10_000L)
                    try {
                        Thread.sleep(waitMs)
                    } catch (_: InterruptedException) {
                        throw IOException("cancelled")
                    }
                } finally {
                    onConn(null)
                    try { conn?.disconnect() } catch (_: Exception) {}
                }
            }
        } ?: throw IllegalStateException("mediastore_output_stream_null")

        if (isCancelled()) throw IOException("cancelled")
        val doneValues = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
        resolver.update(itemUri, doneValues, null, null)
        return totalWritten
    }

    private fun parseExpectedTotal(conn: HttpURLConnection, offset: Long): Long {
        val contentRange = conn.getHeaderField("Content-Range")
        if (!contentRange.isNullOrBlank()) {
            val slash = contentRange.lastIndexOf('/')
            if (slash >= 0 && slash + 1 < contentRange.length) {
                val totalStr = contentRange.substring(slash + 1).trim()
                totalStr.toLongOrNull()?.let { if (it > 0L) return it }
            }
        }
        val len = conn.contentLengthLong
        return if (len > 0L) offset + len else -1L
    }
}
