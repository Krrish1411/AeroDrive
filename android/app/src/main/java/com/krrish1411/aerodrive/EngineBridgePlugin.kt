package com.krrish1411.aerodrive

import android.Manifest
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.view.WindowManager
import androidx.core.content.ContextCompat
import com.getcapacitor.JSObject
import com.getcapacitor.PermissionState
import com.getcapacitor.Plugin
import com.getcapacitor.PluginCall
import com.getcapacitor.PluginMethod
import com.getcapacitor.annotation.CapacitorPlugin
import com.getcapacitor.annotation.Permission
import com.getcapacitor.annotation.PermissionCallback

@CapacitorPlugin(
    name = "EngineBridge",
    permissions = [Permission(alias = "notifications", strings = [Manifest.permission.POST_NOTIFICATIONS])]
)
class EngineBridgePlugin : Plugin() {

    companion object {
        internal fun isAllowedExternalMediaPort(uriPort: Int, enginePort: Int?): Boolean =
            enginePort != null && enginePort > 0 && uriPort == enginePort

        internal fun normalizeExternalMediaMime(rawMime: String?): String {
            val trimmed = rawMime?.trim()?.lowercase() ?: ""
            return if (trimmed.startsWith("video/") || trimmed.startsWith("audio/")) trimmed else "video/*"
        }
    }

    private var fgsReceiverRegistered = false
    private val fgsReceiver = object : BroadcastReceiver() {
        override fun onReceive(ctx: Context?, intent: Intent?) {
            when (intent?.action) {
                AeroDriveService.ACTION_FGS_TIMEOUT -> {
                    val reason = AeroDriveServiceNotifications.fgsTimeoutReason(
                        intent.getStringExtra(AeroDriveService.EXTRA_TIMEOUT_REASON)
                    )
                    notifyListeners("fgsTimeout", JSObject().apply { put("reason", reason) })
                }
                AeroDriveService.ACTION_FGS_STATE_CHANGED -> {
                    val active = intent.getBooleanExtra(AeroDriveService.EXTRA_ACTIVE, false)
                    val reason = intent.getStringExtra(AeroDriveService.EXTRA_FGS_REASON)
                    notifyListeners("fgsStateChanged", JSObject().apply {
                        put("active", active)
                        if (!reason.isNullOrBlank()) put("reason", reason)
                    })
                }
                AeroDriveService.ACTION_ENGINE_EXITED -> {
                    val exitCode = intent.getIntExtra(AeroDriveService.EXTRA_EXIT_CODE, -1)
                    notifyListeners("engineExited", JSObject().apply { put("exitCode", exitCode) })
                }
            }
        }
    }

    override fun load() {
        super.load()
        if (!fgsReceiverRegistered) {
            val filter = IntentFilter().apply {
                addAction(AeroDriveService.ACTION_FGS_TIMEOUT)
                addAction(AeroDriveService.ACTION_FGS_STATE_CHANGED)
                addAction(AeroDriveService.ACTION_ENGINE_EXITED)
            }
            ContextCompat.registerReceiver(context, fgsReceiver, filter, ContextCompat.RECEIVER_NOT_EXPORTED)
            fgsReceiverRegistered = true
        }
    }

    override fun handleOnDestroy() {
        if (fgsReceiverRegistered) {
            try {
                context.unregisterReceiver(fgsReceiver)
            } catch (_: IllegalArgumentException) {
            }
            fgsReceiverRegistered = false
        }
        super.handleOnDestroy()
    }

    private fun safeStartService(intent: Intent): Boolean = try {
        context.startService(intent)
        true
    } catch (_: Exception) {
        false
    }

    @PluginMethod
    fun startEngine(call: PluginCall) {
        val intent = Intent(context, AeroDriveService::class.java).apply {
            action = AeroDriveService.ACTION_START
        }
        val started = safeStartService(intent)
        call.resolve(JSObject().apply { put("started", started) })
    }

    @PluginMethod
    fun stopEngine(call: PluginCall) {
        val intent = Intent(context, AeroDriveService::class.java).apply {
            action = AeroDriveService.ACTION_STOP
        }
        val stopped = safeStartService(intent)
        call.resolve(JSObject().apply { put("stopped", stopped) })
    }

    @PluginMethod
    fun getEngineEndpoint(call: PluginCall) {
        if (!AeroDriveService.isEngineAlive()) {
            call.reject(AeroDriveService.lastError() ?: "engine_not_ready")
            return
        }
        val endpoint = AeroDriveService.currentEndpoint()
        if (endpoint == null) {
            val err = AeroDriveService.lastError() ?: "engine_not_ready"
            call.reject(err)
            return
        }
        val ret = JSObject().apply {
            put("url", endpoint.url)
            put("port", endpoint.port)
            put("token", endpoint.token)
        }
        call.resolve(ret)
    }

