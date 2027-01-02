package com.krrish1411.aerodrive

import org.json.JSONObject

internal object AeroDriveServiceParser {
    private val readyUrlRegex = Regex("""url=http://127\.0\.0\.1:(\d+)""")
    private val readyTokenRegex = Regex("""token=(\S+)""")

    fun parseReadyEndpoint(line: String): EngineEndpoint? {
        val trimmed = line.trim()
        if (trimmed.startsWith("{") && trimmed.contains("\"port\"") && trimmed.contains("\"token\"")) {
            return runCatching {
                val json = JSONObject(trimmed)
                val port = json.getInt("port")
                val token = json.getString("token")
                if (port > 0 && token.isNotEmpty()) EngineEndpoint(port, token) else null
            }.getOrNull()
        }
        if (trimmed.startsWith("AERODRIVE_READY ")) {
            val urlMatch = readyUrlRegex.find(trimmed)
            val tokMatch = readyTokenRegex.find(trimmed)
            if (urlMatch != null && tokMatch != null) {
                return EngineEndpoint(urlMatch.groupValues[1].toInt(), tokMatch.groupValues[1])
            }
        }
        return null
    }
}
