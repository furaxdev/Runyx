import Foundation

/// Runyx Code (internal/codesession on the PC): coding sessions that run
/// on the PC, in a project folder, and that this phone can start, follow
/// live and approve.
struct CodeStatusInfo: Decodable {
    let enabled: Bool
    let projects: [String]
}

struct CodeEvent: Decodable, Identifiable, Hashable {
    let seq: Int
    let kind: String
    let text: String
    let tool: String?
    let approvalID: String?
    let detail: String?
    let needsPC: Bool?
    let decision: String?

    var id: Int { seq }

    enum CodingKeys: String, CodingKey {
        case seq, kind, text, tool, detail, decision
        case approvalID = "approval_id"
        case needsPC = "needs_pc"
    }
}

struct CodeSession: Decodable, Identifiable, Hashable {
    let id: String
    let title: String
    let project: String
    let model: String
    let status: String
    let pinned: Bool
    let origin: String
    let preview: String
    let version: Int
    let mascot: String?
    let mascotTool: String?
    let mascotSince: String?
    let events: [CodeEvent]?

    enum CodingKeys: String, CodingKey {
        case id, title, project, model, status, pinned, origin, preview, version, mascot, events
        case mascotTool = "mascot_tool"
        case mascotSince = "mascot_since"
    }

    /// The mascot for this session, as the PC reports it; "done" turns
    /// back into idle 4 s after it started (the Runyx Code plan).
    func mascotState(now: Date = Date()) -> MascotState {
        switch mascot {
        case "thinking": return .thinking
        case "working": return .working
        case "waiting": return .idle
        case "error": return .error
        case "done":
            if let since = mascotSince.flatMap(CodeSession.parseDate), now.timeIntervalSince(since) < 4 {
                return .done
            }
            return .idle
        default: return .idle
        }
    }

    /// What the mascot is doing, in words, while a turn runs.
    var mascotCaption: String? {
        switch mascot {
        case "thinking": return "Runyx réfléchit…"
        case "working":
            switch mascotTool {
            case "read_file": return "Lit un fichier…"
            case "list_dir": return "Parcourt le projet…"
            case "write_file": return "Écrit un fichier…"
            case "run_command", "command": return "Lance une commande…"
            default: return "Travaille…"
            }
        case "waiting": return "Attend ta validation"
        default: return nil
        }
    }

    private static func parseDate(_ s: String) -> Date? {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f.date(from: s) ?? ISO8601DateFormatter().date(from: s)
    }

    var isWaiting: Bool { status == "waiting" }
    var isRunning: Bool { status == "running" }
    var isBusy: Bool { isWaiting || isRunning }
    var projectLabel: String { project.isEmpty ? "Dossier racine" : project }

    /// The list subtitle, like the Claude app's "Vous attend · …".
    var subtitle: String {
        let state: String
        switch status {
        case "waiting": state = "Vous attend"
        case "running": state = "En cours"
        case "error": state = "Erreur"
        default: state = projectLabel
        }
        return preview.isEmpty ? state : "\(state) · \(preview)"
    }

    static func == (a: CodeSession, b: CodeSession) -> Bool { a.id == b.id && a.version == b.version }
    func hash(into hasher: inout Hasher) { hasher.combine(id) }
}

extension RunyxClient {
    func codeStatus() async throws -> CodeStatusInfo {
        let data = try await send("/api/runyx/code/status", method: "GET")
        return try JSONDecoder().decode(CodeStatusInfo.self, from: data)
    }

    func codeSessions() async throws -> [CodeSession] {
        let data = try await send("/api/runyx/code/sessions", method: "GET")
        return try JSONDecoder().decode([CodeSession].self, from: data)
    }

    func createCodeSession(project: String, model: String, prompt: String) async throws -> CodeSession {
        let data = try await send("/api/runyx/code/sessions", method: "POST",
                                  body: ["project": project, "model": model, "prompt": prompt])
        return try JSONDecoder().decode(CodeSession.self, from: data)
    }

    /// With knownVersion, the PC holds the request (up to ~25 s) until
    /// the session changes, so the screen follows it live.
    func codeSession(id: String, knownVersion: Int? = nil) async throws -> CodeSession {
        var path = "/api/runyx/code/sessions/\(id)"
        if let knownVersion { path += "?wait=1&version=\(knownVersion)" }
        let data = try await send(path, method: "GET")
        return try JSONDecoder().decode(CodeSession.self, from: data)
    }

    func sendCodeMessage(id: String, text: String) async throws {
        _ = try await send("/api/runyx/code/sessions/\(id)/messages", method: "POST", body: ["text": text])
    }

    func stopCodeSession(id: String) async throws {
        _ = try await send("/api/runyx/code/sessions/\(id)/stop", method: "POST")
    }

    func pinCodeSession(id: String, pinned: Bool) async throws {
        _ = try await send("/api/runyx/code/sessions/\(id)/pin", method: "POST", body: ["pinned": pinned])
    }

    func deleteCodeSession(id: String) async throws {
        _ = try await send("/api/runyx/code/sessions/\(id)", method: "DELETE")
    }

    func decideCodeApproval(sessionID: String, approvalID: String, allow: Bool) async throws {
        _ = try await send("/api/runyx/code/sessions/\(sessionID)/approvals/\(approvalID)", method: "POST", body: ["allow": allow])
    }
}