    @PluginMethod
    fun setTransferActive(call: PluginCall) {
        val active = call.getBoolean("active", false) ?: false
        val intent = Intent(context, AeroDriveService::class.java).apply {
            action = AeroDriveService.ACTION_SET_ACTIVE
            putExtra(AeroDriveService.EXTRA_ACTIVE, active)
        }
        if (active) {
            try {
                ContextCompat.startForegroundService(context, intent)
                call.resolve(JSObject().apply {
                    put("active", AeroDriveService.isForegroundActive())
                    put("requested", true)
                })
            } catch (e: Exception) {
                call.resolve(JSObject().apply {
                    put("active", false)
                    put("requested", false)
                    put("reason", e.message ?: "fgs_start_blocked")
                })
            }
            return
        }
        safeStartService(intent)
        call.resolve(JSObject().apply { put("active", false) })
    }

    @PluginMethod
    fun isForegroundActive(call: PluginCall) {
        call.resolve(JSObject().apply { put("active", AeroDriveService.isForegroundActive()) })
    }

    @PluginMethod
    fun requestNotificationPermission(call: PluginCall) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
            call.resolve(JSObject().apply { put("granted", true) })
            return
        }
        val granted = ContextCompat.checkSelfPermission(
            context,
            Manifest.permission.POST_NOTIFICATIONS
        ) == PackageManager.PERMISSION_GRANTED
        if (granted) {
            call.resolve(JSObject().apply { put("granted", true) })
            return
        }
        requestPermissionForAlias("notifications", call, "onNotificationPermissionResult")
    }

    @PermissionCallback
    private fun onNotificationPermissionResult(call: PluginCall) {
        val granted = getPermissionState("notifications") == PermissionState.GRANTED
        call.resolve(JSObject().apply { put("granted", granted) })
    }

    @PluginMethod
    fun setSecureScreen(call: PluginCall) {
        val act = activity ?: run {
            call.reject("activity_unavailable")
            return
        }
        val enabled = call.getBoolean("enabled", false) ?: false
        act.runOnUiThread {
            if (enabled) {
                act.window?.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
            } else {
                act.window?.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
            }
            call.resolve(JSObject().apply { put("enabled", enabled) })
        }
    }

    @PluginMethod
    fun exitApp(call: PluginCall) {
        if (AeroDriveService.isForegroundActive() || SafTransferRegistry.hasActiveTransfers()) {
            activity?.runOnUiThread { activity?.moveTaskToBack(true) }
        } else {
            val stopIntent = Intent(context, AeroDriveService::class.java).apply {
                action = AeroDriveService.ACTION_STOP
            }
            safeStartService(stopIntent)
            activity?.runOnUiThread { activity?.finish() }
        }
        call.resolve()
    }

    @PluginMethod
    fun openNotificationChannelSettings(call: PluginCall) {
        val channelId = call.getString("channelId") ?: AeroDriveService.CHANNEL_TRANSFERS
        try {
            AeroDriveService.openNotificationChannelSettings(context, channelId)
            call.resolve()
        } catch (e: Exception) {
            call.reject("Unable to open notification settings: ${e.message}", e)
        }
    }

    @PluginMethod
    fun openExternalUrl(call: PluginCall) {
        val raw = call.getString("url")?.trim() ?: ""
        val uri = try { Uri.parse(raw) } catch (_: Exception) { null }
        val scheme = uri?.scheme?.lowercase()
        if (uri == null || scheme != "https" || uri.host.isNullOrBlank()) {
            call.reject("invalid_url")
            return
        }
        try {
            val intent = Intent(Intent.ACTION_VIEW, uri).apply {
                addCategory(Intent.CATEGORY_BROWSABLE)
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            context.startActivity(intent)
            call.resolve(JSObject().apply { put("opened", true) })
        } catch (e: Exception) {
            call.reject("open_url_failed: ${e.message}", e)
        }
    }

    @PluginMethod
    fun openExternalMedia(call: PluginCall) {
        val raw = call.getString("url")?.trim() ?: ""
        val uri = try { Uri.parse(raw) } catch (_: Exception) { null }
        val path = uri?.path ?: ""
        val expectedPort = AeroDriveService.currentEndpoint()?.port
        if (uri == null || uri.scheme != "http" || uri.host != "127.0.0.1" || !path.startsWith("/api/v1/stream/")) {
            call.reject("non_loopback_url_rejected")
            return
        }
        if (!isAllowedExternalMediaPort(uri.port, expectedPort)) {
            call.reject("loopback_port_mismatch")
            return
        }
        val mime = normalizeExternalMediaMime(call.getString("mime"))
        try {
            val intent = Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(uri, mime)
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            context.startActivity(intent)
            call.resolve(JSObject().apply { put("opened", true) })
        } catch (e: Exception) {
            call.reject("no_external_player: ${e.message}", e)
        }
    }

    @PluginMethod
    fun setSystemBarsTheme(call: PluginCall) {
        val isDark = call.getBoolean("isDark", true) ?: true
        activity?.runOnUiThread {
            (activity as? MainActivity)?.applySystemBarAppearance(isDark)
        }
        call.resolve(JSObject().apply { put("isDark", isDark) })
    }
}
