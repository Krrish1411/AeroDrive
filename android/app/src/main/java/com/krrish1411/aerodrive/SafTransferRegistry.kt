package com.krrish1411.aerodrive

import android.net.Uri
import java.net.HttpURLConnection
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors

internal object SafTransferRegistry {
    data class ActiveDownload(
        @Volatile var conn: HttpURLConnection? = null,
        @Volatile var itemUri: Uri? = null,
        @Volatile var cancelled: Boolean = false
    )

    data class ActiveUpload(
        @Volatile var conn: HttpURLConnection? = null,
        @Volatile var cancelled: Boolean = false
    )

    val transferPool = Executors.newFixedThreadPool(3)
    val activeDownloads = ConcurrentHashMap<String, ActiveDownload>()
    val activeUploads = ConcurrentHashMap<String, ActiveUpload>()

    fun hasActiveTransfers(): Boolean = activeDownloads.isNotEmpty() || activeUploads.isNotEmpty()

    fun cancelUpload(jobId: String?): Boolean {
        val entry = jobId?.takeIf { it.isNotBlank() }?.let { activeUploads[it] } ?: return false
        entry.cancelled = true
        try { entry.conn?.disconnect() } catch (_: Exception) {}
        return true
    }

    fun cancelDownload(jobId: String?): Boolean {
        val entry = jobId?.takeIf { it.isNotBlank() }?.let { activeDownloads[it] } ?: return false
        entry.cancelled = true
        try { entry.conn?.disconnect() } catch (_: Exception) {}
        return true
    }
}
