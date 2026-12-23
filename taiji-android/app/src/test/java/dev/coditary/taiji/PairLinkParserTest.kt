package dev.coditary.taiji

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class PairLinkParserTest {

    @Test
    fun parsesHttpPairLink() {
        val parsed = PairLinkParser.parse("http://192.168.178.42:7331/pair?code=ABCDEF123456")
        assertNotNull(parsed)
        assertEquals("http://192.168.178.42:7331", parsed!!.serverUrl)
        assertEquals("ABCDEF123456", parsed.code)
    }

    @Test
    fun parsesLegacyRootQueryLink() {
        val parsed = PairLinkParser.parse("http://10.0.0.12:7331/?code=XYZ987")
        assertNotNull(parsed)
        assertEquals("http://10.0.0.12:7331", parsed!!.serverUrl)
        assertEquals("XYZ987", parsed.code)
    }

    @Test
    fun parsesTaijiCustomScheme() {
        val parsed = PairLinkParser.parse("taiji://192.168.1.10:7331/pair?code=CODE42")
        assertNotNull(parsed)
        assertEquals("http://192.168.1.10:7331", parsed!!.serverUrl)
        assertEquals("CODE42", parsed.code)
    }

    @Test
    fun rejectsUnknownSchemes() {
        assertNull(PairLinkParser.parse("mailto:test@example.com"))
        assertNull(PairLinkParser.parse("not-a-url"))
        assertNull(PairLinkParser.parse(""))
    }
}
