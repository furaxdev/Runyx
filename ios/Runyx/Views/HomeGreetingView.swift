import SwiftUI

/// The Chat tab's empty state: a time-of-day greeting and shortcut
/// prompts, shown in place of the message list before the first
/// message of a session. Mirrors web/src/lib/Home.svelte's own
/// greeting + shortcut cards (same `firstName`-from-whoami, same
/// time-of-day text, same four shortcuts), not a new design -- Runyx
/// already has this exact pattern on the web, iOS just didn't have it
/// yet.
struct HomeGreetingView: View {
    let firstName: String
    /// The mascot's mood above the greeting (asleep when the PC is unreachable).
    var mascot: MascotState = .idle
    var onShortcut: (String) -> Void

    private var greeting: String {
        let hour = Calendar.current.component(.hour, from: Date())
        let timeOfDay = hour < 12 ? "Good morning" : hour < 18 ? "Good afternoon" : "Good evening"
        return firstName.isEmpty ? timeOfDay : "\(timeOfDay), \(firstName)"
    }

    private let shortcuts: [(label: String, icon: String, prompt: String)] = [
        (label: "Write", icon: "pencil.line", prompt: "Help me write "),
        (label: "Learn", icon: "book", prompt: "Explain "),
        (label: "Code", icon: "chevron.left.forwardslash.chevron.right", prompt: "Write code to "),
    ]

    var body: some View {
        VStack(spacing: 20) {
            Spacer()

            MascotView(state: mascot, pixelSize: 4)

            Text(greeting)
                .font(.system(.largeTitle, design: .serif, weight: .semibold))
                .multilineTextAlignment(.center)
                .padding(.horizontal, 24)

            HStack(spacing: 8) {
                ForEach(shortcuts, id: \.label) { shortcut in
                    Button {
                        onShortcut(shortcut.prompt)
                    } label: {
                        Label(shortcut.label, systemImage: shortcut.icon)
                            .font(.subheadline)
                    }
                    .buttonStyle(.glass)
                    .tint(RunyxColor.textMuted)
                }
            }

            Spacer()
            Spacer()
        }
        .frame(maxWidth: .infinity)
    }
}
