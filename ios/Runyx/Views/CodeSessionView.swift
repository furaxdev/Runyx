import SwiftUI

/// One Runyx Code session, followed live: the conversation, each tool the
/// model used, and approval cards to allow or refuse a command or a file
/// write from the phone. Commands that run inline code (python -c, node -e…)
/// can only be allowed on the PC; the phone can still refuse them.
struct CodeSessionView: View {
    @Bindable var viewModel: RunyxViewModel
    let sessionID: String
    let initialTitle: String

    @State private var session: CodeSession?
    @State private var error: String?
    @State private var reply = ""
    @State private var deciding: Set<String> = []

    private var events: [CodeEvent] { session?.events ?? [] }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 12) {
                    if let session {
                        Text("\(session.projectLabel) · \(session.model) · lancée depuis \(session.origin == "pc" ? "le PC" : session.origin)")
                            .font(.caption)
                            .foregroundStyle(RunyxColor.textMuted)
                    }
                    ForEach(events) { event in
                        eventView(event).id(event.seq)
                    }
                    if let session, let caption = session.mascotCaption {
                        HStack(spacing: 10) {
                            MascotView(state: session.mascotState(), pixelSize: 2)
                            Text(caption)
                                .font(.subheadline)
                                .foregroundStyle(RunyxColor.textMuted)
                            if session.isWaiting {
                                Image(systemName: "hand.raised")
                                    .foregroundStyle(RunyxColor.accent)
                            }
                        }
                        .id(Int.max)
                    } else if let session, session.mascot == "done" || session.mascot == "error" {
                        // A short "done" (or "error") moment after the turn;
                        // TimelineView turns done back into idle after 4 s.
                        TimelineView(.periodic(from: .now, by: 1)) { context in
                            MascotView(state: session.mascotState(now: context.date), pixelSize: 2)
                        }
                        .id(Int.max)
                    }
                    if let error {
                        Text(error)
                            .font(.footnote)
                            .foregroundStyle(RunyxColor.error)
                    }
                }
                .padding(16)
            }
            .onChange(of: events.last?.seq) { _, last in
                if let last { withAnimation { proxy.scrollTo(last, anchor: .bottom) } }
            }
        }
        .background(RunyxColor.background)
        .navigationTitle(session?.title ?? initialTitle)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if session?.isBusy == true {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Arrêter", systemImage: "stop.circle") { stop() }
                }
            }
        }
        .safeAreaInset(edge: .bottom) { composer }
        .task { await follow() }
    }

    // MARK: - Events

    @ViewBuilder
    private func eventView(_ event: CodeEvent) -> some View {
        switch event.kind {
        case "user":
            HStack {
                Spacer(minLength: 48)
                Text(event.text)
                    .foregroundStyle(RunyxColor.text)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 10)
                    .background(RunyxColor.surfaceSunken, in: .rect(cornerRadius: 18))
            }
        case "assistant":
            Text(LocalizedStringKey(event.text))
                .foregroundStyle(RunyxColor.text)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
        case "tool":
            Label {
                Text(event.text)
                    .font(.footnote.monospaced())
                    .lineLimit(2)
            } icon: {
                Image(systemName: toolIcon(event.tool))
            }
            .foregroundStyle(RunyxColor.textMuted)
        case "approval":
            approvalCard(event)
        default:
            Label(event.text, systemImage: "exclamationmark.triangle")
                .font(.footnote)
                .foregroundStyle(RunyxColor.error)
        }
    }

    private func toolIcon(_ tool: String?) -> String {
        switch tool {
        case "list_dir": return "folder"
        case "read_file": return "doc.text"
        case "write_file": return "square.and.pencil"
        case "run_command": return "terminal"
        default: return "wrench.and.screwdriver"
        }
    }

    private func approvalCard(_ event: CodeEvent) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Label(event.text, systemImage: "hand.raised")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(RunyxColor.text)
            if let detail = event.detail {
                ScrollView(.horizontal) {
                    Text(detail)
                        .font(.caption.monospaced())
                        .foregroundStyle(RunyxColor.textMuted)
                        .textSelection(.enabled)
                        .lineLimit(14)
                        .fixedSize(horizontal: true, vertical: false)
                }
                .padding(10)
                .background(RunyxColor.surfaceSunken, in: .rect(cornerRadius: 10))
            }
            switch event.decision ?? "" {
            case "":
                if event.needsPC == true {
                    Text("Cette commande exécute du code en ligne : elle ne peut être autorisée que sur le PC.")
                        .font(.footnote)
                        .foregroundStyle(RunyxColor.textMuted)
                }
                HStack {
                    Button("Refuser", role: .destructive) { decide(event, allow: false) }
                        .buttonStyle(.bordered)
                    if event.needsPC != true {
                        Button("Autoriser") { decide(event, allow: true) }
                            .buttonStyle(.borderedProminent)
                            .tint(RunyxColor.accent)
                    }
                }
                .disabled(deciding.contains(event.approvalID ?? ""))
            case "allowed":
                Label("Autorisé", systemImage: "checkmark.circle").font(.footnote).foregroundStyle(.green)
            case "denied":
                Label("Refusé", systemImage: "xmark.circle").font(.footnote).foregroundStyle(RunyxColor.error)
            default:
                Label("Expiré", systemImage: "clock").font(.footnote).foregroundStyle(RunyxColor.textMuted)
            }
        }
        .padding(14)
        .background(RunyxColor.surface, in: .rect(cornerRadius: 16))
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(RunyxColor.border))
    }

    // MARK: - Composer

    private var canReply: Bool {
        session?.isBusy == false && !reply.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    private var composer: some View {
        GlassEffectContainer(spacing: 8) {
            HStack(spacing: 10) {
                TextField(session?.isBusy == true ? "Runyx travaille…" : "Répondre", text: $reply, axis: .vertical)
                    .lineLimit(1...5)
                    .padding(.leading, 6)
                Button {
                    send()
                } label: {
                    Image(systemName: "arrow.up")
                        .font(.body.weight(.semibold))
                        .foregroundStyle(canReply ? RunyxColor.accentContrast : RunyxColor.textMuted)
                        .frame(width: 34, height: 34)
                        .glassEffect(canReply ? Glass.regular.tint(RunyxColor.accent).interactive() : Glass.regular.interactive(), in: .circle)
                }
                .buttonStyle(.plain)
                .disabled(!canReply)
                .accessibilityLabel("Envoyer")
            }
            .padding(10)
            .glassEffect(in: .rect(cornerRadius: 26))
        }
        .padding(.horizontal, 12)
        .padding(.bottom, 8)
    }

    // MARK: - Data

    /// Long-polls the PC: each request returns as soon as the session
    /// changes (or after ~25 s), so this screen stays live without hammering.
    private func follow() async {
        while !Task.isCancelled {
            guard let client = viewModel.currentClient() else { return }
            do {
                session = try await client.codeSession(id: sessionID, knownVersion: session?.version)
                error = nil
            } catch {
                if Task.isCancelled { return }
                self.error = error.localizedDescription
                try? await Task.sleep(for: .seconds(3))
            }
        }
    }

    private func refresh() async {
        guard let client = viewModel.currentClient() else { return }
        if let fresh = try? await client.codeSession(id: sessionID) { session = fresh }
    }

    private func decide(_ event: CodeEvent, allow: Bool) {
        guard let client = viewModel.currentClient(), let approvalID = event.approvalID else { return }
        deciding.insert(approvalID)
        Task {
            defer { deciding.remove(approvalID) }
            do {
                try await client.decideCodeApproval(sessionID: sessionID, approvalID: approvalID, allow: allow)
                await refresh()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    private func send() {
        guard let client = viewModel.currentClient() else { return }
        let text = reply.trimmingCharacters(in: .whitespacesAndNewlines)
        Task {
            do {
                try await client.sendCodeMessage(id: sessionID, text: text)
                reply = ""
                await refresh()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    private func stop() {
        guard let client = viewModel.currentClient() else { return }
        Task {
            try? await client.stopCodeSession(id: sessionID)
            await refresh()
        }
    }
}
