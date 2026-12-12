# Blocked items

Things not done, with why, so nothing is silently skipped.

## GitHub API access scoped to `furaxdev/runyx` only (this sandbox)

This session's network proxy allows GitHub API access (`api.github.com`)
only for `furaxdev/runyx`. `add_repo` for other repos was not attempted
repeatedly since the task doesn't call for attaching unrelated repos —
but it means these fetchers, while implemented against real public
release APIs and unit-tested for their selection logic, were never
exercised against the real network in this environment:

- `internal/backend.Fetcher` — fetches `llama-server` from
  `ggml-org/llama.cpp` releases. **Impact**: no real llama-server binary
  could be run here, so `runyx run`'s actual chat loop, multi-model
  concurrency (item 5), acceleration flags (item 6), and the vision
  bridge's auxiliary-model path (item 31) are all implemented and unit
  tested but not exercised end-to-end with real inference.
- `internal/voice.Fetcher` — fetches whisper.cpp/Piper from their GitHub
  releases. **Impact**: STT/TTS subprocess plumbing is tested against
  fake binaries (real argument passing, real stdin/stdout, real JSON
  parsing) and real ffmpeg conversion, but no real speech was ever
  transcribed or synthesized here.

## GPU Saver (colibri): verified further than the fetchers above, but still not run end to end

