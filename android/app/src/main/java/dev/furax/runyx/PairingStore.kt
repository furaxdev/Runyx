package dev.furax.runyx

import android.content.Context

/** Persists the paired PC's connection details across app restarts. */
class PairingStore(context: Context) {
    private val prefs = context.getSharedPreferences("runyx_pairing", Context.MODE_PRIVATE)

    /** True when load() just discarded an old (pre-TLS) pairing the user must redo. */
    var discardedLegacyPairing = false
        private set

    fun load(): PairedHost? {
        val host = prefs.getString("host", null) ?: return null
        val port = prefs.getInt("port", -1)
        val token = prefs.getString("token", null)
        val fingerprint = prefs.getString("fingerprint", null)
        if (port <= 0 || token == null || fingerprint == null ||
            !isPrivateOrLocalHost(host) || !isValidFingerprint(fingerprint)
        ) {
            // Old cleartext pairing (no pinned certificate) or corrupt data: the user re-pairs.
            clear()
            discardedLegacyPairing = true
            return null
        }
        return PairedHost(host, port, token, fingerprint)
    }

    fun save(paired: PairedHost) {
        prefs.edit()
            .putString("host", paired.host)
            .putInt("port", paired.port)
            .putString("token", paired.token)
            .putString("fingerprint", paired.fingerprint)
            .apply()
    }

    fun clear() {
        prefs.edit().clear().apply()
    }
}
