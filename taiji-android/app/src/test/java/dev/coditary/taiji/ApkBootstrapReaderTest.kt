package dev.coditary.taiji

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test
import java.io.ByteArrayOutputStream
import java.io.File
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.nio.charset.StandardCharsets
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream

class ApkBootstrapReaderTest {

    @Test
    fun readsBootstrapFromApkSigningBlock() {
        val json = """{"server_url":"http://192.168.1.42:7331/","token":"tok123","server_id":"srv-9","server_name":"workstation"}"""
        val apkBytes = buildSyntheticApkWithBlock(
            ApkBootstrapReader.BLOCK_ID,
            json.toByteArray(StandardCharsets.UTF_8),
        )
        val tmp = File.createTempFile("taiji-test-", ".apk")
        try {
            tmp.writeBytes(apkBytes)
            val cfg = ApkBootstrapReader.readFromFile(tmp)
            assertNotNull(cfg)
            assertEquals("http://192.168.1.42:7331", cfg!!.serverUrl)
            assertEquals("tok123", cfg.token)
            assertEquals("srv-9", cfg.serverId)
            assertEquals("workstation", cfg.serverName)
        } finally {
            tmp.delete()
        }
    }

    @Test
    fun returnsNullWhenNoBootstrapBlockExists() {
        val apkBytes = buildSyntheticApkWithBlock(0x7109871a, "dummy-v2".toByteArray())
        val tmp = File.createTempFile("taiji-empty-", ".apk")
        try {
            tmp.writeBytes(apkBytes)
            assertNull(ApkBootstrapReader.readFromFile(tmp))
        } finally {
            tmp.delete()
        }
    }

    private fun buildSyntheticApkWithBlock(blockId: Int, payload: ByteArray): ByteArray {
        val zipOut = ByteArrayOutputStream()
        ZipOutputStream(zipOut).use { zos ->
            zos.putNextEntry(ZipEntry("AndroidManifest.xml"))
            zos.write("manifest".toByteArray())
            zos.closeEntry()
        }
        val raw = zipOut.toByteArray()

        var eocdOff = -1
        for (i in raw.size - 22 downTo 0) {
            if (raw[i] == 0x50.toByte() && raw[i + 1] == 0x4b.toByte() &&
                raw[i + 2] == 0x05.toByte() && raw[i + 3] == 0x06.toByte()
            ) {
                eocdOff = i
                break
            }
        }
        val cdOff = ByteBuffer.wrap(raw, eocdOff + 16, 4).order(ByteOrder.LITTLE_ENDIAN).int

        val pairs = ByteArrayOutputStream()
        fun writePair(id: Int, data: ByteArray) {
            val hdr = ByteBuffer.allocate(12).order(ByteOrder.LITTLE_ENDIAN)
            hdr.putLong((4 + data.size).toLong())
            hdr.putInt(id)
            pairs.write(hdr.array())
            pairs.write(data)
        }
        writePair(0x7109871a, "v2-sig".toByteArray())
        if (blockId != 0x7109871a) {
            writePair(blockId, payload)
        }
        val pairsBytes = pairs.toByteArray()
        val sizeOfBlock = (pairsBytes.size + 24).toLong()

        val block = ByteArrayOutputStream()
        block.write(ByteBuffer.allocate(8).order(ByteOrder.LITTLE_ENDIAN).putLong(sizeOfBlock).array())
        block.write(pairsBytes)
        block.write(ByteBuffer.allocate(8).order(ByteOrder.LITTLE_ENDIAN).putLong(sizeOfBlock).array())
        block.write("APK Sig Block 42".toByteArray(StandardCharsets.US_ASCII))
        val blockBytes = block.toByteArray()

        val out = ByteArrayOutputStream()
        out.write(raw, 0, cdOff)
        out.write(blockBytes)
        out.write(raw, cdOff, eocdOff - cdOff)
        val eocd = raw.copyOfRange(eocdOff, raw.size)
        ByteBuffer.wrap(eocd, 16, 4).order(ByteOrder.LITTLE_ENDIAN).putInt(cdOff + blockBytes.size)
        out.write(eocd)
        return out.toByteArray()
    }
}