Unlike the two fetchers above, this session *did* get real, successful
network access to `github.com/JustVugg/colibri` (anonymous git clone,
and a real download of its v2.1.0 Linux release) — enough to verify
the actual release asset names, the real (flat, no leading directory)
archive layout, and `coli`'s real CLI flags (`serve --model --host
--port --model-id --api-key`, `import <gguf> --out <dir>`) by running
`coli --help`/`coli serve --help`/`coli import --help` for real and by
extracting a real downloaded archive, rather than guessing from
documentation. `internal/colibri`'s Fetcher, PickAsset, and
ServeCommand/ImportCommand are built against those verified facts.

**`colibri.Fetcher.Ensure` itself was then actually run against live
GitHub, and hit the same wall as the two fetchers above**: this
session's proxy serves anonymous `git clone` and direct
`github.com/.../releases/download/...` asset downloads fine (both of
which is how the verification above was done), but `api.github.com`
calls for an unattached repository are refused outright ("GitHub
access to this repository is not enabled for this session") — the
exact call `Ensure` makes first, to resolve "latest" into real asset
URLs. So `Ensure`'s release-resolution step is confirmed blocked here
the same way `internal/backend.Fetcher`'s and `internal/voice.Fetcher`'s
are, even though colibri's own repository content was reachable by
other means. A real user's machine has ordinary `api.github.com`
access and isn't affected by this.

**Still not exercised, and honestly can't be from here**: no real GGUF
file (of any size) was available in this sandbox, so `coli import` was
only ever run against a deliberately invalid file (confirming its real
GGUF-magic-byte validation error, not a successful conversion), and
`coli serve` was never actually started against a real imported model
— so the full Runyx-launches-colibri-as-a-subprocess path
(`backend.Manager.Start` with `StartOptions.UseColibri`, through
`waitHealthy` to a real `/health` response, through to a real
`/v1/chat/completions` reply) is implemented and unit tested piece by
piece but not proven end to end. A maintainer with a real large MoE
GGUF and Python 3.10+ should run through `runyx gpu-saver import
<model>` followed by a real chat request before trusting this feature
in production.

**Not actually blocked for a normal user**: outside this sandbox, with
normal internet access, both fetchers hit real, public, officially
documented release APIs and should work as-is. A maintainer with normal
GitHub access should run through `docs/MANUAL_TESTS.md` to confirm.

## No real Android device or emulator

The Android module (`android/`) is a full project (Gradle, manifest,
Compose UI skeleton) intended to compile in CI, but no real device,
emulator, or even an installed Android SDK was used to run it in this
sandbox session. See `docs/MANUAL_TESTS.md`.

## No GPU in this sandbox

Every acceleration path that depends on an actual GPU (CUDA/ROCm/Vulkan
offload, the `BestBackend()` selection beyond "cpu-avx2") is implemented
and its selection *logic* is unit tested with synthetic hardware info,
but never run against real GPU hardware.

## Cannot push git tags to the remote from this sandbox

`git push origin <branch>` works fine, but `git push origin <tag>`
consistently fails with HTTP 403 (confirmed with both annotated and
lightweight tags, and with tag deletion) — the Claude GitHub App's
credentials for this session appear scoped to branch refs only, not tag
refs. Tags (`m1-done`, `m2-done`, etc.) are still created locally in this
session's clone so the milestone history is correct in the commit graph,
but they won't appear on `github.com/furaxdev/Runyx` until someone with
full push access runs `git push origin --tags` from a clone that has
them (or recreates them from the commit hashes recorded in this file and
in commit messages).

## No wake-word / hands-free voice activation

Item 25 asks for a hands-free mode with a wake word, in addition to
push-to-talk. Push-to-talk is implemented (mic button in the web UI and
the Android app, both tested against the real backend). Always-on wake-
word detection needs a dedicated small always-listening model (e.g.
Porcupine, or a custom keyword-spotting model) running continuously,
which is a different kind of component than anything else in this
session and wasn't built. Not silently dropped — just not done.

## mDNS announce doesn't work in this sandbox's network namespace

`pairing.Announce` failed in this sandbox with "could not determine
host IP addresses for vm" — the container's network namespace doesn't
expose a resolvable non-loopback IP the way a real LAN-connected
machine would. The code itself (`internal/pairing`) is standard
`hashicorp/mdns` usage and should work normally on a real machine on a
real LAN; `TestAnnounceAndDiscover` in `internal/pairing` skips with
this exact reason rather than failing, so CI won't be misled either.

## No second physical device for real Android↔PC pairing

The Android app compiles and its pairing-URL codec is unit tested, but
pairing a real phone to a real running `runyx serve` over an actual LAN
— scanning the live QR code, confirming the app can actually reach the
daemon and stream a chat response, confirming push-to-talk records and
transcribes for real — needs a second physical device and wasn't
possible in this single-container sandbox. See docs/MANUAL_TESTS.md.

## Packaging manifests written but not built (no Docker/brew/makepkg/nfpm here)

`scripts/package/` has a real Dockerfile, Homebrew formula, AUR
PKGBUILD, nfpm config, and winget manifest skeleton, all written
against Runyx's actual build process. None were actually built in this
sandbox: there's no running Docker daemon (the `docker` CLI is present
but `docker ps` fails to reach a socket), no Homebrew, no Arch
`makepkg`, and `nfpm` isn't installed. See `scripts/package/README.md`
and `docs/MANUAL_TESTS.md`.

## stable-diffusion.cpp plugin (image generation) not built

Item 12 suggests a stable-diffusion.cpp-based image generation plugin
as a first example. The plugin *system* itself is built and tested
(real subprocess, real MCP protocol — see FEATURES.md item 12), but
writing the actual stable-diffusion.cpp plugin needs the same
GitHub-release-fetch pattern already blocked for llama.cpp/whisper.cpp
in this sandbox, plus new code this session didn't get to. Not started.

## No real microphone / speaker

Push-to-talk and hands-free voice interaction (item 25) need a real audio
input/output device to test the actual user experience (wake word
detection, interruption while speaking). Not available in this sandbox.

## No Mac/Xcode/Swift compiler for the iOS app

`ios/` (B8 in FEATURES.md) was written entirely in this Linux sandbox,
which has no Mac, no Xcode, and no Swift toolchain of any kind. It was
never compiled or run interactively here. The only verification
available is `.github/workflows/ci.yml`'s `ios` job, which runs
XcodeGen + `xcodebuild` for both the Simulator and a real device
(unsigned, `CODE_SIGNING_ALLOWED=NO`) on a real `macos-26` GitHub
Actions runner, then *also* boots a real Simulator, installs and
launches the Simulator build on it, and screenshots the result
(`runyx-ios-simulator-screenshot` artifact) — real compiler
verification plus a real rendered screenshot of the pairing screen
(Liquid Glass included), but still not interactive runtime behavior
(does pairing actually reach a real `runyx serve`, does VisionKit's
scanner actually focus and decode a real QR code, does voice recording
actually work). The real-device build is uploaded as a workflow
artifact (an unsigned `.ipa`) specifically so a maintainer with no Mac
at all can still sideload it onto a real iPhone via Sideloadly/AltStore
PAL (their own Apple ID does the signing, not CI — see ios/README.md's
"Installing on a real iPhone without a Mac") and get real hardware
verification
without ever needing Xcode. See `ios/README.md` for the honest
status and docs/MANUAL_TESTS.md for what a human with a Mac needs to
verify.

## DuckDuckGo now challenges automated/datacenter IPs (item 20's real-network tests)

`internal/websearch`'s real-network tests (`TestSearchRealDuckDuckGo`,
`TestWebSearchOverHTTPRealNetwork`, `TestMCPServeRealSubprocess`'s
web_search call) started failing — not because DuckDuckGo Lite's HTML
markup changed (the regexes in `websearch.go` are unchanged and still
correct), but because DuckDuckGo now answers requests from this
sandbox's network (and, confirmed separately, from GitHub Actions
runners too) with its anti-bot challenge page instead of real results:
HTTP 202, body asking the visitor to pick squares containing a duck
("Unfortunately, bots use DuckDuckGo too"). This is DuckDuckGo
recognizing the request's IP as automated/datacenter traffic, which
`internal/websearch.Client.Search` now detects explicitly
(`ErrBotChallenge`, proven by a real, non-network unit test,
`TestSearchDetectsBotChallenge`, against a fake server serving the same
challenge markup) rather than silently returning zero results — before
this fix, a challenged request looked identical to "DuckDuckGo had
nothing for this query", which is actively misleading. The three
real-network tests now skip (not fail) specifically on this condition,
with the actual error message in the skip reason, while still failing
for real on any other kind of breakage (a genuine markup change, a
real HTTP error, etc.).

**This is not something this project attempts to work around further**:
no CAPTCHA-solving, no residential-proxy rotation, no user-agent
spoofing beyond what was already there. §7's "web search is opt-in,
self-labeled untrusted, no tracking params added" posture is about
respecting the user and the sites being searched, and building evasion
against a site's own anti-automation measure would cut directly against
that. If DuckDuckGo's challenge becomes the normal case from CI/sandbox
networks going forward, item 20 (web search) will just reliably skip
its real-network coverage in those environments — the feature itself is
unaffected for an end user running `runyx serve` from an ordinary
residential/office network, which DuckDuckGo has no reason to challenge.

## Desktop Control: Windows/macOS backends compile but were never run against a real display

internal/desktopcontrol's per-platform screen-capture/input backends
(see docs/DECISIONS.md's entry on this) were written directly against
each OS's real API (GDI/user32 on Windows via pure-Go syscalls, Quartz/
Core Graphics on macOS via cgo), verified only by `go build`/`go vet`
cross-compiling for `windows/amd64` and `darwin/arm64` in this sandbox
-- there is no Windows or macOS machine anywhere in this repository's
sandbox to actually run them against. CI's `windows-release` leg only
cross-compiles (no native Windows runner in that job), and
`darwin-release`'s native macos-26 runner only smoke-tests
`runyx version`, nothing GUI-interactive. **Impact**: the Windows
SendInput/GetDIBits struct layouts and the macOS CGEvent/
CGImageDestination calls are correct by careful reading of each
platform's documented C struct layout and API contracts, not by having
actually clicked a real button or captured a real pixel on either OS.

**The Linux backend is the one real exception**: it was verified for
real, in this very sandbox and in CI, against an actual (virtual, via
Xvfb) X server -- see `TestLinuxControllerAgainstRealXServer` in
`internal/desktopcontrol/controller_linux_test.go`, which does a real
GetImage capture and real XTEST FakeInput calls over a real X11
connection, not a fake one.

**Known, documented limitation, not a bug**: Linux `TypeText` only
covers Latin-1 (U+0000-U+00FF -- every character French needs, plus
ASCII) and only characters whose keysym already exists somewhere in
the live keyboard layout (a bare Xvfb server with no xkbcomp layout
loaded has no accented keys bound at all, confirmed live by that same
test). A full, universal fix (temporarily remapping a spare keycode via
`ChangeKeyboardMapping`, the way `xdotool type` handles arbitrary
Unicode) is a real follow-up, not attempted here given the scope
already covered. Windows and macOS have no such limitation: SendInput's
`KEYEVENTF_UNICODE` and `CGEventKeyboardSetUnicodeString` both accept
any Unicode code point directly.

Recommended real next step, if a Windows or macOS machine becomes
available: run `internal/desktopcontrol`'s test suite there directly
(no code changes needed -- `TestLinuxControllerAgainstRealXServer`'s
Linux-only build tag is the only platform-gated test file; a similar
`controller_windows_test.go`/`controller_darwin_test.go` doing the
equivalent real round-trip, e.g. screenshotting after opening Notepad/
TextEdit and typing into it, would close this gap the same way the
Linux one already is).
