package dev.furax.runyx

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedReader
import java.io.InputStreamReader
import java.io.OutputStreamWriter
import java.net.URL
import javax.net.ssl.HttpsURLConnection

/**
 * Minimal HTTPS client for a paired Runyx daemon: chat (streaming via the
 * OpenAI-compatible endpoint), the dashboard, and voice transcription.
 * Every connection pins the PC's TLS certificate (see CertPinning).
 * Deliberately dependency-free (no OkHttp/Retrofit) to keep the app
 * buildable without extra network libraries in this first pass.
 */
class RunyxClient(private val baseUrl: String, private val token: String?, private val fingerprint: String) {

    constructor(host: PairedHost) : this(host.baseUrl, host.token, host.fingerprint)

    companion object {
        /**
         * Trades a pairing request's single-use code for a device token
         * (POST /api/runyx/pairing/exchange, pinned, no Authorization).
         */
        suspend fun exchangePairingCode(request: PairingRequest): PairedHost = withContext(Dispatchers.IO) {
            val client = RunyxClient(request.baseUrl, null, request.fingerprint)
            val conn = client.openConnection(URL("${request.baseUrl}/api/runyx/pairing/exchange"), "POST")
            try {
                conn.doOutput = true
                val body = JSONObject().apply { put("Code", request.code) }
                OutputStreamWriter(conn.outputStream).use { it.write(body.toString()) }
                when (val status = conn.responseCode) {
                    200 -> {}
                    400, 401 -> throw InvalidPairingCodeException(
                        "Code d'appairage refusé ou expiré : affichez un nouveau QR code sur le PC."
                    )
                    else -> throw java.io.IOException("unexpected HTTP status $status")
                }
                val token = runCatching {
                    JSONObject(conn.inputStream.bufferedReader().readText()).getString("token")
                }.getOrNull()
                if (token == null || !isValidDeviceToken(token)) {
                    throw java.io.IOException("malformed pairing response")
                }
                PairedHost(request.host, request.port, token, request.fingerprint)
            } finally {
                conn.disconnect()
            }
        }
    }

    /** One chat message in Runyx's/OpenAI's wire shape. */
    data class ChatMessage(val role: String, val content: String)

    /**
     * Streams a chat completion, invoking onDelta for each token chunk as
     * it arrives (Server-Sent-Events parsing of "data: {...}" lines).
     */
    suspend fun streamChat(model: String, messages: List<ChatMessage>, onDelta: (String) -> Unit) =
        withContext(Dispatchers.IO) {
            val url = URL("$baseUrl/v1/chat/completions")
            val conn = openConnection(url, "POST")
            conn.doOutput = true

            val payload = JSONObject().apply {
                put("model", model)
                put("stream", true)
                put("messages", JSONArray().apply {
                    messages.forEach { m ->
                        put(JSONObject().apply { put("role", m.role); put("content", m.content) })
                    }
                })
            }
            OutputStreamWriter(conn.outputStream).use { it.write(payload.toString()) }

            BufferedReader(InputStreamReader(conn.inputStream)).use { reader ->
                reader.lineSequence().forEach { line ->
                    if (!line.startsWith("data: ")) return@forEach
                    val data = line.removePrefix("data: ")
                    if (data == "[DONE]") return@forEach
                    runCatching {
                        val chunk = JSONObject(data)
                        val choices = chunk.optJSONArray("choices") ?: return@runCatching
                        if (choices.length() == 0) return@runCatching
                        val delta = choices.getJSONObject(0).optJSONObject("delta") ?: return@runCatching
                        val content = delta.optString("content", "")
                        if (content.isNotEmpty()) onDelta(content)
                    }
                }
            }
        }

    /** Fetches the dashboard stats (used on the home screen). */
    suspend fun dashboard(): JSONObject = withContext(Dispatchers.IO) {
        val conn = openConnection(URL("$baseUrl/api/runyx/dashboard"), "GET")
        JSONObject(conn.inputStream.bufferedReader().readText())
    }

    /** Lists installed models, for the model picker. */
    suspend fun models(): List<String> = withContext(Dispatchers.IO) {
        val conn = openConnection(URL("$baseUrl/v1/models"), "GET")
        val body = JSONObject(conn.inputStream.bufferedReader().readText())
        val data = body.optJSONArray("data") ?: JSONArray()
        (0 until data.length()).map { data.getJSONObject(it).getString("id") }
    }

    /** Opens a pinned HTTPS connection to the paired PC (LAN hosts only). */
    internal fun openConnection(url: URL, method: String): HttpsURLConnection {
        if (url.protocol != "https" || !isPrivateOrLocalHost(url.host)) {
            throw java.io.IOException("refusing to connect to a non-LAN or non-HTTPS host")
        }
        val conn = url.openConnection() as HttpsURLConnection
        conn.sslSocketFactory = CertPinning.sslSocketFactory(fingerprint)
        conn.hostnameVerifier = CertPinning.hostnameVerifier(fingerprint)
        conn.instanceFollowRedirects = false
        conn.requestMethod = method
        conn.connectTimeout = 10_000
        conn.readTimeout = 60_000
        conn.setRequestProperty("Content-Type", "application/json")
        if (!token.isNullOrEmpty()) {
            conn.setRequestProperty("Authorization", "Bearer $token")
        }
        return conn
    }
}
