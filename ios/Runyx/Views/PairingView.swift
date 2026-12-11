import SwiftUI

/// Pairing screen: scan the PC's QR code live (VisionKit), or paste the
/// `runyx://pair?...` link directly. Mirrors
/// android/.../PairingScreen.kt's two-path flow.
struct PairingView: View {
    @Bindable var viewModel: RunyxViewModel
    @State private var manualCode = ""
    @State private var showScanner = false

    var body: some View {
        ScrollView {
            VStack(spacing: 24) {
                Spacer(minLength: 40)

                ZStack {
                    Circle()
                        .fill(RunyxColor.mascotBackdrop)
                        .frame(width: 72, height: 72)
                    Image("Mascot")
                        .resizable()
                        .interpolation(.none)
                        .aspectRatio(contentMode: .fit)
                        .frame(width: 44, height: 44)
                }

                VStack(spacing: 6) {
                    Text("Runyx")
                        .font(.system(.largeTitle, design: .serif, weight: .semibold))
                    Text("Pair this phone with your Runyx PC to chat, from anywhere on your network.")
                        .font(.subheadline)
                        .foregroundStyle(RunyxColor.textMuted)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, 24)
                }

                VStack(spacing: 16) {
                    Button {
                        showScanner = true
                    } label: {
                        Label("Scan QR code", systemImage: "qrcode.viewfinder")
                            .frame(maxWidth: .infinity)
                            .padding(.vertical, 6)
                    }
                    .buttonStyle(.glassProminent)
                    .tint(RunyxColor.accent)

                    HStack {
                        Rectangle().fill(RunyxColor.border).frame(height: 1)
                        Text("or paste a link")
                            .font(.caption)
                            .foregroundStyle(RunyxColor.textMuted)
                        Rectangle().fill(RunyxColor.border).frame(height: 1)
                    }

                    TextField("runyx://pair?d=...", text: $manualCode)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .font(.system(.body, design: .monospaced))
                        .padding()
                        .glassEffect(in: .rect(cornerRadius: 14))

                    Button {
                        viewModel.pairWithCode(manualCode)
                    } label: {
                        Text("Pair")
                            .frame(maxWidth: .infinity)
                            .padding(.vertical, 6)
                    }
                    .buttonStyle(.glass)
                    .disabled(manualCode.isEmpty || viewModel.isPairing)

                    if viewModel.isPairing {
                        ProgressView()
                    }
                }
                .padding(.horizontal, 28)

                if let notice = viewModel.pairingNotice {
                    Label(notice, systemImage: "lock")
                        .font(.footnote)
                        .foregroundStyle(RunyxColor.textMuted)
                        .padding(.horizontal, 28)
                }

                if let error = viewModel.pairingError {
                    Label(error, systemImage: "exclamationmark.triangle")
                        .font(.footnote)
                        .foregroundStyle(RunyxColor.error)
                        .padding()
                        .glassEffect(in: .rect(cornerRadius: 12))
                        .padding(.horizontal, 28)
                }

                Spacer(minLength: 24)
            }
        }
        .background(RunyxColor.background)
        .sheet(isPresented: $showScanner) {
            ScannerSheet { payload in
                showScanner = false
                viewModel.pairWithCode(payload)
            }
        }
    }
}

/// Wraps QRScannerView with a dismiss button and a manual-fallback
/// hint, since VisionKit's scanner needs camera permission that may be
/// denied -- the manual paste field on the screen underneath always
/// remains usable either way.
private struct ScannerSheet: View {
    @Environment(\.dismiss) private var dismiss
    var onScan: (String) -> Void

    var body: some View {
        NavigationStack {
            QRScannerView(onScan: onScan)
                .ignoresSafeArea()
                .navigationTitle("Scan the PC's QR code")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Cancel") { dismiss() }
                    }
                }
        }
    }
}
