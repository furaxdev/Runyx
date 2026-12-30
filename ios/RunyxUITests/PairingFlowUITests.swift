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
    private static let codeReadySentinelPath = "/tmp/runyx_ui_test_code_ready"
    private static let wantsCodePath = "/tmp/runyx_ui_test_wants_code"

    func testPairWithRealRunyxServe() throws {
        // Ask the CI script for a pairing code only now: codes expire after
        // 10 minutes and the runner can take longer than that to get here.
        try Data("now".utf8).write(to: URL(fileURLWithPath: Self.wantsCodePath))
        var pairingURL = ""
        for _ in 0..<120 {
            if let text = try? String(contentsOfFile: Self.pairingURLPath, encoding: .utf8) {
                pairingURL = text.trimmingCharacters(in: .whitespacesAndNewlines)
                if !pairingURL.isEmpty { break }
            }
            Thread.sleep(forTimeInterval: 1)
        }
        XCTAssertFalse(pairingURL.isEmpty, "no pairing URL at \(Self.pairingURLPath) after asking for one")

        let app = XCUIApplication()
        app.launch()

        let field = app.textFields["runyx://pair?d=..."]
        XCTAssertTrue(field.waitForExistence(timeout: 10), "pairing screen's manual-code field never appeared")
        field.tap()
        field.typeText(pairingURL)

        let pairButton = app.buttons["Pair"]
        XCTAssertTrue(pairButton.waitForExistence(timeout: 5))
        pairButton.tap()

        // A successful pair exchanges the single-use code for a token
        // over pinned TLS, stores it in the Keychain and transitions
        // RootView to ChatView, whose composer has this placeholder
        // (see ChatView.swift) -- its presence is what actually proves
        // pairing worked, not just that no error appeared.
        let composer = app.textFields["Type a message..."]
        if !composer.waitForExistence(timeout: 30) {
            // Whatever the pairing screen shows (its error carries the
            // underlying error code) is the only diagnosis CI gets.
            let visible = app.staticTexts.allElementsBoundByIndex.map(\.label).joined(separator: " | ")
            XCTFail("expected the Chat screen after pairing -- still on the pairing screen means pairing failed. Visible: \(visible)")
            return
        }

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
        // The drawer (the app's navigation since the TabView was
        // replaced) opens and lists its sections, then closes again via
        // "Nouveau chat" so the screenshot below shows the chat screen.
        let drawerButton = app.buttons["drawer-button"]
        XCTAssertTrue(drawerButton.waitForExistence(timeout: 5), "expected the drawer (hamburger) button on the chat screen")
        // On a slow runner the first tap right after pairing can land
        // while the chat screen is still settling and be dropped (one
        // CI run: the tap was synthesized, the drawer never opened, and
        // the hierarchy still showed the chat screen). Tap again, up to
        // three times, before calling it a failure.
        var drawerOpened = false
        for _ in 0..<3 where !drawerOpened {
            drawerButton.tap()
            drawerOpened = app.buttons["Routines"].waitForExistence(timeout: 5)
        }
        XCTAssertTrue(drawerOpened, "expected the drawer to list Routines")
        XCTAssertTrue(app.buttons["Contrôle du PC"].exists, "expected the drawer to list Desktop Control")
        app.buttons["Nouveau chat"].tap()
        XCTAssertTrue(composer.waitForExistence(timeout: 5), "expected to be back on the chat screen after closing the drawer")

        Thread.sleep(forTimeInterval: 1)
        // `try?` here previously meant a write failure would be
        // silently swallowed -- and the CI script's polling loop never
        // once saw the sentinel appear on the two most recent real
        // runs (both still finished and passed, so the app/view code
        // itself is fine; only the signal to the CI script was
        // missing). Using `try` instead surfaces any real failure as
        // an actual test failure with a real error message, instead of
        // another silent, unexplained miss.
        try Data("ready".utf8).write(to: URL(fileURLWithPath: Self.readySentinelPath))

        // A plain Thread.sleep() here left the Simulator with no touch
        // events for several seconds straight -- long enough for its
        // idle timer to kick in and return to the Home Screen before
        // the CI script's simctl screenshot actually ran (confirmed:
        // the captured framebuffer showed the Home Screen's app icons,
        // not the Chat screen). Tapping "New chat" on an already-empty
        // chat is a harmless no-op (no navigation, no keyboard, so the
        // screenshot stays clean) that still counts as a real touch
        // event, resetting that idle timer, while giving the CI
        // script's polling loop time to notice the sentinel and
        // screenshot.
        let newChat = app.buttons["New chat"]
        for _ in 0..<5 {
            if newChat.exists { newChat.tap() }
            Thread.sleep(forTimeInterval: 1)
        }

        // Runyx Code: the CI daemon has agent_work_dir set and a few saved
        // sessions, so this proves the screen decodes the PC's real API
        // (pinned + recent sessions), then signals the CI script for a
        // second real-framebuffer screenshot.
        drawerButton.tap()
        // By identifier: the home screen also has a "Code" suggestion chip.
        let codeRow = app.buttons["drawer-Code"]
        XCTAssertTrue(codeRow.waitForExistence(timeout: 5), "expected the drawer to list Code")
        codeRow.tap()
        XCTAssertTrue(app.staticTexts["Ajouter un mode sombre au site"].waitForExistence(timeout: 15), "expected the pinned demo session from the PC")
        XCTAssertTrue(app.staticTexts["Corriger les tests du parser"].exists, "expected a recent demo session from the PC")
        XCTAssertTrue(app.textFields["code-composer"].exists || app.textViews["code-composer"].exists, "expected the Nouvelle session composer")
        Thread.sleep(forTimeInterval: 1)
        try Data("ready".utf8).write(to: URL(fileURLWithPath: Self.codeReadySentinelPath))
        let title = app.navigationBars["Code"]
        for _ in 0..<5 {
            if title.exists { title.tap() }
            Thread.sleep(forTimeInterval: 1)
        }
    }
}
