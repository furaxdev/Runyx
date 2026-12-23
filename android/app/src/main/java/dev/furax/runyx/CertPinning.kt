package dev.furax.runyx

import java.security.MessageDigest
import java.security.cert.Certificate
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocketFactory
import javax.net.ssl.X509TrustManager

/**
 * Trusts the paired PC's self-signed TLS certificate only when the SHA-256
 * of its leaf DER equals the fingerprint pinned from the pairing QR code
 * (internal/daemon/tls.go certFingerprint). Applied per connection only.
 */
object CertPinning {
    fun sha256Hex(der: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(der).joinToString("") { "%02x".format(it) }

    /** Constant-time check of cert's SHA-256 against a lowercase hex fingerprint. */
    fun matches(cert: Certificate, fingerprint: String): Boolean {
        if (!isValidFingerprint(fingerprint)) return false
        val actual = MessageDigest.getInstance("SHA-256").digest(cert.encoded)
        return MessageDigest.isEqual(actual, hexToBytes(fingerprint))
    }

    class PinnedTrustManager(private val fingerprint: String) : X509TrustManager {
        override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {
            throw CertificateException("client certificates are not supported")
        }

        override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
            val leaf = chain?.firstOrNull() ?: throw CertificateException("empty certificate chain")
            if (!matches(leaf, fingerprint)) {
                throw CertificateException("server certificate does not match the pinned fingerprint")
            }
        }

        override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
    }

    fun sslSocketFactory(fingerprint: String): SSLSocketFactory =
        SSLContext.getInstance("TLS").apply {
            init(null, arrayOf(PinnedTrustManager(fingerprint)), null)
        }.socketFactory

    // The PC's cert has no SAN for its LAN IP, so the pin replaces hostname checking.
    fun hostnameVerifier(fingerprint: String): HostnameVerifier = HostnameVerifier { _, session ->
        runCatching { session.peerCertificates.firstOrNull()?.let { matches(it, fingerprint) } }
            .getOrNull() ?: false
    }

    private fun hexToBytes(hex: String): ByteArray =
        ByteArray(hex.length / 2) { i -> hex.substring(2 * i, 2 * i + 2).toInt(16).toByte() }
}
