package com.krrish1411.aerodrive

import java.io.IOException

object SafUploadRetryHelper {
    fun sanitizeMimeType(raw: String?): String {
        val cleaned = (raw ?: "")
            .replace("\r", "")
            .replace("\n", "")
            .replace("\u0000", "")
            .trim()
        return cleaned.ifEmpty { "application/octet-stream" }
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
            } catch (e: IOException) {
                val msg = (e.message ?: "").lowercase()
                if (isCancelled() || msg.contains("cancelled") || msg.contains("http_4") || attempt >= maxAttempts) {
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
                if (status in 500..599 && attempt < maxAttempts && !isCancelled()) {
                    sleepBackoff(attempt, isCancelled)
                    continue
                }
                return status
            } catch (e: IOException) {
                val msg = (e.message ?: "").lowercase()
                if (isCancelled() || msg.contains("cancelled") || msg.contains("http_4") || attempt >= maxAttempts) {
                    throw e
                }
                sleepBackoff(attempt, isCancelled)
            }
        }
    }

    private fun sleepBackoff(attempt: Int, isCancelled: () -> Boolean) {
        val waitMs = (attempt * 2000L).coerceAtMost(6000L)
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
