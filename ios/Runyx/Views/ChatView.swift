import PhotosUI
import SwiftUI
import UniformTypeIdentifiers

/// Main chat screen: text input, push-to-talk mic, and streamed
/// replies. Mirrors android/.../ChatScreen.kt. Liquid Glass is used on
/// the floating composer bar and its controls (the "control layer"),
/// not on every message bubble -- matching Apple's own guidance that
/// glass belongs on the navigation/control layer floating above
/// content, not as a content treatment itself.
struct ChatView: View {
    @Bindable var viewModel: RunyxViewModel
    @State private var input = ""
    /// After a reply the mascot celebrates (or frowns) for a moment.
    @State private var mascotFlash: MascotState?
    @State private var voiceRecorder = VoiceRecorder()
    @FocusState private var inputFocused: Bool
    @State private var showCamera = false
    @State private var showFileImporter = false
    @State private var photosPickerItem: PhotosPickerItem?

    private var leadingButtonIcon: String {
        if viewModel.isStreaming { return "stop.fill" }
        if viewModel.isRecording { return "stop.fill" }
        return "mic.fill"
    }

    var body: some View {
        VStack(spacing: 0) {
            if viewModel.messages.isEmpty && !viewModel.isStreaming {
                HomeGreetingView(firstName: viewModel.firstName,
                                 mascot: viewModel.availableModels.isEmpty && viewModel.chatError != nil ? .sleep : .idle) { prompt in
                    input = prompt
                    inputFocused = true
                }
            } else {
                ScrollViewReader { proxy in
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 10) {
                            ForEach(viewModel.messages) { message in
                                MessageBubble(role: message.role, text: message.content)
                                    .id(message.id)
                            }
                            if viewModel.isStreaming {
                                if viewModel.liveReply.isEmpty {
                                    TypingIndicator()
                                } else {
                                    HStack(alignment: .bottom, spacing: 8) {
                                        MascotView(state: .working, pixelSize: 1.5)
                                        MessageBubble(role: "assistant", text: viewModel.liveReply, streaming: true)
                                    }
                                    .id("live-reply")
                                }
                            } else if let mascotFlash {
                                MascotView(state: mascotFlash, pixelSize: 1.5)
                                    .transition(.opacity)
                                    .id("mascot-flash")
                            }
                        }
                        .padding(12)
                    }
                    .onChange(of: viewModel.messages.count) { _, _ in scrollToEnd(proxy) }
                    .onChange(of: viewModel.liveReply) { _, _ in scrollToEnd(proxy) }
                    .onChange(of: viewModel.isStreaming) { wasStreaming, isStreaming in
                        guard wasStreaming, !isStreaming else {
                            if isStreaming { mascotFlash = nil }
                            return
                        }
                        let flash: MascotState = viewModel.chatError == nil ? .done : .error
                        mascotFlash = flash
                        Task {
                            try? await Task.sleep(for: .seconds(flash == .done ? 3 : 8))
                            if mascotFlash == flash { withAnimation { mascotFlash = nil } }
                        }
                    }
                }
            }

