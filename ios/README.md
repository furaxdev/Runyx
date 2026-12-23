# Runyx for iOS

A SwiftUI companion app for Runyx, mirroring `android/`'s feature set
(pair with a PC over the LAN, chat, push-to-talk voice) with Apple's
Liquid Glass design language (iOS 26+).

**Honest status**: this was written in a Linux sandbox with no Mac, no
Xcode, and no Swift compiler available -- it was never built or run
interactively by the author. CI (`.github/workflows/ci.yml`'s `ios`
job) compiles it for both the Simulator and a real device on a real
macOS runner on every push, boots a real Simulator to install, launch,
and screenshot the app (the `runyx-ios-simulator-screenshot` artifact),
and *also* builds and runs a real `runyx serve` on the runner and
drives a real XCUITest (`RunyxUITests/PairingFlowUITests.swift`)
through actually pairing with it -- typing a real pairing URL into the
real pairing screen, tapping the real "Pair" button, and confirming the
real Chat screen appears, screenshotted too
(`runyx-ios-paired-chat-screenshot`). So pairing itself has real,
automated, end-to-end verification, not just a compile check. What's
still unverified: sending an actual chat message, push-to-talk voice,
and VisionKit's live camera QR scanner (no camera in a Simulator, and
not exercised by the author on a real device either). Treat the first
real interactive session with chat/voice/camera -- on a Mac, or
sideloaded per the section below -- as part of bringing this up, not as
a formality.

## Requirements

- A Mac with Xcode 26 or newer (for the iOS 26 SDK and Liquid Glass
  APIs this code uses: `.glassEffect()`, `GlassEffectContainer`,
  `.buttonStyle(.glass)`/`.glassProminent`).
