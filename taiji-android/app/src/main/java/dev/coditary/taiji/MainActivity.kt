package dev.coditary.taiji

import android.Manifest
import android.annotation.SuppressLint
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.view.View
import android.webkit.CookieManager
import android.webkit.JavascriptInterface
import android.webkit.PermissionRequest
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.ProgressBar
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import androidx.activity.OnBackPressedCallback
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import org.json.JSONObject
import java.io.File
import java.util.concurrent.Executors

class MainActivity : AppCompatActivity() {

    private lateinit var prefs: TaijiPrefs
    private lateinit var webView: WebView
    private lateinit var offlineOverlay: ScrollView
    private lateinit var offlineTitle: TextView
    private lateinit var offlineMessage: TextView
    private lateinit var lanStatusText: TextView
    private lateinit var connectingSpinner: ProgressBar
    private lateinit var btnScanQr: Button
    private lateinit var btnRetry: Button

    private val ioExecutor = Executors.newSingleThreadExecutor()
    private val updateExecutor = Executors.newSingleThreadExecutor()
    private val mainHandler = Handler(Looper.getMainLooper())
    private var lanDiscovery: LanDiscovery? = null
    private var disconnectFallbackRunnable: Runnable? = null
    private var autoPollRunnable: Runnable? = null
    private var fileChooserCallback: ValueCallback<Array<Uri>>? = null
    private var pendingAudioPermissionRequest: PermissionRequest? = null
    private var loadedServerUrl: String = ""
    private var loadedUiBuild: String = ""
    private var screenState: ConnectionScreenState = ConnectionScreenState.CONNECTING
    private var probeInFlight: Boolean = false
    private var probeGeneration: Int = 0
    private var isResumed: Boolean = false
    private var updateInFlight: Boolean = false
    private var pendingInstallApk: File? = null
    private lateinit var installedBuildInfo: AppBuildInfo

