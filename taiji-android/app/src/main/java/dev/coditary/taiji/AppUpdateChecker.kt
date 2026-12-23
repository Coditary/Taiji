package dev.coditary.taiji

import android.content.Context
import android.os.Build
import org.json.JSONObject
import java.nio.charset.StandardCharsets

data class AppBuildInfo(
    val versionCode: Int,
    val versionName: String,
    val buildId: String,
)

object AppUpdateChecker {
    private const val ASSET_NAME = "taiji-build.json"

    fun parseBuildJson(raw: String): AppBuildInfo? {
        if (raw.isBlank()) return null
        return try {
            val obj = JSONObject(raw)
            val code = obj.optInt("version_code", 0)
            val name = obj.optString("version_name", "").trim()
            val buildId = obj.optString("build_id", "").trim()
            if (code <= 0 && name.isEmpty() && buildId.isEmpty()) {
                null
            } else {
                AppBuildInfo(versionCode = code, versionName = name, buildId = buildId)
            }
        } catch (_: Exception) {
            null
        }
    }

    fun isUpdateAvailable(
        installed: AppBuildInfo,
        serverVersionCode: Int,
        serverBuildId: String,
        apkAvailable: Boolean,
    ): Boolean {
        if (!apkAvailable) return false
        if (serverVersionCode > installed.versionCode) return true
        val trimmedBuild = serverBuildId.trim()
        if (trimmedBuild.isNotEmpty() && trimmedBuild != installed.buildId) {
            if (serverVersionCode <= 0 || serverVersionCode >= installed.versionCode) {
                return true
            }
        }
        return false
    }

    @Suppress("DEPRECATION")
    fun loadInstalled(context: Context): AppBuildInfo {
        val fromAsset = try {
            context.assets.open(ASSET_NAME).use { input ->
                parseBuildJson(input.readBytes().toString(StandardCharsets.UTF_8))
            }
        } catch (_: Exception) {
            null
        }
        if (fromAsset != null) {
            return fromAsset
        }

        return try {
            val pi = context.packageManager.getPackageInfo(context.packageName, 0)
            val code = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                pi.longVersionCode.toInt()
            } else {
                pi.versionCode
            }
            AppBuildInfo(
                versionCode = code,
                versionName = pi.versionName.orEmpty(),
                buildId = "",
            )
        } catch (_: Exception) {
            AppBuildInfo(versionCode = 1, versionName = "", buildId = "")
        }
    }
}
