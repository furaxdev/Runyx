# Runyx for iOS

A SwiftUI companion app for Runyx, mirroring `android/`'s feature set
(pair with a PC over the LAN, chat, push-to-talk voice) with Apple's
Liquid Glass design language (iOS 26+).

**Honest status**: this was written in a Linux sandbox with no Mac, no
Xcode, and no Swift compiler available -- it was never built or run by
the author. CI (`.github/workflows/ci.yml`'s `ios` job) compiles it for
the Simulator on a real macOS runner on every push, which is the only
real verification it has had. If that job is green, the code at least
type-checks against a real Xcode/iOS SDK; it has never been run on a
simulator or a real device, so runtime behavior (does pairing actually
work against a real `runyx serve`, does the camera scanner actually
focus and decode, does the Liquid Glass styling actually look right) is
unverified. Treat the first real run on a Mac as part of bringing this
up, not as a formality.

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
- `Views/PairingView.swift`, `Views/ChatView.swift` -- the two screens,
  with Liquid Glass used on the control layer (the composer bar and its
  buttons, the pairing screen's text field and error banner) rather
  than on every message bubble, matching Apple's own guidance that
  glass belongs on controls/navigation floating above content, not as a
  content treatment.

## What's not implemented (parity gaps with Android)

- Share Sheet target (`android/`'s "share text to Runyx" from any app).
- A model picker UI (the view model loads `availableModels` but nothing
  currently lets the user choose a non-default one).
- Settings/About screen (Android doesn't have one either at this
  writing, for what it's worth).
