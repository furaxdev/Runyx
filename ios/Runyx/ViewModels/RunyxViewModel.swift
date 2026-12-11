import Foundation
import Observation

/// One message in the on-screen transcript.
struct UIMessage: Identifiable {
    let id = UUID()
    let role: String
    let content: String
}

/// Holds pairing state and drives chat against the paired PC. Mirrors
/// android/.../RunyxViewModel.kt's responsibilities, adapted to
/// Swift's Observation framework instead of Compose state.
@MainActor
@Observable
final class RunyxViewModel {
    var paired: PairedHost?
    var pairingError: String?
    /// Shown on the pairing screen when an old (pre-TLS) pairing was discarded.
    var pairingNotice: String?
    var isPairing = false

    var messages: [UIMessage] = []
    var liveReply: String = ""
    var isStreaming = false
    var selectedModel: String?
    var availableModels: [String] = []
    var chatError: String?

    var isRecording = false
    var isTranscribing = false

    /// Files picked from the "+" menu (camera, Photos, Files), already
    /// converted to text by the daemon and waiting to ride along with
    /// the next sent message -- same two-step flow (upload now, merge
    /// into the message text at send time) as web/src/lib/Chat.svelte's
    /// sendMessage.
    var pendingAttachments: [AttachmentResult] = []
    var isUploadingAttachment = false

    /// The paired PC's OS username, best-effort, for the Chat tab's
    /// greeting (see HomeGreetingView.swift). Empty until fetched, in
    /// which case the greeting just omits the name.
    var firstName: String = ""

    /// The drawer's Recents, newest first, and the chat they map to.
    var conversations: [ConversationSummary] = []
    var currentConversationID: String?

    /// The PC's permission mode ("ask", "plan", "auto", "bypass").
    var permissionMode: String = "ask"

    private let store = PairingStore()
    private var client: RunyxClient?
    private var streamTask: Task<Void, Never>?
    // Bumped by newChat(), so a reply still arriving for the previous
    // chat can't land in the new one.
    private var chatGeneration = UUID()

    func start() {
        paired = store.load()
        if store.discardedLegacyPairing {
            pairingNotice = "Runyx utilise désormais une connexion chiffrée : appairez à nouveau ce téléphone."
        }
        if let paired {
            client = RunyxClient(baseURL: paired.baseURL, token: paired.token, fingerprint: paired.fingerprint)
            Task { await loadModels() }
        }
    }

    /// Parses the QR payload, then exchanges its single-use code for a
    /// device token over pinned TLS before saving the pairing.
    func pairWithCode(_ rawCode: String) {
        guard !isPairing else { return }
        pairingError = nil
        let request: PairingRequest
        do {
            request = try parsePairingURL(rawCode.trimmingCharacters(in: .whitespacesAndNewlines))
        } catch {
            pairingError = error.localizedDescription
            return
        }
        isPairing = true
        Task {
            do {
                let token = try await RunyxClient.exchangePairingCode(request)
                let host = PairedHost(host: request.host, port: request.port, token: token, fingerprint: request.fingerprint)
                store.save(host)
                pairingNotice = nil
                isPairing = false
                paired = host
                client = RunyxClient(baseURL: host.baseURL, token: host.token, fingerprint: host.fingerprint)
                await loadModels()
            } catch {
                isPairing = false
                pairingError = (error as? LocalizedError)?.errorDescription
                    ?? "L'appairage a échoué. Réessayez avec un nouveau QR code."
            }
        }
    }

    func unpair() {
        store.clear()
        paired = nil
        client = nil
        newChat()
        conversations = []
    }

    private func loadModels() async {
        guard let client else { return }
        do {
            availableModels = try await client.models()
            if selectedModel == nil { selectedModel = availableModels.first }
        } catch {
            chatError = "Could not reach the paired PC: \(error.localizedDescription)"
        }
        // Best-effort: a missing/failed whoami just means an anonymous
        // greeting, never worth surfacing as a chatError.
        firstName = (try? await client.whoami()) ?? ""
        await refreshConversations()
    }

    /// Uploads one picked file through the "+" menu and queues its
    /// converted text as a pending attachment. Errors (no vision model
    /// configured, an unsupported file type) surface as chatError
    /// rather than silently dropping the attachment, since the user
    /// otherwise has no sign anything happened.
    func addAttachment(fileData: Data, fileName: String, mimeType: String) {
        guard let client else { return }
        isUploadingAttachment = true
        Task {
            do {
                let result = try await client.uploadAttachment(fileData: fileData, fileName: fileName, mimeType: mimeType)
                pendingAttachments.append(result)
            } catch {
                chatError = "\(fileName): \(error.localizedDescription)"
            }
            isUploadingAttachment = false
        }
    }

    func removeAttachment(_ attachment: AttachmentResult) {
        pendingAttachments.removeAll { $0.id == attachment.id }
    }

