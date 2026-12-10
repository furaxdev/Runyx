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
    private static let screenshotPath = "/tmp/runyx-paired-chat-screenshot.png"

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

        // `composer.waitForExistence` only proves the element exists,
        // not that RootView's pairing-to-RootTabView crossfade
        // (RunyxApp.swift's `.animation(.easeInOut(duration: 0.24),
        // value: viewModel.paired)`) and the Models/Settings data
        // loaded alongside it (RunyxViewModel.loadModels/whoami) have
        // actually finished settling -- a screenshot taken right on
        // existence showed real but transient layout artifacts
        // (duplicated composer/tab-bar rendering) from catching that
        // mid-animation. A short pause here is cheap insurance against
        // that, not a fix for app logic.
        Thread.sleep(forTimeInterval: 1)

        let screenshot = app.screenshot()
        try screenshot.pngRepresentation.write(to: URL(fileURLWithPath: Self.screenshotPath))
    }
}
