package com.krrish1411.aerodrive

import android.app.DownloadManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Environment
import android.view.WindowManager
import com.getcapacitor.JSObject
import com.getcapacitor.Plugin
import com.getcapacitor.PluginCall
import com.getcapacitor.PluginMethod
import com.getcapacitor.annotation.CapacitorPlugin

@CapacitorPlugin(name = "EngineBridge")
class EngineBridgePlugin : Plugin() {

    @PluginMethod
    fun startEngine(call: PluginCall) {
        val intent = Intent(context, AeroDriveService::class.java).apply {
            action = AeroDriveService.ACTION_START
        }
        context.startService(intent)
        val ret = JSObject().apply {
            put("started", true)
        }
        call.resolve(ret)
    }

    @PluginMethod
    fun stopEngine(call: PluginCall) {
        val intent = Intent(context, AeroDriveService::class.java).apply {
            action = AeroDriveService.ACTION_STOP
        }
        context.startService(intent)
        val ret = JSObject().apply {
            put("stopped", true)
        }
        call.resolve(ret)
    }

    @PluginMethod
    fun getEngineEndpoint(call: PluginCall) {
        if (!AeroDriveService.isEngineAlive()) {
            val intent = Intent(context, AeroDriveService::class.java).apply {
                action = AeroDriveService.ACTION_START
            }
            context.startService(intent)
            call.reject(AeroDriveService.lastError() ?: "engine_restarting")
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
        context.startService(intent)
        call.resolve(JSObject().apply { put("active", active) })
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
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            context.startActivity(intent)
            call.resolve(JSObject().apply { put("opened", true) })
        } catch (e: Exception) {
            call.reject("open_url_failed: ${e.message}", e)
        }
    }

    @PluginMethod
    fun downloadApkUpdate(call: PluginCall) {
        val raw = call.getString("url")?.trim() ?: ""
        if (!raw.startsWith("https://")) {
            call.reject("invalid_url")
            return
        }
        val fileName = (call.getString("fileName")?.trim()).takeUnless { it.isNullOrBlank() } ?: "AeroDrive-update.apk"
        try {
            val dm = context.getSystemService(Context.DOWNLOAD_SERVICE) as DownloadManager
            val req = DownloadManager.Request(Uri.parse(raw)).apply {
                setTitle(fileName)
                setDescription("Downloading AeroDrive update")
                setMimeType("application/vnd.android.package-archive")
                setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE_NOTIFY_COMPLETED)
                setDestinationInExternalPublicDir(Environment.DIRECTORY_DOWNLOADS, fileName)
            }
            val id = dm.enqueue(req)
            call.resolve(JSObject().apply { put("enqueued", true); put("downloadId", id) })
        } catch (e: Exception) {
            call.reject("apk_download_failed: ${e.message}", e)
        }
    }
}
