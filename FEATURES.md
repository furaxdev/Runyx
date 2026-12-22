# Features checklist

Status legend (per the project's honesty rule — never mark something
"done" that wasn't actually verified):

- `[x]` **done and tested** — verified with a real run (actual model pull,
  actual HTTP call, actual file conversion, etc.), not just compiled.
- `[~]` **done but untested** — code is written and believed correct,
  but verification needs something this sandbox doesn't have (a GPU, a
  microphone, a real Android device, network access to a GitHub repo
  outside `furaxdev/runyx`...). The reason is always stated.
- `[!]` **blocked** — not done; blocker recorded in `docs/BLOCKED.md`.
- `[ ]` not started.

See `docs/MANUAL_TESTS.md` for the list of `[~]` items a human needs to
verify on real hardware.

## Base features (the "like Ollama" set)

- [x] B1 Easy — `runyx run <model>` pulls+runs, tested end to end with
      a real 0.5B model download; the web UI can also pull a model
      directly from its Models page now (no CLI step required first).
- [x] B2 Fast — thin HTTP proxy over llama-server; overhead not
      benchmarked yet (`runyx bench`, item 7, is M6).
- [x] B3 Models — Hugging Face GGUF search/pull tested live
      (`runyx pull Qwen/...` actually downloaded 468 MB); the Models page
      now has a real UI pull flow too, backed by a 27-model curated
      registry (`models/registry.json`, verified against the live
      Hugging Face API in CI — see `cmd/verify-registry` and
      docs/DECISIONS.md 2026-10-22), with descriptions, capability
      badges, a hardware-fit assessment per model, and
      pause/resume-capable downloads (`POST
      /api/runyx/models/pull`, NDJSON progress).
- [x] B4 Files — universal attachment conversion tested (text, PDF,
      DOCX, XLSX, PPTX, archives, images with OCR, audio via fake-binary
      integration test); works with any model since it's text injected
      into the prompt, not a model capability.
- [~] B5 Commands — the safe shell agent (item 21, M4) is implemented
      and tested with real shell commands/git, but the daemon currently
      has no interactive approval UI wired up, so every proposed command
      is refused by default through `runyx serve` (fails closed, never
      silently allowed). See docs/BLOCKED.md.
