import SwiftUI

/// The mascot's moods, one animation each (mascot/<state>-dark.svg).
enum MascotState: String, CaseIterable {
    case idle, thinking, working, done, error, sleep

    var accessibilityLabel: String {
        switch self {
        case .idle: return "Runyx"
        case .thinking: return "Runyx réfléchit"
        case .working: return "Runyx travaille"
        case .done: return "Terminé"
        case .error: return "Erreur"
        case .sleep: return "Runyx dort"
        }
    }
}

/// One image of an animation: '.' is transparent, any other character
/// indexes MascotSprites.palette (0-9, then a-z).
struct MascotFrame {
    let ms: Int
    let rows: [String]
}

/// The animated pixel-art mascot, drawn pixel by pixel in a Canvas from
/// the sprites generated out of the SVGs (MascotSprites.swift), so it
/// stays perfectly crisp at any size. Follows Reduce Motion by holding
/// the first frame.
struct MascotView: View {
    let state: MascotState
    /// Points per sprite pixel; the sprite is 16x20 pixels.
    var pixelSize: CGFloat = 4

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        TimelineView(.animation(minimumInterval: 1.0 / 20, paused: reduceMotion)) { context in
            Canvas { gc, _ in
                draw(frame(at: context.date), in: &gc)
            }
        }
        .frame(width: CGFloat(MascotSprites.width) * pixelSize,
               height: CGFloat(MascotSprites.height) * pixelSize)
        .accessibilityElement()
        .accessibilityLabel(state.accessibilityLabel)
        .accessibilityAddTraits(.isImage)
    }

    private func frame(at date: Date) -> MascotFrame {
        let frames = MascotSprites.frames[state] ?? []
        guard let first = frames.first else { return MascotFrame(ms: 1, rows: []) }
        if reduceMotion || frames.count == 1 { return first }
        let cycle = frames.reduce(0) { $0 + $1.ms }
        var t = Int((date.timeIntervalSinceReferenceDate * 1000).truncatingRemainder(dividingBy: Double(cycle)))
        for f in frames {
            if t < f.ms { return f }
            t -= f.ms
        }
        return first
    }

    private func draw(_ frame: MascotFrame, in gc: inout GraphicsContext) {
        for (y, row) in frame.rows.enumerated() {
            // Merge horizontal runs of one color into a single rect: fewer
            // fills and no hairline seams between neighbouring pixels.
            var x = 0
            let chars = Array(row)
            while x < chars.count {
                let ch = chars[x]
                var end = x + 1
                while end < chars.count && chars[end] == ch { end += 1 }
                if ch != ".", let index = Int(String(ch), radix: 36), index < MascotSprites.palette.count {
                    let rect = CGRect(x: CGFloat(x) * pixelSize, y: CGFloat(y) * pixelSize,
                                      width: CGFloat(end - x) * pixelSize, height: pixelSize)
                    gc.fill(Path(rect), with: .color(Self.color(MascotSprites.palette[index])), style: FillStyle(antialiased: false))
                }
                x = end
            }
        }
    }

    private static func color(_ rgb: UInt32) -> Color {
        Color(red: Double((rgb >> 16) & 0xFF) / 255,
              green: Double((rgb >> 8) & 0xFF) / 255,
              blue: Double(rgb & 0xFF) / 255)
    }
}
