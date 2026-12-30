import SwiftUI

/// The slide-in menu: new chat, the app's sections, then the PC's recent
/// conversations.
struct DrawerView: View {
    @Bindable var viewModel: RunyxViewModel
    let screen: MainShellView.Screen
    let onSelect: (Destination) -> Void

    enum Destination {
        case newChat
        case conversation(ConversationSummary)
        case screen(MainShellView.Screen)
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 10) {
                    MascotView(state: .idle, pixelSize: 2)
                    Text("Runyx")
                        .font(.title2.weight(.semibold))
                        .foregroundStyle(RunyxColor.text)
                }
                .padding(.horizontal, 12)
                .padding(.bottom, 8)

                row("Nouveau chat", icon: "square.and.pencil", selected: false) {
                    onSelect(.newChat)
                }
                row("Code", icon: "chevron.left.forwardslash.chevron.right", selected: screen == .code) {
                    onSelect(.screen(.code))
                }
                row("Routines", icon: "clock.arrow.circlepath", selected: screen == .routines) {
                    onSelect(.screen(.routines))
                }
                row("Modèles", icon: "cpu", selected: screen == .models) {
                    onSelect(.screen(.models))
                }
                row("Contrôle du PC", icon: "display", selected: screen == .desktop) {
                    onSelect(.screen(.desktop))
                }
                row("Runyx Pro", icon: "sparkles", selected: screen == .pro) {
                    onSelect(.screen(.pro))
                }
                row("Réglages", icon: "gearshape", selected: screen == .settings) {
                    onSelect(.screen(.settings))
                }

                Text("Récents")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(RunyxColor.textMuted)
                    .padding(.horizontal, 12)
                    .padding(.top, 20)
                    .padding(.bottom, 4)

                if viewModel.conversations.isEmpty {
                    Text("Aucune conversation pour l'instant.")
                        .font(.subheadline)
                        .foregroundStyle(RunyxColor.textMuted)
                        .padding(.horizontal, 12)
                } else {
                    ForEach(viewModel.conversations) { conversation in
                        let selected = screen == .chat && viewModel.currentConversationID == conversation.id
                        Button {
                            onSelect(.conversation(conversation))
                        } label: {
                            Text(conversation.title.isEmpty ? "Sans titre" : conversation.title)
                                .lineLimit(1)
                                .foregroundStyle(RunyxColor.text)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(.horizontal, 12)
                                .padding(.vertical, 9)
                                .background(selected ? RunyxColor.surfaceSunken : .clear, in: .rect(cornerRadius: 10))
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 16)
        }
        .frame(maxHeight: .infinity)
        .background(RunyxColor.background.ignoresSafeArea())
        .task { await viewModel.refreshConversations() }
    }

    private func row(_ title: String, icon: String, selected: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Label(title, systemImage: icon)
                .foregroundStyle(RunyxColor.text)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 12)
                .padding(.vertical, 10)
                .background(selected ? RunyxColor.surfaceSunken : .clear, in: .rect(cornerRadius: 10))
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("drawer-\(title)")
    }
}