    private val qrScannerLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult()
    ) { result ->
        if (result.resultCode == RESULT_OK) {
            loadedServerUrl = ""
            loadedUiBuild = ""
            probeGeneration++
            probeInFlight = false
            connectUsingSavedServer(ReconnectTrigger.QR_SCANNED)
        }
    }

    private val installPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult()
    ) {
        val apk = pendingInstallApk
        pendingInstallApk = null
        if (apk != null && apk.exists() && packageManager.canRequestPackageInstalls()) {
            launchApkInstaller(apk)
        } else if (apk != null) {
            dispatchUpdateState("error", "Bitte „Aus dieser Quelle zulassen“ für Taiji aktivieren und erneut tippen.")
        }
    }

    private val filePickerLauncher = registerForActivityResult(
        ActivityResultContracts.GetMultipleContents()
    ) { uris ->
        fileChooserCallback?.onReceiveValue(uris.toTypedArray())
        fileChooserCallback = null
    }

    private val recordAudioPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.RequestPermission()
    ) { granted ->
        val pending = pendingAudioPermissionRequest
        pendingAudioPermissionRequest = null
        if (pending == null) {
            return@registerForActivityResult
        }
        if (AudioCapturePermissionPolicy.shouldGrantWebPermission(granted, audioCaptureRequested = true)) {
            pending.grant(arrayOf(PermissionRequest.RESOURCE_AUDIO_CAPTURE))
        } else {
            pending.deny()
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)

        val rootContainer: View = findViewById(R.id.rootContainer)
        ViewCompat.setOnApplyWindowInsetsListener(rootContainer) { view, insets ->
            val systemBars = insets.getInsets(
                WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout()
            )
            val ime = insets.getInsets(WindowInsetsCompat.Type.ime())
            view.setPadding(
                systemBars.left,
                systemBars.top,
                systemBars.right,
                maxOf(systemBars.bottom, ime.bottom),
            )
            WindowInsetsCompat.CONSUMED
        }
        ViewCompat.requestApplyInsets(rootContainer)

        prefs = TaijiPrefs(this)
        installedBuildInfo = AppUpdateChecker.loadInstalled(this)
        webView = findViewById(R.id.webView)
        offlineOverlay = findViewById(R.id.offlineOverlay)
        offlineTitle = findViewById(R.id.offlineTitle)
        offlineMessage = findViewById(R.id.offlineMessage)
        lanStatusText = findViewById(R.id.lanStatusText)
        connectingSpinner = findViewById(R.id.connectingSpinner)
        btnScanQr = findViewById(R.id.btnScanQr)
        btnRetry = findViewById(R.id.btnRetry)

        configureWebView()

        btnScanQr.setOnClickListener { launchQrScanner() }
        btnRetry.setOnClickListener { connectUsingSavedServer(ReconnectTrigger.MANUAL_RETRY) }

        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (webView.visibility == View.VISIBLE && webView.canGoBack()) {
                    webView.goBack()
                } else {
                    isEnabled = false
                    onBackPressedDispatcher.onBackPressed()
                }
            }
        })

        // 1. Check incoming deep-link / QR intent first
        if (handleIncomingIntent(intent)) {
            return
        }

        // 2. On first launch (nothing saved yet), try reading personalized APK bootstrap block
        if (prefs.load() == null) {
            bootstrapFromOwnApk()
        }

        // 3. Connect or show offline/QR screen
        connectUsingSavedServer(ReconnectTrigger.INITIAL_LAUNCH)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleIncomingIntent(intent)
    }

    override fun onResume() {
        super.onResume()
        isResumed = true
        val saved = prefs.load()
        if (screenState == ConnectionScreenState.OFFLINE) {
            ensureLanDiscovery(saved)
            if (saved != null) {
                startAutoPoll()
                connectUsingSavedServer(ReconnectTrigger.ON_RESUME)
            }
        } else if (screenState == ConnectionScreenState.CONNECTED && saved != null) {
            checkForUiBuildUpdate(saved)
        }
    }

    override fun onPause() {
        isResumed = false
        stopAutoPoll()
        stopLanDiscovery(hideStatus = false)
        super.onPause()
    }

    override fun onDestroy() {
        stopAutoPoll()
        stopLanDiscovery(hideStatus = true)
        cancelDisconnectTimer()
        ioExecutor.shutdownNow()
        updateExecutor.shutdownNow()
        pendingAudioPermissionRequest?.deny()
        pendingAudioPermissionRequest = null
        webView.destroy()
        super.onDestroy()
    }

    @SuppressLint("SetJavaScriptEnabled")
    private fun configureWebView() {
        val settings: WebSettings = webView.settings
        settings.javaScriptEnabled = true
        settings.domStorageEnabled = true
        settings.allowFileAccess = false
        settings.mediaPlaybackRequiresUserGesture = false
        settings.userAgentString = "${settings.userAgentString} TaijiAndroid/1.0"

        CookieManager.getInstance().setAcceptCookie(true)
        CookieManager.getInstance().setAcceptThirdPartyCookies(webView, true)

        webView.addJavascriptInterface(TaijiJsBridge(), "TaijiNative")

        webView.webViewClient = object : WebViewClient() {
            override fun onReceivedError(
                view: WebView,
                request: WebResourceRequest,
                error: WebResourceError,
            ) {
                if (request.isForMainFrame &&
                    ReconnectUiPolicy.shouldTransitionToDisconnected(screenState)
                ) {
                    showDisconnectedAndDiscover("Server nicht erreichbar (${error.description})")
                }
            }
        }

        webView.webChromeClient = object : WebChromeClient() {
            override fun onShowFileChooser(
                webView: WebView?,
                filePathCallback: ValueCallback<Array<Uri>>?,
                fileChooserParams: FileChooserParams?,
            ): Boolean {
                fileChooserCallback?.onReceiveValue(null)
                fileChooserCallback = filePathCallback
                filePickerLauncher.launch("image/*")
                return true
            }

            override fun onPermissionRequest(request: PermissionRequest) {
                val audioCaptureRequested =
                    request.resources.contains(PermissionRequest.RESOURCE_AUDIO_CAPTURE)
                val recordAudioGranted = ContextCompat.checkSelfPermission(
                    this@MainActivity,
                    Manifest.permission.RECORD_AUDIO,
                ) == PackageManager.PERMISSION_GRANTED
                if (AudioCapturePermissionPolicy.shouldGrantWebPermission(
                        recordAudioGranted,
                        audioCaptureRequested,
                    )
                ) {
                    request.grant(arrayOf(PermissionRequest.RESOURCE_AUDIO_CAPTURE))
                    return
                }
                if (AudioCapturePermissionPolicy.shouldRequestRuntimePermission(
                        recordAudioGranted,
                        audioCaptureRequested,
                    )
                ) {
                    pendingAudioPermissionRequest?.deny()
                    pendingAudioPermissionRequest = request
                    recordAudioPermissionLauncher.launch(Manifest.permission.RECORD_AUDIO)
                    return
                }
                request.deny()
            }
        }
    }

    private fun bootstrapFromOwnApk() {
        val apkPath = applicationInfo?.sourceDir ?: return
        val boot = ApkBootstrapReader.readFromFile(File(apkPath)) ?: return
        prefs.save(
            SavedServer(
                serverUrl = boot.serverUrl,
                token = boot.token,
                serverId = boot.serverId,
                serverName = boot.serverName,
            )
        )
    }

    private fun handleIncomingIntent(intent: Intent?): Boolean {
        val uriStr = intent?.dataString ?: return false
        val parsed = PairLinkParser.parse(uriStr) ?: return false

        if (parsed.code.isEmpty()) {
            // Opened via "Open in App" button without a new pairing code -> connect with saved token
            val saved = prefs.load()
            if (saved != null) {
                if (saved.serverUrl != parsed.serverUrl) {
                    prefs.updateServerUrl(parsed.serverUrl)
                }
                probeGeneration++
                probeInFlight = false
                connectUsingSavedServer(ReconnectTrigger.PAIR_INTENT)
                return true
            }
            return false
        }

        probeGeneration++
        probeInFlight = false
        showConnecting("Kopple mit ${parsed.serverUrl}…")
        val gen = probeGeneration
        ioExecutor.execute {
            when (val res = TaijiClient.pair(parsed.serverUrl, parsed.code)) {
                is PairResult.Success -> {
                    prefs.save(res.server)
                    mainHandler.post {
                        if (gen != probeGeneration) return@post
                        loadedServerUrl = ""
                        loadedUiBuild = ""
                        openWebUi(res.server)
                    }
                }
                is PairResult.Failure -> {
                    mainHandler.post {
                        if (gen != probeGeneration) return@post
                        showDisconnectedAndDiscover(res.message)
                    }
                }
            }
        }
        return true
    }

    private fun connectUsingSavedServer(trigger: ReconnectTrigger) {
        val saved = prefs.load()
        if (saved == null) {
            if (ReconnectUiPolicy.shouldTransitionToDisconnected(screenState)) {
                showOfflineOverlay(
                    title = "Noch nicht verbunden",
                    message = "Scanne den QR-Code aus `taiji web --lan`, um Taiji direkt zu verbinden.",
                    showRetry = false,
                )
            }
            ensureLanDiscovery(saved = null)
            return
        }

        if (probeInFlight) return
        probeInFlight = true
        val gen = ++probeGeneration

        val label = saved.serverName.ifBlank { saved.serverUrl }
        if (ReconnectUiPolicy.shouldShowConnecting(screenState, trigger)) {
            showConnecting("Verbinde mit $label…")
        } else if (trigger == ReconnectTrigger.MANUAL_RETRY) {
            btnRetry.isEnabled = false
        }

        ioExecutor.execute {
            val health = TaijiClient.checkHealth(saved.serverUrl, saved.token)
            mainHandler.post {
                if (gen != probeGeneration) return@post
                probeInFlight = false
                btnRetry.isEnabled = true

                when (health) {
                    is HealthResult.Ok -> {
                        openWebUi(saved, health.uiBuild)
                    }
                    is HealthResult.Unauthorized -> {
                        stopAutoPoll()
                        stopLanDiscovery(hideStatus = true)
                        showOfflineOverlay(
                            title = "Neu verbinden erforderlich",
                            message = "Die gespeicherte Verbindung zu $label wurde abgelehnt. Bitte QR-Code erneut scannen.",
                            showRetry = true,
                        )
                    }
                    is HealthResult.Unreachable -> {
                        if (ReconnectUiPolicy.shouldTransitionToDisconnected(screenState)) {
                            showDisconnectedAndDiscover(
                                "Server $label (${saved.serverUrl}) ist nicht erreichbar."
                            )
                        } else {
                            // Already showing the offline screen: stay completely steady (no flicker).
                            ensureLanDiscovery(saved)
                            startAutoPoll()
                        }
                    }
                }
            }
        }
    }

    private fun checkForUiBuildUpdate(server: SavedServer) {
        ioExecutor.execute {
            val health = TaijiClient.checkHealth(server.serverUrl, server.token)
            if (health is HealthResult.Ok) {
                mainHandler.post {
                    if (!isResumed || screenState != ConnectionScreenState.CONNECTED) return@post
                    if (ReconnectUiPolicy.shouldReloadWebView(
                            loadedServerUrl = loadedServerUrl,
                            targetServerUrl = server.serverUrl,
                            loadedUiBuild = loadedUiBuild,
                            serverUiBuild = health.uiBuild,
                        )
                    ) {
                        openWebUi(server, health.uiBuild)
                    }
                }
            }
        }
    }

    private fun openWebUi(server: SavedServer, uiBuild: String = "") {
        screenState = ConnectionScreenState.CONNECTED
        cancelDisconnectTimer()
        stopAutoPoll()
        stopLanDiscovery(hideStatus = true)

        val cm = CookieManager.getInstance()
        cm.setCookie(
            server.serverUrl,
            "taiji_web_session=${server.token}; Path=/; Max-Age=31536000; SameSite=Lax"
        )
        cm.flush()

        offlineOverlay.visibility = View.GONE
        webView.visibility = View.VISIBLE
        if (ReconnectUiPolicy.shouldReloadWebView(
                loadedServerUrl = loadedServerUrl,
                targetServerUrl = server.serverUrl,
                loadedUiBuild = loadedUiBuild,
                serverUiBuild = uiBuild,
            )
        ) {
            loadedServerUrl = server.serverUrl
            if (uiBuild.isNotBlank()) {
                loadedUiBuild = uiBuild.trim()
            }
            webView.clearCache(true)
            webView.loadUrl(server.serverUrl, mapOf("Cache-Control" to "no-cache"))
        }
    }

    private fun showConnecting(message: String) {
        screenState = ConnectionScreenState.CONNECTING
        stopAutoPoll()
        webView.visibility = View.GONE
        offlineOverlay.visibility = View.VISIBLE
        offlineTitle.text = "Verbinde…"
        offlineMessage.text = message
        connectingSpinner.visibility = View.VISIBLE
        btnRetry.visibility = View.GONE
        lanStatusText.visibility = View.GONE
    }

    private fun showOfflineOverlay(title: String, message: String, showRetry: Boolean) {
        screenState = ConnectionScreenState.OFFLINE
        webView.visibility = View.GONE
        offlineOverlay.visibility = View.VISIBLE
        offlineTitle.text = title
        offlineMessage.text = message
        connectingSpinner.visibility = View.GONE
        btnRetry.visibility = if (showRetry) View.VISIBLE else View.GONE
        btnRetry.isEnabled = true
    }

    private fun showDisconnectedAndDiscover(reason: String) {
        val saved = prefs.load()
        showOfflineOverlay(
            title = "Nicht verbunden",
            message = "$reason\n\nStelle sicher, dass `taiji web --lan` läuft, oder scanne einen neuen QR-Code.",
            showRetry = saved != null,
        )
        ensureLanDiscovery(saved)
        if (saved != null) {
            startAutoPoll()
        }
    }

    private fun ensureLanDiscovery(saved: SavedServer?) {
        if (lanDiscovery != null) return
        val statusMsg = "Suche Taiji im lokalen WLAN…"
        if (lanStatusText.visibility != View.VISIBLE || lanStatusText.text.isNullOrBlank()) {
            lanStatusText.visibility = View.VISIBLE
            lanStatusText.text = statusMsg
        }

        val discovery = LanDiscovery(this) { found ->
            mainHandler.post {
                val foundText = "Im WLAN gefunden: ${found.serverName} (${found.serverUrl})"
                if (lanStatusText.visibility != View.VISIBLE || lanStatusText.text != foundText) {
                    lanStatusText.visibility = View.VISIBLE
                    lanStatusText.text = foundText
                }
            }
            if (saved == null) return@LanDiscovery

            // If same server_id (e.g. PC DHCP IP changed) or token works on discovered host, auto-reconnect silently!
            val idMatches = saved.serverId.isNotEmpty() && saved.serverId == found.serverId
            val shouldProbe = idMatches || saved.serverId.isEmpty()
            if (!shouldProbe) return@LanDiscovery

            ioExecutor.execute {
                val health = TaijiClient.checkHealth(found.serverUrl, saved.token)
                if (health is HealthResult.Ok) {
                    val updated = saved.copy(
                        serverUrl = found.serverUrl,
                        serverId = found.serverId.ifBlank { saved.serverId },
                        serverName = found.serverName.ifBlank { saved.serverName },
                    )
                    prefs.save(updated)
                    mainHandler.post {
                        loadedServerUrl = ""
                        loadedUiBuild = ""
                        openWebUi(updated, health.uiBuild)
                    }
                }
            }
        }
        lanDiscovery = discovery
        discovery.start()
    }

    private fun stopLanDiscovery(hideStatus: Boolean) {
        lanDiscovery?.stop()
        lanDiscovery = null
        if (hideStatus) {
            lanStatusText.visibility = View.GONE
        }
    }

    private fun startAutoPoll() {
        if (!isResumed || autoPollRunnable != null) return
        val r = object : Runnable {
            override fun run() {
                autoPollRunnable = null
                if (!isResumed || screenState != ConnectionScreenState.OFFLINE) return
                connectUsingSavedServer(ReconnectTrigger.AUTO_POLL)
                if (isResumed && screenState == ConnectionScreenState.OFFLINE) {
                    autoPollRunnable = this
                    mainHandler.postDelayed(this, AUTO_POLL_INTERVAL_MS)
                }
            }
        }
        autoPollRunnable = r
        mainHandler.postDelayed(r, AUTO_POLL_INTERVAL_MS)
    }

    private fun stopAutoPoll() {
        autoPollRunnable?.let { mainHandler.removeCallbacks(it) }
        autoPollRunnable = null
    }

    private fun launchQrScanner() {
        stopAutoPoll()
        stopLanDiscovery(hideStatus = true)
        cancelDisconnectTimer()
        qrScannerLauncher.launch(Intent(this, QrScannerActivity::class.java))
    }

    private fun scheduleDisconnectCheck() {
        if (disconnectFallbackRunnable != null) return
        val r = Runnable {
            disconnectFallbackRunnable = null
            if (screenState == ConnectionScreenState.CONNECTED) {
                connectUsingSavedServer(ReconnectTrigger.WS_DISCONNECT_FALLBACK)
            }
        }
        disconnectFallbackRunnable = r
        mainHandler.postDelayed(r, DISCONNECT_FALLBACK_DELAY_MS)
    }

    private fun cancelDisconnectTimer() {
        disconnectFallbackRunnable?.let { mainHandler.removeCallbacks(it) }
        disconnectFallbackRunnable = null
    }

    private fun startInAppUpdate() {
        if (updateInFlight) return
        val saved = prefs.load()
        if (saved == null) {
            dispatchUpdateState("error", "Kein Server gespeichert")
            return
        }
        updateInFlight = true
        dispatchUpdateState("downloading", "Lade neue Taiji-APK…")

        updateExecutor.execute {
            val result = ApkUpdater.downloadUpdate(this, saved)
            mainHandler.post {
                updateInFlight = false
                when (result) {
                    is ApkDownloadResult.Success -> {
                        if (!packageManager.canRequestPackageInstalls()) {
                            pendingInstallApk = result.apkFile
                            dispatchUpdateState(
                                "permission_required",
                                "Bitte App-Installationen für Taiji erlauben…",
                            )
                            Toast.makeText(
                                this,
                                "Bitte einmalig „Aus dieser Quelle zulassen“ für Taiji aktivieren",
                                Toast.LENGTH_LONG,
                            ).show()
                            val settingsIntent = Intent(
                                Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                Uri.parse("package:$packageName"),
                            )
                            installPermissionLauncher.launch(settingsIntent)
                        } else {
                            launchApkInstaller(result.apkFile)
                        }
                    }
                    is ApkDownloadResult.Failure -> {
                        dispatchUpdateState("error", result.message)
                    }
                }
            }
        }
    }

    private fun launchApkInstaller(apkFile: File) {
        try {
            dispatchUpdateState("installing", "Öffne Android-Installer…")
            startActivity(ApkUpdater.buildInstallIntent(this, apkFile))
        } catch (e: Exception) {
            dispatchUpdateState("error", e.message ?: "Installer konnte nicht geöffnet werden")
        }
    }

    private fun dispatchUpdateState(state: String, message: String) {
        val payload = JSONObject()
            .put("state", state)
            .put("message", message)
            .toString()
        webView.evaluateJavascript(
            "window.dispatchEvent(new CustomEvent('taiji:update-state', { detail: $payload }));",
            null,
        )
    }

    inner class TaijiJsBridge {
        @JavascriptInterface
        fun openQrScanner() {
            mainHandler.post { launchQrScanner() }
        }

        @JavascriptInterface
        fun getServerInfo(): String {
            val saved = prefs.load() ?: return "{}"
            return JSONObject()
                .put("serverUrl", saved.serverUrl)
                .put("serverId", saved.serverId)
                .put("serverName", saved.serverName)
                .toString()
        }

        @JavascriptInterface
        fun getAppVersionInfo(): String {
            return JSONObject()
                .put("versionCode", installedBuildInfo.versionCode)
                .put("versionName", installedBuildInfo.versionName)
                .put("buildId", installedBuildInfo.buildId)
                .toString()
        }

        @JavascriptInterface
        fun downloadAndInstallUpdate() {
            mainHandler.post { startInAppUpdate() }
        }

        @JavascriptInterface
        fun onConnectionState(state: String) {
            mainHandler.post {
                when {
                    state == "connected" -> {
                        cancelDisconnectTimer()
                        if (ReconnectUiPolicy.shouldRestoreWebViewOnWsConnected(screenState)) {
                            prefs.load()?.let { openWebUi(it) }
                        }
                    }
                    ReconnectUiPolicy.shouldScheduleDisconnectCheck(screenState, state) -> {
                        scheduleDisconnectCheck()
                    }
                }
            }
        }

        @JavascriptInterface
        fun onAuthExpired() {
            mainHandler.post {
                cancelDisconnectTimer()
                stopAutoPoll()
                stopLanDiscovery(hideStatus = true)
                showOfflineOverlay(
                    title = "Neu verbinden erforderlich",
                    message = "Die Sitzung ist nicht mehr gültig. Bitte scanne den QR-Code auf dem Computer.",
                    showRetry = true,
                )
            }
        }
    }

    companion object {
        private const val DISCONNECT_FALLBACK_DELAY_MS = 6000L
        private const val AUTO_POLL_INTERVAL_MS = 4000L
    }
}
