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

    private var fgsTimeoutReceiverRegistered = false
    private val fgsTimeoutReceiver = object : BroadcastReceiver() {
        override fun onReceive(ctx: Context?, intent: Intent?) {
            if (intent?.action != AeroDriveService.ACTION_FGS_TIMEOUT) return
            val reason = AeroDriveServiceNotifications.fgsTimeoutReason(
                intent.getStringExtra(AeroDriveService.EXTRA_TIMEOUT_REASON)
            )
            notifyListeners("fgsTimeout", JSObject().apply { put("reason", reason) })
        }
    }

    override fun load() {
        super.load()
        if (!fgsTimeoutReceiverRegistered) {
            val filter = IntentFilter(AeroDriveService.ACTION_FGS_TIMEOUT)
            ContextCompat.registerReceiver(context, fgsTimeoutReceiver, filter, ContextCompat.RECEIVER_NOT_EXPORTED)
            fgsTimeoutReceiverRegistered = true
        }
    }

    override fun handleOnDestroy() {
        if (fgsTimeoutReceiverRegistered) {
            try {
                context.unregisterReceiver(fgsTimeoutReceiver)
            } catch (_: IllegalArgumentException) {
            }
            fgsTimeoutReceiverRegistered = false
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
                call.resolve(JSObject().apply { put("active", true) })
            } catch (e: Exception) {
                call.resolve(JSObject().apply {
                    put("active", false)
                    put("reason", e.message ?: "fgs_start_blocked")
                })
            }
            return
        }
        safeStartService(intent)
        call.resolve(JSObject().apply { put("active", false) })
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
        val enabled = call.getBoolean("enabled", false) ?: false
        activity?.runOnUiThread {
            if (enabled) {
                activity?.window?.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
            } else {
                activity?.window?.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
            }
        }
        call.resolve(JSObject().apply { put("enabled", enabled) })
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
        if (!raw.startsWith("https://") && !raw.startsWith("http://")) {
            call.reject("invalid_url")
            return
        }
        try {
            val intent = Intent(Intent.ACTION_VIEW, Uri.parse(raw)).apply {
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
        if (uri == null || uri.scheme != "http" || uri.host != "127.0.0.1" || !path.startsWith("/api/v1/stream/")) {
            call.reject("non_loopback_url_rejected")
            return
        }
        val rawMime = call.getString("mime")?.trim() ?: ""
        val mime = if (rawMime.isNotEmpty()) rawMime else "video/*"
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
