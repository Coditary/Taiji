package dev.coditary.taiji

import android.content.Context
import android.content.Intent
import androidx.core.content.FileProvider
import java.io.File
import java.io.FileOutputStream
import java.net.HttpURLConnection
import java.net.URL

sealed class ApkDownloadResult {
    data class Success(val apkFile: File) : ApkDownloadResult()
    data class Failure(val message: String) : ApkDownloadResult()
}

object ApkUpdater {
    private const val CONNECT_TIMEOUT_MS = 5000
    private const val READ_TIMEOUT_MS = 30000

    fun downloadUpdate(context: Context, server: SavedServer): ApkDownloadResult {
        var conn: HttpURLConnection? = null
        return try {
            val url = URL("${server.serverUrl.trimEnd('/')}/api/v1/mobile/taiji.apk")
            conn = (url.openConnection() as HttpURLConnection).apply {
                requestMethod = "GET"
                connectTimeout = CONNECT_TIMEOUT_MS
                readTimeout = READ_TIMEOUT_MS
                setRequestProperty("Authorization", "Bearer ${server.token}")
            }
            val code = conn.responseCode
            if (code != 200) {
                return ApkDownloadResult.Failure("Download fehlgeschlagen (HTTP $code)")
            }

            val updatesDir = File(context.cacheDir, "updates").apply { mkdirs() }
            val tmpFile = File(updatesDir, "taiji-update.apk.tmp")
            val outFile = File(updatesDir, "taiji-update.apk")

            conn.inputStream.use { input ->
                FileOutputStream(tmpFile).use { output ->
                    val buf = ByteArray(16 * 1024)
                    while (true) {
                        val n = input.read(buf)
                        if (n <= 0) break
                        output.write(buf, 0, n)
                    }
                    output.flush()
                }
            }

            if (tmpFile.length() <= 0L) {
                tmpFile.delete()
                return ApkDownloadResult.Failure("Heruntergeladene APK ist leer")
            }

            if (outFile.exists()) {
                outFile.delete()
            }
            if (!tmpFile.renameTo(outFile)) {
                tmpFile.copyTo(outFile, overwrite = true)
                tmpFile.delete()
            }

            ApkDownloadResult.Success(outFile)
        } catch (e: Exception) {
            ApkDownloadResult.Failure(e.message ?: "Update-Download fehlgeschlagen")
        } finally {
            conn?.disconnect()
        }
    }

    fun buildInstallIntent(context: Context, apkFile: File): Intent {
        val uri = FileProvider.getUriForFile(
            context,
            "${context.packageName}.fileprovider",
            apkFile,
        )
        return Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, "application/vnd.android.package-archive")
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
    }
}
