import SwiftUI

/// Pairing status, disconnect, and app info -- takes the web UI's
/// "Agent" tab's place in the bottom navigation (see RootTabView.swift
/// for why: the shell agent, item 21, has no approval UI on any
/// client yet, iOS included, so there's nothing for an Agent tab to
/// drive). Disconnect moved here from ChatView's own toolbar, where it
/// used to be the only setting the app had.
struct SettingsView: View {
    @Bindable var viewModel: RunyxViewModel

    private var appVersion: String {
        Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "—"
    }

    var body: some View {
        NavigationStack {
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
}