    /// Sends a user message (optionally pre-filled from a Share Sheet
    /// extension) and streams the assistant's reply. Any pending
    /// attachments ride along, appended to the message text exactly as
    /// web/src/lib/Chat.svelte's sendMessage does, so both clients send
    /// the model the identical shape.
    func send(_ text: String) {
        guard let client, let model = selectedModel, !text.isEmpty || !pendingAttachments.isEmpty else { return }

        var fullContent = text
        for attachment in pendingAttachments {
            fullContent += "\n\n[Attachment: \(attachment.fileName)]\n\(attachment.text)"
        }
        pendingAttachments = []

        messages.append(UIMessage(role: "user", content: fullContent))
        isStreaming = true
        liveReply = ""
        chatError = nil

        let history = messages.map { ChatMessage(role: $0.role, content: $0.content) }
        streamTask?.cancel()
        let generation = chatGeneration
        streamTask = Task {
            let conversationID = await persist(role: "user", content: fullContent, titleHint: text, model: model)
            var reply: String?
            do {
                try await client.streamChat(model: model, messages: history) { [weak self] delta in
                    guard let self else { return }
                    Task { @MainActor in self.liveReply += delta }
                }
                reply = liveReply
            } catch is CancellationError {
                reply = liveReply.isEmpty ? nil : liveReply
            } catch let urlError as URLError where urlError.code == .cancelled {
                // Task cancellation sometimes surfaces as URLError(.cancelled)
                // rather than CancellationError, depending on where in
                // URLSession's async bytes iteration the cancellation lands.
                reply = liveReply.isEmpty ? nil : liveReply
            } catch {
                guard generation == chatGeneration else { return }
                let content = liveReply.isEmpty
                    ? "[error: \(error.localizedDescription)]"
                    : "\(liveReply)\n\n[error: \(error.localizedDescription)]"
                messages.append(UIMessage(role: "assistant", content: content))
            }
            if let reply, let conversationID {
                try? await client.addMessage(conversationID: conversationID, role: "assistant", content: reply)
            }
            guard generation == chatGeneration else { return }
            if let reply {
                messages.append(UIMessage(role: "assistant", content: reply))
            }
            isStreaming = false
            liveReply = ""
            await refreshConversations()
        }
    }

    /// Saves a message to the PC's history (creating the conversation on
    /// the first message), like the web UI does, so chats from the phone
    /// show up in the drawer's Recents and on the PC. Best-effort: a PC
    /// without history storage still chats, it just doesn't remember.
    private func persist(role: String, content: String, titleHint: String, model: String) async -> String? {
        guard let client else { return nil }
        if currentConversationID == nil {
            let trimmed = titleHint.trimmingCharacters(in: .whitespacesAndNewlines)
            let title = trimmed.isEmpty ? "New chat" : String(trimmed.prefix(60))
            currentConversationID = try? await client.newConversation(title: title, model: model).id
        }
        guard let id = currentConversationID else { return nil }
        try? await client.addMessage(conversationID: id, role: role, content: content)
        return id
    }

    /// Starts a fresh, empty chat (the drawer's and toolbar's "New chat").
    func newChat() {
        streamTask?.cancel()
        chatGeneration = UUID()
        messages = []
        liveReply = ""
        isStreaming = false
        pendingAttachments = []
        chatError = nil
        currentConversationID = nil
    }

    /// Loads a past conversation from the PC's history into the chat.
    func openConversation(_ conversation: ConversationSummary) {
        guard let client else { return }
        newChat()
        currentConversationID = conversation.id
        if !conversation.model.isEmpty, availableModels.contains(conversation.model) {
            selectedModel = conversation.model
        }
        Task {
            do {
                let stored = try await client.conversationMessages(id: conversation.id)
                guard currentConversationID == conversation.id else { return }
                messages = stored.map { UIMessage(role: $0.role, content: $0.content) }
            } catch {
                chatError = "Could not load this conversation: \(error.localizedDescription)"
            }
        }
    }

    /// Refreshes what the drawer shows: recent conversations and the PC's
    /// permission mode (read-only here; only the PC can change it).
    func refreshConversations() async {
        guard let client else { return }
        if let list = try? await client.listConversations() {
            conversations = list.sorted { $0.updatedAt > $1.updatedAt }
        }
        if let mode = try? await client.permissionMode() {
            permissionMode = mode
        }
    }

    var permissionModeLabel: String {
        switch permissionMode {
        case "plan": return "Lecture seule"
        case "auto": return "Auto"
        case "bypass": return "Tout autoriser"
        default: return "Demander"
        }
    }

    func stopStreaming() {
        streamTask?.cancel()
    }

    /// Exposes the current client to VoiceRecorder's upload step,
    /// without making the client itself a public stored property (the
    /// rest of the app only ever needs it indirectly, through this
    /// view model's own send/loadModels).
    func currentClient() -> RunyxClient? { client }

    /// Called once a voice recording has been transcribed.
    func onTranscribed(_ text: String) {
        isTranscribing = false
        if !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            send(text)
        }
    }
}
