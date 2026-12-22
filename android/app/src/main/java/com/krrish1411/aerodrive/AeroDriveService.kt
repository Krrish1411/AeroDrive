package com.krrish1411.aerodrive

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.provider.Settings
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import androidx.core.app.NotificationCompat
import org.json.JSONObject
import java.io.BufferedReader
import java.io.File
import java.io.InputStreamReader
import java.security.KeyStore
import java.security.SecureRandom
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicReference
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

data class EngineEndpoint(val port: Int, val token: String) {
    val url: String get() = "http://127.0.0.1:$port"
}

class AeroDriveService : Service() {

    companion object {
        const val CHANNEL_TRANSFERS = "aerodrive_transfers"
        const val NOTIF_ID = 4101
        private const val IDLE_DEMOTE_DELAY_MS = 15_000L
        private const val KEYSTORE_ALIAS = "aerodrive_engine_storage_key_v1"
        private const val PREFS_NAME = "aerodrive_engine_prefs"
        private const val PREF_WRAPPED_KEY = "wrapped_storage_key_b64"
        private const val PREF_WRAPPED_IV = "wrapped_storage_iv_b64"

        const val ACTION_START = "com.krrish1411.aerodrive.ACTION_START"
        const val ACTION_STOP = "com.krrish1411.aerodrive.ACTION_STOP"
        const val ACTION_SET_ACTIVE = "com.krrish1411.aerodrive.ACTION_SET_ACTIVE"
        const val EXTRA_ACTIVE = "extra_active"

        private val endpointRef = AtomicReference<EngineEndpoint?>(null)
        private val lastErrorRef = AtomicReference<String?>(null)
        private val processRef = AtomicReference<Process?>(null)

        fun currentEndpoint(): EngineEndpoint? = endpointRef.get()
        fun lastError(): String? = lastErrorRef.get()
        fun isEngineAlive(): Boolean = processRef.get()?.isAlive == true && endpointRef.get() != null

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
    private var process: Process? = null
    private var isForegroundActive = false

    private val demoteRunnable = Runnable {
        if (!isForegroundActive) return@Runnable
        stopForeground(STOP_FOREGROUND_REMOVE)
        isForegroundActive = false
    }

    override fun onCreate() {
        super.onCreate()
        ensureNotificationChannel()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                stopEngine()
                stopSelf()
                return START_NOT_STICKY
            }
            ACTION_SET_ACTIVE -> {
                val active = intent.getBooleanExtra(EXTRA_ACTIVE, false)
                updateForegroundState(active)
                return START_STICKY
            }
            else -> {
                ensureEngineStarted()
                return START_STICKY
            }
        }
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onDestroy() {
        mainHandler.removeCallbacks(demoteRunnable)
        stopEngine()
        executor.shutdownNow()
        super.onDestroy()
    }

    private fun ensureEngineStarted() {
        if (process?.isAlive == true && endpointRef.get() != null) return
        executor.execute {
            if (process?.isAlive == true && endpointRef.get() != null) return@execute
            try {
                lastErrorRef.set(null)
                val binary = File(applicationInfo.nativeLibraryDir, "libaerodrive.so")
                if (!binary.exists()) {
                    lastErrorRef.set("libaerodrive.so missing at ${binary.absolutePath}")
                    return@execute
                }
                val storageKeyB64 = loadOrCreateStorageKeyB64()
                val pb = ProcessBuilder(
                    binary.absolutePath,
                    "--data-dir=${filesDir.absolutePath}",
                    "--ram-cap-mb=64",
                    "--port=0"
                ).apply {
                    directory(filesDir)
                    redirectErrorStream(true)
                    environment()["AERODRIVE_ANDROID_KEYSTORE_KEY"] = storageKeyB64
                }
                val proc = pb.start()
                process = proc
                processRef.set(proc)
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
            }
        }
    }

    private fun stopEngine() {
        endpointRef.set(null)
        processRef.set(null)
        process?.destroy()
        process = null
        if (isForegroundActive) {
            stopForeground(STOP_FOREGROUND_REMOVE)
            isForegroundActive = false
        }
    }

    private fun updateForegroundState(active: Boolean) {
        if (active) {
            mainHandler.removeCallbacks(demoteRunnable)
            if (!isForegroundActive) {
                val notification = buildTransferNotification()
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                    startForeground(
                        NOTIF_ID,
                        notification,
                        ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
                    )
                } else {
                    startForeground(NOTIF_ID, notification)
                }
                isForegroundActive = true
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
        return NotificationCompat.Builder(this, CHANNEL_TRANSFERS)
            .setSmallIcon(android.R.drawable.stat_sys_upload)
            .setContentTitle("AeroDrive syncing")
            .setContentText("Active transfer in progress")
            .setOngoing(true)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .build()
    }

    private fun loadOrCreateStorageKeyB64(): String {
        val prefs = getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        val wrappedB64 = prefs.getString(PREF_WRAPPED_KEY, null)
        val ivB64 = prefs.getString(PREF_WRAPPED_IV, null)
        val masterKey = getOrCreateKeyStoreKey()

        if (wrappedB64 != null && ivB64 != null) {
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            val spec = GCMParameterSpec(128, Base64.decode(ivB64, Base64.NO_WRAP))
            cipher.init(Cipher.DECRYPT_MODE, masterKey, spec)
            val raw = cipher.doFinal(Base64.decode(wrappedB64, Base64.NO_WRAP))
            return Base64.encodeToString(raw, Base64.NO_WRAP)
        }

        val raw = ByteArray(32).also { SecureRandom().nextBytes(it) }
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, masterKey)
        val encrypted = cipher.doFinal(raw)
        prefs.edit()
            .putString(PREF_WRAPPED_KEY, Base64.encodeToString(encrypted, Base64.NO_WRAP))
            .putString(PREF_WRAPPED_IV, Base64.encodeToString(cipher.iv, Base64.NO_WRAP))
            .apply()
        return Base64.encodeToString(raw, Base64.NO_WRAP)
    }

    private fun getOrCreateKeyStoreKey(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val existing = ks.getKey(KEYSTORE_ALIAS, null) as? SecretKey
        if (existing != null) return existing
        val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        val spec = KeyGenParameterSpec.Builder(
            KEYSTORE_ALIAS,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
        )
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build()
        gen.init(spec)
        return gen.generateKey()
    }
}
