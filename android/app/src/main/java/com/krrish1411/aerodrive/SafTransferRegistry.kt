package com.krrish1411.aerodrive

import android.content.Context
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import java.net.HttpURLConnection
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

internal object SafTransferRegistry {
    class ActiveDownload(
        @Volatile var conn: HttpURLConnection? = null,
        @Volatile var itemUri: Uri? = null,
        @Volatile var cancelled: Boolean = false
    )

    class ActiveUpload(
        @Volatile var conn: HttpURLConnection? = null,
        @Volatile var cancelled: Boolean = false
    )

    private const val STALE_PENDING_AGE_SEC = 3600L
    private val hasSweptPending = AtomicBoolean(false)

    val transferPool = Executors.newFixedThreadPool(3)
    private val cancelExecutor = Executors.newSingleThreadExecutor()
    val activeDownloads = ConcurrentHashMap<String, ActiveDownload>()
    val activeUploads = ConcurrentHashMap<String, ActiveUpload>()

    fun hasActiveTransfers(): Boolean = activeDownloads.isNotEmpty() || activeUploads.isNotEmpty()

    fun tryRegisterUpload(jobId: String, entry: ActiveUpload): Boolean =
        activeUploads.putIfAbsent(jobId, entry) == null

    fun removeUpload(jobId: String, entry: ActiveUpload): Boolean =
        activeUploads.remove(jobId, entry)

    fun tryRegisterDownload(jobId: String, entry: ActiveDownload): Boolean =
        activeDownloads.putIfAbsent(jobId, entry) == null

    fun removeDownload(jobId: String, entry: ActiveDownload): Boolean =
        activeDownloads.remove(jobId, entry)

    fun cancelUpload(jobId: String?): Boolean {
        val entry = jobId?.takeIf { it.isNotBlank() }?.let { activeUploads[it] } ?: return false
        entry.cancelled = true
        val conn = entry.conn
        if (conn != null) cancelExecutor.execute { try { conn.disconnect() } catch (_: Exception) {} }
        return true
    }

    fun cancelDownload(jobId: String?): Boolean {
        val entry = jobId?.takeIf { it.isNotBlank() }?.let { activeDownloads[it] } ?: return false
        entry.cancelled = true
        val conn = entry.conn
        if (conn != null) cancelExecutor.execute { try { conn.disconnect() } catch (_: Exception) {} }
        return true
    }

    // Deletes orphaned (>1h) IS_PENDING=1 rows in Download/AeroDrive left behind by process kills.
    fun sweepStalePendingDownloads(appContext: Context) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) return
        if (!hasSweptPending.compareAndSet(false, true)) return
        transferPool.execute {
            try {
                if (activeDownloads.isNotEmpty()) {
                    hasSweptPending.set(false)
                    return@execute
                }
                val resolver = appContext.contentResolver
                val cutoffSec = (System.currentTimeMillis() / 1000L) - STALE_PENDING_AGE_SEC
                val relPath = "${Environment.DIRECTORY_DOWNLOADS}/AeroDrive/"
                val selection = "${MediaStore.Downloads.IS_PENDING} = 1 AND ${MediaStore.Downloads.RELATIVE_PATH} = ? AND ${MediaStore.Downloads.DATE_ADDED} < ?"
                val args = arrayOf(relPath, cutoffSec.toString())
                resolver.delete(MediaStore.Downloads.EXTERNAL_CONTENT_URI, selection, args)
            } catch (_: Exception) {
                hasSweptPending.set(false)
            }
        }
    }
}
