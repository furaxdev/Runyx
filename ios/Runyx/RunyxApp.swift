import SwiftUI

@main
struct RunyxApp: App {
    @State private var viewModel = RunyxViewModel()

    var body: some Scene {
        WindowGroup {
            RootView(viewModel: viewModel)
                .onAppear { viewModel.start() }
        }
    }
}

/// Routes between pairing and the main tabbed app based on whether a
/// PC is already paired, with a crossfade matching the Android app's
/// own transition between these two screens.
private struct RootView: View {
    @Bindable var viewModel: RunyxViewModel
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        Group {
            if viewModel.paired == nil {
                PairingView(viewModel: viewModel)
            } else {
                RootTabView(viewModel: viewModel)
            }
        }
        .animation(.easeInOut(duration: 0.24), value: viewModel.paired)
        // Hides chat/desktop content from the app switcher snapshot.
        .overlay {
            if scenePhase != .active {
                Rectangle()
                    .fill(.background)
                    .ignoresSafeArea()
            }
        }
    }
}
