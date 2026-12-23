package dev.coditary.taiji

import java.net.URI
import java.net.URLDecoder
import java.nio.charset.StandardCharsets

data class ParsedPairLink(
    val serverUrl: String,
    val code: String,
)

/**
 * Parses Taiji LAN pairing URLs from QR codes or Android intents:
 * - http://192.168.1.10:7331/pair?code=ABCDEF123456
 * - http://192.168.1.10:7331/?code=ABCDEF123456
 * - taiji://192.168.1.10:7331/pair?code=ABCDEF123456
 * - https://myhost.ts.net/pair?code=ABCDEF123456
 */
object PairLinkParser {
    fun parse(raw: String?): ParsedPairLink? {
        val text = raw?.trim().orEmpty()
        if (text.isEmpty()) return null
        val uri = try {
            URI(text)
        } catch (_: Exception) {
            return null
        }

        val scheme = uri.scheme?.lowercase() ?: return null
        val httpScheme = when (scheme) {
            "http", "https" -> scheme
            "taiji" -> "http"
            else -> return null
        }

        val host = uri.host?.trim().orEmpty()
        if (host.isEmpty()) return null

        val portPart = if (uri.port > 0) ":${uri.port}" else ""
        val serverUrl = "$httpScheme://$host$portPart"
        val code = queryParam(uri.rawQuery, "code")
        return ParsedPairLink(serverUrl = serverUrl, code = code)
    }

    private fun queryParam(rawQuery: String?, key: String): String {
        if (rawQuery.isNullOrBlank()) return ""
        for (part in rawQuery.split('&')) {
            val idx = part.indexOf('=')
            val k = if (idx >= 0) part.substring(0, idx) else part
            if (decode(k) == key) {
                val v = if (idx >= 0) part.substring(idx + 1) else ""
                return decode(v).trim()
            }
        }
        return ""
    }

    private fun decode(s: String): String =
        try {
            URLDecoder.decode(s, StandardCharsets.UTF_8.name())
        } catch (_: Exception) {
            s
        }
}
