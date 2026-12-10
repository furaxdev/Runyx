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

    var messages: [UIMessage] = []
    var liveReply: String = ""
    var isStreaming = false
    var selectedModel: String?
    var availableModels: [String] = []
    var chatError: String?

    var isRecording = false
    var isTranscribing = false

    /// The paired PC's OS username, best-effort, for the Chat tab's
    /// greeting (see HomeGreetingView.swift). Empty until fetched, in
    /// which case the greeting just omits the name.
    var firstName: String = ""

    private let store = PairingStore()
    private var client: RunyxClient?
    private var streamTask: Task<Void, Never>?

    func start() {
        paired = store.load()
        if let paired {
            client = RunyxClient(baseURL: paired.baseURL, token: paired.token)
            Task { await loadModels() }
        }
    }

    func pairWithCode(_ rawCode: String) {
        pairingError = nil
        do {
            let host = try parsePairingURL(rawCode)
            store.save(host)
            paired = host
            client = RunyxClient(baseURL: host.baseURL, token: host.token)
            Task { await loadModels() }
        } catch {
            pairingError = error.localizedDescription
        }
    }

    func unpair() {
        store.clear()
        paired = nil
        client = nil
        messages = []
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
    }

    /// Sends a user message (optionally pre-filled from a Share Sheet
    /// extension) and streams the assistant's reply.
    func send(_ text: String) {
        guard let client, let model = selectedModel, !text.isEmpty else { return }

        messages.append(UIMessage(role: "user", content: text))
        isStreaming = true
        liveReply = ""
        chatError = nil

        streamTask?.cancel()
        streamTask = Task {
            do {
                let history = messages.map { ChatMessage(role: $0.role, content: $0.content) }
                try await client.streamChat(model: model, messages: history) { [weak self] delta in
                    guard let self else { return }
                    Task { @MainActor in self.liveReply += delta }
                }
                messages.append(UIMessage(role: "assistant", content: liveReply))
            } catch is CancellationError {
                if !liveReply.isEmpty {
                    messages.append(UIMessage(role: "assistant", content: liveReply))
                }
            } catch let urlError as URLError where urlError.code == .cancelled {
                // Task cancellation sometimes surfaces as URLError(.cancelled)
                // rather than CancellationError, depending on where in
                // URLSession's async bytes iteration the cancellation lands.
                if !liveReply.isEmpty {
                    messages.append(UIMessage(role: "assistant", content: liveReply))
                }
            } catch {
                let content = liveReply.isEmpty
                    ? "[error: \(error.localizedDescription)]"
                    : "\(liveReply)\n\n[error: \(error.localizedDescription)]"
                messages.append(UIMessage(role: "assistant", content: content))
            }
            isStreaming = false
            liveReply = ""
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