            if let error = viewModel.chatError {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(RunyxColor.error)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 4)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }

            composer
        }
        .background(RunyxColor.background)
        .navigationTitle(viewModel.selectedModel ?? "Runyx")
        .navigationBarTitleDisplayMode(.inline)
        .fullScreenCover(isPresented: $showCamera) {
            CameraCaptureView { data in
                viewModel.addAttachment(fileData: data, fileName: "photo.jpg", mimeType: "image/jpeg")
            }
            .ignoresSafeArea()
        }
        .fileImporter(isPresented: $showFileImporter, allowedContentTypes: [.item]) { result in
            guard let url = try? result.get() else { return }
            guard url.startAccessingSecurityScopedResource() else { return }
            defer { url.stopAccessingSecurityScopedResource() }
            guard let data = try? Data(contentsOf: url) else { return }
            let mimeType = UTType(filenameExtension: url.pathExtension)?.preferredMIMEType ?? "application/octet-stream"
            viewModel.addAttachment(fileData: data, fileName: url.lastPathComponent, mimeType: mimeType)
        }
        .onChange(of: photosPickerItem) { _, item in
            guard let item else { return }
            Task {
                if let data = try? await item.loadTransferable(type: Data.self) {
                    viewModel.addAttachment(fileData: data, fileName: "photo.jpg", mimeType: "image/jpeg")
                }
                photosPickerItem = nil
            }
        }
    }

    // Model picker, attachment chips, and the composer row (model / "+"
    // / mic / send, all one box), matching the Claude app's composer.
    private var composer: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !viewModel.pendingAttachments.isEmpty {
                attachmentChips
            }

            // One box, like the Claude app's composer: the text on its own
            // full-width line, every control on the row below it. The box
            // and its buttons are Liquid Glass in one container, so the
            // buttons' glass blends with the box instead of stacking on it.
            GlassEffectContainer(spacing: 8) {
                VStack(alignment: .leading, spacing: 10) {
                    TextField(viewModel.isStreaming ? "(waiting for reply...)" : "Type a message...", text: $input, axis: .vertical)
                        .lineLimit(1...6)
                        .focused($inputFocused)
                        .disabled(viewModel.isTranscribing)
                        .padding(.horizontal, 6)
                        .padding(.top, 4)

                    HStack(spacing: 8) {
                        attachMenu
                        modelMenu
                        Spacer(minLength: 0)
                        micButton
                        sendButton
                    }
                }
                .padding(12)
                .glassEffect(in: .rect(cornerRadius: 26))
            }
        }
        .padding(.horizontal, 12)
        .padding(.bottom, 8)
    }

    private var attachMenu: some View {
        Menu {
            Button {
                showCamera = true
            } label: {
                Label("Appareil photo", systemImage: "camera")
            }
            PhotosPicker(selection: $photosPickerItem, matching: .images) {
                Label("Photos", systemImage: "photo.on.rectangle")
            }
            Button {
                showFileImporter = true
            } label: {
                Label("Fichiers", systemImage: "doc")
            }
            Divider()
            // Read-only on purpose: only the PC itself can change the
            // permission mode (see docs/SECURITY.md).
            Button {} label: {
                Label("Autorisation : \(viewModel.permissionModeLabel)", systemImage: "forward.end.alt")
            }
            .disabled(true)
        } label: {
            glassCircle("plus", foreground: RunyxColor.text)
        }
        .buttonStyle(.plain)
        .disabled(viewModel.isUploadingAttachment)
        .accessibilityLabel("Ajouter")
    }

    // The pill hugs its label, so long model names are shortened here
    // rather than letting the pill stretch across the row.
    private var shortModelName: String {
        guard let name = viewModel.selectedModel else { return "Modèle" }
        return name.count > 18 ? String(name.prefix(17)) + "…" : name
    }

    /// The model switcher, inside the composer like the Claude app's.
    private var modelMenu: some View {
        Menu {
            ForEach(viewModel.availableModels, id: \.self) { name in
                Button {
                    viewModel.selectedModel = name
                } label: {
                    if name == viewModel.selectedModel {
                        Label(name, systemImage: "checkmark")
                    } else {
                        Text(name)
                    }
                }
            }
        } label: {
            HStack(spacing: 4) {
                Text(shortModelName)
                    .lineLimit(1)
                Image(systemName: "chevron.down")
                    .font(.caption2.weight(.semibold))
            }
            .font(.subheadline)
            .foregroundStyle(RunyxColor.textMuted)
            .padding(.horizontal, 10)
            .frame(height: 34)
            .fixedSize()
            .glassEffect(.regular.interactive(), in: .capsule)
        }
        .buttonStyle(.plain)
        .disabled(viewModel.availableModels.isEmpty)
        .accessibilityLabel("Modèle")
    }

    private var micButton: some View {
        Button {
            if viewModel.isStreaming {
                viewModel.stopStreaming()
            } else {
                toggleRecording()
            }
        } label: {
            let active = viewModel.isRecording || viewModel.isStreaming
            glassCircle(leadingButtonIcon,
                        foreground: active ? .white : RunyxColor.text,
                        tint: active ? RunyxColor.error : nil)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(viewModel.isStreaming ? "Arrêter" : "Dicter")
    }

    private var canSend: Bool {
        !(input.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && viewModel.pendingAttachments.isEmpty) && !viewModel.isStreaming
    }

    private var sendButton: some View {
        Button {
            let text = input
            input = ""
            viewModel.send(text)
        } label: {
            glassCircle("arrow.up",
                        foreground: canSend ? RunyxColor.accentContrast : RunyxColor.textMuted,
                        tint: canSend ? RunyxColor.accent : nil)
        }
        .buttonStyle(.plain)
        .disabled(!canSend)
        .accessibilityLabel("Envoyer")
    }

    /// A round Liquid Glass button face that reacts to touch; tinted
    /// glass for the states that need to stand out (send, recording).
    private func glassCircle(_ name: String, foreground: Color, tint: Color? = nil) -> some View {
        Image(systemName: name)
            .font(.body.weight(.semibold))
            .foregroundStyle(foreground)
            .frame(width: 34, height: 34)
            .glassEffect(tint.map { Glass.regular.tint($0).interactive() } ?? Glass.regular.interactive(), in: .circle)
    }

    /// One removable chip per pending attachment, above the composer --
    /// same "show exactly what the model will receive" transparency as
    /// web/src/lib/Composer.svelte's chips.
    private var attachmentChips: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                ForEach(viewModel.pendingAttachments) { attachment in
                    HStack(spacing: 4) {
                        Text(attachment.fileName)
                            .font(.caption)
                            .lineLimit(1)
                        Button {
                            viewModel.removeAttachment(attachment)
                        } label: {
                            Image(systemName: "xmark.circle.fill")
                                .font(.caption)
                        }
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                    .glassEffect(in: .rect(cornerRadius: 14))
                }
                if viewModel.isUploadingAttachment {
                    ProgressView().controlSize(.small)
                }
            }
        }
    }

    private func scrollToEnd(_ proxy: ScrollViewProxy) {
        withAnimation(.easeOut(duration: 0.2)) {
            if viewModel.isStreaming {
                proxy.scrollTo("live-reply", anchor: .bottom)
            } else if let last = viewModel.messages.last {
                proxy.scrollTo(last.id, anchor: .bottom)
            }
        }
    }

    private func toggleRecording() {
        if viewModel.isRecording {
            Task {
                viewModel.isRecording = false
                viewModel.isTranscribing = true
                guard let client = viewModel.currentClient() else { return }
                do {
                    let text = try await voiceRecorder.stopAndTranscribe(client: client)
                    viewModel.onTranscribed(text)
                } catch {
                    viewModel.isTranscribing = false
                    viewModel.chatError = "Transcription: \(error.localizedDescription)"
                }
            }
        } else {
            Task {
                do {
                    try await voiceRecorder.start()
                    viewModel.isRecording = true
                } catch {
                    viewModel.chatError = "Microphone: \(error.localizedDescription)"
                }
            }
        }
    }
}

