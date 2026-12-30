import Foundation
import Security

/// Persists the paired PC's connection details (including its device
/// token and pinned certificate fingerprint) across app launches, in
/// the iOS Keychain rather than UserDefaults -- unlike Android's SharedPreferences, which is
/// already sandboxed per-app storage Android treats as adequate for
/// this, iOS's Keychain is the dedicated, hardware-backed place for a
/// bearer credential like this pairing token, and the standard choice
/// any iOS app would use for one. Mirrors android/.../PairingStore.kt's
/// load/save/clear shape, not its storage mechanism.
final class PairingStore {
    private let service = "dev.furax.runyx.pairing"
    private let account = "paired-host"

    private var baseQuery: [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
        ]
    }

    /// Set by load() when it found a pre-TLS pairing (no certificate
    /// fingerprint) and discarded it, so the user must pair again.
    private(set) var discardedLegacyPairing = false

    func load() -> PairedHost? {
        var query = baseQuery
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne

        var result: AnyObject?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        guard status == errSecSuccess, let data = result as? Data else { return nil }
        // An old pairing has no "fingerprint" key, so decoding fails.
        guard let paired = try? JSONDecoder().decode(PairedHost.self, from: data),
              isValidCertificateFingerprint(paired.fingerprint) else {
            clear()
            discardedLegacyPairing = true
            return nil
        }
        return paired
    }

    func save(_ paired: PairedHost) {
        guard let data = try? JSONEncoder().encode(paired) else { return }

        // Keychain has no simple upsert: delete any existing item for
        // this service/account first, then add the new one. Simpler and
        // just as reliable as splitting this into a conditional
        // SecItemUpdate/SecItemAdd, since this is a single small item
        // written only on pairing (not a hot path).
        SecItemDelete(baseQuery as CFDictionary)

        var attributes = baseQuery
        attributes[kSecValueData as String] = data
        // Readable as soon as the device has been unlocked once since
        // boot, and never synced to iCloud Keychain or backed up to
        // another device -- this token is only meaningful on this
        // specific phone, paired to one specific PC on one specific LAN.
        attributes[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly

        SecItemAdd(attributes as CFDictionary, nil)
    }

    func clear() {
        SecItemDelete(baseQuery as CFDictionary)
    }
}