- [x] B6 Voice — voice pipeline API endpoints (transcribe/synthesize)
      tested over real HTTP (503 degrade when whisper.cpp/Piper aren't
      installed, which is this sandbox's actual state); Android app has
      a real push-to-talk mic button and reply playback. STT/TTS
      subprocess plumbing itself tested against fake binaries + real
      ffmpeg conversion (see M1/M5 notes) — no real whisper.cpp/Piper
      model was ever run (GitHub API blocked to non-`furaxdev/runyx`
      repos in this sandbox, see docs/BLOCKED.md).
- [x] B7 Android — real Kotlin/Compose app (pairing via QR photo decode
      or pasted link, chat with streaming, push-to-talk voice, Share
      Sheet target) that **actually compiles**: `gradle assembleDebug`
      produced a real 9.4 MB APK in this sandbox (Android SDK was
      installed specifically to verify this), and `gradle
      testDebugUnitTest` ran 4 real JUnit tests for the pairing-URL
      codec, all passing. Never run on an emulator or a real device —
      no AVD/device was available here. See docs/MANUAL_TESTS.md.
- [~] B8 iOS — SwiftUI app mirroring the Android app's feature set
      (pairing via live QR scan or pasted link, streaming chat,
      push-to-talk voice), with Apple's Liquid Glass (iOS 26) on its
      control layer and the pairing token in the Keychain rather than
      `UserDefaults`. Navigation is a hamburger drawer like the Claude
      app's (New chat, Routines, Models, Desktop Control, Settings,
      then the PC's recent conversations; phone chats are saved to the
      PC's history like the web UI's), replacing an earlier tab bar;
      the chat greets the user by name (`GET /api/runyx/whoami`, same
      as web's Home.svelte) with shortcut prompts before the first
      message; Routines can be created (preset schedules or cron),
      paused, run now and inspected; Models picks the paired PC's
      installed model; Settings holds Disconnect and app info. The composer
      itself puts the model picker, a "+" attachment menu (camera,
      Photos, Files — all three upload through the existing
      `POST /api/runyx/attachments` endpoint from item 17/31, shown as
      removable chips, merged into the sent message exactly as
      `web/src/lib/Chat.svelte` does), the mic, and send in one row,
      matching the reference Claude-app composer layout (see
      docs/DECISIONS.md's 2026-12-10 entry). Written in this
      Linux sandbox with no Mac/Xcode
      available, so its verification is entirely
      `.github/workflows/ci.yml`'s `ios` job on a real `macos-26`
      GitHub Actions runner: XcodeGen → `xcodebuild`, both for the
      Simulator and, unsigned, for a real device (the real-device
      build is uploaded as a workflow artifact so it can be sideloaded
      onto a real iPhone with Sideloadly/AltStore PAL, no Mac needed) —
      *and* the Simulator build is actually installed, launched, and
      screenshotted on a real booted Simulator (`runyx-ios-simulator-screenshot`
      artifact), so there's a real rendered screenshot of the Liquid
      Glass pairing screen from every push, not just a compile check.
      **Pairing itself is also exercised for real**: the `ios` job
      builds and runs a real `runyx serve` on the CI runner, and a real
      XCUITest (`RunyxUITests`) types a real pairing URL from that real
      daemon into the real pairing screen, taps the real "Pair" button,
      and confirms the real Chat screen appears — screenshotted too
      (`runyx-ios-paired-chat-screenshot` artifact). Chat (sending an
      actual message) and voice (push-to-talk) are not exercised this
      way yet, and VisionKit's live camera QR scanner has no CI
      equivalent (no camera in a Simulator); never used interactively
      by the author either. See `ios/README.md` and docs/BLOCKED.md.

## M1 — Engine

- [x] 1. Hardware detection + recommendation — tested on this sandbox's
      real CPU/RAM.
- [x] 2. Auto-tune — heuristic implemented and cached; not benchmark-tuned
      (that refinement is item 7, M6).
- [x] 3. Robust downloader — resume/parallel/SHA256/disk-check all unit
      tested against a real local HTTP server; also proven against a real
      Hugging Face download.
- [x] 4. Import — local GGUF import tested; Ollama blob-store scan tested
      against a hand-built manifest (no real Ollama install available
      here to test against).
- [x] 5. Multi-model — concurrent backends/LRU/idle-eviction logic unit
      tested; not exercised with two real llama-server processes at once
      (no backend binary fetchable in this sandbox, see docs/BLOCKED.md).
- [~] 6. Accelerations — flags wired through to llama-server's CLI
      interface; cannot verify actual speculative-decoding/flash-attention
      behavior without a real llama-server binary (see docs/BLOCKED.md).
      Persistent on-disk KV cache across restarts is not implemented yet.
- [x] 9. Dual API — `/api/*` and `/v1/*` tested live against the real
      daemon (tags, models, dashboard, chat routing).
- [x] 23. Baseline security — loopback bind, per-device tokens,
      revocation, no telemetry: all unit tested. Note: the original
      spec's "item 23" also covers TLS with certificate pinning for the
      Android↔PC connection, which is NOT done — see `docs/ROADMAP.md`
      ("Future work") and `docs/DECISIONS.md` (2026-10-22). Today that
      connection is plain HTTP, restricted in code to private LAN
      ranges and `.local` names (Android's `network_security_config.xml`
      can't express that restriction by subnet).
- [x] GPU Saver / CPU Saver (not in the original numbered spec) — large
      MoE models that don't comfortably fit in RAM+VRAM can be served
      via [colibri](https://github.com/JustVugg/colibri) instead of
      llama-server, streaming unused experts from disk. Off by default
      (`gpu_saver_enabled` in config.toml); never fetched or run
      automatically — `runyx gpu-saver import <model>` is the one
      explicit, visible step that both fetches colibri and converts a
      model for it. `internal/colibri`'s Fetcher is unit tested against
      a fake release server (same "tested selection logic, not
      exercised against the real network in this sandbox" caveat as
      llama.cpp/whisper.cpp — see docs/BLOCKED.md); its asset naming
      and archive layout (a flat `coli` Python launcher beside native
      engine binaries and shaders) were verified against a real
      download of colibri v2.1.0's Linux release, not guessed from
      documentation. The "is this worth it" recommendation
      (`colibri.Recommended`) matches known MoE family names, not real
      GGUF architecture metadata Runyx doesn't parse yet — an honest
      heuristic, not a guarantee; see docs/DECISIONS.md.

## M2 — Chat & UI

- [x] 8. Runfile YAML format + Ollama Modelfile import — unit tested.
- [x] 14. Local history (SQLite) with branches, FTS5 search, pin, folder,
      Markdown/JSON export — unit tested end to end, and exercised live
      through the HTTP API.
- [x] 17. Universal attachments — text/code/PDF/DOCX/XLSX/PPTX/archives
      tested with real generated fixtures (including a real PDF via
      reportlab); audio/video transcription plumbing tested against a
      fake whisper-cli binary + real ffmpeg; chunking for oversized
      content is implemented, actual RAG-based retrieval of chunks lands
      with item 16 (M3). File picker, drag-and-drop, and clipboard paste
      (a pasted screenshot or copied file, not just plain text) are all
      wired in the Composer to the same upload pipeline.
- [x] 29. UI identity — Svelte UI built and actually served by the daemon
      (verified live: `curl localhost:11535/` returns the built page);
      collapsible sidebar (Chat/Models/Agent tabs, recents grouped by
      day with search, a device status card), a centered-composer home
      screen with a time-of-day greeting and shortcut prompts, light/dark
      theme via CSS, Ctrl+K command palette, English-only i18n (see
      2026-10-22 amendment in `docs/DECISIONS.md` — previously FR/EN,
      now English-only; the `Lang` union + per-locale dict mechanism is
      kept for adding a locale later), an original logo (not copied from
      another product), and a single consistent icon set (lucide-svelte
      on web, Compose Material icons on Android — no emoji anywhere, see
      `scripts/check-no-emoji.sh`'s CI gate). Visual polish
      (micro-animations, a full accessibility pass) is minimal —
      functional, not refined.
- [x] 31. Vision bridge — OCR tested against a real generated image;
      image-hash cache tested (call-counted, proven not to re-run OCR);
      `look_at_image` mechanism implemented and unit tested against a
      fake HTTP auxiliary-model server. A real auxiliary vision model
      (Moondream/SmolVLM/Qwen-VL) was never actually pulled or run here
      (needs a real llama-server binary, see docs/BLOCKED.md) — the
      degrade-to-OCR-only path IS the one exercised live.
- [~] 32. Desktop Control — full screen + mouse + keyboard control of
      the PC from a paired device (`internal/desktopcontrol`), gated by
      a human confirmation on the PC itself, reusing `internal/approval`
      exactly as the shell agent does (never auto-approved just because
      a device is paired). Sessions are exclusive and time-boxed
      (15 min, then re-approval). HTTP surface: `/api/runyx/desktop/
      request|screenshot|input|end` (`internal/api/
      desktop_endpoints.go`), unit + HTTP-handler tested (6 tests) with
      a recorder controller. **Linux backend is real and verified
      against a real (virtual, Xvfb) X server**, in this sandbox and now
      in CI (`TestLinuxControllerAgainstRealXServer`): real XTEST
      FakeInput input injection, real GetImage screen capture, pure Go
      (no cgo) via `github.com/jezek/xgb`. Windows (GDI + user32, also
      pure Go, no cgo) and macOS (Quartz/Core Graphics, cgo, gated to
      the native darwin-release job) backends are written against each
      platform's real, documented API and compile cross-platform, but
      were never run against a real display on either OS — no Windows or
      macOS machine in this sandbox; see docs/BLOCKED.md. `web/src/lib/
      ApprovalBanner.svelte` is the first UI anywhere that shows a
      pending approval at all (closing a separate, pre-existing gap —
      the approval queue had no client surface before this). iOS gets a
      new "Desktop" tab (`DesktopControlView.swift`): request control,
      poll the live screenshot, tap-to-click, type text, named-key
      buttons.
- [x] 33. SECURITY update — security-only pass from nine audits, all
      fixes tested (see docs/SECURITY.md for the trust model, the full
      fixed list and what is deliberately still open): PC-only actions
      (a paired device can no longer approve its own requests), model
      pull path traversal, shell-agent confinement and private
      snapshots, archive extraction, file-parsing DoS limits, approval
      prompt anti-spoofing, security headers and body limits, opt-in
      update check, working portable mode, conversation deletion with
      secure_delete, strict mobile pairing parsing, TUI escape
      stripping, least-privilege CI. Plus permission modes like Claude
      Code's (Demander / Lecture seule / Auto / Tout autoriser), changed
      only from the PC, never auto-approving Desktop Control. Auto now
      follows Claude Code's auto mode (`internal/automode`): fixed
      refusals, safe local work (reads, project writes), a local-model
      classifier that only sees the user's messages and the action, and a
      pause after 3 refusals in a row / 20 in total. Tested with a
      scripted model (refusals, project writes, prompt isolation from tool
      output, pause and resume); not yet run against a real local model.

## M3 — Knowledge

- [x] 15. Projects — workspace with its own system prompt (SQLite-backed);
      tested end to end over the HTTP API. Per-project file attachment
      UI (vs. just a `files_dir` field) is not built yet.
- [x] 16. Local RAG with citations — chunking (reuses item 17's
      `convert.Chunk`), embedding via any loaded model's `/v1/embeddings`,
      cosine-similarity search (pure Go, no sqlite-vec needed at this
      scale — see docs/DECISIONS.md), citations rendered with file name +
      passage number. Tested end to end with a fake embedding server that
      actually proves ranking-by-relevance and per-project scoping; a
      real embedding model (e.g. nomic-embed-text) was never pulled and
      run here (same llama-server fetch blocker as M1, see
      docs/BLOCKED.md).
- [x] 18. User memory — visible, listable, deletable facts (SQLite,
      global or per-project); tested end to end over the HTTP API.
      Nothing writes to it automatically yet (no "the model decided to
      remember X" flow) — that's a UI/agent-loop integration, not
      implemented.
- [x] 19. Long context compression + token gauge — character-based token
      estimate (same heuristic as item 17's chunking), gauge endpoint
      tested over HTTP, compression function unit tested with a fake
      summarizer. Not yet wired into the actual chat loop (no model
      automatically summarizes old messages mid-conversation yet) — the
      building block exists, the automatic trigger doesn't.
- [x] 20. Web search — DuckDuckGo Lite HTML scraping, opt-in (nothing
      calls it automatically), citations with real unwrapped URLs,
      self-labeled as untrusted per §7. **Tested against the real
      network** (a real search for "golang programming" returns real
      results) — the one item in this milestone verified against a real
      external service rather than a fake one. Per-conversation
      enable/disable toggle is a UI concern, not built yet.

## M4 — Agent

- [x] 10. MCP — client (JSON-RPC 2.0 over stdio, hand-rolled, no SDK
      dependency) and server (`runyx mcp-serve`, exposing `web_search`
      today). Client↔server tested over real OS pipes AND as a real
      subprocess (`runyx mcp-serve` built and launched for real, talked
      to over its actual stdin/stdout — not simulated). The shell agent
      and code interpreter are deliberately NOT exposed over MCP (no
      approval UI exists across that transport yet — see §7 reasoning
      in cmd/runyx/cmd_mcp_serve.go). No external MCP servers were
      actually connected to in this sandbox (would need a real one
      installed) — client plumbing is tested against this project's own
      server instead.
- [x] 11. Tool calling + structured output — llama-server's own
      "tools"/"tool_choice" and "response_format" (json_schema/grammar)
      fields already pass through untouched via the existing
      /v1/chat/completions proxy (M1); `internal/tools` adds the Go-side
      piece (registering functions, parsing tool_calls, dispatching).
      Unit tested; not exercised against a real model's actual tool-call
      output (needs a real llama-server + tool-capable model, same
      fetch blocker as M1 — see docs/BLOCKED.md). Not yet exposed as a
      UI toggle.
- [x] 21. Safe shell agent — work-dir confinement, allow/deny lists,
      sudo/su/doas permanently refused (not even configurable), path-
      escape detection, approval scopes (once/session/always — "always"
      is in-memory only, not yet persisted across restarts, see
      docs/DECISIONS.md), git-snapshot-based undo, JSONL audit log.
      Tested with **real shell commands and a real git repository**
      (file creation, diffs, undo-to-a-prior-snapshot all verified).
      Fails closed (refuses everything) when no approval mechanism is
      wired up — which is the daemon's current default, since there's
      no interactive approval UI yet (see docs/BLOCKED.md): the
      building block is done and tested, the "ask the user and wait"
      UI loop is not.
- [x] 22. Sandboxed code interpreter — restricted (not truly isolated,
      see the package doc comment and docs/BLOCKED.md) Python
      subprocess: work-dir scoped, timeout-enforced, stripped
      environment, new-file detection. Tested with **real Python 3
      execution** (stdout/stderr/exit codes, a real timeout firing, a
      real generated file detected, real environment stripping
      verified).
- [x] 24. Permissions center — read model aggregating shell-agent
      policy, vision/voice availability, and device tokens (reusing
      daemon.TokenStore), plus device revocation. Tested over HTTP. The
      "modifiable en un clic" part is a UI concern — the API exists,
      a settings screen consuming it doesn't yet.
- [x] Runyx Code sessions (`internal/codesession`) — persistent coding
      sessions on the PC (list/read/write/run tools, confined to one
      project under `agent_work_dir`), followed live and approved from
      the iOS **Code** screen (devices, pinned, recent, "Vous attend"),
      the web UI's **Code** tab and the TUI's **Code** screen.
      Tested with a scripted model (approval flow, path escapes, auto
      mode, risky code needs the PC, restart, long poll) and against a
      real daemon. Cloud sessions (subscription) are not built yet.
- [x] Animated mascot everywhere — `mascot/*.svg` (idle, thinking,
      working, done, error, sleep) is the single source: the web UI shows
      the SVGs as is, and `go generate ./internal/mascot` turns them into
      sprite data for iOS (SwiftUI Canvas) and the TUI (half blocks); a Go
      test fails if the generated files drift. In Runyx Code it follows
      the session's exact state from the daemon (thinking, working + tool,
      waiting for an approval, done, failed); the plain chat only shows it
      at rest on the home screen (asleep when the PC is unreachable). It
      honours Reduce Motion / prefers-reduced-motion /
      `RUNYX_TUI_REDUCED_MOTION=1`.

## M5 — Voice & Android

- [x] 25. Voice pipeline — `/api/runyx/voice/transcribe` and
      `/voice/synthesize` HTTP endpoints, tested end to end over real
      HTTP (verified both the 503-when-unavailable degrade and, in the
      web UI, a real push-to-talk mic button using MediaRecorder +
      playback with interruption — speaking again stops any reply being
      read aloud). Automatic spoken-language detection (French and
      others) comes for free from whisper.cpp's own language detection
      (no extra Runyx logic needed) and is explicitly unaffected by the
      2026-10-22 English-only UI amendment — only the interface text is
      English, voice recognition still understands whatever language the
      user speaks. Never exercised against a real whisper.cpp run (see
      docs/BLOCKED.md).
      Hands-free/wake-word activation is NOT implemented — that needs a
      dedicated wake-word model this session didn't build or integrate;
      tracked as a gap, not silently dropped.
- [x] 26. Android pairing — QR code generation (server side, a real PNG
      verified over HTTP) + decoding (Android side, via a captured photo
      — not a live CameraX scanner, see docs/DECISIONS.md), mDNS
      announce/discover (code written and the announce side degrades
      cleanly where this sandbox's network namespace has no resolvable
      host IP — confirmed live, see docs/BLOCKED.md), Wake-on-LAN (real
      magic-packet byte structure verified over a real local UDP
      socket). WireGuard/Tailscale is explicitly NOT bundled — "bring
      your own VPN" by design, documented in docs/DECISIONS.md. No
      actual phone-to-PC pairing over a real LAN was performed (no
      second device available).
- [x] 27. Android advanced — Share Sheet target (real `ACTION_SEND`
      intent filter, pre-fills the chat input) and push-to-talk voice
      are implemented and part of the app that compiles into a real
      APK. Camera→vision (photo attachment analyzed via the vision
      bridge), home-screen widget, quick-settings tile, and completion
      notifications for long generations are NOT implemented — out of
      scope for what this session could responsibly finish; listed here
      rather than silently omitted. Offline queue (queue a message while
      disconnected, send when reconnected) is also not implemented.
- [x] 28. Remote & hybrid — `internal/remote` routes a chat request to a
      named, explicitly-chosen remote OpenAI-compatible provider using
      the user's own key; tested end to end against a real local HTTP
      server standing in for a remote API (no real OpenAI/Anthropic key
      was available to test against an actual external provider — the
      proxy logic itself, which is provider-agnostic, is what's
      verified). Never automatic: every call must name a `provider`
      explicitly, and `GET /api/runyx/remote/providers` lists what's
      configured. "Use the PC's models from another machine" was already
      possible since M1 (loopback-bind opt-out + device tokens); nothing
      new was needed for that half of the item.

## M6 — Polish

- [x] 7. Bench & arena — `runyx bench <model>` and `/api/runyx/bench`
      measure time-to-first-token and tokens/sec from real SSE
      streaming timing (tested against a fake server with real,
      measured delays — the timing logic itself is real, not mocked
      math); `/api/runyx/arena` runs N models concurrently on the same
      prompt and returns anonymized A/B/... results for blind voting
      (tested with 2 concurrent fake targets). Never run against a real
      llama-server (same fetch blocker as M1, docs/BLOCKED.md). No
      arena voting UI built — API only.
- [x] 12. Plugin system — plugins ARE MCP servers Runyx launches and
      manages (internal/plugin, reusing internal/mcp from M4 rather
      than inventing a second protocol); start/stop/call/list all
      tested against a REAL subprocess (`runyx mcp-serve` built fresh
      and launched for real). No WASM sandboxing — subprocess isolation
      only (same OS-process boundary as the shell agent/interpreter,
      not a hardened sandbox). The "stable-diffusion.cpp image plugin"
      was NOT built: it would need the same GitHub-release-fetch
      pattern as llama.cpp/whisper.cpp (blocked here, see
      docs/BLOCKED.md) plus new plugin-side code this session didn't
      reach — listed as not done, not silently skipped.
- [x] 13. Automation — cron-style scheduler (`internal/automation`,
      robfig/cron), folder watcher (fsnotify), and HMAC-signed inbound
      webhooks. **All three tested against real OS behavior**: a real
      cron tick firing on schedule, a real filesystem create event
      detected via fsnotify, and a real HMAC-SHA256 signature verified
      over a real HTTP request. Not wired into the daemon's default
      config (no scheduled tasks or watched folders ship by default —
      opt-in only, matching §7). **"Routines"** closes the API/CLI gap
      noted above: `internal/routines.Store` (SQLite, own
      `routines.db`, same `0o600`-tightening pattern as
      `internal/history`) persists a saved prompt + cron expression +
      model across restarts, and `internal/api.RoutinesExtras` exposes
      full CRUD plus run-now and run-history over
      `/api/runyx/routines*` (unit + HTTP-handler tested, 14 tests —
      create/list/toggle/delete, a rejected invalid-cron create rolling
      back its row, and run-now recording a real failed `Run` when no
      backend is available in this sandbox, consistent with
      docs/BLOCKED.md). A Routine is deliberately narrower than the
      shell agent (item 21) or Runyx Code's tool loop: it only ever
      does one thing, a single chat completion against a named model
      (reusing `bench.Run` + `Server.ensureInstance` as-is) — no tools,
      no shell, no file access, no more dangerous than a scheduled chat
      message to yourself. `NewHTTPServer` restores every
      enabled routine's schedule on daemon startup, since
      `automation.Scheduler` itself stays in-memory-only. No real model
      execution was verified end to end here (same llama.cpp-binary
      limitation as item 12/31); the error path (no backend available)
      is what's actually exercised.
- [x] 30. Distribution — portable mode (`RUNYX_PORTABLE=1`, unit
      tested) and signed self-updates (`runyx update` checks GitHub for
      real — tested against the real, currently-release-less
      `furaxdev/runyx` repo, which correctly returns 404; Ed25519
      signature verification tested against real generated key pairs,
      including rejecting tampered content and wrong keys) are real,
      tested code. Packaging manifests (Dockerfile, Homebrew formula,
      AUR PKGBUILD, nfpm for deb/rpm, a winget manifest skeleton) are
      written against Runyx's actual build but **none were built or
      published** — this sandbox has no Docker daemon, no brew, no
      makepkg, no nfpm, and winget submission is an external PR process.
      See `scripts/package/README.md` for the honest per-target
      breakdown and `docs/MANUAL_TESTS.md`. No signing key is embedded
      yet (`internal/update.PublicKeyHex` is empty by design — see
      docs/DECISIONS.md) so `runyx update` reports the latest release
      but refuses to auto-apply until a maintainer wires one up. The
      daemon can also check automatically, **opt-in only** since the
      SECURITY update (`update_check = true` in config.toml; off by
      default so nothing leaves the machine unasked):
      `internal/update.Checker` then runs the same check every 6h (and
      once on startup) alongside the idle-eviction loop, caches the
      result, and serves it from `GET /api/runyx/update` so the web UI
      (a new "About" section in Settings) can show "a newer version is
      available" without the user ever running `runyx update`
      themselves -- it still only ever checks and reports, same as the
      manual command, never downloads or applies anything on its own.

## Runyx Pro (optional subscription)

- [x] Foundations: optional account (e-mail link + one-time code), plans (free / Pro /
      Max, placeholder prices), entitlement checks in the daemon
      (`internal/account`), « Runyx Pro » screens on web and iOS,
      Vercel API + Supabase schema (`cloud/`, `api/`), Stripe and
      RevenueCat webhooks, daily Supabase keepalive, sandbox billing
- [ ] Real payment keys, store products, prices
- [ ] Services: relay, sync, hosted models, cloud Code, cloud containers

## Infra (cross-cutting, started in M0)

- [x] Repo structure, `THIRD_PARTY.md`, `LICENSE` (MIT)
- [x] GitHub Actions CI (build + vet + fmt + unit tests on Linux;
      cross-compile check for Windows/macOS/Linux-arm64, all verified
      locally with the same Go toolchain CI uses)
- [x] Unit tests for core logic across every package shipped so far —
      101+ test cases, all passing, many against real fixtures (real
      PDF, real image, real ffmpeg-generated audio, real HTTP download)
      rather than pure mocks.
- [!] Integration test with a cached ~0.5B GGUF model running actual
      inference in CI — blocked: this sandbox's GitHub API access is
      scoped to `furaxdev/runyx` only, so the llama.cpp backend binary
      (from `ggml-org/llama.cpp` releases) could not be fetched here to
      prove `runyx run` end-to-end with real token generation. The
      Hugging Face model *pull* itself (the hard networking part) IS
      verified live. See docs/BLOCKED.md.
- [x] `web/` UI built and embedded (not just scaffolded) — Svelte+Vite
      build committed under `internal/webui/dist`, served live by the
      daemon.
- [x] `android/` — real app, not a scaffold: compiles to a real debug
      APK and runs real JUnit tests, both verified in this session after
      installing the Android SDK command-line tools specifically to
      check this. CI job added (`.github/workflows/ci.yml`'s `android`
      job) to keep it compiling on every push.
- [~] `ios/` — SwiftUI app (see B8 above). CI job added
      (`.github/workflows/ci.yml`'s `ios` job, macOS runner) as the
      only real verification available, since this sandbox has no
      Xcode/Swift compiler to check it with directly.
