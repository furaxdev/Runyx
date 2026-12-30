import SwiftUI
import UIKit

/// Same palette as web/src/lib/theme.css and android/.../Theme.kt: warm,
/// one quiet ink-blue accent, no gradients/neon. SwiftUI picks light/dark
/// automatically via these semantic colors; Liquid Glass (iOS 26, see
/// Views/*.swift) sits on top of this palette rather than replacing it --
/// glass is a material, not a color scheme.
enum RunyxColor {
    static let accent = Color(light: 0x28527A, dark: 0x6FA0C9)
    static let accentContrast = Color(light: 0xFFFFFF, dark: 0x15232E)
    static let background = Color(light: 0xFAF7F2, dark: 0x211E1B)
    static let surface = Color(light: 0xFFFFFF, dark: 0x2A2622)
    static let surfaceSunken = Color(light: 0xF1ECE3, dark: 0x1A1815)
    static let text = Color(light: 0x2A2521, dark: 0xEDE7DE)
    static let textMuted = Color(light: 0x6B6258, dark: 0xA89D8E)
    static let border = Color(light: 0xE4DCD0, dark: 0x3A352E)
    static let error = Color(light: 0xB3492F, dark: 0xE08066)

    /// Fixed navy backdrop for the mascot badge (not light/dark
    /// adaptive): the mascot artwork itself (Assets.xcassets/Mascot,
    /// same pixel-art used for the Android launcher icon and the
    /// Windows/macOS installers) is drawn for a dark background
    /// regardless of the app's own color scheme, same as how a real
    /// app icon doesn't adapt to dark mode either.
    static let mascotBackdrop = Color(light: 0x1B2233, dark: 0x1B2233)
}

private extension Color {
    /// Builds a Color from a 0xRRGGBB literal, picking light or dark at
    /// render time based on the current color scheme.
    init(light: UInt32, dark: UInt32) {
        self = Color(uiColor: UIColor { trait in
            let hex = trait.userInterfaceStyle == .dark ? dark : light
            return UIColor(
                red: CGFloat((hex >> 16) & 0xFF) / 255,
                green: CGFloat((hex >> 8) & 0xFF) / 255,
                blue: CGFloat(hex & 0xFF) / 255,
                alpha: 1
            )
        })
    }
}
