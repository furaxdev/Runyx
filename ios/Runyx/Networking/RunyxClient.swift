import CryptoKit
import Foundation
import Security

/// One chat message in Runyx's/OpenAI's wire shape.
struct ChatMessage: Codable {
    let role: String
    let content: String
}

enum RunyxClientError: LocalizedError {
    case badResponse(Int)
    case noBody

    var errorDescription: String? {
        switch self {
        case .badResponse(let code): return "request failed: HTTP \(code)"
        case .noBody: return "empty response body"
        }
    }
}

/// What the daemon's /api/runyx/attachments endpoint hands back once a
/// file (image, document, audio, video) has been converted to
/// model-ready text -- same shape web/src/lib/api.ts's uploadAttachment
/// reads, since it's the same JSON response.
struct AttachmentResult: Codable, Identifiable {
    var id: String { fileName }
    let fileName: String
    let kind: String
    let text: String
    let warnings: [String]?

    enum CodingKeys: String, CodingKey {
        case fileName = "file_name"
        case kind, text, warnings
    }
}

/// Accepts the server's TLS certificate only if the SHA-256 of its leaf
/// certificate's DER matches the fingerprint from the pairing QR code
/// (the daemon's certificate is self-signed, so there is no CA to trust).
final class PinnedCertificateDelegate: NSObject, URLSessionDelegate {
    private let fingerprint: String
    // What our own check last concluded (nil: never asked), so a failed
    // pairing can tell "pin mismatch" apart from "iOS refused the cert".
    private(set) var pinMatched: Bool?

    init(fingerprint: String) {
        self.fingerprint = fingerprint.lowercased()
    }

    func urlSession(
        _ session: URLSession,
        didReceive challenge: URLAuthenticationChallenge,
        completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void
    ) {
        guard challenge.protectionSpace.authenticationMethod == NSURLAuthenticationMethodServerTrust else {
            completionHandler(.performDefaultHandling, nil)
            return
        }
        guard let trust = challenge.protectionSpace.serverTrust,
              let chain = SecTrustCopyCertificateChain(trust) as? [SecCertificate],
              let leaf = chain.first else {
            completionHandler(.cancelAuthenticationChallenge, nil)
            return
        }
        let der = SecCertificateCopyData(leaf) as Data
        let hex = SHA256.hash(data: der).map { String(format: "%02x", $0) }.joined()
        pinMatched = !fingerprint.isEmpty && hex == fingerprint
        if pinMatched == true {
            completionHandler(.useCredential, URLCredential(trust: trust))
        } else {
            completionHandler(.cancelAuthenticationChallenge, nil)
        }
    }
}

/// Why exchanging a pairing code for a device token failed. Messages
/// never include the code or any token.
enum PairingExchangeError: LocalizedError {
    case rejected
    case certificateMismatch(detail: String)
    case unreachable(detail: String)
    case badResponse(Int)

    var errorDescription: String? {
        switch self {
        case .rejected:
            return "Code d'appairage invalide, expiré ou déjà utilisé. Affichez un nouveau QR code sur le PC."
        case .certificateMismatch(let detail):
            return "Connexion sécurisée au PC impossible. Appairage annulé. (\(detail))"
        case .unreachable(let detail):
            return "Impossible de joindre le PC. Vérifiez qu'il est allumé et sur le même réseau. (\(detail))"
        case .badResponse(let code):
            return "Le PC a répondu de façon inattendue (HTTP \(code))."
        }
    }
}

private func makePinnedSession(fingerprint: String, timeout: TimeInterval) -> URLSession {
    let config = URLSessionConfiguration.default
    config.timeoutIntervalForRequest = timeout
    return URLSession(configuration: config, delegate: PinnedCertificateDelegate(fingerprint: fingerprint), delegateQueue: nil)
}

/// Minimal HTTP client for a paired Runyx daemon: chat (streaming via
/// the OpenAI-compatible endpoint), the dashboard, and voice
/// transcription. Mirrors android/.../RunyxClient.kt's shape and
/// behavior so both clients speak to the daemon identically. Every
/// request goes over HTTPS through a session pinned to the PC's
/// certificate fingerprint.
final class RunyxClient {
    private let baseURL: String
    private let token: String?
    private let session: URLSession

