package dev.coditary.taiji

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AudioCapturePermissionPolicyTest {

    @Test
    fun grantsWebAudioWhenRecordPermissionAlreadyHeld() {
        assertTrue(
            AudioCapturePermissionPolicy.shouldGrantWebPermission(
                recordAudioGranted = true,
                audioCaptureRequested = true,
            )
        )
        assertTrue(
            AudioCapturePermissionPolicy.shouldGrantWebPermission(
                recordAudioGranted = true,
                audioCaptureRequested = true,
            )
        )
    }

    @Test
    fun requestsRuntimePermissionWhenWebViewAsksForMicWithoutGrant() {
        assertTrue(
            AudioCapturePermissionPolicy.shouldRequestRuntimePermission(
                recordAudioGranted = false,
                audioCaptureRequested = true,
            )
        )
        assertFalse(
            AudioCapturePermissionPolicy.shouldGrantWebPermission(
                recordAudioGranted = false,
                audioCaptureRequested = true,
            )
        )
    }

    @Test
    fun ignoresNonAudioWebPermissionRequests() {
        assertFalse(
            AudioCapturePermissionPolicy.shouldGrantWebPermission(
                recordAudioGranted = true,
                audioCaptureRequested = false,
            )
        )
        assertFalse(
            AudioCapturePermissionPolicy.shouldRequestRuntimePermission(
                recordAudioGranted = false,
                audioCaptureRequested = false,
            )
        )
        assertFalse(
            AudioCapturePermissionPolicy.shouldRequestRuntimePermission(
                recordAudioGranted = true,
                audioCaptureRequested = true,
            )
        )
    }
}
