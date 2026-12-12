import SwiftUI

/// The paired app's single navigation container: one NavigationStack
/// showing the current screen, a hamburger button that opens a drawer
/// (like the Claude app), and "new chat" on the right. Replaces the old
/// TabView, whose floating glass tab bar never coexisted cleanly with
/// the chat composer (see docs/DECISIONS.md).
struct MainShellView: View {
    @Bindable var viewModel: RunyxViewModel

    enum Screen: Hashable {
        case chat, code, routines, models, desktop, pro, settings
    }

    @State private var screen: Screen = .chat
    @State private var drawerOpen = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        ZStack(alignment: .leading) {
            NavigationStack {
                content
                    .toolbar {
                        ToolbarItem(placement: .topBarLeading) {
                            Button {
                                setDrawer(open: true)
                            } label: {
                                Image(systemName: "line.3.horizontal")
                            }
                            .accessibilityLabel("Menu")
                            .accessibilityIdentifier("drawer-button")
                        }
                        if screen == .chat {
                            ToolbarItem(placement: .topBarTrailing) {
                                Button {
                                    viewModel.newChat()
                                } label: {
                                    Image(systemName: "square.and.pencil")
                                }
                                .accessibilityLabel("New chat")
                            }
                        }
                    }
            }
            // A fresh stack per screen, so a pushed detail page never
            // lingers on top of the next screen picked in the drawer.
            .id(screen)

            if drawerOpen {
                Color.black.opacity(0.35)
                    .ignoresSafeArea()
                    .onTapGesture { setDrawer(open: false) }
                    .transition(.opacity)
                    .accessibilityHidden(true)

                DrawerView(viewModel: viewModel, screen: screen) { destination in
                    navigate(to: destination)
                }
                .frame(maxWidth: 320)
                .transition(.move(edge: .leading))
                .gesture(
                    DragGesture().onEnded { value in
                        if value.translation.width < -60 { setDrawer(open: false) }
                    }
                )
            }
        }
    }

    @ViewBuilder
    private var content: some View {
        switch screen {
        case .chat:
            ChatView(viewModel: viewModel)
        case .code:
            CodeView(viewModel: viewModel)
        case .routines:
            RoutinesView(viewModel: viewModel)
        case .models:
            ModelsView(viewModel: viewModel)
        case .desktop:
            DesktopControlView(viewModel: viewModel)
        case .pro:
            ProView(viewModel: viewModel)
        case .settings:
            SettingsView(viewModel: viewModel)
        }
    }

    private func setDrawer(open: Bool) {
        withAnimation(reduceMotion ? nil : .snappy(duration: 0.25)) {
            drawerOpen = open
        }
    }

    private func navigate(to destination: DrawerView.Destination) {
        switch destination {
        case .newChat:
            viewModel.newChat()
            screen = .chat
        case .conversation(let conversation):
            viewModel.openConversation(conversation)
            screen = .chat
        case .screen(let target):
            screen = target
        }
        setDrawer(open: false)
    }
}
