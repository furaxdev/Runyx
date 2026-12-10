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
        NavigationStack {
            VStack(spacing: 0) {
                if viewModel.messages.isEmpty && !viewModel.isStreaming {
                    HomeGreetingView(firstName: viewModel.firstName) { prompt in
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
                                        MessageBubble(role: "assistant", text: viewModel.liveReply, streaming: true)
                                            .id("live-reply")
                                    }
                                }
                            }
                            .padding(12)
                        }
                        .onChange(of: viewModel.messages.count) { _, _ in scrollToEnd(proxy) }
                        .onChange(of: viewModel.liveReply) { _, _ in scrollToEnd(proxy) }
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
    }

    // Model picker, attachment chips, and the composer row (model / "+"
    // / mic / send, all one box) -- matching the reference screenshot's
    // layout rather than the composer and model picker living in
    // separate places. No GlassEffectContainer wrapper -- see
    // docs/DECISIONS.md's 2026-12-10 entry: nesting one inside a Tab's
    // NavigationStack, alongside iOS 26's own floating glass tab bar,
    // produced a real, reproducible duplicate-rendering bug (this
    // composer and the tab bar both appearing a second time, unstyled,
    // mid-screen). Each element below still renders real Liquid Glass
    // on its own -- GlassEffectContainer's only job is letting multiple
    // glass shapes visually merge into each other, not making glass
    // render at all, so this is a cohesion trade-off, not a feature loss.
    private var composer: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !viewModel.pendingAttachments.isEmpty {
                attachmentChips
            }

            HStack(spacing: 10) {
                modelMenu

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
                } label: {
                    Image(systemName: "plus")
                        .frame(width: 36, height: 36)
                }
                .buttonStyle(.glass)
                .disabled(viewModel.isUploadingAttachment)

                TextField(viewModel.isStreaming ? "(waiting for reply...)" : "Type a message...", text: $input, axis: .vertical)
                    .lineLimit(1...5)
                    .focused($inputFocused)
                    .disabled(viewModel.isTranscribing)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 10)
                    .glassEffect(in: .rect(cornerRadius: 20))

                Button {
                    if viewModel.isStreaming {
                        viewModel.stopStreaming()
                    } else {
                        toggleRecording()
                    }
                } label: {
                    Image(systemName: leadingButtonIcon)
                        .frame(width: 36, height: 36)
                }
                .buttonStyle(.glass)
                .tint(viewModel.isRecording || viewModel.isStreaming ? RunyxColor.error : nil)

                Button {
                    let text = input
                    input = ""
                    viewModel.send(text)
                } label: {
                    Image(systemName: "arrow.up")
                        .frame(width: 36, height: 36)
                }
                .buttonStyle(.glassProminent)
                .tint(RunyxColor.accent)
                .disabled((input.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && viewModel.pendingAttachments.isEmpty) || viewModel.isStreaming)
            }
        }
        .padding(10)
        .padding(.horizontal, 10)
        .padding(.bottom, 8)
    }

    /// Compact model-switcher, folded into the composer row per the
    /// reference screenshot rather than living only in the Models tab.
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
            Image(systemName: "cpu")
                .frame(width: 36, height: 36)
        }
        .buttonStyle(.glass)
        .disabled(viewModel.availableModels.isEmpty)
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
        HStack(spacing: 4) {
            ForEach(0..<3, id: \.self) { i in
                PulsingDot(delay: Double(i) * 0.15)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
        .background(RunyxColor.surfaceSunken)
        .clipShape(.rect(topLeadingRadius: 16, bottomLeadingRadius: 4, bottomTrailingRadius: 16, topTrailingRadius: 16))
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
