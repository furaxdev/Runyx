import SwiftUI

/// "Desktop Control" (requested directly: full screen + mouse +
/// keyboard control of the paired PC, like Claude's own computer use)
/// -- gated by a human confirmation on that PC before anything starts
/// (see internal/desktopcontrol's doc comment and the web UI's new
/// ApprovalBanner.svelte, which is what actually shows that
/// confirmation). This view only ever talks to the already-built
/// /api/runyx/desktop/* endpoints; all approval logic lives server
/// side.
struct DesktopControlView: View {
    @Bindable var viewModel: RunyxViewModel
    @Environment(\.scenePhase) private var scenePhase

    private enum Phase: Equatable {
        case idle
        case waitingForApproval
        case active(token: String)
        case error(String)
    }

    @State private var phase: Phase = .idle
    @State private var frame: UIImage?
    @State private var pollTask: Task<Void, Never>?
    @State private var requestTask: Task<Void, Never>?
    @State private var typedText = ""

    var body: some View {
        NavigationStack {
            Group {
                switch phase {
                case .idle:
                    idleView
                case .waitingForApproval:
                    waitingView
                case .active:
                    activeView
                case .error(let message):
                    errorView(message)
                }
            }
            .navigationTitle("Desktop")
            .navigationBarTitleDisplayMode(.inline)
        }
        .onDisappear { endSession() }
        .onChange(of: scenePhase) { _, newPhase in
            if newPhase != .active { endSession() }
        }
    }

