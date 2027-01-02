package com.krrish1411.aerodrive

import android.content.Context
import android.net.wifi.WifiManager
import android.os.Build
import android.os.PowerManager
import android.util.Log

class AeroDrivePowerLocks(private val context: Context) {
    private val lock = Any()
    private var wakeLock: PowerManager.WakeLock? = null
    private var wifiLock: WifiManager.WifiLock? = null

    fun acquire() = synchronized(lock) {
        try {
            val pm = context.getSystemService(Context.POWER_SERVICE) as? PowerManager
            if (pm != null) {
                val wl = wakeLock ?: pm.newWakeLock(
                    PowerManager.PARTIAL_WAKE_LOCK,
                    "AeroDrive::TransferWakeLock"
                ).apply { setReferenceCounted(false); wakeLock = this }
                wl.acquire(WAKE_LOCK_TIMEOUT_MS)
            }
        } catch (_: Exception) {
            // Best-effort wake lock acquisition.
        }
        try {
            val wm = context.applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager
            if (wm != null) {
                @Suppress("DEPRECATION")
                val mode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                    WifiManager.WIFI_MODE_FULL_LOW_LATENCY
                } else {
                    WifiManager.WIFI_MODE_FULL_HIGH_PERF
                }
                val wifi = wifiLock ?: wm.createWifiLock(mode, "AeroDrive::TransferWifiLock")
                    .apply { setReferenceCounted(false); wifiLock = this }
                if (!wifi.isHeld) wifi.acquire()
            }
        } catch (_: Exception) {
            // Best-effort wifi lock acquisition.
        }
    }

    fun renewIfHeld() = synchronized(lock) {
        try {
            wakeLock?.let { if (it.isHeld) it.acquire(WAKE_LOCK_TIMEOUT_MS) }
        } catch (_: Exception) {
            // Best-effort wake lock renewal.
        }
    }

    fun release() = synchronized(lock) {
        try { wakeLock?.let { if (it.isHeld) it.release() } } catch (e: Exception) { Log.d("AeroDrive", "wakeLock release failed", e) }
        try { wifiLock?.let { if (it.isHeld) it.release() } } catch (e: Exception) { Log.d("AeroDrive", "wifiLock release failed", e) }
    }

    companion object {
        private const val WAKE_LOCK_TIMEOUT_MS = 2L * 60L * 60L * 1000L
    }
}
