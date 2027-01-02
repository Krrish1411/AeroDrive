package com.krrish1411.aerodrive

import android.content.ContentResolver
import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.provider.MediaStore
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.URL

object SafDownloadHelper {
    private const val MAX_RETRIES = 8
    private const val RANGE_CHUNK_BYTES = 8L * 1024L * 1024L

    fun downloadResumableToMediaStore(
        resolver: ContentResolver,
        itemUri: Uri,
        endpointUrl: String,
        streamPath: String,
        token: String,
        chunkSize: Int,
        isCancelled: () -> Boolean,
        onConn: (HttpURLConnection?) -> Unit,
        fileName: String = "",
        onBeforeFinalize: () -> Unit = {},
        onProgress: (bytesDone: Long, bytesTotal: Long, speedBps: Long, phase: String) -> Unit
    ): Long {
        if (!SafZipValidator.isSafeStreamPath(streamPath)) throw IOException("invalid_stream_path")
        val initialOut = resolver.openOutputStream(itemUri)
            ?: throw IllegalStateException("mediastore_output_stream_null")
        val total = streamResumable(
            initialOut,
            { resolver.openOutputStream(itemUri, "wt") ?: throw IllegalStateException("mediastore_reopen_null") },
            endpointUrl, streamPath, token, chunkSize, SafZipValidator.isZipFileName(fileName), isCancelled, onConn, onProgress
        )
        if (isCancelled()) throw IOException("cancelled")
        if (SafZipValidator.isZipFileName(fileName) && !SafZipValidator.validateZipMediaStore(resolver, itemUri)) {
            try { resolver.delete(itemUri, null, null) } catch (_: Exception) {}
            throw IOException("Incomplete ZIP archive")
        }
        val doneValues = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
        try {
            val updated = resolver.update(itemUri, doneValues, null, null)
            if (updated <= 0) throw IOException("mediastore_finalize_failed")
            onBeforeFinalize()
        } catch (e: Exception) {
            try { resolver.delete(itemUri, null, null) } catch (_: Exception) {}
            throw e
        }
        return total
    }

    fun resolveLegacyDownloadFile(context: Context, fileName: String): File =
        SafDownloadUtils.resolveLegacyDownloadFile(context, fileName)

    fun saveBytesToDownloads(context: Context, base64Data: String, fileName: String, mimeType: String): String =
        SafDownloadUtils.saveBytesToDownloads(context, base64Data, fileName, mimeType)

    fun downloadResumableToFile(
        targetFile: File,
        endpointUrl: String,
        streamPath: String,
        token: String,
        chunkSize: Int,
        isCancelled: () -> Boolean,
        onConn: (HttpURLConnection?) -> Unit,
        context: Context? = null,
        onProgress: (bytesDone: Long, bytesTotal: Long, speedBps: Long, phase: String) -> Unit
    ): Long {
        if (!SafZipValidator.isSafeStreamPath(streamPath)) throw IOException("invalid_stream_path")
        val total = streamResumable(
            FileOutputStream(targetFile),
            { FileOutputStream(targetFile, false) },
            endpointUrl, streamPath, token, chunkSize, SafZipValidator.isZipFileName(targetFile.name), isCancelled, onConn, onProgress
        )
        if (SafZipValidator.isZipFileName(targetFile.name) && !SafZipValidator.validateZipFile(targetFile)) {
            targetFile.delete()
            throw IOException("Incomplete ZIP archive")
        }
        if (context != null) SafZipValidator.scanLegacyDownload(context, targetFile)
        return total
    }

