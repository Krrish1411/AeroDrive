package com.krrish1411.aerodrive

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.view.WindowManager
import androidx.core.app.ActivityCompat
import androidx.core.content.ContextCompat
import com.getcapacitor.JSObject
import com.getcapacitor.Plugin
import com.getcapacitor.PluginCall
import com.getcapacitor.PluginMethod
import com.getcapacitor.annotation.CapacitorPlugin

@CapacitorPlugin(name = "EngineBridge")
class EngineBridgePlugin : Plugin() {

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
        safeStartService(intent)
        call.resolve(JSObject().apply { put("active", active) })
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
        if (!granted) {
            activity?.let { act ->
                ActivityCompat.requestPermissions(act, arrayOf(Manifest.permission.POST_NOTIFICATIONS), 9001)
            }
        }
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
        activity?.runOnUiThread { activity?.finish() }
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
        val mime = call.getString("mime")?.trim()?.ifEmpty { "video/*" } ?: "video/*"
        if (!raw.startsWith("http://") && !raw.startsWith("https://")) {
            call.reject("invalid_url")
            return
        }
        try {
            val intent = Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(Uri.parse(raw), mime)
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
