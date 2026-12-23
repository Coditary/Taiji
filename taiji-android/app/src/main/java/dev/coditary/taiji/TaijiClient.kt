package dev.coditary.taiji

import org.json.JSONObject
import java.io.BufferedReader
import java.io.InputStreamReader
import java.io.OutputStreamWriter
import java.net.HttpURLConnection
import java.net.URL
import java.nio.charset.StandardCharsets

sealed class HealthResult {
    data class Ok(val uiBuild: String = "") : HealthResult()
    data object Unauthorized : HealthResult()
    data class Unreachable(val reason: String) : HealthResult()
}

sealed class PairResult {
    data class Success(val server: SavedServer) : PairResult()
    data class Failure(val message: String) : PairResult()
}

object TaijiClient {
    private const val CONNECT_TIMEOUT_MS = 2500
    private const val READ_TIMEOUT_MS = 3000

    fun checkHealth(serverUrl: String, token: String): HealthResult {
        var conn: HttpURLConnection? = null
        return try {
            val url = URL("${serverUrl.trimEnd('/')}/api/v1/health")
            conn = (url.openConnection() as HttpURLConnection).apply {
                requestMethod = "GET"
                useCaches = false
                connectTimeout = CONNECT_TIMEOUT_MS
                readTimeout = READ_TIMEOUT_MS
                setRequestProperty("Authorization", "Bearer $token")
                setRequestProperty("Accept", "application/json")
                setRequestProperty("Cache-Control", "no-cache")
            }
            when (val code = conn.responseCode) {
                200 -> {
                    val body = conn.inputStream?.let {
                        BufferedReader(InputStreamReader(it, StandardCharsets.UTF_8)).use { r -> r.readText() }
                    }.orEmpty()
                    val uiBuild = try {
                        JSONObject(body).optString("ui_build", "").trim()
                    } catch (_: Exception) {
                        ""
                    }
                    HealthResult.Ok(uiBuild = uiBuild)
                }
                401, 403 -> HealthResult.Unauthorized
                else -> HealthResult.Unreachable("HTTP $code")
            }
        } catch (e: Exception) {
            HealthResult.Unreachable(e.message ?: "Nicht erreichbar")
        } finally {
            conn?.disconnect()
        }
    }

    fun pair(serverUrl: String, code: String): PairResult {
        var conn: HttpURLConnection? = null
        return try {
            val baseUrl = serverUrl.trimEnd('/')
            val url = URL("$baseUrl/api/v1/pair")
            conn = (url.openConnection() as HttpURLConnection).apply {
                requestMethod = "POST"
                doOutput = true
                connectTimeout = CONNECT_TIMEOUT_MS
                readTimeout = READ_TIMEOUT_MS
                setRequestProperty("Content-Type", "application/json; charset=utf-8")
                setRequestProperty("Accept", "application/json")
            }
            val payload = JSONObject().put("code", code).toString()
            OutputStreamWriter(conn.outputStream, StandardCharsets.UTF_8).use { writer ->
                writer.write(payload)
            }
            val status = conn.responseCode
            val stream = if (status in 200..299) conn.inputStream else conn.errorStream
            val body = stream?.let {
                BufferedReader(InputStreamReader(it, StandardCharsets.UTF_8)).use { r -> r.readText() }
            }.orEmpty()

            if (status != 200) {
                val errMsg = try {
                    JSONObject(body).optString("error", "Pairing fehlgeschlagen (HTTP $status)")
                } catch (_: Exception) {
                    "Pairing fehlgeschlagen (HTTP $status)"
                }
                return PairResult.Failure(errMsg)
            }

            val obj = JSONObject(body)
            val token = obj.optString("token", "").trim()
            if (token.isEmpty()) {
                return PairResult.Failure("Server lieferte keinen Token zurück")
            }
            PairResult.Success(
                SavedServer(
                    serverUrl = baseUrl,
                    token = token,
                    serverId = obj.optString("server_id", "").trim(),
                    serverName = obj.optString("server_name", "").trim(),
                )
            )
        } catch (e: Exception) {
            PairResult.Failure(e.message ?: "Verbindung fehlgeschlagen")
        } finally {
            conn?.disconnect()
        }
    }
}