    private fun streamResumable(
        initialOutput: OutputStream,
        truncateAndReopen: () -> OutputStream,
        endpointUrl: String,
        streamPath: String,
        token: String,
        chunkSize: Int,
        isZip: Boolean,
        isCancelled: () -> Boolean,
        onConn: (HttpURLConnection?) -> Unit,
        onProgress: (bytesDone: Long, bytesTotal: Long, speedBps: Long, phase: String) -> Unit
    ): Long {
        var output = initialOutput
        var totalWritten = 0L
        var expectedTotal = -1L
        var retries = 0
        var fullRestarts = 0
        var rangeSupported = true
        val speedTracker = SafZipValidator.RollingSpeedTracker()
        var lastEmitMs = System.currentTimeMillis()
        val buf = ByteArray(chunkSize)

        try {
            while (!isCancelled()) {
                var conn: HttpURLConnection? = null
                var retryAfterHeader: String? = null
                try {
                    conn = (URL("$endpointUrl$streamPath").openConnection() as HttpURLConnection).apply {
                        requestMethod = "GET"
                        setRequestProperty("Authorization", "Bearer $token")
                        if (totalWritten > 0L && rangeSupported) {
                            val rangeEnd = if (expectedTotal > 0L) {
                                minOf(expectedTotal - 1L, totalWritten + RANGE_CHUNK_BYTES - 1L)
                            } else {
                                totalWritten + RANGE_CHUNK_BYTES - 1L
                            }
                            setRequestProperty("Range", "bytes=$totalWritten-$rangeEnd")
                        }
                        connectTimeout = 15_000
                        readTimeout = 60_000
                    }
                    onConn(conn)
                    if (isCancelled()) throw IOException("cancelled")

                    val code = conn.responseCode
                    retryAfterHeader = conn.getHeaderField("Retry-After")
                    if (conn.getHeaderField("Accept-Ranges")?.equals("none", ignoreCase = true) == true) rangeSupported = false
                    if (totalWritten > 0L && code == 200) {
                        if (++fullRestarts > 1) throw IOException("download_stream_not_resumable")
                        try { output.close() } catch (e: Exception) { android.util.Log.d("AeroDrive", "output close on restart failed", e) }
                        output = truncateAndReopen()
                        totalWritten = 0L
                        expectedTotal = -1L
                    }
                    val okCode = if (totalWritten == 0L) code == 200 else (code == 206)
                    if (!okCode) throw IOException("download_failed_http_$code")

                    val (chunkExpected, parsedTotal) = SafDownloadUtils.parseRangeHeaders(conn, totalWritten, code)
                    if (expectedTotal <= 0L && parsedTotal > 0L) {
                        expectedTotal = parsedTotal
                        onProgress(totalWritten, expectedTotal.coerceAtLeast(0L), 0L, "downloading")
                    } else if (code == 200 && parsedTotal <= 0L) {
                        rangeSupported = false
                    }

                    var bytesReadThisRequest = 0L
                    conn.inputStream.use { input ->
                        while (!isCancelled()) {
                            val n = input.read(buf)
                            if (n <= 0) break
                            output.write(buf, 0, n)
                            totalWritten += n
                            bytesReadThisRequest += n
                            val now = System.currentTimeMillis()
                            if (now - lastEmitMs >= 150L) {
                                lastEmitMs = now
                                onProgress(totalWritten, expectedTotal.coerceAtLeast(0L), speedTracker.sample(totalWritten, now), "downloading")
                            }
                        }
                    }

                    if (isCancelled()) throw IOException("cancelled")
                    if (code == 206 && chunkExpected > 0L && bytesReadThisRequest == chunkExpected && expectedTotal > 0L && totalWritten < expectedTotal) {
                        retries = 0
                        continue
                    }
                    if (chunkExpected > 0L && bytesReadThisRequest < chunkExpected) {
                        throw IOException("unexpected end of stream ($bytesReadThisRequest/$chunkExpected)")
                    }
                    if (expectedTotal > 0L && totalWritten < expectedTotal) {
                        throw IOException("unexpected end of stream ($totalWritten/$expectedTotal)")
                    }
                    if (SafDownloadUtils.isTruncatedUnknownSize(isZip, chunkExpected, expectedTotal)) {
                        throw IOException("download_missing_size_header")
                    }
                    output.flush()
                    break
                } catch (e: IOException) {
                    if (isCancelled()) throw e
                    val msg = e.message ?: ""
                    val httpCode = msg.substringAfter("download_failed_http_", "").toIntOrNull()
                    val nonRetryableHttp = httpCode != null && httpCode in 400..499 && !SafDownloadUtils.isRetryableDownloadHttpStatus(httpCode)
                    if (!rangeSupported && retries > 0) throw e
                    if (nonRetryableHttp || msg == "download_stream_not_resumable" || msg == "download_missing_size_header" || retries >= MAX_RETRIES) {
                        throw e
                    }
                    retries++
                    onProgress(totalWritten, expectedTotal.coerceAtLeast(0L), 0L, "waiting_network")
                    val fallbackWaitMs = (retries * 2000L).coerceAtMost(10_000L)
                    val waitMs = SafDownloadUtils.parseRetryAfterMs(retryAfterHeader, fallbackWaitMs)
                    val deadline = System.currentTimeMillis() + waitMs
                    while (System.currentTimeMillis() < deadline) {
                        if (isCancelled()) throw IOException("cancelled")
                        try { Thread.sleep(100L) } catch (_: InterruptedException) { throw IOException("cancelled") }
                    }
                } finally {
                    onConn(null)
                    try { conn?.disconnect() } catch (_: Exception) {}
                }
            }
        } finally {
            try { output.close() } catch (_: Exception) {}
        }

        if (isCancelled()) throw IOException("cancelled")
        return totalWritten
    }
}