- [XcodeGen](https://github.com/yonaskolb/XcodeGen) to turn
  `project.yml` into a real `.xcodeproj` (`brew install xcodegen`).
  The `.xcodeproj` itself isn't committed -- generating it is a
  one-line, deterministic step, and a hand-maintained `.xcodeproj` is
  exactly the kind of multi-thousand-line generated file that's
  miserable to review or merge-conflict-resolve by hand.

## Build and run locally

```bash
cd ios
xcodegen generate
open Runyx.xcodeproj
```

Pick a Simulator or your own device as the run destination and hit Run.
For a real device, Xcode will ask you to pick a Team (your Apple ID is
enough for local development, no paid Developer Program needed just to
run it on your own phone via Xcode).

## Installing on a real iPhone without a Mac

You don't need a Mac, Xcode, or even the Simulator just to run this on
your own phone to test it. Every push to this repo, CI
(`.github/workflows/ci.yml`'s `ios` job) also builds an **unsigned**
`.ipa` for a real device and uploads it as a workflow artifact
(`runyx-ios-unsigned-ipa`, kept for 14 days). To install it:

1. Find the `ios` job's run for the commit you want (GitHub -> Actions),
   open it, and download the `runyx-ios-unsigned-ipa` artifact -- it's
   a zip containing `Runyx-unsigned.ipa`.
2. On a Windows or Linux PC, install **[Sideloadly](https://sideloadly.io)**
   and Apple's **Apple Mobile Device Support** driver (installing
   iTunes from apple.com, even without using it, is the easiest way to
   get this driver on Windows).
3. Plug your iPhone in by USB, open Sideloadly, drag `Runyx-unsigned.ipa`
   into it, enter your (free) Apple ID when it asks, and click Start.
   Sideloadly re-signs the app with your Apple ID's personal signing
   identity and installs it directly -- this is the same signing
   Xcode would do for a "Run on my own device" build, just done from a
   PC instead of from Xcode.
4. First launch: on the iPhone, go to Settings -> General -> VPN &
   Device Management, and trust the developer certificate under your
   Apple ID's entry.
5. **A free Apple ID's signature expires after 7 days** (a paid Apple
   Developer Program membership extends this to a year, see below) --
   after that, the app stops launching until you re-sideload it with
   Sideloadly again (same steps, no new download needed unless the
   code changed).

This needs no macOS anywhere, virtual or real -- and tests the actual
app on actual hardware (VisionKit's camera scanner, AVAudioRecorder,
Keychain, real pairing to a real `runyx serve` on your LAN), which the
CI job's Simulator-only compile check never did and never could.

## Getting it onto TestFlight

This needs a paid Apple Developer Program membership ($99/year) and can
only be done from a Mac with Xcode signed into that account -- none of
it can be done from this sandbox:

1. In [App Store Connect](https://appstoreconnect.apple.com), create a
   new app with the bundle ID `dev.furax.runyx` (or change
   `PRODUCT_BUNDLE_IDENTIFIER` in `project.yml` first if you want a
   different one you control).
2. In Xcode, select the `Runyx` target -> Signing & Capabilities, pick
   your Team, and let Xcode manage signing automatically.
3. Product -> Archive (not just Run/Build -- an archive is a release
   build meant for distribution).
4. In the Organizer window that opens after archiving, "Distribute App"
   -> "App Store Connect" -> "Upload". This both signs it for
   distribution and uploads the build.
5. Back in App Store Connect, under TestFlight, the build appears after
   Apple finishes processing it (minutes, sometimes longer for a first
   submission). Add yourself (and anyone else) as an internal tester,
   or add external testers and submit for Beta App Review (only
   required for external testing, not internal).
6. Testers install the **TestFlight** app from the App Store, accept
   the invite (email link, or a redeem code you generate in App Store
   Connect), and install Runyx through it -- exactly the "Prêt à
   tester" / "Utiliser un code" screen already seen.

## What's implemented

- `Models/PairedHost.swift` -- parses the `runyx://pair?d=...` URL
  (same encoding as `internal/pairing.Info.URL()` on the Go side and
  android/.../Pairing.kt), and enforces the same "LAN or `.local` only"
  rule Android does.
- `Storage/PairingStore.swift` -- the paired host + device token in the
  iOS Keychain (`kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly`:
  never iCloud-synced or backed up, since the token is only meaningful
  on this phone, paired to one specific PC).
- `Networking/RunyxClient.swift` -- streaming chat completions
  (Server-Sent Events over `URLSession.bytes`), the dashboard, model
  list, and multipart audio upload for transcription. No third-party
  networking library, matching Android's own "dependency-free" choice.
- `Audio/VoiceRecorder.swift` -- push-to-talk recording (AAC/.m4a, same
  container Android's `MediaRecorder` produces) via `AVAudioRecorder`.
- `Views/QRScannerView.swift` -- live QR scanning via VisionKit's
  `DataScannerViewController` (iOS 16+). This is the one deliberate
  divergence from Android, which instead takes a single photo and
  decodes it with zxing -- live scanning is the better-fitting,
  native-feeling UX on iOS, where VisionKit already provides it.
- `Views/PairingView.swift`, with Liquid Glass used on the control
  layer (the composer bar and its buttons, the pairing screen's text
  field and error banner) rather than on every message bubble, matching
  Apple's own guidance that glass belongs on controls/navigation
  floating above content, not as a content treatment.
- `Views/MainShellView.swift` + `Views/DrawerView.swift` -- once paired,
  one navigation stack with a hamburger drawer like the Claude app's:
  New chat, Routines, Models, Desktop Control, Settings, then the PC's
  recent conversations (chats from the phone are saved to the PC's
  history, same as the web UI's). Replaced an earlier TabView, whose
  floating glass tab bar rendered duplicated over the chat composer.
  - `Views/RoutinesView.swift` -- list, create (preset schedules or
    custom cron), pause/resume, run now, and past runs of the PC's
    Routines.
  - `Views/ChatView.swift` -- the chat screen: `Views/HomeGreetingView.swift`'s
    time-of-day greeting and shortcut prompts (same `whoami` endpoint
    and same shortcuts as web's own Home.svelte) before the first
    message, the message list and composer after.
  - `Views/ModelsView.swift` -- lists the paired PC's installed models
    with a checkmark on the selected one; closes what used to be a
    parity gap here (`availableModels` was loaded but nothing let the
    user choose a non-default one).
  - `Views/SettingsView.swift` -- paired PC address, Disconnect (moved
    here from ChatView's old toolbar), app version.
- `RunyxUITests/PairingFlowUITests.swift` -- a real XCUITest, run by CI
  against a real `runyx serve`, that proves pairing actually works end
  to end (see docs/DECISIONS.md's 2026-12-09 entry for how).

## What's not implemented (parity gaps with Android)

- Share Sheet target (`android/`'s "share text to Runyx" from any app).