private struct MessageBubble: View {
    let role: String
    let text: String
    var streaming: Bool = false

    private var isUser: Bool { role == "user" }

    var body: some View {
        HStack {
            if isUser { Spacer(minLength: 40) }
            HStack(alignment: .bottom, spacing: 2) {
                Text(text)
                    .font(.body)
                    .foregroundStyle(isUser ? RunyxColor.accentContrast : RunyxColor.text)
                if streaming {
                    BlinkingCursor(color: RunyxColor.text)
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .background(isUser ? RunyxColor.accent : RunyxColor.surfaceSunken)
            .clipShape(.rect(
                topLeadingRadius: 16,
                bottomLeadingRadius: isUser ? 16 : 4,
                bottomTrailingRadius: isUser ? 4 : 16,
                topTrailingRadius: 16
            ))
            if !isUser { Spacer(minLength: 40) }
        }
    }
}

private struct BlinkingCursor: View {
    let color: Color
    @State private var visible = true

    var body: some View {
        Rectangle()
            .fill(color.opacity(visible ? 1 : 0.15))
            .frame(width: 2, height: 16)
            .onAppear {
                withAnimation(.easeInOut(duration: 0.6).repeatForever(autoreverses: true)) {
                    visible.toggle()
                }
            }
    }
}

private struct TypingIndicator: View {
    var body: some View {
        HStack(alignment: .bottom, spacing: 8) {
            MascotView(state: .thinking, pixelSize: 1.5)
            HStack(spacing: 4) {
                ForEach(0..<3, id: \.self) { i in
                    PulsingDot(delay: Double(i) * 0.15)
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 14)
            .background(RunyxColor.surfaceSunken)
            .clipShape(.rect(topLeadingRadius: 16, bottomLeadingRadius: 4, bottomTrailingRadius: 16, topTrailingRadius: 16))
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// One dot of the typing indicator, pulsing on its own delayed cycle so
/// the three dots animate in a staggered wave rather than in lockstep.
private struct PulsingDot: View {
    let delay: Double
    @State private var dim = false

    var body: some View {
        Circle()
            .fill(RunyxColor.textMuted)
            .frame(width: 7, height: 7)
            .opacity(dim ? 0.25 : 1)
            .onAppear {
                withAnimation(.easeInOut(duration: 0.9).repeatForever(autoreverses: true).delay(delay)) {
                    dim = true
                }
            }
    }
}