    private var idleView: some View {
        VStack(spacing: 16) {
            Image(systemName: "display")
                .font(.system(size: 48))
                .foregroundStyle(RunyxColor.textMuted)
            Text("Control this PC's screen, mouse, and keyboard from your phone.")
                .multilineTextAlignment(.center)
                .foregroundStyle(RunyxColor.textMuted)
                .padding(.horizontal, 32)
            Button("Request Control") { requestControl() }
                .buttonStyle(.glassProminent)
                .tint(RunyxColor.accent)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var waitingView: some View {
        VStack(spacing: 16) {
            ProgressView()
            Text("Waiting for approval on the PC...")
                .foregroundStyle(RunyxColor.textMuted)
            Button("Cancel") { endSession() }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func errorView(_ message: String) -> some View {
        VStack(spacing: 16) {
            Image(systemName: "exclamationmark.triangle")
                .font(.system(size: 40))
                .foregroundStyle(RunyxColor.error)
            Text(message)
                .multilineTextAlignment(.center)
                .foregroundStyle(RunyxColor.textMuted)
                .padding(.horizontal, 32)
            Button("Try Again") { phase = .idle }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var activeView: some View {
        VStack(spacing: 10) {
            GeometryReader { geo in
                if let frame {
                    Image(uiImage: frame)
                        .resizable()
                        .scaledToFit()
                        .frame(width: geo.size.width, height: geo.size.height)
                        .contentShape(Rectangle())
                        .gesture(
                            SpatialTapGesture().onEnded { event in
                                sendTap(at: event.location, displaySize: displayedImageSize(in: geo.size, image: frame))
                            }
                        )
                } else {
                    ProgressView()
                        .frame(width: geo.size.width, height: geo.size.height)
                }
            }
            .frame(maxHeight: .infinity)
            .background(Color.black)
            .clipShape(.rect(cornerRadius: 12))
            .padding(.horizontal, 10)

            HStack(spacing: 8) {
                ForEach(["escape", "tab", "backspace", "enter"], id: \.self) { key in
                    Button(keyLabel(key)) { sendKey(key) }
                        .buttonStyle(.glass)
                }
            }

            HStack(spacing: 8) {
                TextField("Type text to send...", text: $typedText)
                    .textFieldStyle(.roundedBorder)
                Button("Send") {
                    let text = typedText
                    typedText = ""
                    sendText(text)
                }
                .buttonStyle(.glassProminent)
                .disabled(typedText.isEmpty)
            }
            .padding(.horizontal, 10)

            Button("End Session", role: .destructive) { endSession() }
                .padding(.bottom, 6)
        }
    }

    private func keyLabel(_ key: String) -> String {
        switch key {
        case "escape": return "Esc"
        case "tab": return "Tab"
        case "backspace": return "⌫"
        case "enter": return "⏎"
        default: return key
        }
    }

    // Maps a tap's location inside the view's frame (geo.size) to the
    // remote PC's real screen coordinates, accounting for scaledToFit
    // letterboxing: the image is centered and scaled to fit, so the
    // actual drawn image rect can be smaller than geo.size on one axis.
    private func displayedImageSize(in containerSize: CGSize, image: UIImage) -> CGSize {
        let imageAspect = image.size.width / image.size.height
        let containerAspect = containerSize.width / containerSize.height
        if imageAspect > containerAspect {
            return CGSize(width: containerSize.width, height: containerSize.width / imageAspect)
        } else {
            return CGSize(width: containerSize.height * imageAspect, height: containerSize.height)
        }
    }

    private func sendTap(at location: CGPoint, displaySize: CGSize) {
        guard case .active(let token) = phase, let frame else { return }
        let scaleX = frame.size.width / displaySize.width
        let scaleY = frame.size.height / displaySize.height
        let x = Int(location.x * scaleX)
        let y = Int(location.y * scaleY)
        guard x >= 0, y >= 0, x < Int(frame.size.width), y < Int(frame.size.height) else { return }
        Task {
            guard let client = viewModel.currentClient() else { return }
            try? await client.desktopInput(token: token, action: "move", extra: ["X": x, "Y": y])
            try? await client.desktopInput(token: token, action: "click", extra: ["Button": "left"])
        }
    }

    private func sendKey(_ key: String) {
        guard case .active(let token) = phase else { return }
        Task {
            try? await viewModel.currentClient()?.desktopInput(token: token, action: "key", extra: ["Key": key])
        }
    }

    private func sendText(_ text: String) {
        guard case .active(let token) = phase, !text.isEmpty else { return }
        Task {
            try? await viewModel.currentClient()?.desktopInput(token: token, action: "type", extra: ["Text": text])
        }
    }

    private func requestControl() {
        guard let client = viewModel.currentClient() else { return }
        requestTask?.cancel()
        phase = .waitingForApproval
        requestTask = Task {
            do {
                let token = try await client.requestDesktopControl(requesterLabel: UIDevice.current.name)
                // Approved after the user cancelled or left: end it in a fresh (uncancelled) Task.
                guard !Task.isCancelled, phase == .waitingForApproval else {
                    Task { await client.endDesktopControl(token: token) }
                    return
                }
                requestTask = nil
                phase = .active(token: token)
                startPolling(token: token)
            } catch {
                guard !Task.isCancelled, phase == .waitingForApproval else { return }
                requestTask = nil
                phase = .error("Desktop Control was denied, expired, or the PC couldn't start it: \(error.localizedDescription)")
            }
        }
    }

    private func startPolling(token: String) {
        pollTask?.cancel()
        pollTask = Task {
            guard let client = viewModel.currentClient() else { return }
            while !Task.isCancelled {
                if let data = try? await client.desktopScreenshot(token: token), let image = UIImage(data: data) {
                    frame = image
                } else {
                    // A failed screenshot most likely means the session
                    // ended (expired, or "End Session" from this same
                    // phone) -- stop polling rather than spinning on a
                    // dead session.
                    break
                }
                try? await Task.sleep(for: .milliseconds(700))
            }
        }
    }

    private func endSession() {
        requestTask?.cancel()
        requestTask = nil
        pollTask?.cancel()
        pollTask = nil
        if case .active(let token) = phase {
            Task { await viewModel.currentClient()?.endDesktopControl(token: token) }
        }
        frame = nil
        phase = .idle
    }
}
