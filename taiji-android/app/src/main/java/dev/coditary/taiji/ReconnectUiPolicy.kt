package dev.coditary.taiji

enum class ConnectionScreenState {
    CONNECTING,
    CONNECTED,
    OFFLINE,
}

enum class ReconnectTrigger {
    INITIAL_LAUNCH,
    PAIR_INTENT,
    QR_SCANNED,
    MANUAL_RETRY,
    AUTO_POLL,
    ON_RESUME,
    WS_DISCONNECT_FALLBACK,
}

/**
 * Pure state-transition logic for deciding when the UI may show the loading/connecting
 * state or restart LAN discovery, preventing flicker on the offline screen during
 * automatic background checks.
 */
object ReconnectUiPolicy {

    /**
     * Whether starting a connection probe for [trigger] while currently on [currentScreen]
     * should replace the UI with the "Verbinde…" loading state.
     *
     * Background probes (auto-poll, onResume, WebSocket disconnect fallback) and manual retries
     * from the offline screen run silently without replacing the UI with a loading screen.
     */
    fun shouldShowConnecting(
        currentScreen: ConnectionScreenState,
        trigger: ReconnectTrigger,
    ): Boolean {
        return when (trigger) {
            ReconnectTrigger.INITIAL_LAUNCH -> currentScreen != ConnectionScreenState.OFFLINE
            ReconnectTrigger.PAIR_INTENT,
            ReconnectTrigger.QR_SCANNED -> true
            ReconnectTrigger.MANUAL_RETRY,
            ReconnectTrigger.AUTO_POLL,
            ReconnectTrigger.ON_RESUME,
            ReconnectTrigger.WS_DISCONNECT_FALLBACK -> false
        }
    }

    /**
     * Whether a WebSocket state report from the WebView should schedule a disconnect fallback check.
     * Only active while the WebView is currently shown (CONNECTED); once already OFFLINE,
     * background WebView reconnect attempts must not keep re-triggering checks.
     */
    fun shouldScheduleDisconnectCheck(
        currentScreen: ConnectionScreenState,
        wsState: String,
    ): Boolean {
        if (currentScreen != ConnectionScreenState.CONNECTED) return false
        return wsState == "reconnecting" || wsState == "disconnected"
    }

    /**
     * Whether an Unreachable health result (or main-frame WebView error) should transition
     * the UI into the disconnected screen and start LAN discovery.
     * If already OFFLINE, this is a no-op so the screen and LAN status never flicker.
     */
    fun shouldTransitionToDisconnected(
        currentScreen: ConnectionScreenState,
    ): Boolean {
        return currentScreen != ConnectionScreenState.OFFLINE
    }

    /**
     * Whether a WebView "connected" event should restore the WebView immediately.
     */
    fun shouldRestoreWebViewOnWsConnected(
        currentScreen: ConnectionScreenState,
    ): Boolean {
        return currentScreen == ConnectionScreenState.OFFLINE
    }

    /**
     * Whether the WebView should clear its cache and reload because either the target server
     * changed or the server is now serving a different embedded web UI build.
     */
    fun shouldReloadWebView(
        loadedServerUrl: String,
        targetServerUrl: String,
        loadedUiBuild: String,
        serverUiBuild: String,
    ): Boolean {
        if (loadedServerUrl != targetServerUrl) return true
        val nextBuild = serverUiBuild.trim()
        if (nextBuild.isEmpty()) return false
        return loadedUiBuild.trim() != nextBuild
    }
}
