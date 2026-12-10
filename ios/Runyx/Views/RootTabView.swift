import SwiftUI

/// Shown once paired: three tabs mirroring web/src/lib/Sidebar.svelte's
/// own Chat/Models tabs, with Settings in place of web's "Agent" tab
/// (the shell agent, item 21, has no approval UI on any client yet --
/// there's nothing an Agent tab could drive). iOS 26's TabView renders
/// this as a floating glass bar automatically; no styling needed here
/// for that, Liquid Glass is the platform default for this exact kind
/// of bottom navigation.
struct RootTabView: View {
    @Bindable var viewModel: RunyxViewModel

    var body: some View {
        TabView {
            Tab("Chat", systemImage: "message.fill") {
                ChatView(viewModel: viewModel)
            }
            Tab("Models", systemImage: "cpu") {
                ModelsView(viewModel: viewModel)
            }
            Tab("Desktop", systemImage: "display") {
                DesktopControlView(viewModel: viewModel)
            }
            Tab("Settings", systemImage: "gearshape.fill") {
                SettingsView(viewModel: viewModel)
            }
        }
    }
}