    init(baseURL: String, token: String?, fingerprint: String) {
        self.baseURL = baseURL
        self.token = token
        self.session = makePinnedSession(fingerprint: fingerprint, timeout: 60)
    }

    deinit {
        // A URLSession retains its delegate until invalidated.
        session.finishTasksAndInvalidate()
    }

    /// Trades a single-use pairing code for this phone's device token,
    /// over TLS pinned to the fingerprint from the same QR code.
    static func exchangePairingCode(_ pairing: PairingRequest) async throws -> String {
        guard let url = URL(string: pairing.baseURL + "/api/runyx/pairing/exchange") else {
            throw PairingExchangeError.unreachable(detail: "bad URL")
        }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONSerialization.data(withJSONObject: ["Code": pairing.code])

        let session = makePinnedSession(fingerprint: pairing.fingerprint, timeout: 20)
        defer { session.finishTasksAndInvalidate() }

        let result: (Data, URLResponse)
        do {
            result = try await session.data(for: req)
        } catch let urlError as URLError {
            // Error code plus what our pin check saw: never a secret, and
            // the only way to tell a pin mismatch from iOS rejecting the
            // certificate on its own.
            let pin: String
            switch (session.delegate as? PinnedCertificateDelegate)?.pinMatched {
            case .some(true): pin = "empreinte OK"
            case .some(false): pin = "empreinte différente"
            case .none: pin = "certificat non vérifié"
            }
            let detail = "URLError \(urlError.code.rawValue), \(pin)"
            // A cancelled server-trust challenge surfaces as .cancelled.
            switch urlError.code {
            case .cancelled, .serverCertificateUntrusted, .serverCertificateHasUnknownRoot,
                 .serverCertificateHasBadDate, .serverCertificateNotYetValid, .secureConnectionFailed:
                throw PairingExchangeError.certificateMismatch(detail: detail)
            default:
                throw PairingExchangeError.unreachable(detail: detail)
            }
        }
        let (data, response) = result
        guard let http = response as? HTTPURLResponse else {
            throw PairingExchangeError.badResponse(0)
        }
        if http.statusCode == 401 {
            throw PairingExchangeError.rejected
        }
        guard http.statusCode == 200 else {
            throw PairingExchangeError.badResponse(http.statusCode)
        }
        guard let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let token = obj["token"] as? String,
              isValidDeviceToken(token) else {
            throw PairingExchangeError.badResponse(http.statusCode)
        }
        return token
    }

    private func request(_ path: String, method: String) -> URLRequest {
        var req = URLRequest(url: URL(string: baseURL + path)!)
        req.httpMethod = method
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        if let token, !token.isEmpty {
            req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        return req
    }

    /// Streams a chat completion, invoking onDelta for each content
    /// chunk as it arrives (Server-Sent-Events parsing of "data: {...}"
    /// lines), matching the Android client's streamChat exactly.
    func streamChat(model: String, messages: [ChatMessage], onDelta: @escaping (String) -> Void) async throws {
        var req = request("/v1/chat/completions", method: "POST")
        let payload: [String: Any] = [
            "model": model,
            "stream": true,
            "messages": messages.map { ["role": $0.role, "content": $0.content] },
        ]
        req.httpBody = try JSONSerialization.data(withJSONObject: payload)

        let (bytes, response) = try await session.bytes(for: req)
        if let http = response as? HTTPURLResponse, http.statusCode >= 400 {
            throw RunyxClientError.badResponse(http.statusCode)
        }

        for try await line in bytes.lines {
            guard line.hasPrefix("data: ") else { continue }
            let data = String(line.dropFirst("data: ".count))
            if data == "[DONE]" { continue }
            guard let jsonData = data.data(using: .utf8),
                  let chunk = try? JSONSerialization.jsonObject(with: jsonData) as? [String: Any],
                  let choices = chunk["choices"] as? [[String: Any]],
                  let first = choices.first,
                  let delta = first["delta"] as? [String: Any],
                  let content = delta["content"] as? String,
                  !content.isEmpty
            else { continue }
            onDelta(content)
        }
    }

    /// Fetches the dashboard stats (used on the home screen).
    func dashboard() async throws -> [String: Any] {
        let (data, response) = try await session.data(for: request("/api/runyx/dashboard", method: "GET"))
        if let http = response as? HTTPURLResponse, http.statusCode >= 400 {
            throw RunyxClientError.badResponse(http.statusCode)
        }
        guard let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw RunyxClientError.noBody
        }
        return obj
    }

