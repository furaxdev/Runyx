import XCTest

/// Drives the real pairing flow against a real `runyx serve` the CI
/// job (.github/workflows/ci.yml's `ios` job) starts on the runner
/// itself, over the app's actual UI -- not a unit test of
/// `parsePairingURL` in isolation, the real PairingView screen typing
/// a real pairing URL and tapping the real "Pair" button, then
/// confirming the real ChatView appears. This is the first real
/// end-to-end proof that pairing works, not just that its pieces
/// compile.
final class PairingFlowUITests: XCTestCase {
    /// Written by the CI job's "Pair with a real runyx serve" step
    /// after it starts a real daemon and fetches a real pairing URL
    /// from it (see ci.yml) -- read directly from disk rather than via
    /// environment variables or launch arguments, since the Simulator
    /// (unlike a real device) runs as an ordinary, unsandboxed macOS
    /// process and can read arbitrary host paths, which is simpler and
    /// more robust here than threading a value through xcodebuild's
    /// test-launch environment plumbing.
    private static let pairingURLPath = "/tmp/runyx_pairing_url.txt"
    private static let readySentinelPath = "/tmp/runyx_ui_test_ready"

    func testPairWithRealRunyxServe() throws {
        let pairingURL = try String(contentsOfFile: Self.pairingURLPath, encoding: .utf8)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        XCTAssertFalse(pairingURL.isEmpty, "empty pairing URL at \(Self.pairingURLPath)")

        let app = XCUIApplication()
        app.launch()

        let field = app.textFields["runyx://pair?d=..."]
        XCTAssertTrue(field.waitForExistence(timeout: 10), "pairing screen's manual-code field never appeared")
        field.tap()
        field.typeText(pairingURL)

        let pairButton = app.buttons["Pair"]
        XCTAssertTrue(pairButton.waitForExistence(timeout: 5))
        pairButton.tap()

        // A successful pair stores the token in the Keychain and
        // transitions RootView to ChatView, whose composer has this
        // placeholder (see ChatView.swift) -- its presence is what
        // actually proves pairing worked, not just that no error
        // appeared.
        let composer = app.textFields["Type a message..."]
        XCTAssertTrue(
            composer.waitForExistence(timeout: 15),
            "expected the Chat screen after pairing -- still on the pairing screen means pairing failed"
        )

        // `app.screenshot()` (XCUITest's own snapshot API, which does not
        // grab the real framebuffer the way `xcrun simctl io screenshot`
        // does) showed real, reproducible duplicate rendering of Liquid
        // Glass content here -- unchanged across two different app-code
        // fixes (removing the settle-timing gap, removing
        // GlassEffectContainer; see docs/DECISIONS.md's 2026-12-10
        // entries), which is strong evidence the bug is in that capture
        // path itself, not in this app's views: the *pairing* screen's
        // own screenshot, taken via the real framebuffer grab in the CI
        // script, never showed this. So this test doesn't call
        // `app.screenshot()` at all -- it signals readiness via a
        // sentinel file and waits, letting the CI script take the real
        // screenshot the same proven-good way in the meantime.
        Thread.sleep(forTimeInterval: 1)
        try? "ready".write(toFile: Self.readySentinelPath, atomically: true, encoding: .utf8)

        // A plain Thread.sleep() here left the Simulator with no touch
        // events for several seconds straight -- long enough for its
        // idle timer to kick in and return to the Home Screen before
        // the CI script's simctl screenshot actually ran (confirmed:
        // the captured framebuffer showed the Home Screen's app icons,
        // not the Chat screen). Re-tapping the already-selected "Chat"
        // tab is a harmless no-op (it doesn't navigate anywhere new or
        // focus the text field, so the keyboard never appears and the
        // screenshot stays clean) that still counts as a real touch
        // event, resetting that idle timer, while giving the CI
        // script's polling loop time to notice the sentinel and
        // screenshot.
        let chatTab = app.buttons["Chat"]
        for _ in 0..<5 {
            if chatTab.exists { chatTab.tap() }
            Thread.sleep(forTimeInterval: 1)
        }
    }
}
