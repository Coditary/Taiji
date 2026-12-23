package dev.coditary.taiji

import android.content.Context

data class SavedServer(
    val serverUrl: String,
    val token: String,
    val serverId: String,
    val serverName: String,
)

class TaijiPrefs(context: Context) {
    private val prefs = context.getSharedPreferences("taiji_connection", Context.MODE_PRIVATE)

    fun load(): SavedServer? {
        val url = prefs.getString(KEY_SERVER_URL, "")?.trim().orEmpty()
        val token = prefs.getString(KEY_TOKEN, "")?.trim().orEmpty()
        if (url.isEmpty() || token.isEmpty()) return null
        return SavedServer(
            serverUrl = url.trimEnd('/'),
            token = token,
            serverId = prefs.getString(KEY_SERVER_ID, "")?.trim().orEmpty(),
            serverName = prefs.getString(KEY_SERVER_NAME, "")?.trim().orEmpty(),
        )
    }

    fun save(server: SavedServer) {
        prefs.edit()
            .putString(KEY_SERVER_URL, server.serverUrl.trimEnd('/'))
            .putString(KEY_TOKEN, server.token.trim())
            .putString(KEY_SERVER_ID, server.serverId.trim())
            .putString(KEY_SERVER_NAME, server.serverName.trim())
            .apply()
    }

    fun updateServerUrl(serverUrl: String) {
        prefs.edit()
            .putString(KEY_SERVER_URL, serverUrl.trimEnd('/'))
            .apply()
    }

    companion object {
        private const val KEY_SERVER_URL = "server_url"
        private const val KEY_TOKEN = "token"
        private const val KEY_SERVER_ID = "server_id"
        private const val KEY_SERVER_NAME = "server_name"
    }
}
