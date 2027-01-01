package com.krrish1411.aerodrive

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.wifi.WifiManager
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.provider.Settings
import androidx.core.app.NotificationCompat
import org.json.JSONObject
import java.io.BufferedReader
import java.io.File
import java.io.InputStreamReader
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference

data class EngineEndpoint(val port: Int, val token: String) {
    val url: String get() = "http://127.0.0.1:$port"
}

class AeroDriveService : Service() {

    companion object {
        const val CHANNEL_TRANSFERS = "aerodrive_transfers"
        const val NOTIF_ID = 4101
        private const val IDLE_DEMOTE_DELAY_MS = 15_000L

        const val ACTION_START = "com.krrish1411.aerodrive.ACTION_START"
        const val ACTION_STOP = "com.krrish1411.aerodrive.ACTION_STOP"
        const val ACTION_SET_ACTIVE = "com.krrish1411.aerodrive.ACTION_SET_ACTIVE"
        const val EXTRA_ACTIVE = "extra_active"

        private val endpointRef = AtomicReference<EngineEndpoint?>(null)
        private val lastErrorRef = AtomicReference<String?>(null)
        private val processRef = AtomicReference<Process?>(null)
        val foregroundActiveRef = AtomicBoolean(false)

        fun currentEndpoint(): EngineEndpoint? = endpointRef.get()
        fun lastError(): String? = lastErrorRef.get()
        fun isEngineAlive(): Boolean = processRef.get()?.isAlive == true && endpointRef.get() != null
        fun isForegroundActive(): Boolean = foregroundActiveRef.get()

        fun openNotificationChannelSettings(context: Context, channelId: String = CHANNEL_TRANSFERS) {
            val intent = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                Intent(Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS).apply {
                    putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
                    putExtra(Settings.EXTRA_CHANNEL_ID, channelId)
                }
            } else {
                Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS).apply {
                    data = android.net.Uri.fromParts("package", context.packageName, null)
                }
            }
            intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            context.startActivity(intent)
        }
    }

    private val executor = Executors.newSingleThreadExecutor()
    private val mainHandler = Handler(Looper.getMainLooper())
    private val starting = AtomicBoolean(false)
    private val engineLifecycleLock = Any()
    @Volatile private var pendingStopThread: Thread? = null
    private val powerLocks by lazy { AeroDrivePowerLocks(this) }

    private val demoteRunnable = Runnable {
        if (!foregroundActiveRef.compareAndSet(true, false)) return@Runnable
        powerLocks.release()
        try { stopForeground(STOP_FOREGROUND_REMOVE) } catch (_: Exception) {}
    }

    override fun onCreate() {
        super.onCreate()
        ensureNotificationChannel()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent == null) {
            stopSelf()
            return START_NOT_STICKY
        }
        when (intent.action) {
            ACTION_STOP -> {
                stopEngine()
                stopSelf()
                return START_NOT_STICKY
            }
            ACTION_SET_ACTIVE -> {
                val active = intent.getBooleanExtra(EXTRA_ACTIVE, false)
                updateForegroundState(active)
                return START_NOT_STICKY
            }
            else -> {
                ensureEngineStarted()
                return START_NOT_STICKY
            }
        }
    }

    override fun onTimeout(startId: Int, fgsType: Int) {
        lastErrorRef.set("fgs_timeout")
        powerLocks.release()
        if (foregroundActiveRef.compareAndSet(true, false)) {
            try { stopForeground(STOP_FOREGROUND_REMOVE) } catch (_: Exception) {}
        }
        sendBroadcast(Intent("com.krrish1411.aerodrive.FGS_TIMEOUT").setPackage(packageName))
        notifyTimeoutPaused()
        stopSelf(startId)
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onDestroy() {
        mainHandler.removeCallbacks(demoteRunnable)
        powerLocks.release()
        stopEngine(block = true)
        executor.shutdownNow()
        super.onDestroy()
    }

    private fun ensureEngineStarted() {
        if (isEngineAlive() || !starting.compareAndSet(false, true)) return
        executor.execute {
            if (isEngineAlive()) {
                starting.set(false)
                return@execute
            }
            try {
                lastErrorRef.set(null)
                val binary = File(applicationInfo.nativeLibraryDir, "libaerodrive.so")
                if (!binary.exists()) {
                    lastErrorRef.set("libaerodrive.so missing at ${binary.absolutePath}")
                    return@execute
                }
                val storageKeyB64 = AeroDriveStorageKey.loadOrCreateStorageKeyB64(this)
                val pb = ProcessBuilder(
                    binary.absolutePath,
                    "--data-dir=${filesDir.absolutePath}",
                    "--port=0"
                ).apply {
                    directory(filesDir)
                    redirectErrorStream(true)
                    environment()["AERODRIVE_ANDROID_KEYSTORE_KEY"] = storageKeyB64
                }
                val prevStop = synchronized(engineLifecycleLock) { pendingStopThread }
                if (prevStop != null && prevStop.isAlive) {
                    try { prevStop.join(19_000) } catch (_: InterruptedException) {}
                }
                val proc = synchronized(engineLifecycleLock) {
                    if (isEngineAlive()) return@execute
                    pb.start().also { processRef.set(it) }
                }
                Thread({
                    try { proc.waitFor() } catch (_: InterruptedException) {}
                    if (processRef.get() === proc) {
                        processRef.set(null)
                        endpointRef.set(null)
                    }
                }, "aerodrive-proc-watch").apply { isDaemon = true; start() }
                BufferedReader(InputStreamReader(proc.inputStream)).use { reader ->
                    var ready = false
                    while (true) {
                        val line = reader.readLine() ?: break
                        val trimmed = line.trim()
                        if (!ready) {
                            if (trimmed.startsWith("{") && trimmed.contains("\"port\"") && trimmed.contains("\"token\"")) {
                                runCatching {
                                    val json = JSONObject(trimmed)
                                    val port = json.getInt("port")
                                    val token = json.getString("token")
                                    if (port > 0 && token.isNotEmpty()) {
                                        endpointRef.set(EngineEndpoint(port, token))
                                        ready = true
                                    }
                                }
                            } else if (trimmed.startsWith("AERODRIVE_READY ")) {
                                val urlMatch = Regex("""url=http://127\.0\.0\.1:(\d+)""").find(trimmed)
                                val tokMatch = Regex("""token=(\S+)""").find(trimmed)
                                if (urlMatch != null && tokMatch != null) {
                                    endpointRef.set(EngineEndpoint(urlMatch.groupValues[1].toInt(), tokMatch.groupValues[1]))
                                    ready = true
                                }
                            }
                        }
                    }
                }
                if (endpointRef.get() == null) {
                    lastErrorRef.set("Engine exited before reporting endpoint")
                }
            } catch (e: Exception) {
                lastErrorRef.set("Engine start failed: ${e.message}")
            } finally {
                starting.set(false)
            }
        }
    }

    private fun stopEngine(block: Boolean = false) {
        endpointRef.set(null)
        powerLocks.release()
        if (foregroundActiveRef.compareAndSet(true, false)) {
            try { stopForeground(STOP_FOREGROUND_REMOVE) } catch (_: Exception) {}
        }
        val t = synchronized(engineLifecycleLock) {
            val procToStop = processRef.getAndSet(null) ?: return
            Thread({
                procToStop.destroy()
                try {
                    if (!procToStop.waitFor(18, TimeUnit.SECONDS)) procToStop.destroyForcibly()
                } catch (_: InterruptedException) { procToStop.destroyForcibly() }
            }, "aerodrive-stop").apply { isDaemon = true }.also { pendingStopThread = it }
        }
        t.start()
        if (block) {
            try { t.join(5_000) } catch (_: InterruptedException) {}
        }
    }

    private fun updateForegroundState(active: Boolean) {
        if (active) {
            mainHandler.removeCallbacks(demoteRunnable)
            powerLocks.acquire()
            if (!foregroundActiveRef.get()) {
                val notification = buildTransferNotification()
                try {
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                        startForeground(NOTIF_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
                    } else {
                        startForeground(NOTIF_ID, notification)
                    }
                    foregroundActiveRef.set(true)
                } catch (e: Exception) {
                    lastErrorRef.set("fgs_start_blocked: ${e.message}")
                    foregroundActiveRef.set(false)
                }
            }
        } else {
            mainHandler.removeCallbacks(demoteRunnable)
            mainHandler.postDelayed(demoteRunnable, IDLE_DEMOTE_DELAY_MS)
        }
    }

    private fun ensureNotificationChannel() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        if (nm.getNotificationChannel(CHANNEL_TRANSFERS) != null) return
        val channel = NotificationChannel(
            CHANNEL_TRANSFERS,
            "Transfers & Sync",
            NotificationManager.IMPORTANCE_LOW
        ).apply {
            description = "Active AeroDrive uploads, downloads, and cloud metadata sync"
        }
        nm.createNotificationChannel(channel)
    }

    private fun buildTransferNotification(): Notification {
        val launchIntent = Intent(this, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val pi = PendingIntent.getActivity(
            this,
            0,
            launchIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        return NotificationCompat.Builder(this, CHANNEL_TRANSFERS)
            .setSmallIcon(android.R.drawable.stat_sys_upload)
            .setContentTitle("AeroDrive syncing")
            .setContentText("Active transfer in progress")
            .setContentIntent(pi)
            .setProgress(0, 0, true)
            .setOngoing(true)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .build()
    }

    private fun notifyTimeoutPaused() {
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager ?: return
        val note = NotificationCompat.Builder(this, CHANNEL_TRANSFERS)
            .setSmallIcon(android.R.drawable.stat_sys_warning)
            .setContentTitle("AeroDrive background limit reached")
            .setContentText("Reopen AeroDrive to keep transfers running smoothly.")
            .setAutoCancel(true).setPriority(NotificationCompat.PRIORITY_LOW).build()
        nm.notify(NOTIF_ID + 1, note)
    }
}
