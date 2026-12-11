import Foundation

/// A paired PC as stored on this phone: its address, the device token
/// obtained from the pairing-code exchange, and the pinned SHA-256
/// fingerprint of its TLS certificate. Every request goes over HTTPS.
struct PairedHost: Codable, Equatable {
    let host: String
    let port: Int
    let token: String
    let fingerprint: String

    var baseURL: String { "https://\(host):\(port)" }
}

/// What a pairing QR code carries (`internal/pairing.Info.URL()` on the
/// Go side): where the PC is, a single-use pairing code to exchange for
/// a device token, and the PC's certificate fingerprint to pin.
struct PairingRequest: Equatable {
    let host: String
    let port: Int
    let code: String
    let fingerprint: String

    var baseURL: String { "https://\(host):\(port)" }
}

/// Thrown when a decoded string isn't a valid Runyx pairing URL.
struct InvalidPairingCodeError: LocalizedError {
    let message: String
    var errorDescription: String? { message }
}

private let pairingURLPrefix = "runyx://pair?d="

/// Decodes a `runyx://pair?d=<base64url of "host:port:code:fingerprint">`
/// URL, exactly matching the encoding in `internal/pairing.Info.URL()`.
func parsePairingURL(_ url: String) throws -> PairingRequest {
    // Error messages never echo the URL/payload: it contains the pairing code.
    guard url.hasPrefix(pairingURLPrefix) else {
        throw InvalidPairingCodeError(message: "Ce n'est pas un code d'appairage Runyx.")
    }
    let encoded = String(url.dropFirst(pairingURLPrefix.count))
    guard matchesWhole(encoded, base64URLPattern),
          let decodedData = decodeBase64URLNoPadding(encoded),
          let decoded = String(data: decodedData, encoding: .utf8) else {
        throw InvalidPairingCodeError(message: "Code d'appairage illisible.")
    }
    let parts = decoded.split(separator: ":", omittingEmptySubsequences: false).map(String.init)
    if parts.count == 3 {
        throw InvalidPairingCodeError(
            message: "Ce QR code vient d'une ancienne version de Runyx. "
                + "Mettez à jour Runyx sur le PC, puis affichez un nouveau QR code."
        )
    }
    guard parts.count == 4 else {
        throw InvalidPairingCodeError(message: "Code d'appairage mal formé.")
    }
    guard matchesWhole(parts[1], portPattern), let port = Int(parts[1]), (1...65535).contains(port) else {
        throw InvalidPairingCodeError(message: "Port invalide dans le code d'appairage.")
    }
    let host = parts[0]
    guard isPrivateOrLocalHost(host) else {
        throw InvalidPairingCodeError(
            message: "Appairage refusé : Runyx ne se connecte qu'à un PC de votre réseau local."
        )
    }
    let code = parts[2]
    guard matchesWhole(code, pairingCodePattern) else {
        throw InvalidPairingCodeError(message: "Code d'appairage invalide.")
    }
    let fingerprint = parts[3]
    guard isValidCertificateFingerprint(fingerprint) else {
        throw InvalidPairingCodeError(message: "Empreinte de certificat invalide dans le code d'appairage.")
    }
    return PairingRequest(host: host, port: port, code: code, fingerprint: fingerprint)
}

/// Lowercase hex SHA-256, as the daemon reports its certificate fingerprint.
func isValidCertificateFingerprint(_ s: String) -> Bool {
    matchesWhole(s, fingerprintPattern)
}

/// A device token is sent in an HTTP header, so only allow header-safe characters.
func isValidDeviceToken(_ s: String) -> Bool {
    matchesWhole(s, tokenPattern)
}

private let base64URLPattern = "^[A-Za-z0-9_-]+\\z"
private let portPattern = "^[1-9][0-9]{0,4}\\z"
private let tokenPattern = "^[A-Za-z0-9_-]+\\z"
private let pairingCodePattern = "^pc_[0-9a-f]{32}\\z"
private let fingerprintPattern = "^[0-9a-f]{64}\\z"
private let ipv4LabelPattern = "^(0|[1-9][0-9]{0,2})\\z"
private let mdnsNamePattern = "(?i)^[a-z0-9-]+\\.local\\z"
private let hostCharsPattern = "^[A-Za-z0-9.-]+\\z"

/// Whole-string regex match (patterns end in `\z`, since ICU's `$` also matches before a trailing newline).
private func matchesWhole(_ s: String, _ pattern: String) -> Bool {
    s.range(of: pattern, options: .regularExpression) != nil
}

/// Reports whether host is something the app allows pairing with: a
/// strictly-formatted private IPv4 address (RFC 1918), loopback,
/// link-local, or a single-label mDNS ".local" name. App Transport
/// Security has no CIDR syntax for IP ranges, so this check is what
/// actually enforces "LAN only". Mirrors Android's
/// `isPrivateOrLocalHost` exactly.
func isPrivateOrLocalHost(_ host: String) -> Bool {
    guard matchesWhole(host, hostCharsPattern) else { return false }
    if matchesWhole(host, mdnsNamePattern) { return true }
    let labels = host.split(separator: ".", omittingEmptySubsequences: false).map(String.init)
    guard labels.count == 4, labels.allSatisfy({ matchesWhole($0, ipv4LabelPattern) }) else { return false }
    let octets = labels.compactMap { Int($0) }
    guard octets.count == 4, octets.allSatisfy({ $0 <= 255 }) else { return false }
    let a = octets[0]
    let b = octets[1]
    if a == 10 { return true } // 10.0.0.0/8
    if a == 172 && (16...31).contains(b) { return true } // 172.16.0.0/12
    if a == 192 && b == 168 { return true } // 192.168.0.0/16
    if a == 127 { return true } // 127.0.0.0/8 (loopback, same-device testing)
    if a == 169 && b == 254 { return true } // 169.254.0.0/16 (link-local)
    return false
}

/// Decodes unpadded URL-safe base64 (Go's `base64.RawURLEncoding`),
/// matching Android's `decodeBase64UrlNoPadding`.
private func decodeBase64URLNoPadding(_ s: String) -> Data? {
    var base64 = s.replacingOccurrences(of: "-", with: "+")
        .replacingOccurrences(of: "_", with: "/")
    let remainder = base64.count % 4
    if remainder > 0 {
        base64 += String(repeating: "=", count: 4 - remainder)
    }
    return Data(base64Encoded: base64)
}
