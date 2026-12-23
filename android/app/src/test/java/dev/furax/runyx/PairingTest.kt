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
 * "host:port:code:fingerprint").
 */
class PairingTest {
    private val code = "pc_0123456789abcdef0123456789abcdef"
    private val fp = "8340d40789664779111273964c8c6a961bba15251473d8b4df89fb5a27400ce5"
    private val enc = java.util.Base64.getUrlEncoder().withoutPadding()
    private fun url(payload: String) = "runyx://pair?d=" + enc.encodeToString(payload.toByteArray())

    @Test
    fun `parses a valid v2 pairing URL`() {
        // Same bytes Go's base64.RawURLEncoding produces for this payload.
        val req = parsePairingUrl(url("192.168.1.50:11535:$code:$fp"))
        assertEquals("192.168.1.50", req.host)
        assertEquals(11535, req.port)
        assertEquals(code, req.code)
        assertEquals(fp, req.fingerprint)
        assertEquals("https://192.168.1.50:11535", req.baseUrl)
        assertFalse(req.toString().contains(code))
        val paired = PairedHost(req.host, req.port, "runyx_" + "a".repeat(64), req.fingerprint)
        assertEquals("https://192.168.1.50:11535", paired.baseUrl)
        assertFalse(paired.toString().contains("runyx_"))
    }

    @Test
    fun `rejects an old 3-field payload with an update message`() {
        // base64.RawURLEncoding("192.168.1.50:11535:runyx_abc123"), an old daemon's QR code
        val ex = assertThrows(InvalidPairingCodeException::class.java) {
            parsePairingUrl("runyx://pair?d=MTkyLjE2OC4xLjUwOjExNTM1OnJ1bnl4X2FiYzEyMw")
        }
        assertEquals(OUTDATED_PC_MESSAGE, ex.message)
        assertTrue(ex.message!!.contains("Mettez à jour Runyx sur le PC"))
        assertFalse(ex.message!!.contains("runyx_abc123"))
    }

    @Test
    fun `rejects bad codes and fingerprints`() {
        for (payload in listOf(
            "10.0.0.1:11535:runyx_abc:$fp",
            "10.0.0.1:11535:pc_0123:$fp",
            "10.0.0.1:11535:pc_0123456789ABCDEF0123456789ABCDEF:$fp",
            "10.0.0.1:11535:pc_0123456789abcdef0123456789abcdef0:$fp",
            "10.0.0.1:11535:${code}x:$fp",
            "10.0.0.1:11535::$fp",
            "10.0.0.1:11535:$code:",
            "10.0.0.1:11535:$code:${fp.uppercase()}",
            "10.0.0.1:11535:$code:${fp.dropLast(1)}",
            "10.0.0.1:11535:$code:${fp}0",
            "10.0.0.1:11535:$code:${fp.dropLast(1)}g",
            "10.0.0.1:11535:$code:$fp:extra",
        )) {
            assertThrows(payload, InvalidPairingCodeException::class.java) { parsePairingUrl(url(payload)) }
        }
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
        assertThrows(InvalidPairingCodeException::class.java) {
            parsePairingUrl(url("8.8.8.8:11535:$code:$fp"))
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
        for (payload in listOf(
            "10.0.0.1.attacker.com:11535:$code:$fp",
            "evil.com#.10.0.0.1:11535:$code:$fp",
            "010.1.2.3:11535:$code:$fp",
            "10.0.0.1:0:$code:$fp",
            "10.0.0.1:70000:$code:$fp",
            "10.0.0.1:+80:$code:$fp",
            "10.0.0.1:011535:$code:$fp",
            "10.0.0.1:11535::",
            "10.0.0.1:11535:tok/../x:$fp",
            "[::1]:11535:$code:$fp",
            "user@10.0.0.1:11535:$code:$fp",
        )) {
            assertThrows(payload, InvalidPairingCodeException::class.java) { parsePairingUrl(url(payload)) }
        }
        val good = url("10.0.0.1:11535:$code:$fp")
        assertTrue(parsePairingUrl(good).host == "10.0.0.1")
        for (suffix in listOf("#frag", "&x=1", "/path")) {
            assertThrows(suffix, InvalidPairingCodeException::class.java) { parsePairingUrl(good + suffix) }
        }
    }

    @Test
    fun `error messages never echo the code, payload or token`() {
        for (payload in listOf(
            "8.8.8.8:11535:$code:$fp",
            "10.0.0.1:99999:$code:$fp",
            "10.0.0.1:11535:$code:${fp.uppercase()}",
            "10.0.0.1:11535:${code}ff:$fp",
            "8.8.8.8:11535:runyx_abc123",
        )) {
            val u = url(payload)
            val ex = assertThrows(InvalidPairingCodeException::class.java) { parsePairingUrl(u) }
            val msg = ex.message!!
            assertFalse(msg, msg.contains(code))
            assertFalse(msg, msg.contains("runyx_abc123"))
            assertFalse(msg, msg.contains(u.removePrefix("runyx://pair?d=")))
            assertFalse(msg, msg.contains(fp.uppercase()))
        }
        val ex2 = assertThrows(InvalidPairingCodeException::class.java) {
            parsePairingUrl("https://example.com/?token=runyx_secret")
        }
        assertFalse(ex2.message!!.contains("runyx_secret"))
    }
}
