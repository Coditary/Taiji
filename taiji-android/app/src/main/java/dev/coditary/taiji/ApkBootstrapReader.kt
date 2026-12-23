package dev.coditary.taiji

import org.json.JSONObject
import java.io.File
import java.io.RandomAccessFile
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.nio.charset.StandardCharsets

data class ApkBootstrapConfig(
    val serverUrl: String,
    val token: String,
    val serverId: String = "",
    val serverName: String = "",
)

/**
 * Reads the custom APK Signing Block entry (ID 0x7461696a / "taij") embedded
 * by `taiji web --lan` when delivering personalized Taiji.apk downloads.
 */
object ApkBootstrapReader {
    const val BLOCK_ID: Int = 0x7461696a
    private const val MAGIC = "APK Sig Block 42"
    private const val EOCD_MIN_SIZE = 22
    private const val EOCD_MAX_COMMENT = 65535

    fun readFromFile(apkFile: File): ApkBootstrapConfig? {
        if (!apkFile.isFile || !apkFile.canRead()) return null
        return try {
            RandomAccessFile(apkFile, "r").use { raf ->
                val raw = readRawPayload(raf) ?: return null
                parseJson(raw)
            }
        } catch (_: Exception) {
            null
        }
    }

    fun readRawPayload(raf: RandomAccessFile): ByteArray? {
        val fileLen = raf.length()
        if (fileLen < EOCD_MIN_SIZE) return null

        val searchLen = minOf(fileLen, (EOCD_MIN_SIZE + EOCD_MAX_COMMENT).toLong()).toInt()
        val tailStart = fileLen - searchLen
        val tail = ByteArray(searchLen)
        raf.seek(tailStart)
        raf.readFully(tail)

        var eocdOffsetInTail = -1
        for (i in searchLen - EOCD_MIN_SIZE downTo 0) {
            if (tail[i] == 0x50.toByte() &&
                tail[i + 1] == 0x4b.toByte() &&
                tail[i + 2] == 0x05.toByte() &&
                tail[i + 3] == 0x06.toByte()
            ) {
                val commentLen = readUInt16LE(tail, i + 20)
                if (i + EOCD_MIN_SIZE + commentLen == searchLen) {
                    eocdOffsetInTail = i
                    break
                }
            }
        }
        if (eocdOffsetInTail < 0) return null

        val cdOffset = readUInt32LE(tail, eocdOffsetInTail + 16)
        if (cdOffset < 32L || cdOffset > tailStart + eocdOffsetInTail) return null

        val footer = ByteArray(24)
        raf.seek(cdOffset - 24L)
        raf.readFully(footer)
        val magicStr = String(footer, 8, 16, StandardCharsets.US_ASCII)
        if (magicStr != MAGIC) return null

        val size2 = readInt64LE(footer, 0)
        if (size2 < 24L || size2 > cdOffset) return null

        val blockStart = cdOffset - size2 - 8L
        if (blockStart < 0L) return null

        val header = ByteArray(8)
        raf.seek(blockStart)
        raf.readFully(header)
        val size1 = readInt64LE(header, 0)
        if (size1 != size2) return null

        val bodyLen = (size2 - 24L).toInt()
        if (bodyLen <= 0 || bodyLen > 16 * 1024 * 1024) return null

        val body = ByteArray(bodyLen)
        raf.seek(blockStart + 8L)
        raf.readFully(body)

        val buf = ByteBuffer.wrap(body).order(ByteOrder.LITTLE_ENDIAN)
        while (buf.remaining() >= 12) {
            val pairLen = buf.long
            if (pairLen < 4L || pairLen > buf.remaining()) break
            val id = buf.int
            val valLen = (pairLen - 4L).toInt()
            if (id == BLOCK_ID) {
                val payload = ByteArray(valLen)
                buf.get(payload)
                return payload
            } else {
                buf.position(buf.position() + valLen)
            }
        }
        return null
    }

    fun parseJson(raw: ByteArray): ApkBootstrapConfig? {
        val text = String(raw, StandardCharsets.UTF_8)
        val obj = JSONObject(text)
        val serverUrl = obj.optString("server_url", "").trim().trimEnd('/')
        val token = obj.optString("token", "").trim()
        if (serverUrl.isEmpty() || token.isEmpty()) return null
        return ApkBootstrapConfig(
            serverUrl = serverUrl,
            token = token,
            serverId = obj.optString("server_id", "").trim(),
            serverName = obj.optString("server_name", "").trim(),
        )
    }

    private fun readUInt16LE(b: ByteArray, off: Int): Int =
        (b[off].toInt() and 0xff) or ((b[off + 1].toInt() and 0xff) shl 8)

    private fun readUInt32LE(b: ByteArray, off: Int): Long =
        ((b[off].toLong() and 0xffL)) or
            ((b[off + 1].toLong() and 0xffL) shl 8) or
            ((b[off + 2].toLong() and 0xffL) shl 16) or
            ((b[off + 3].toLong() and 0xffL) shl 24)

    private fun readInt64LE(b: ByteArray, off: Int): Long =
        ByteBuffer.wrap(b, off, 8).order(ByteOrder.LITTLE_ENDIAN).long
}
