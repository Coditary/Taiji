package dev.coditary.taiji

object AudioCapturePermissionPolicy {
    fun shouldGrantWebPermission(recordAudioGranted: Boolean, audioCaptureRequested: Boolean): Boolean {
        return audioCaptureRequested && recordAudioGranted
    }

    fun shouldRequestRuntimePermission(recordAudioGranted: Boolean, audioCaptureRequested: Boolean): Boolean {
        return audioCaptureRequested && !recordAudioGranted
    }
}