    /// Lists installed models, for the model picker.
    func models() async throws -> [String] {
        let (data, response) = try await session.data(for: request("/v1/models", method: "GET"))
        if let http = response as? HTTPURLResponse, http.statusCode >= 400 {
            throw RunyxClientError.badResponse(http.statusCode)
        }
        guard let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any],
              let items = obj["data"] as? [[String: Any]] else {
            return []
        }
        return items.compactMap { $0["id"] as? String }
    }

    /// Fetches the paired PC's OS username (best-effort first name),
    /// for the Chat tab's time-of-day greeting -- same endpoint and
    /// same purpose as web/src/lib/Home.svelte's `api.whoami()`.
    func whoami() async throws -> String {
        let (data, response) = try await session.data(for: request("/api/runyx/whoami", method: "GET"))
        if let http = response as? HTTPURLResponse, http.statusCode >= 400 {
            throw RunyxClientError.badResponse(http.statusCode)
        }
        guard let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            return ""
        }
        return obj["first_name"] as? String ?? ""
    }

    /// Uploads a recorded audio clip for transcription (push-to-talk),
    /// mirroring android/.../VoiceRecorder.kt's multipart upload.
    func transcribe(audioFileURL: URL) async throws -> String {
        let boundary = "RunyxBoundary\(UUID().uuidString)"
        var req = request("/api/runyx/voice/transcribe", method: "POST")
        req.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")

        var body = Data()
        body.append("--\(boundary)\r\n".data(using: .utf8)!)
        body.append("Content-Disposition: form-data; name=\"file\"; filename=\"recording.m4a\"\r\n".data(using: .utf8)!)
        body.append("Content-Type: audio/mp4\r\n\r\n".data(using: .utf8)!)
        body.append(try Data(contentsOf: audioFileURL))
        body.append("\r\n--\(boundary)--\r\n".data(using: .utf8)!)

        let (data, response) = try await session.upload(for: req, from: body)
        if let http = response as? HTTPURLResponse, http.statusCode >= 400 {
            throw RunyxClientError.badResponse(http.statusCode)
        }
        guard let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            return ""
        }
        return obj["text"] as? String ?? ""
    }

    /// Uploads a file (photo, camera capture, or a document from
    /// Files) for the "+" attachment menu, mirroring
    /// web/src/lib/api.ts's uploadAttachment exactly -- same endpoint,
    /// same multipart shape, same response. The daemon converts images
    /// through its vision bridge and documents through its own
    /// converters; the caller only ever sees back the resulting text.
    func uploadAttachment(fileData: Data, fileName: String, mimeType: String) async throws -> AttachmentResult {
        let boundary = "RunyxBoundary\(UUID().uuidString)"
        var req = request("/api/runyx/attachments", method: "POST")
        req.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")

        var body = Data()
        body.append("--\(boundary)\r\n".data(using: .utf8)!)
        body.append("Content-Disposition: form-data; name=\"file\"; filename=\"\(sanitizedMultipartFileName(fileName))\"\r\n".data(using: .utf8)!)
        body.append("Content-Type: \(sanitizedMIMEType(mimeType))\r\n\r\n".data(using: .utf8)!)
        body.append(fileData)
        body.append("\r\n--\(boundary)--\r\n".data(using: .utf8)!)

        let (data, response) = try await session.upload(for: req, from: body)
        if let http = response as? HTTPURLResponse, http.statusCode >= 400 {
            throw RunyxClientError.badResponse(http.statusCode)
        }
        return try JSONDecoder().decode(AttachmentResult.self, from: data)
    }

    /// Asks this daemon's PC to let this phone control its screen,
    /// mouse, and keyboard (Desktop Control). Blocks until a human on
    /// that PC approves, denies, or the request expires (the request
    /// timeout below is intentionally long -- see internal/approval's
    /// DefaultTTL of 10 minutes -- since a human may not be looking at
    /// their PC right away).
    func requestDesktopControl(requesterLabel: String) async throws -> String {
        var req = request("/api/runyx/desktop/request", method: "POST")
        req.timeoutInterval = 11 * 60
        req.httpBody = try JSONSerialization.data(withJSONObject: ["RequesterLabel": requesterLabel])
        let (data, response) = try await session.data(for: req)
        if let http = response as? HTTPURLResponse, http.statusCode >= 400 {
            throw RunyxClientError.badResponse(http.statusCode)
        }
        guard let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any],
              let token = obj["token"] as? String else {
            throw RunyxClientError.noBody
        }
        return token
    }

    /// Fetches the controlled PC's current screen as PNG data.
    func desktopScreenshot(token: String) async throws -> Data {
        var req = request("/api/runyx/desktop/screenshot", method: "POST")
        req.httpBody = try JSONSerialization.data(withJSONObject: ["Token": token])
        let (data, response) = try await session.data(for: req)
        if let http = response as? HTTPURLResponse, http.statusCode >= 400 {
            throw RunyxClientError.badResponse(http.statusCode)
        }
        return data
    }

    /// Sends one input action (move/click/scroll/type/key) to the
    /// controlled PC. `extra` holds whichever of X/Y/Button/DY/Text/Key
    /// that action needs; see internal/api/desktop_endpoints.go.
    func desktopInput(token: String, action: String, extra: [String: Any] = [:]) async throws {
        var payload: [String: Any] = ["Token": token, "Action": action]
        for (k, v) in extra { payload[k] = v }
        var req = request("/api/runyx/desktop/input", method: "POST")
        req.httpBody = try JSONSerialization.data(withJSONObject: payload)
        let (_, response) = try await session.data(for: req)
        if let http = response as? HTTPURLResponse, http.statusCode >= 400 {
            throw RunyxClientError.badResponse(http.statusCode)
        }
    }

    /// Ends a Desktop Control session early. Best-effort: the session
    /// also expires on its own TTL, so a failure here isn't surfaced.
    func endDesktopControl(token: String) async {
        var req = request("/api/runyx/desktop/end", method: "POST")
        req.httpBody = try? JSONSerialization.data(withJSONObject: ["Token": token])
        _ = try? await session.data(for: req)
    }
}

