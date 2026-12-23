package dev.coditary.taiji

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ReconnectUiPolicyTest {

    @Test
    fun initialLaunchAndPairingShowConnectingScreen() {
        assertTrue(
            ReconnectUiPolicy.shouldShowConnecting(
                ConnectionScreenState.CONNECTING,
                ReconnectTrigger.INITIAL_LAUNCH,
            )
        )
        assertTrue(
            ReconnectUiPolicy.shouldShowConnecting(
                ConnectionScreenState.OFFLINE,
                ReconnectTrigger.PAIR_INTENT,
            )
        )
        assertTrue(
            ReconnectUiPolicy.shouldShowConnecting(
                ConnectionScreenState.OFFLINE,
                ReconnectTrigger.QR_SCANNED,
            )
        )
    }

    @Test
    fun backgroundChecksWhileOfflineNeverFlickerConnectingScreen() {
        assertFalse(
            ReconnectUiPolicy.shouldShowConnecting(
                ConnectionScreenState.OFFLINE,
                ReconnectTrigger.AUTO_POLL,
            )
        )
        assertFalse(
            ReconnectUiPolicy.shouldShowConnecting(
                ConnectionScreenState.OFFLINE,
                ReconnectTrigger.ON_RESUME,
            )
        )
        assertFalse(
            ReconnectUiPolicy.shouldShowConnecting(
                ConnectionScreenState.OFFLINE,
                ReconnectTrigger.WS_DISCONNECT_FALLBACK,
            )
        )
        assertFalse(
            ReconnectUiPolicy.shouldShowConnecting(
                ConnectionScreenState.OFFLINE,
                ReconnectTrigger.MANUAL_RETRY,
            )
        )
    }

    @Test
    fun disconnectFallbackCheckWhileConnectedStaysSilent() {
        assertFalse(
            ReconnectUiPolicy.shouldShowConnecting(
                ConnectionScreenState.CONNECTED,
                ReconnectTrigger.WS_DISCONNECT_FALLBACK,
            )
        )
    }

    @Test
    fun webSocketDisconnectEventsIgnoredWhenAlreadyOffline() {
        assertTrue(
            ReconnectUiPolicy.shouldScheduleDisconnectCheck(
                ConnectionScreenState.CONNECTED,
                "reconnecting",
            )
        )
        assertTrue(
            ReconnectUiPolicy.shouldScheduleDisconnectCheck(
                ConnectionScreenState.CONNECTED,
                "disconnected",
            )
        )
        assertFalse(
            ReconnectUiPolicy.shouldScheduleDisconnectCheck(
                ConnectionScreenState.OFFLINE,
                "reconnecting",
            )
        )
        assertFalse(
            ReconnectUiPolicy.shouldScheduleDisconnectCheck(
                ConnectionScreenState.OFFLINE,
                "disconnected",
            )
        )
        assertFalse(
            ReconnectUiPolicy.shouldScheduleDisconnectCheck(
                ConnectionScreenState.CONNECTING,
                "reconnecting",
            )
        )
    }

    @Test
    fun unreachableWhileAlreadyOfflineDoesNotResetOverlayOrRestartDiscovery() {
        assertTrue(ReconnectUiPolicy.shouldTransitionToDisconnected(ConnectionScreenState.CONNECTING))
        assertTrue(ReconnectUiPolicy.shouldTransitionToDisconnected(ConnectionScreenState.CONNECTED))
        assertFalse(ReconnectUiPolicy.shouldTransitionToDisconnected(ConnectionScreenState.OFFLINE))
    }

    @Test
    fun wsConnectedRestoresWebViewWhenCurrentlyOffline() {
        assertTrue(ReconnectUiPolicy.shouldRestoreWebViewOnWsConnected(ConnectionScreenState.OFFLINE))
        assertFalse(ReconnectUiPolicy.shouldRestoreWebViewOnWsConnected(ConnectionScreenState.CONNECTED))
    }

    @Test
    fun webViewReloadsWhenServerUrlOrUiBuildChanges() {
        assertTrue(
            ReconnectUiPolicy.shouldReloadWebView(
                loadedServerUrl = "",
                targetServerUrl = "http://192.168.1.10:7331",
                loadedUiBuild = "",
                serverUiBuild = "abc123def456",
            )
        )
        assertTrue(
            ReconnectUiPolicy.shouldReloadWebView(
                loadedServerUrl = "http://192.168.1.10:7331",
                targetServerUrl = "http://192.168.1.10:7331",
                loadedUiBuild = "abc123def456",
                serverUiBuild = "999888777666",
            )
        )
        assertTrue(
            ReconnectUiPolicy.shouldReloadWebView(
                loadedServerUrl = "http://192.168.1.10:7331",
                targetServerUrl = "http://192.168.1.10:7331",
                loadedUiBuild = "",
                serverUiBuild = "999888777666",
            )
        )
        assertFalse(
            ReconnectUiPolicy.shouldReloadWebView(
                loadedServerUrl = "http://192.168.1.10:7331",
                targetServerUrl = "http://192.168.1.10:7331",
                loadedUiBuild = "abc123def456",
                serverUiBuild = "abc123def456",
            )
        )
        assertFalse(
            ReconnectUiPolicy.shouldReloadWebView(
                loadedServerUrl = "http://192.168.1.10:7331",
                targetServerUrl = "http://192.168.1.10:7331",
                loadedUiBuild = "abc123def456",
                serverUiBuild = "",
            )
        )
    }
}
