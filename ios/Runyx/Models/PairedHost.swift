import Foundation

/// A paired PC's address + device token, decoded from the QR code
/// Runyx's `/api/runyx/pairing/qrcode` endpoint renders, matching
/// `internal/pairing.Info.URL()`'s "runyx://pair?d=<base64>" format on
/// the Go side. Mirrors android/.../Pairing.kt's `PairedHost` exactly.
struct PairedHost: Codable, Equatable {
    let host: String
    let port: Int
    let token: String

    var baseURL: String { "http://\(host):\(port)" }
}

/// Thrown when a decoded string isn't a valid Runyx pairing URL.
struct InvalidPairingCodeError: LocalizedError {
    let message: String
    var errorDescription: String? { message }
}

private let pairingURLPrefix = "runyx://pair?d="

/// Decodes a `runyx://pair?d=<base64 of "host:port:token">` URL, exactly
/// matching the encoding in `internal/pairing.Info.URL()` (Go side) and
/// android/.../Pairing.kt's `parsePairingUrl`.
func parsePairingURL(_ url: String) throws -> PairedHost {
    // Error messages never echo the URL/payload: it contains the device token.
    guard url.hasPrefix(pairingURLPrefix) else {
        throw InvalidPairingCodeError(message: "not a Runyx pairing code")
    }
    let encoded = String(url.dropFirst(pairingURLPrefix.count))
    guard matchesWhole(encoded, base64URLPattern),
          let decodedData = decodeBase64URLNoPadding(encoded),
          let decoded = String(data: decodedData, encoding: .utf8) else {
        throw InvalidPairingCodeError(message: "could not decode pairing payload")
    }
    let parts = decoded.split(separator: ":", omittingEmptySubsequences: false).map(String.init)
    guard parts.count == 3 else {
        throw InvalidPairingCodeError(message: "malformed pairing payload")
    }
    guard matchesWhole(parts[1], portPattern), let port = Int(parts[1]), (1...65535).contains(port) else {
        throw InvalidPairingCodeError(message: "malformed port in pairing payload")
    }
    let host = parts[0]
    guard isPrivateOrLocalHost(host) else {
        throw InvalidPairingCodeError(
            message: "refusing to pair with a non-private host: Runyx only talks "
                + "cleartext HTTP to a PC on your own LAN (see docs/DECISIONS.md, item 23)"
        )
    }
    let token = parts[2]
    guard matchesWhole(token, tokenPattern) else {
        throw InvalidPairingCodeError(message: "malformed token in pairing payload")
    }
    return PairedHost(host: host, port: port, token: token)
}

private let base64URLPattern = "^[A-Za-z0-9_-]+\\z"
private let portPattern = "^[1-9][0-9]{0,4}\\z"
private let tokenPattern = "^[A-Za-z0-9_-]+\\z"
private let ipv4LabelPattern = "^(0|[1-9][0-9]{0,2})\\z"
private let mdnsNamePattern = "(?i)^[a-z0-9-]+\\.local\\z"
private let hostCharsPattern = "^[A-Za-z0-9.-]+\\z"

/// Whole-string regex match (patterns end in `\z`, since ICU's `$` also matches before a trailing newline).
private func matchesWhole(_ s: String, _ pattern: String) -> Bool {
    s.range(of: pattern, options: .regularExpression) != nil
}

/// Reports whether host is something the app allows talking plain HTTP
/// to: a strictly-formatted private IPv4 address (RFC 1918), loopback,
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
