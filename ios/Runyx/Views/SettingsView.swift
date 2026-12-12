import SwiftUI

/// Pairing status, disconnect, and app info, reached from the drawer.
struct SettingsView: View {
    @Bindable var viewModel: RunyxViewModel

    private var appVersion: String {
        Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "—"
    }

    var body: some View {
        List {
            Section("Paired PC") {
                if let paired = viewModel.paired {
                    LabeledContent("Address", value: paired.baseURL)
                }
                Button("Disconnect", role: .destructive) {
                    viewModel.unpair()
                }
            }
            Section("About") {
                LabeledContent("Version", value: appVersion)
            }
        }
        .navigationTitle("Settings")
        .navigationBarTitleDisplayMode(.inline)
    }
}
