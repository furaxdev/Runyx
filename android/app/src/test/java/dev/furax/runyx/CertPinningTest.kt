package dev.furax.runyx

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import java.security.cert.CertificateException
import java.security.cert.CertificateFactory
import java.security.cert.X509Certificate

/** Checks the TLS pin against a fixed self-signed cert whose SHA-256 was computed with openssl. */
class CertPinningTest {
    private val pem = """
        MIIBgDCCASegAwIBAgIUDzJ7E3R0bWTdpNw0m+R0N2El8wUwCgYIKoZIzj0EAwIw
        FTETMBEGA1UEAwwKcnVueXgtdGVzdDAgFw0yNjEyMTEwNTQyMjBaGA8yMTI2MTEx
        NzA1NDIyMFowFTETMBEGA1UEAwwKcnVueXgtdGVzdDBZMBMGByqGSM49AgEGCCqG
        SM49AwEHA0IABCUxut97drgoyvJIXiyzeCBnmWhd4lMPXxbvUMEI+3WRwU2Du3e4
        outgg9zz+LLxVR/WxYUWxsrZwhdDrNQSvkqjUzBRMB0GA1UdDgQWBBS8qhIaYxXy
        Kva+wxuO0243iXfMLDAfBgNVHSMEGDAWgBS8qhIaYxXyKva+wxuO0243iXfMLDAP
        BgNVHRMBAf8EBTADAQH/MAoGCCqGSM49BAMCA0cAMEQCIF+Q8FDXz91Ks9xVIIeR
        BxNLPtNmA4SW5KCSDCskikIUAiB/pGPumZLWMMmZQ+5POM6MCbfNCQrGqEUFILPr
        9yZ4sg==
    """.trimIndent().replace("\n", "")

    // `openssl x509 -outform DER | sha256sum`
    private val fp = "8340d40789664779111273964c8c6a961bba15251473d8b4df89fb5a27400ce5"

    private val cert: X509Certificate = CertificateFactory.getInstance("X.509")
        .generateCertificate(java.util.Base64.getDecoder().decode(pem).inputStream()) as X509Certificate

    @Test
    fun `sha256Hex matches the openssl fingerprint`() {
        assertEquals(fp, CertPinning.sha256Hex(cert.encoded))
    }

    @Test
    fun `matches only the exact pinned fingerprint`() {
        assertTrue(CertPinning.matches(cert, fp))
        assertFalse(CertPinning.matches(cert, fp.replaceFirst('8', '9')))
        assertFalse(CertPinning.matches(cert, fp.uppercase()))
        assertFalse(CertPinning.matches(cert, ""))
        assertFalse(CertPinning.matches(cert, fp.dropLast(2)))
    }

    @Test
    fun `trust manager accepts the pinned cert and rejects anything else`() {
        CertPinning.PinnedTrustManager(fp).checkServerTrusted(arrayOf(cert), "ECDHE_ECDSA")
        val other = CertPinning.PinnedTrustManager("0".repeat(64))
        assertThrows(CertificateException::class.java) { other.checkServerTrusted(arrayOf(cert), "ECDHE_ECDSA") }
        assertThrows(CertificateException::class.java) {
            CertPinning.PinnedTrustManager(fp).checkServerTrusted(emptyArray(), "ECDHE_ECDSA")
        }
        assertEquals(0, CertPinning.PinnedTrustManager(fp).acceptedIssuers.size)
    }
}