/// Strips characters that could break out of a quoted multipart header
/// value (quotes, backslashes, CR/LF and other non-printable characters).
private func sanitizedMultipartFileName(_ name: String) -> String {
    let kept = name.unicodeScalars.filter { scalar in
        if scalar == "\"" || scalar == "\\" { return false }
        switch scalar.properties.generalCategory {
        case .control, .format, .lineSeparator, .paragraphSeparator, .surrogate, .unassigned, .privateUse:
            return false
        default:
            return true
        }
    }
    let cleaned = String(kept).trimmingCharacters(in: .whitespaces)
    return cleaned.isEmpty ? "file" : cleaned
}

private func sanitizedMIMEType(_ type: String) -> String {
    let allowed = type.range(of: "^[A-Za-z0-9!#$&^_.+-]+/[A-Za-z0-9!#$&^_.+-]+\\z", options: .regularExpression) != nil
    return allowed ? type : "application/octet-stream"
}

/// A conversation in the paired PC's history (same JSON as
/// web/src/lib/api.ts's Conversation, which uses Go's field names).
struct ConversationSummary: Decodable, Identifiable, Hashable {
    let id: String
    let title: String
    let model: String
    let updatedAt: String

    enum CodingKeys: String, CodingKey {
        case id = "ID", title = "Title", model = "Model", updatedAt = "UpdatedAt"
    }
}

struct StoredMessage: Decodable {
    let role: String
    let content: String

