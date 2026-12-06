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
    guard url.hasPrefix(pairingURLPrefix) else {
        throw InvalidPairingCodeError(message: "not a Runyx pairing code: \(url)")
    }
    let encoded = String(url.dropFirst(pairingURLPrefix.count))
    guard let decodedData = decodeBase64URLNoPadding(encoded),
          let decoded = String(data: decodedData, encoding: .utf8) else {
        throw InvalidPairingCodeError(message: "could not decode pairing payload")
    }
    let parts = decoded.split(separator: ":", omittingEmptySubsequences: false).map(String.init)
    guard parts.count == 3 else {
        throw InvalidPairingCodeError(message: "malformed pairing payload: \(decoded)")
    }
    guard let port = Int(parts[1]) else {
        throw InvalidPairingCodeError(message: "malformed port in pairing payload: \(parts[1])")
    }
    let host = parts[0]
    guard isPrivateOrLocalHost(host) else {
        throw InvalidPairingCodeError(
            message: "refusing to pair with non-private host \"\(host)\": Runyx only talks "
                + "cleartext HTTP to a PC on your own LAN (see docs/DECISIONS.md, item 23)"
        )
    }
    return PairedHost(host: host, port: port, token: parts[2])
}

/// Reports whether host is something the app allows talking plain HTTP
/// to: a private IPv4 range (RFC 1918), loopback, or an mDNS ".local"
/// name. Mirrors Android's `isPrivateOrLocalHost` exactly, including
/// the same comment about why this is enforced in app code rather than
/// left to the OS: iOS's App Transport Security exceptions (like
/// Android's network_security_config.xml) can allow cleartext for
/// named domains and `.local`, but have no CIDR/subnet syntax for IP
/// ranges, so this check is what actually enforces "LAN only" for the
/// common case of pairing with a bare LAN IP.
func isPrivateOrLocalHost(_ host: String) -> Bool {
    if host.lowercased().hasSuffix(".local") { return true }
    let octets = host.split(separator: ".").compactMap { Int($0) }
    guard octets.count == 4, octets.allSatisfy({ (0...255).contains($0) }) else { return false }
    let a = octets[0]
    let b = octets[1]
    if a == 10 { return true } // 10.0.0.0/8
    if a == 172 && (16...31).contains(b) { return true } // 172.16.0.0/12
    if a == 192 && b == 168 { return true } // 192.168.0.0/16
    if a == 127 { return true } // 127.0.0.0/8 (loopback, same-device testing)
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
