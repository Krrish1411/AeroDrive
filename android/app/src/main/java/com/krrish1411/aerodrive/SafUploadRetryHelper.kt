package com.krrish1411.aerodrive

import java.io.FileNotFoundException
import java.io.IOException
import kotlin.random.Random

object SafUploadRetryHelper {
    fun sanitizeMimeType(raw: String?): String {
        val cleaned = (raw ?: "")
            .replace("\r", "")
            .replace("\n", "")
            .replace("\u0000", "")
            .trim()
        return cleaned.ifEmpty { "application/octet-stream" }
    }

    fun isRetryableHttpStatus(status: Int): Boolean =
        status == 408 || status == 429 || status in 500..599

    fun isRetryableUploadException(e: IOException): Boolean {
        if (e is FileNotFoundException) return false
        val msg = (e.message ?: "").lowercase()
        if (msg.contains("cancelled")) return false
        val code = Regex("""http_([0-9]{3})""").find(msg)?.groupValues?.getOrNull(1)?.toIntOrNull()
        if (code != null && code in 400..499 && !isRetryableHttpStatus(code)) return false
        return true
    }

    internal fun computeJitteredBackoffMs(attempt: Int, jitterFactor: Double = Random.nextDouble(-0.25, 0.25)): Long {
        val base = (attempt * 2000L).coerceAtMost(6000L)
        return (base * (1.0 + jitterFactor)).toLong().coerceAtLeast(200L)
    }

    fun <T> retryTransientUpload(
        maxAttempts: Int = 3,
        isCancelled: () -> Boolean,
        block: () -> T
    ): T {
        var attempt = 0
        while (true) {
            attempt++
            try {
                return block()
            } catch (e: SecurityException) {
                throw e
            } catch (e: IOException) {
                if (isCancelled() || !isRetryableUploadException(e) || attempt >= maxAttempts) {
                    throw e
                }
                sleepBackoff(attempt, isCancelled)
            }
        }
    }

    fun retryTransientHttpUpload(
        maxAttempts: Int = 3,
        isCancelled: () -> Boolean,
        block: () -> Int
    ): Int {
        var attempt = 0
        while (true) {
            attempt++
            try {
                val status = block()
                if (isRetryableHttpStatus(status) && attempt < maxAttempts && !isCancelled()) {
                    sleepBackoff(attempt, isCancelled)
                    continue
                }
                return status
            } catch (e: SecurityException) {
                throw e
            } catch (e: IOException) {
                if (isCancelled() || !isRetryableUploadException(e) || attempt >= maxAttempts) {
                    throw e
                }
                sleepBackoff(attempt, isCancelled)
            }
        }
    }

    private fun sleepBackoff(attempt: Int, isCancelled: () -> Boolean) {
        val waitMs = computeJitteredBackoffMs(attempt)
        val deadline = System.currentTimeMillis() + waitMs
        while (System.currentTimeMillis() < deadline) {
            if (isCancelled()) throw IOException("cancelled")
            try {
                Thread.sleep(100L)
            } catch (_: InterruptedException) {
                throw IOException("cancelled")
            }
        }
    }
}