    enum CodingKeys: String, CodingKey {
        case role = "Role", content = "Content"
    }
}

/// A saved prompt the PC runs on a schedule (see internal/routines).
struct Routine: Decodable, Identifiable, Hashable {
    let id: String
    let name: String
    let cronExpr: String
    let prompt: String
    let model: String
    var enabled: Bool

    enum CodingKeys: String, CodingKey {
        case id = "ID", name = "Name", cronExpr = "CronExpr", prompt = "Prompt", model = "Model", enabled = "Enabled"
    }
}

struct RoutineRun: Decodable, Identifiable {
    let id: String
    let startedAt: String
    let output: String
    let error: String

    enum CodingKeys: String, CodingKey {
        case id = "ID", startedAt = "StartedAt", output = "Output", error = "Error"
    }
}

/// The daemon's error body, so a rejected request (e.g. a too-frequent
/// routine schedule) can show the PC's own explanation.
private struct ErrorBody: Decodable {
    let error: String
}

enum RunyxAPIError: LocalizedError {
    case server(Int, String)

    var errorDescription: String? {
        switch self {
        case .server(let code, let message): return message.isEmpty ? "request failed: HTTP \(code)" : message
        }
    }
}

extension RunyxClient {
    private func send(_ path: String, method: String, body: [String: Any]? = nil) async throws -> Data {
        var req = request(path, method: method)
        if let body {
            req.httpBody = try JSONSerialization.data(withJSONObject: body)
        }
        let (data, response) = try await session.data(for: req)
        if let http = response as? HTTPURLResponse, http.statusCode >= 400 {
            let message = (try? JSONDecoder().decode(ErrorBody.self, from: data))?.error ?? ""
            throw RunyxAPIError.server(http.statusCode, message)
        }
        return data
    }

    func listConversations() async throws -> [ConversationSummary] {
        let data = try await send("/api/runyx/conversations", method: "GET")
        return (try? JSONDecoder().decode([ConversationSummary].self, from: data)) ?? []
    }

    func newConversation(title: String, model: String) async throws -> ConversationSummary {
        let data = try await send("/api/runyx/conversations", method: "POST", body: ["Title": title, "Model": model])
        return try JSONDecoder().decode(ConversationSummary.self, from: data)
    }

    func conversationMessages(id: String) async throws -> [StoredMessage] {
        let data = try await send("/api/runyx/conversations/\(id)/messages", method: "GET")
        return (try? JSONDecoder().decode([StoredMessage].self, from: data)) ?? []
    }

    func addMessage(conversationID: String, role: String, content: String) async throws {
        _ = try await send("/api/runyx/conversations/\(conversationID)/messages", method: "POST", body: ["Role": role, "Content": content])
    }

    func listRoutines() async throws -> [Routine] {
        let data = try await send("/api/runyx/routines", method: "GET")
        return (try? JSONDecoder().decode([Routine].self, from: data)) ?? []
    }

    func createRoutine(name: String, cronExpr: String, prompt: String, model: String) async throws {
        _ = try await send("/api/runyx/routines", method: "POST", body: ["Name": name, "CronExpr": cronExpr, "Prompt": prompt, "Model": model])
    }

    func setRoutineEnabled(id: String, enabled: Bool) async throws {
        _ = try await send("/api/runyx/routines/\(id)/toggle", method: "POST", body: ["Enabled": enabled])
    }

    func deleteRoutine(id: String) async throws {
        _ = try await send("/api/runyx/routines/\(id)", method: "DELETE")
    }

    func runRoutineNow(id: String) async throws {
        _ = try await send("/api/runyx/routines/\(id)/run-now", method: "POST")
    }

    func routineRuns(id: String) async throws -> [RoutineRun] {
        let data = try await send("/api/runyx/routines/\(id)/runs", method: "GET")
        return (try? JSONDecoder().decode([RoutineRun].self, from: data)) ?? []
    }

    func permissionMode() async throws -> String {
        let data = try await send("/api/runyx/permission-mode", method: "GET")
        let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any]
        return obj?["mode"] as? String ?? "ask"
    }
}
