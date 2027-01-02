package com.krrish1411.aerodrive

import android.content.Context
import android.content.Intent
import android.net.Uri
import com.getcapacitor.JSObject
import com.getcapacitor.PluginCall

internal object EngineBridgeMediaHelper {

    fun openExternalMedia(context: Context, call: PluginCall) {
        val raw = call.getString("url")?.trim() ?: ""
        val uri = try { Uri.parse(raw) } catch (_: Exception) { null }
        val path = uri?.path ?: ""
        val expectedPort = AeroDriveService.currentEndpoint()?.port
        if (uri == null || uri.scheme != "http" || uri.host != "127.0.0.1" || uri.userInfo != null || !path.startsWith("/api/v1/stream/")) {
            call.reject("non_loopback_url_rejected")
            return
        }
        if (path.split('/').any { it == ".." }) {
            call.reject("path_traversal_rejected")
            return
        }
        val queryNames = try { uri.queryParameterNames } catch (_: Exception) { emptySet() }
        if (queryNames.any { it != "ticket" }) {
            call.reject("unexpected_query_param_rejected")
            return
        }
        if (!EngineBridgePlugin.isAllowedExternalMediaPort(uri.port, expectedPort)) {
            call.reject("loopback_port_mismatch")
            return
        }
        val mime = EngineBridgePlugin.normalizeExternalMediaMime(call.getString("mime"))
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
}
