package dev.furax.runyx

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Pure-JVM unit test (no Android runtime needed) for the pairing URL
 * format, checked against the exact same encoding the Go daemon side
 * produces (internal/pairing.Info.URL(), base64.RawURLEncoding of
 * "host:port:token").
 */
class PairingTest {
    @Test
    fun `parses a valid pairing URL`() {
        // base64.RawURLEncoding("192.168.1.50:11535:runyx_abc123")
        val url = "runyx://pair?d=MTkyLjE2OC4xLjUwOjExNTM1OnJ1bnl4X2FiYzEyMw"
        val host = parsePairingUrl(url)
        assertEquals("192.168.1.50", host.host)
        assertEquals(11535, host.port)
        assertEquals("runyx_abc123", host.token)
        assertEquals("http://192.168.1.50:11535", host.baseUrl)
    }

    @Test
    fun `rejects a non-runyx URL`() {
        assertThrows(InvalidPairingCodeException::class.java) {
            parsePairingUrl("https://example.com")
        }
    }

    @Test
    fun `rejects malformed base64`() {
        assertThrows(InvalidPairingCodeException::class.java) {
            parsePairingUrl("runyx://pair?d=not-valid-base64!!!")
        }
    }

    @Test
    fun `rejects a payload missing fields`() {
        // decodes to "host-only", missing port and token
        assertThrows(InvalidPairingCodeException::class.java) {
            parsePairingUrl("runyx://pair?d=aG9zdC1vbmx5")
        }
    }

    @Test
    fun `rejects a public-internet host`() {
        // base64.RawURLEncoding("8.8.8.8:11535:runyx_abc123")
        val url = "runyx://pair?d=OC44LjguODoxMTUzNTpydW55eF9hYmMxMjM"
        assertThrows(InvalidPairingCodeException::class.java) {
            parsePairingUrl(url)
        }
    }

    @Test
    fun `isPrivateOrLocalHost accepts RFC1918 ranges, loopback and mDNS names`() {
        for (host in listOf("10.1.2.3", "172.16.0.1", "172.31.255.255", "192.168.0.1", "127.0.0.1", "169.254.1.2", "mypc.local", "MyPC.LOCAL", "10.0.0.0")) {
            assert(isPrivateOrLocalHost(host)) { "$host should be allowed" }
        }
    }

    @Test
    fun `isPrivateOrLocalHost rejects public addresses and garbage`() {
        for (host in listOf("8.8.8.8", "1.1.1.1", "172.32.0.1", "example.com", "not-an-ip")) {
            assert(!isPrivateOrLocalHost(host)) { "$host should be rejected" }
        }
    }

    @Test
    fun `isPrivateOrLocalHost rejects non-canonical and smuggled hosts`() {
        for (host in listOf(
            "10.0.0.1.attacker.com",
            "evil.com#.10.0.0.1",
            "010.1.2.3",
            "10.01.2.3",
            "0x0a.0.0.1",
            "10.0.0",
            "10.0.0.1.",
            ".10.0.0.1",
            "10..0.1",
            "10.0.0.256",
            "10.0.0.1000",
            "+10.0.0.1",
            "10.0.0.-1",
            "user@10.0.0.1",
            "10.0.0.1/path",
            "10.0.0.1?q=1",
            "10.0.0.1 ",
            "a.b.local",
            "evil.com.local",
            ".local",
            "my_pc.local",
            "mypc.local#",
            "",
        )) {
            assertFalse("$host should be rejected", isPrivateOrLocalHost(host))
        }
    }

    @Test
    fun `parsePairingUrl rejects smuggled hosts and trailing URL parts`() {
        val enc = java.util.Base64.getUrlEncoder().withoutPadding()
        fun url(payload: String) = "runyx://pair?d=" + enc.encodeToString(payload.toByteArray())
        for (payload in listOf(
            "10.0.0.1.attacker.com:11535:runyx_abc",
            "evil.com#.10.0.0.1:11535:runyx_abc",
            "010.1.2.3:11535:runyx_abc",
            "10.0.0.1:0:runyx_abc",
            "10.0.0.1:70000:runyx_abc",
            "10.0.0.1:+80:runyx_abc",
            "10.0.0.1:11535:",
            "10.0.0.1:11535:tok/../x",
        )) {
            assertThrows(payload, InvalidPairingCodeException::class.java) { parsePairingUrl(url(payload)) }
        }
        val good = url("10.0.0.1:11535:runyx_abc")
        assertTrue(parsePairingUrl(good).host == "10.0.0.1")
        for (suffix in listOf("#frag", "&x=1", "/path")) {
            assertThrows(suffix, InvalidPairingCodeException::class.java) { parsePairingUrl(good + suffix) }
        }
    }

    @Test
    fun `error messages never echo the token`() {
        // base64.RawURLEncoding("8.8.8.8:11535:runyx_abc123")
        val ex = assertThrows(InvalidPairingCodeException::class.java) {
            parsePairingUrl("runyx://pair?d=OC44LjguODoxMTUzNTpydW55eF9hYmMxMjM")
        }
        assertFalse(ex.message!!.contains("runyx_abc123"))
        val ex2 = assertThrows(InvalidPairingCodeException::class.java) {
            parsePairingUrl("https://example.com/?token=runyx_secret")
        }
        assertFalse(ex2.message!!.contains("runyx_secret"))
    }
}
