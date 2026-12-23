package dev.coditary.taiji

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AppUpdateCheckerTest {

    @Test
    fun parsesBuildMetadataJson() {
        val info = AppUpdateChecker.parseBuildJson(
            """{"version_code":2,"version_name":"0.2.0","build_id":"deadbeef1234"}"""
        )
        assertNotNull(info)
        assertEquals(2, info!!.versionCode)
        assertEquals("0.2.0", info.versionName)
        assertEquals("deadbeef1234", info.buildId)
    }

    @Test
    fun rejectsInvalidBuildMetadataJson() {
        assertNull(AppUpdateChecker.parseBuildJson("not-json"))
        assertNull(AppUpdateChecker.parseBuildJson(""))
    }

    @Test
    fun detectsNewerVersionCode() {
        val installed = AppBuildInfo(versionCode = 1, versionName = "0.1.0", buildId = "aaa")
        assertTrue(
            AppUpdateChecker.isUpdateAvailable(
                installed = installed,
                serverVersionCode = 2,
                serverBuildId = "aaa",
                apkAvailable = true,
            )
        )
    }

    @Test
    fun detectsChangedBuildIdAtSameVersionCode() {
        val installed = AppBuildInfo(versionCode = 2, versionName = "0.2.0", buildId = "old123")
        assertTrue(
            AppUpdateChecker.isUpdateAvailable(
                installed = installed,
                serverVersionCode = 2,
                serverBuildId = "new456",
                apkAvailable = true,
            )
        )
    }

    @Test
    fun ignoresSameBuildAndOlderVersionsAndUnavailableApk() {
        val installed = AppBuildInfo(versionCode = 2, versionName = "0.2.0", buildId = "same123")
        assertFalse(
            AppUpdateChecker.isUpdateAvailable(
                installed = installed,
                serverVersionCode = 2,
                serverBuildId = "same123",
                apkAvailable = true,
            )
        )
        assertFalse(
            AppUpdateChecker.isUpdateAvailable(
                installed = installed,
                serverVersionCode = 1,
                serverBuildId = "older999",
                apkAvailable = true,
            )
        )
        assertFalse(
            AppUpdateChecker.isUpdateAvailable(
                installed = installed,
                serverVersionCode = 3,
                serverBuildId = "newer999",
                apkAvailable = false,
            )
        )
    }
}
