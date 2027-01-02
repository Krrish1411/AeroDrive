package com.krrish1411.aerodrive

import android.app.Service
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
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
        const val ACTION_FGS_TIMEOUT = "com.krrish1411.aerodrive.FGS_TIMEOUT"
        const val ACTION_FGS_STATE_CHANGED = "com.krrish1411.aerodrive.FGS_STATE_CHANGED"
        const val ACTION_ENGINE_EXITED = "com.krrish1411.aerodrive.ENGINE_EXITED"
        const val EXTRA_ACTIVE = "extra_active"
        const val EXTRA_FGS_REASON = "fgs_reason"
        const val EXTRA_TIMEOUT_REASON = "reason"
        const val EXTRA_EXIT_CODE = "exit_code"
        private const val WAKELOCK_RENEW_INTERVAL_MS = 60L * 60L * 1000L // 1h < 2h timeout

        private val endpointRef = AtomicReference<EngineEndpoint?>(null)
        private val lastErrorRef = AtomicReference<String?>(null)
        private val processRef = AtomicReference<Process?>(null)
        val foregroundActiveRef = AtomicBoolean(false)

        fun currentEndpoint(): EngineEndpoint? = endpointRef.get()
        fun lastError(): String? = lastErrorRef.get()
        fun isEngineAlive(): Boolean = processRef.get()?.isAlive == true && endpointRef.get() != null
        fun isForegroundActive(): Boolean = foregroundActiveRef.get()

        fun openNotificationChannelSettings(context: android.content.Context, channelId: String = CHANNEL_TRANSFERS) {
            AeroDriveServiceNotifications.openChannelSettings(context, channelId)
        }
    }

    private val executor = Executors.newSingleThreadExecutor()
    private val mainHandler = Handler(Looper.getMainLooper())
    private val starting = AtomicBoolean(false)
    private val engineLifecycleLock = Any()
    @Volatile private var pendingStopThread: Thread? = null
    @Volatile private var timedOut = false
    private val powerLocks by lazy { AeroDrivePowerLocks(this) }

    private val renewWakeLockRunnable = object : Runnable {
        override fun run() {
            if (!foregroundActiveRef.get()) return
            powerLocks.renewIfHeld()
            mainHandler.postDelayed(this, WAKELOCK_RENEW_INTERVAL_MS)
        }
    }

    private val demoteRunnable = Runnable {
        mainHandler.removeCallbacks(renewWakeLockRunnable)
        if (!foregroundActiveRef.compareAndSet(true, false)) return@Runnable
        powerLocks.release()
        try { stopForeground(STOP_FOREGROUND_REMOVE) } catch (_: Exception) {}
        emitForegroundState(false, "idle")
    }

    override fun onCreate() {
        super.onCreate()
        AeroDriveServiceNotifications.ensureNotificationChannel(this)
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
        timedOut = true
        lastErrorRef.set("fgs_timeout")
        mainHandler.removeCallbacks(demoteRunnable)
        mainHandler.removeCallbacks(renewWakeLockRunnable)
        powerLocks.release()
        if (foregroundActiveRef.compareAndSet(true, false)) {
            try { stopForeground(STOP_FOREGROUND_REMOVE) } catch (_: Exception) {}
        }
        sendBroadcast(
            Intent(ACTION_FGS_TIMEOUT)
                .setPackage(packageName)
                .putExtra(EXTRA_TIMEOUT_REASON, "fgs_timeout")
        )
        AeroDriveServiceNotifications.notifyTimeoutPaused(this)
        stopEngine(block = false)
        stopSelf(startId)
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onDestroy() {
        mainHandler.removeCallbacks(demoteRunnable)
        mainHandler.removeCallbacks(renewWakeLockRunnable)
        powerLocks.release()
        stopEngine(block = !timedOut)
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
            var startedProc: Process? = null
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
                    pb.start().also { processRef.set(it); startedProc = it }
                }
                Thread({
                    val exitCode = try { proc.waitFor() } catch (_: InterruptedException) { -1 }
                    if (processRef.get() === proc) {
                        processRef.set(null)
                        endpointRef.set(null)
                        lastErrorRef.set("engine_exited_code_$exitCode")
                        mainHandler.removeCallbacks(renewWakeLockRunnable)
                        powerLocks.release()
                        if (foregroundActiveRef.compareAndSet(true, false)) {
                            try { stopForeground(STOP_FOREGROUND_REMOVE) } catch (_: Exception) {}
                        }
                        sendBroadcast(
                            Intent(ACTION_ENGINE_EXITED)
                                .setPackage(packageName)
                                .putExtra(EXTRA_EXIT_CODE, exitCode)
                        )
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
                    startedProc?.destroyForcibly()
                    if (processRef.get() === startedProc) processRef.set(null)
                }
            } catch (e: Exception) {
                lastErrorRef.set("Engine start failed: ${e.message}")
                if (endpointRef.get() == null) {
                    startedProc?.destroyForcibly()
                    if (processRef.get() === startedProc) processRef.set(null)
                }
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
            if (!foregroundActiveRef.get()) {
                val notification = AeroDriveServiceNotifications.buildTransferNotification(this)
                try {
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                        startForeground(NOTIF_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
                    } else {
                        startForeground(NOTIF_ID, notification)
                    }
                    foregroundActiveRef.set(true)
                    emitForegroundState(true, null)
                    powerLocks.acquire()
                    mainHandler.removeCallbacks(renewWakeLockRunnable)
                    mainHandler.postDelayed(renewWakeLockRunnable, WAKELOCK_RENEW_INTERVAL_MS)
                } catch (e: Exception) {
                    val reason = e.message ?: "fgs_start_blocked"
                    lastErrorRef.set("fgs_start_blocked: $reason")
                    foregroundActiveRef.set(false)
                    emitForegroundState(false, reason)
                    powerLocks.release()
                    mainHandler.removeCallbacks(renewWakeLockRunnable)
                    stopSelf()
                }
            } else {
                emitForegroundState(true, null)
                powerLocks.acquire()
            }
        } else {
            mainHandler.removeCallbacks(demoteRunnable)
            mainHandler.postDelayed(demoteRunnable, IDLE_DEMOTE_DELAY_MS)
        }
    }

    private fun emitForegroundState(active: Boolean, reason: String?) {
        sendBroadcast(Intent(ACTION_FGS_STATE_CHANGED).setPackage(packageName).apply {
            putExtra(EXTRA_ACTIVE, active)
            if (!reason.isNullOrBlank()) putExtra(EXTRA_FGS_REASON, reason)
        })
    }
}
