package dev.furax.runyx

import android.graphics.Bitmap
import com.google.zxing.BinaryBitmap
import com.google.zxing.MultiFormatReader
import com.google.zxing.RGBLuminanceSource
import com.google.zxing.common.HybridBinarizer

/**
 * A pairing request decoded from the QR code Runyx's
 * `/api/runyx/pairing/qrcode` endpoint renders (internal/pairing.Info.URL()):
 * the PC's address, a single-use pairing code and the pinned TLS fingerprint.
 */
data class PairingRequest(val host: String, val port: Int, val code: String, val fingerprint: String) {
    val baseUrl: String get() = "https://$host:$port"

    // Never print the single-use code (e.g. in logs or crash reports).
    override fun toString() = "PairingRequest(host=$host, port=$port)"
}

/** A paired PC: address, device token and the pinned SHA-256 of its TLS certificate. */
data class PairedHost(val host: String, val port: Int, val token: String, val fingerprint: String) {
    val baseUrl: String get() = "https://$host:$port"

    override fun toString() = "PairedHost(host=$host, port=$port)"
}

/** Thrown when a decoded string isn't a valid Runyx pairing URL. */
class InvalidPairingCodeException(message: String) : Exception(message)

const val OUTDATED_PC_MESSAGE =
    "Ce QR code vient d'une ancienne version de Runyx. Mettez à jour Runyx sur le PC, " +
        "puis affichez un nouveau QR code."

/**
 * Decodes a `runyx://pair?d=<base64url of "host:port:code:fingerprint">` URL,
 * exactly matching the encoding in internal/pairing.Info.URL() (Go side).
 */
fun parsePairingUrl(url: String): PairingRequest {
    // Error messages never echo the URL/payload: it contains the pairing code.
    val prefix = "runyx://pair?d="
    if (!url.startsWith(prefix)) {
        throw InvalidPairingCodeException("Ce n'est pas un code d'appairage Runyx.")
    }
    val encoded = url.removePrefix(prefix)
    if (!BASE64URL_RE.matches(encoded)) {
        throw InvalidPairingCodeException("Code d'appairage mal formé.")
    }
    val decoded = try {
        String(decodeBase64UrlNoPadding(encoded), Charsets.UTF_8)
    } catch (e: Exception) {
        throw InvalidPairingCodeException("Impossible de décoder le code d'appairage.")
    }
    val parts = decoded.split(":")
    if (parts.size == 3) {
        throw InvalidPairingCodeException(OUTDATED_PC_MESSAGE)
    }
    if (parts.size != 4) {
        throw InvalidPairingCodeException("Contenu du code d'appairage mal formé.")
    }
    val port = parts[1].takeIf { PORT_RE.matches(it) }?.toIntOrNull()?.takeIf { it in 1..65535 }
        ?: throw InvalidPairingCodeException("Port invalide dans le code d'appairage.")
    val host = parts[0]
    if (!isPrivateOrLocalHost(host)) {
        throw InvalidPairingCodeException(
            "Appairage refusé : Runyx ne se connecte qu'à un PC de votre réseau local."
        )
    }
    val code = parts[2]
    if (!CODE_RE.matches(code)) {
        throw InvalidPairingCodeException("Code d'appairage invalide.")
    }
    val fingerprint = parts[3]
    if (!FINGERPRINT_RE.matches(fingerprint)) {
        throw InvalidPairingCodeException("Empreinte du certificat invalide dans le code d'appairage.")
    }
    return PairingRequest(host = host, port = port, code = code, fingerprint = fingerprint)
}

private val BASE64URL_RE = Regex("^[A-Za-z0-9_-]+$")
private val PORT_RE = Regex("^[1-9][0-9]{0,4}$")
private val CODE_RE = Regex("^pc_[0-9a-f]{32}$")
private val FINGERPRINT_RE = Regex("^[0-9a-f]{64}$")
private val TOKEN_RE = Regex("^runyx_[0-9a-f]{64}$")

/** Reports whether token has the daemon's device-token shape. */
fun isValidDeviceToken(token: String): Boolean = TOKEN_RE.matches(token)

/** Reports whether fp is a lowercase hex SHA-256 fingerprint. */
fun isValidFingerprint(fp: String): Boolean = FINGERPRINT_RE.matches(fp)
private val IPV4_LABEL_RE = Regex("^(0|[1-9][0-9]{0,2})$")
private val MDNS_NAME_RE = Regex("^[a-z0-9-]+\\.local$", RegexOption.IGNORE_CASE)
private val HOST_CHARS_RE = Regex("^[A-Za-z0-9.-]+$")

/**
 * Reports whether host is something the app allows talking to: a
 * strictly-formatted private IPv4 address (RFC 1918), loopback,
 * link-local, or a single-label mDNS ".local" name. Android's
 * network_security_config.xml has no CIDR/subnet syntax for IP ranges,
 * so this app-level check is what actually enforces "LAN only".
 * Mirrors iOS's isPrivateOrLocalHost exactly.
 */
fun isPrivateOrLocalHost(host: String): Boolean {
    if (!HOST_CHARS_RE.matches(host)) return false
    if (MDNS_NAME_RE.matches(host)) return true
    val labels = host.split(".")
    if (labels.size != 4 || labels.any { !IPV4_LABEL_RE.matches(it) }) return false
    val octets = labels.map { it.toInt() }
    if (octets.any { it > 255 }) return false
    val (a, b, _, _) = octets
    return when {
        a == 10 -> true // 10.0.0.0/8
        a == 172 && b in 16..31 -> true // 172.16.0.0/12
        a == 192 && b == 168 -> true // 192.168.0.0/16
        a == 127 -> true // 127.0.0.0/8 (loopback, same-device testing)
        a == 169 && b == 254 -> true // 169.254.0.0/16 (link-local)
        else -> false
    }
}

/**
 * Decodes unpadded URL-safe base64 (Go's base64.RawURLEncoding) using
 * java.util.Base64 (available since API 26, our minSdk) instead of
 * android.util.Base64, so this logic is also testable as a plain JVM
 * unit test (android.* classes are unavailable/stubbed under
 * src/test without Robolectric).
 */
private fun decodeBase64UrlNoPadding(s: String): ByteArray {
    val padded = when (s.length % 4) {
        2 -> "$s=="
        3 -> "$s="
        else -> s
    }
    return java.util.Base64.getUrlDecoder().decode(padded)
}

/**
 * Decodes a QR code from a captured photo (see the camera-intent flow in
 * PairingScreen) using zxing's pure-Java decoder — no CameraX/live-scan
 * dependency needed for this first pass.
 */
fun decodeQRCode(bitmap: Bitmap): String? {
    val width = bitmap.width
    val height = bitmap.height
    val pixels = IntArray(width * height)
    bitmap.getPixels(pixels, 0, width, 0, 0, width, height)
    val source = RGBLuminanceSource(width, height, pixels)
    val binaryBitmap = BinaryBitmap(HybridBinarizer(source))
    return try {
        MultiFormatReader().decode(binaryBitmap).text
    } catch (e: Exception) {
        null // no QR code found in the image
    }
}
