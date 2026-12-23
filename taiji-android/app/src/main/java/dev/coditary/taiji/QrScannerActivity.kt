package dev.coditary.taiji

import android.Manifest
import android.content.pm.PackageManager
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.HapticFeedbackConstants
import android.widget.Button
import android.widget.TextView
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.camera.core.Camera
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.core.content.ContextCompat
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.MultiFormatReader
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.common.HybridBinarizer
import java.util.EnumMap
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

class QrScannerActivity : AppCompatActivity() {

    private lateinit var previewView: PreviewView
    private lateinit var scannerStatus: TextView
    private lateinit var btnTorch: Button
    private lateinit var btnClose: Button
    private lateinit var prefs: TaijiPrefs

    private val cameraExecutor = Executors.newSingleThreadExecutor()
    private val pairExecutor = Executors.newSingleThreadExecutor()
    private val mainHandler = Handler(Looper.getMainLooper())
    private val processingQr = AtomicBoolean(false)

    private var camera: Camera? = null
    private var torchOn = false

    private val qrReader: MultiFormatReader = MultiFormatReader().apply {
        val hints = EnumMap<DecodeHintType, Any>(DecodeHintType::class.java)
        hints[DecodeHintType.POSSIBLE_FORMATS] = listOf(BarcodeFormat.QR_CODE)
        hints[DecodeHintType.TRY_HARDER] = true
        setHints(hints)
    }

    private val cameraPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.RequestPermission()
    ) { granted ->
        if (granted) {
            startCamera()
        } else {
            scannerStatus.text = "Kamera-Berechtigung erforderlich, um den Taiji QR-Code zu scannen."
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_qr_scanner)

        prefs = TaijiPrefs(this)
        previewView = findViewById(R.id.previewView)
        scannerStatus = findViewById(R.id.scannerStatus)
        btnTorch = findViewById(R.id.btnTorch)
        btnClose = findViewById(R.id.btnCloseScanner)

        btnClose.setOnClickListener {
            setResult(RESULT_CANCELED)
            finish()
        }
        btnTorch.setOnClickListener {
            torchOn = !torchOn
            camera?.cameraControl?.enableTorch(torchOn)
        }

        if (ContextCompat.checkSelfPermission(this, Manifest.permission.CAMERA) ==
            PackageManager.PERMISSION_GRANTED
        ) {
            startCamera()
        } else {
            cameraPermissionLauncher.launch(Manifest.permission.CAMERA)
        }
    }

    override fun onDestroy() {
        cameraExecutor.shutdownNow()
        pairExecutor.shutdownNow()
        super.onDestroy()
    }

    private fun startCamera() {
        val cameraProviderFuture = ProcessCameraProvider.getInstance(this)
        cameraProviderFuture.addListener({
            val cameraProvider = cameraProviderFuture.get()
            val preview = Preview.Builder().build().also {
                it.surfaceProvider = previewView.surfaceProvider
            }

            val analysis = ImageAnalysis.Builder()
                .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                .build()
                .also {
                    it.setAnalyzer(cameraExecutor) { imageProxy ->
                        analyzeFrame(imageProxy)
                    }
                }

            try {
                cameraProvider.unbindAll()
                camera = cameraProvider.bindToLifecycle(
                    this,
                    CameraSelector.DEFAULT_BACK_CAMERA,
                    preview,
                    analysis,
                )
            } catch (e: Exception) {
                scannerStatus.text = "Kamera konnte nicht gestartet werden: ${e.message}"
            }
        }, ContextCompat.getMainExecutor(this))
    }

    private fun analyzeFrame(imageProxy: ImageProxy) {
        if (processingQr.get()) {
            imageProxy.close()
            return
        }
        try {
            val plane = imageProxy.planes.firstOrNull() ?: return
            val width = imageProxy.width
            val height = imageProxy.height
            val rowStride = plane.rowStride
            val buffer = plane.buffer
            val data = ByteArray(buffer.remaining())
            buffer.get(data)

            val source = PlanarYUVLuminanceSource(
                data,
                rowStride,
                height,
                0,
                0,
                width,
                height,
                false,
            )
            val bitmap = BinaryBitmap(HybridBinarizer(source))
            val result = try {
                qrReader.decodeWithState(bitmap)
            } catch (_: Exception) {
                null
            } finally {
                qrReader.reset()
            }

            val text = result?.text ?: return
            val parsed = PairLinkParser.parse(text) ?: return
            if (parsed.code.isEmpty()) return

            if (processingQr.compareAndSet(false, true)) {
                handleScannedLink(parsed)
            }
        } finally {
            imageProxy.close()
        }
    }

    private fun handleScannedLink(parsed: ParsedPairLink) {
        mainHandler.post {
            previewView.performHapticFeedback(HapticFeedbackConstants.CONFIRM)
            scannerStatus.text = "QR erkannt — verbinde mit ${parsed.serverUrl}…"
        }
        pairExecutor.execute {
            when (val res = TaijiClient.pair(parsed.serverUrl, parsed.code)) {
                is PairResult.Success -> {
                    prefs.save(res.server)
                    mainHandler.post {
                        setResult(RESULT_OK)
                        finish()
                    }
                }
                is PairResult.Failure -> {
                    mainHandler.post {
                        scannerStatus.text = "Fehler: ${res.message} — erneut versuchen…"
                        mainHandler.postDelayed({
                            processingQr.set(false)
                            scannerStatus.setText(R.string.scanner_hint)
                        }, 1800L)
                    }
                }
            }
        }
    }
}
