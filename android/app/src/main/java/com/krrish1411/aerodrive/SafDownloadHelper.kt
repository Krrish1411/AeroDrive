package com.krrish1411.aerodrive

import android.content.ContentResolver
import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.util.Base64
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
        if (!SafZipValidator.isSafeApiPath(streamPath)) throw IOException("invalid_stream_path")
        val initialOut = resolver.openOutputStream(itemUri)
            ?: throw IllegalStateException("mediastore_output_stream_null")
        val total = streamResumable(
            initialOut,
            { resolver.openOutputStream(itemUri, "wt") ?: throw IllegalStateException("mediastore_reopen_null") },
            endpointUrl, streamPath, token, chunkSize, isCancelled, onConn, onProgress
        )
        if (isCancelled()) throw IOException("cancelled")
        if (SafZipValidator.isZipFileName(fileName) && !SafZipValidator.validateZipMediaStore(resolver, itemUri)) {
            try { resolver.delete(itemUri, null, null) } catch (_: Exception) {}
            throw IOException("Incomplete ZIP archive")
        }
        val doneValues = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
        try {
            resolver.update(itemUri, doneValues, null, null)
            onBeforeFinalize()
        } catch (e: Exception) {
            try { resolver.delete(itemUri, null, null) } catch (_: Exception) {}
            throw e
        }
        return total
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
            val dot = safeName.lastIndexOf('.')
            target = File(dir, if (dot > 0) "${safeName.substring(0, dot)}_$idx${safeName.substring(dot)}" else "${safeName}_$idx")
            idx++
        }
        return target
    }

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
        if (!SafZipValidator.isSafeApiPath(streamPath)) throw IOException("invalid_stream_path")
        val total = streamResumable(
            FileOutputStream(targetFile),
            { FileOutputStream(targetFile, false) },
            endpointUrl, streamPath, token, chunkSize, isCancelled, onConn, onProgress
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
                if (conn.getHeaderField("Accept-Ranges")?.equals("none", ignoreCase = true) == true) rangeSupported = false
                if (totalWritten > 0L && code == 200) {
                    if (++fullRestarts > 1) throw IOException("download_stream_not_resumable")
                    try { output.close() } catch (_: Exception) {}
                    output = truncateAndReopen()
                    totalWritten = 0L
                    expectedTotal = -1L
                }
                val okCode = if (totalWritten == 0L) code == 200 else (code == 206)
                if (!okCode) throw IOException("download_failed_http_$code")

                val (chunkExpected, parsedTotal) = parseRangeHeaders(conn, totalWritten)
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
                output.flush()
                break
            } catch (e: IOException) {
                if (isCancelled()) throw e
                val msg = e.message ?: ""
                if (!rangeSupported && retries > 0) throw e
                if (msg.startsWith("download_failed_http_4") || msg == "download_stream_not_resumable" || retries >= MAX_RETRIES) {
                    throw e
                }
                retries++
                onProgress(totalWritten, expectedTotal.coerceAtLeast(0L), 0L, "waiting_network")
                val waitMs = (retries * 2000L).coerceAtMost(10_000L)
                val deadline = System.currentTimeMillis() + waitMs
                while (System.currentTimeMillis() < deadline) {
                    if (isCancelled()) throw IOException("cancelled")
                    try {
                        Thread.sleep(100L)
                    } catch (_: InterruptedException) {
                        throw IOException("cancelled")
                    }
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

    private fun parseRangeHeaders(conn: HttpURLConnection, offset: Long): Pair<Long, Long> {
        var chunkExpected = -1L
        var total = -1L
        val contentRange = conn.getHeaderField("Content-Range")
        if (!contentRange.isNullOrBlank()) {
            val slash = contentRange.lastIndexOf('/')
            if (slash >= 0 && slash + 1 < contentRange.length) {
                total = contentRange.substring(slash + 1).trim().toLongOrNull() ?: -1L
            }
            val rangePart = contentRange.substringAfter("bytes ", "").substringBefore('/').trim()
            val dash = rangePart.indexOf('-')
            if (dash > 0 && dash + 1 < rangePart.length) {
                val start = rangePart.substring(0, dash).toLongOrNull()
                val end = rangePart.substring(dash + 1).toLongOrNull()
                if (start != null && end != null && end >= start) {
                    chunkExpected = end - start + 1L
                }
            }
        }
        val len = conn.contentLengthLong
        if (chunkExpected <= 0L && len > 0L) chunkExpected = len
        if (total <= 0L && len > 0L) total = offset + len
        return chunkExpected to total
    }

    fun saveBytesToDownloads(
        context: Context,
        base64Data: String,
        fileName: String,
        mimeType: String
    ): String {
        val bytes = Base64.decode(base64Data, Base64.DEFAULT)
        val safeName = SafFolderHelper.sanitizeName(fileName)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            val resolver = context.contentResolver
            val values = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, safeName)
                put(MediaStore.Downloads.MIME_TYPE, mimeType)
                put(MediaStore.Downloads.RELATIVE_PATH, "${Environment.DIRECTORY_DOWNLOADS}/AeroDrive")
                put(MediaStore.Downloads.IS_PENDING, 1)
            }
            val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
                ?: throw IllegalStateException("mediastore_insert_failed")
            try {
                resolver.openOutputStream(uri)?.use { it.write(bytes) }
                    ?: throw IllegalStateException("mediastore_open_failed")
                val done = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
                resolver.update(uri, done, null, null)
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
