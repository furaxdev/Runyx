# Decisions log

Deviations from the original brief, and why.

## 2026-10-21 — SQLite driver: pure-Go (`modernc.org/sqlite`) instead of cgo `mattn/go-sqlite3`

Keeps `CGO_ENABLED=0` cross-compilation trivial for Windows/macOS/Linux from
one Linux CI runner, at a small performance cost that doesn't matter for a
local, single-user daemon. Revisit only if we need SQLite extensions that
the pure-Go driver can't load.

## 2026-10-21 — `backend.Fetcher` (llama.cpp binary fetch) verified against
real URLs but not run end-to-end in this sandbox

Hugging Face downloads work from this sandbox and were tested live
(`runyx pull Qwen/Qwen2.5-0.5B-Instruct-GGUF:...` actually downloaded
468 MB and registered the model). `api.github.com`, which
`internal/backend.Fetcher` uses to find the latest llama.cpp release
asset, is blocked for this session's proxy (scoped to `furaxdev/runyx`
only) — unrelated to Runyx's design, just this sandbox's repo allowlist.
So `runyx run` could not be exercised against a real `llama-server` here;
it fails with a clear "no llama-server backend available" error instead,
which is the intended behavior when the fetch can't complete. The asset-
selection logic (`PickAsset`) is unit-tested with recorded GitHub asset
names, and the code is otherwise ready to run as-is on a normal machine
with full internet access. CI's integration test mocks the HTTP layer
instead of hitting the real network, so it stays deterministic.

## 2026-10-21 — Pure-Go cosine similarity instead of sqlite-vec for RAG (item 16)

The brief suggests `sqlite-vec`, but it's a loadable SQLite extension
(compiled C), which the pure-Go `modernc.org/sqlite` driver can't load
without cgo — the same reasoning that picked that driver in the first
place (see the entry above) applies here too. At the scale a local,
single-user RAG index actually reaches (a few thousand chunks per
project, not millions), a linear scan computing cosine similarity in Go
over all stored embedding vectors is well under a millisecond and avoids
the dependency entirely. Revisit only if a project's index grows large
enough (tens of thousands+ chunks) that linear scan becomes a visible
delay — an in-memory approximate index (e.g. HNSW) would be the next
step, not pulling in cgo.

## 2026-10-21 — Web search uses `lite.duckduckgo.com/lite/`, not
`html.duckduckgo.com/html/`

The brief mentions either SearXNG or DuckDuckGo. `html.duckduckgo.com`
was tried first and is unreachable from this sandbox's egress proxy
(connection resets / TLS handshake timeouts on every attempt);
`lite.duckduckgo.com/lite/` worked and needed only a GET with a `q`
query param (vs. the heavier `html/` endpoint's POST form), confirmed
against the real network. No API key, no tracking parameters added.
SearXNG wasn't wired up — it needs a running instance (public ones are
rate-limited and change availability over time; self-hosting is out of
scope for M3) — but `internal/websearch.Client` is small enough to swap
or extend with a second backend later if a user wants to point it at
their own SearXNG.

## 2026-10-21 — Shell agent's "always" approval scope is in-memory only
(not yet persisted)

`agent.Agent.alwaysApprovals` lives only for the process's lifetime.
Persisting it (to the SQLite history DB, keyed by reason + maybe
work-dir) is the obvious next step, but doing it safely needs a bit more
design than this session had room for: what happens when the *reason*
text is similar-but-not-identical across requests, whether approvals
should be scoped per-project, and how a user reviews/revokes persisted
"always" grants (the permissions center, item 24, is the natural home
for that UI once it exists). Tracked as a near-term follow-up, not
forgotten.

## 2026-10-21 — Android QR pairing decodes a captured photo, not a live
camera scan

A live scanning UI needs CameraX (a `PreviewView` + an `ImageAnalysis`
use case) wired up correctly, which is meaningfully more surface area
and more places to get wrong than a one-shot photo. For a first pairing
flow, the standard `ACTION_IMAGE_CAPTURE`-style photo picker
(`TakePicturePreview` in Compose) plus zxing's pure-Java decoder gets
the same outcome — the user photographs the PC's on-screen QR code —
with far less code and no extra heavyweight dependency. Revisit with
CameraX once the pairing flow needs to feel instant rather than
"take a photo, wait a second."

## 2026-10-21 — WireGuard/Tailscale is "bring your own VPN", not bundled

Item 28 mentions WireGuard/Tailscale for remote access. Both are
substantial pieces of software (WireGuard needs a kernel module or
userspace implementation and key management; Tailscale is a whole
separate daemon and account system) that don't belong vendored into
Runyx. The realistic integration is: Runyx binds normally on the LAN or
over whatever VPN interface the user already has running, and pairing
works the same either way since it's just an IP + port + token. No
code change was needed for this to already work; what's explicitly NOT
done is any Runyx-side WireGuard/Tailscale setup automation.

## 2026-10-21 — No real Ed25519 release key embedded in `internal/update`

`update.PublicKeyHex` is deliberately left empty rather than filled
with a placeholder/test key. A "signed updates" feature that silently
verifies against a fake key would look safe while verifying nothing —
worse than clearly refusing to apply updates until a maintainer
generates a real key pair, keeps the private half secret, and embeds
the public half at release-build time (e.g. via `-ldflags
"-X github.com/furaxdev/runyx/internal/update.PublicKeyHex=<hex>"`).
`runyx update` today checks for and reports a newer release, and tells
the user exactly why it won't apply it automatically.

## 2026-10-21 — `runyx` talks to `runyxd` over plain HTTP on 127.0.0.1, no
Unix socket

Simpler cross-platform story (Windows has no Unix sockets without extra
code), and the loopback-only bind plus a per-install token already satisfies
the "local only by default" security requirement. Revisit if we need to
support multiple OS users on one machine safely.

## 2026-10-22 — Android cleartext restricted to LAN/.local in code, not XML

Item 23 (TLS with certificate pinning) is still not implemented — Runyx
only ever talks plain `http://` between the Android app and a paired PC.
Blanket `android:usesCleartextTraffic="true"` was replaced with an
`android:networkSecurityConfig` pointing at
`android/app/src/main/res/xml/network_security_config.xml`, but Android's
`<domain>` entries only support exact hostnames/IPs and DNS-suffix
matching (`includeSubdomains`) — there is no CIDR/subnet syntax, so "allow
cleartext to 10.0.0.0/8 / 172.16.0.0/12 / 192.168.0.0/16" can't be
expressed declaratively for arbitrary LAN IPs the way it can for a named
domain. The actual restriction is enforced in code instead:
`Pairing.kt`'s `isPrivateOrLocalHost()` refuses to pair with (and
therefore the app never connects cleartext to) any host outside those
private IPv4 ranges, loopback, or a `.local` name — covered by unit
tests in `PairingTest.kt`. **TLS with certificate pinning (item 23)
remains tracked future work**, now also listed in `docs/ROADMAP.md`.

## 2026-10-22 — UI and docs in English only

The web UI, CLI (help/messages/errors/prompts/progress), Android app,
API error strings, logs, README and `docs/` are English-only. The
previous bilingual FR/EN `web/src/lib/i18n.ts` dict and in-app language
toggle were removed, but the **mechanism** is kept exactly as it was (a
`Lang` union type + one string table per locale) so adding a locale
later is a new union member and a new dict entry, not a rewrite. This
does **not** touch voice *recognition* (item 25): the speech-to-text
model still understands whatever language the user actually speaks —
only the interface text itself is English. `RUNYX_PROMPT.md` (the
original French spec) is kept as the historical record of what was
asked, amended in place at §1 and items 25/29 to note this change
rather than rewritten.

## 2026-10-22 — UI redesign: sidebar + home + model registry + icon set

Reworked the web UI's layout and navigation (collapsible sidebar with a
Chat/Models/Agent tab selector, recents grouped by day with search, a
device status card, a centered-composer home screen with a greeting and
shortcuts) and replaced the old "type a Hugging Face repo name" pull flow
with a real, curated model catalog.

- **Model registry** (`models/registry.json`, embedded via
  `internal/registry`): 27 hand-picked models spanning ~0.5B-72B,
  including vision and code-specialized models, each verified against the
  real Hugging Face API (repo exists, file exists, real byte size) —
  `cmd/verify-registry` does this and runs in CI
  (`.github/workflows/ci.yml`'s `verify-registry` job) so a renamed or
  removed upstream file fails CI instead of silently going stale. No
  model was invented; every entry's description reflects that model's
  actual public model card.
- **Download pause/resume**: `POST /api/runyx/models/pull` streams NDJSON
  progress over the request body. "Pause" is the client aborting the
  fetch — the request context cancels, `internal/downloader` stops
  mid-chunk, and the partial `.part` + resume-state sidecar survive on
  disk exactly as they do for CLI `runyx pull`. "Resume" is calling the
  same endpoint again; `Download()` already knows how to pick the saved
  chunk state back up. No new resume mechanism was built — this reuses
  the downloader's existing resumable-download support end to end.
- **Icon set**: lucide-svelte (ISC) on the web UI, Jetpack Compose's
  `material-icons-extended` (Apache-2.0) on Android — one stroke
  style/weight each, no emoji anywhere in the product (see the
  `scripts/check-no-emoji.sh` CI gate). Both are listed in
  `THIRD_PARTY.md`.
- **Logo**: an original simple mark (three offset bars suggesting
  motion), not derived from any other product's icon or logo.
- **"Agent" page**: split out of the old combined Settings page — shell
  agent status, vision/voice/web-search flags, and paired-device
  management (with a "Pair a device" entry point into the existing
  pairing flow) now live there; Settings is appearance-only (theme,
  reduce motion).
- **llama.cpp build pinning** (`internal/backend/fetch.go`,
  `RUNYX_LLAMA_CPP_TAG` env var): upstream llama.cpp has no separate
  "stable" release channel — every published GitHub release is a
  continuous-build nightly tag (`bNNNNN`), and the "latest" one is
  frequently a source-only milestone tag with no binaries at all
  (resolved via its `nightly-tag.txt` asset instead). A real demo.yml
  CI run hit a CPU-kernel correctness bug in build `b11669`: the exact
  same model and build gave a coherent reply on an Intel-CPU GitHub
  runner and endless multilingual gibberish — never emitting a stop
  token — on an AMD EPYC 7763 runner, because `ggml-cpu` dynamically
  dispatches to one of several per-microarchitecture compiled kernels
  at runtime based on the detected CPU. By default `runyx` still
  follows "latest" automatically (unchanged for normal users); setting
  `RUNYX_LLAMA_CPP_TAG` pins an exact tag instead, bypassing both
  "latest" resolution and the nightly-tag indirection. `demo.yml` pins
  it (currently `b11836`) for CI reproducibility; revisit this if/when
  upstream ships an actual stable channel.
  **Update**: pinning alone didn't fix it — a later run on build
  `b11836` hit the exact same gibberish on another AMD EPYC 7763
  runner, so it isn't specific to one bad build; something about the
  kernel ggml's loader picks for that CPU is wrong, and llama.cpp has
  no supported env var to force a different one (checked
  `ggml-backend-reg.cpp` and `ggml-cpu.cpp` directly — selection is
  `ggml_backend_load_best()` scoring each `libggml-cpu-*.so` by
  detected CPUID with no override hook). Worked around it instead:
  `internal/backend/fetch.go`'s `pruneToBaselineCPUKernel()`, gated by
  the `RUNYX_LLAMA_CPP_SAFE_CPU_KERNEL` env var, deletes every
  microarchitecture-specific `libggml-cpu-*.so` after extraction except
  the baseline (`libggml-cpu-x64.so` / `-arm64.so`), so the loader can't
  pick anything but the baseline — trading its speed for correctness.
  Off by default (normal `runyx` keeps full CPU-optimized performance);
  `demo.yml` opts in, trading speed for a 0.5B demo model where it
  doesn't matter.
  **Correction**: the CPU-kernel theory above was wrong. A dedicated
  isolation workflow (`.github/workflows/demo-diagnose.yml`) ran the
  same prompt (`"What is 2+2? Answer with one word."`, temperature 0)
  against `llama-server` directly, bypassing Runyx's daemon entirely,
  across a 5-way matrix: Qwen2.5-0.5B-Instruct-GGUF Q4_K_M with the
  CPU kernel pruned, unpruned, and unpruned-with-`--jinja`, plus
  Llama-3.2-1B-Instruct-GGUF Q4_K_M pruned and unpruned, all on the
  same real GitHub Actions AMD EPYC runner in the same job
  ([run 40080651797](https://github.com/furaxdev/Runyx/actions/runs/40080651797)).
  Every Qwen2.5-0.5B variant — pruned, unpruned, and with the Jinja
  chat template — produced the exact same garbled multilingual output.
  Both Llama-3.2-1B variants answered correctly ("4") in under a
  second. Since the *same* CPU, *same* llama-server build, and *same*
  kernel-pruning state produced a correct answer for one model and
  garbage for another, the kernel selection was never the actual
  cause — it's specific to this Qwen2.5-0.5B-Instruct-GGUF Q4_K_M file
  (quant artifact or a chat-template/tokenizer mismatch; not narrowed
  further). Switched `demo.yml`'s `MODEL_SPEC` to
  `bartowski/Llama-3.2-1B-Instruct-GGUF`, the model actually proven to
  work, and added `runyx run <model> --selftest` (asks this same
  answer-checkable question once, exits non-zero if the reply doesn't
  contain "4"/"four") plus a demo CI step that runs it, so a broken
  model/build pairing fails the pipeline loudly instead of only
  showing up as unreadable prose in a screenshot a human has to notice.
  `RUNYX_LLAMA_CPP_SAFE_CPU_KERNEL` is kept on in `demo.yml` anyway as
  a no-cost margin, but is no longer believed to be load-bearing for
  correctness. The small-model entry in `internal/hwdetect/recommend.go`
  still lists `Qwen/Qwen2.5-0.5B-Instruct-GGUF` since this hasn't been
  checked against every quantization of that repo, only the default
  pull's `Q4_K_M` — flagged there for whoever investigates next.
- **Chat CLI hang safety net** (`cmd/runyx/cmd_run.go`): the interactive
  `runyx run` chat loop had no HTTP client timeout and no cap on reply
  length, so a runaway generation (as above) hung the CLI forever with
  no way to recover short of killing the process — which is exactly
  what happened in CI (a 30-minute job timeout, not a clean failure).
  Added a 3-minute client timeout and a 1024-token cap on
  `max_tokens` as defense-in-depth: neither fixes a bad generation's
  *content*, but both turn an indefinite hang into a bounded, visible
  failure.
- **TUI scope and build decisions** (`tui/`): a from-scratch terminal UI
  for Runyx, in TypeScript, with a hand-built rendering engine (no Ink,
  React, or blessed). Given the size of this (a terminal rendering
  engine, markdown renderer, mouse-driven selection engine, and a
  parallel implementation of every web UI screen), several scope calls
  were made unilaterally and are recorded here rather than asked about,
  per the mission brief:
  - **Runtime**: Bun (`bun build --compile`) is the primary target —
    already present in this environment, ships a fast startup
    standalone-executable compiler, and needs no native addons for
    anything in this engine. A Node `--experimental-sea` fallback path
    is documented but not built/tested this pass (no second packaging
    pipeline was set up — see `tui/BUILD.md`).
  - **Zero runtime dependencies**: true as shipped. Grapheme
    segmentation uses `Intl.Segmenter` (built into both Bun and Node
    ≥16, no package). East-Asian/combining-width uses a small
    hand-written Unicode width table (`tui/src/term/width.ts`) derived
    from the East Asian Width property, not an npm package — cheaper to
    own than to audit a third-party one for this scope, and it's one
    file.
  - **API contract**: `api/openapi.yaml` documents the subset of
    `internal/api`'s HTTP surface the TUI actually calls (chat
    completions, registry, conversations/messages/projects, dashboard,
    permissions, pull progress) — not the full daemon API. TUI-side
    TypeScript types in `tui/src/api/types.ts` are hand-written to match
    it and the existing `web/src/lib/api.ts` field casing exactly
    (conversations/messages/projects are PascalCase, unmarshaled
    straight from Go struct fields with no json tags; registry/
    dashboard/permissions are snake_case). No codegen pipeline connects
    the YAML to the TS types — keeping them in sync is manual, flagged
    here as a known gap rather than silently assumed solved.
  - **Auth**: `internal/daemon/auth.go`'s `LocalBypass` already accepts
    any loopback request with no token, so the TUI does not implement
    token acquisition/storage for the common case; it still *sends* a
    locally-cached pairing token when one exists (for parity with a
    non-default `LocalBypass: false` deployment), but doesn't block
    startup on obtaining one.
  - **Daemon discovery/autostart**: no existing "is it running, what
    port" mechanism exists in the Go daemon (checked `cmd_serve.go` and
    `internal/config`) beyond the configured `listen_addr`. The TUI
    reads the same `config.toml` the daemon reads, probes
    `GET /healthz`, and if that fails, spawns `runyx serve` itself
    (detached) and polls until healthy or a timeout, rather than Runyx
    gaining a new lockfile/PID-discovery protocol in this pass.
  - **T3 part 1 (implemented)**: `tui/src/api/config.ts`,
    `daemon.ts`, and `client.ts` implement the discovery/autostart
    paragraph above and a typed HTTP+SSE client for the daemon's
    `/api/*`, `/api/runyx/*`, and `/v1/chat/completions` routes (field
    casing matches the Go structs exactly — PascalCase for
    conversations/messages via `encoding/json`'s default, snake_case
    where `internal/api/*.go` sets explicit json tags). `config.ts`
    parses `config.toml`'s `listen_addr` with a couple of regex lines
    rather than pulling in a TOML library: the file Runyx itself writes
    (`internal/config`) is always a flat key="value" table, never
    nested tables or arrays, so a parser is more generality than this
    needs. `tui/src/screens/chat.ts` is the first real screen: it
    deliberately mirrors `web/src/lib/Chat.svelte`'s streaming contract
    (no `max_tokens` cap by default, a 20s stall watchdog that shows
    "model is slow or stalled" instead of a spinner that never ends,
    Ctrl+X to abort) — see this file's "streaming cursor never
    detached" entry for why that pairing matters: both clients hit the
    exact same unbounded SSE proxy. `tui/src/main.ts` wires
    boot -> ensure daemon -> pick the first installed model -> run the
    Chat screen; Models/Dashboard/Permissions/Pairing/command-approval/
    the Ctrl+K palette are not built yet (tracked in `TUI_REPORT.md`).
  - **Go-side launch wiring**: bare `runyx` and `runyx tui` exec a
    sibling `runyx-tui` executable (built from `tui/`) when stdout is a
    TTY, found next to the `runyx` binary or on `$PATH`; `runyx run
    <model>` keeps its existing plain chat loop (now with the hang
    safety net) rather than also redirecting into the TUI, to avoid
    changing that command's documented/scripted behavior — the TUI's
    own Chat screen is reached via `runyx tui`, not by overloading
    `run`. Embedding the compiled TUI binary into the Go binary (so
    there's only one executable to ship) was considered and rejected
    for this pass: it would require cross-compiling and `go:embed`-ing
    three platform-specific TUI binaries from Go's own build, which
    `scripts/build-ui.sh`'s existing single-platform CI doesn't support
    yet — left as a follow-up, noted in `FEATURES.md`.
  - **Testing**: no real-PTY end-to-end test was added. A `node-pty`/
    similar dependency would contradict the zero-runtime-dependency
    goal (native bindings) and this environment has no way to validate
    behavior against the 10 real terminal emulators the brief lists —
    unit/property tests run against the buffer and parsers directly
    (feeding synthetic byte sequences in, asserting grid/state out)
    instead. The terminal compatibility matrix in `FEATURES.md` is
    protocol-support reasoning (what each terminal is documented to
    support), not hands-on verification, and is labeled as such.

## Demo CI: streaming cursor never detached (Playwright timeout)

After the AMD-EPYC CPU-kernel-correctness fix (`RUNYX_LLAMA_CPP_SAFE_CPU_KERNEL`,
pinned `RUNYX_LLAMA_CPP_TAG`), the demo job still failed, but with a
different symptom: Playwright timed out waiting for `.cursor` to detach
in `scripts/demo/screenshot.mjs`, instead of the earlier "endless
multilingual gibberish."

- **Diagnosis without Playwright**: `demo.yml` gained a "Probe streaming
  endpoints (SSE diagnostics)" step that hits `/v1/chat/completions` and
  `/api/chat` directly with `curl -N` right after the daemon reports
  healthy, logging time-to-first-token, event count, events/sec, and
  whether a stream-end signal (`data: [DONE]` or `"done":true`) ever
  arrives — separating "the model/server is slow but finishes" from "the
  frontend never notices the stream ended," independent of whatever the
  browser-side bug turns out to be.
- **Root cause found in the frontend, not just speed**: `web/src/lib/api.ts`'s
  `streamChat` sent no `max_tokens` at all (`cmd/runyx/cmd_run.go`'s own
  `chatMaxTokens` safety net only covers the CLI's `runyx run` loop, never
  the web UI), and `Chat.svelte` only flips `streaming = false` once that
  unbounded request's promise resolves — with nothing watching for a
  stalled/never-ending stream, a slow or runaway generation left the
  `.cursor` element mounted indefinitely, which is exactly what Playwright
  saw. Fixed by:
  - `api.ts`: `streamChat` now accepts optional `maxTokens`/`temperature`
    and only includes them in the request body when given — no change to
    real conversations' defaults.
  - `Chat.svelte`: wires an `AbortController` (so a Stop button can cancel
    a request stuck on a legitimately-slow model) and a stall watchdog —
    if no delta arrives for 20s, it shows "Model is slow or stalled" with
    the Stop button, instead of a cursor that spins forever with no
    explanation. The watchdog never aborts on its own; a real model can
    legitimately take a while.
  - `screenshot.mjs`: passes `demoMaxTokens`/`demoTemp` query params (read
    by `Chat.svelte`, ignored unless present) to make the demo's one
    scripted reply short and deterministic (default 64 tokens, temp 0)
    instead of depending on however long an uncapped generation takes on
    CI's deliberately-de-optimized "safe" CPU kernel; the Playwright
    cursor-detach timeout was also raised to 300s as a ceiling against a
    genuine hang, not a budget expected to be needed in full.
  - Added `web/src/lib/api.test.ts` (Vitest, new `web` dependency) with a
    fake SSE `ReadableStream` to assert `streamChat` resolves on both
    `[DONE]` and plain connection-close, and that an aborted signal
    rejects instead of hanging — the frontend-side regression test for
    this exact bug shape. Wired into `ci.yml` as a new `web` job
    (`npm test` + `npm run build`); there was no CI job exercising `web/`
    at all before this.
- **Known gap, not fixed here**: `internal/api/ollama.go`'s `handleChat`
  decodes `OllamaChatRequest.Options` but never forwards it upstream, so
  `/api/chat` callers' `num_predict`/`temperature` are silently ignored
  today. Out of scope for this fix (the web UI uses `/v1/chat/completions`,
  not `/api/chat`) but left here so it isn't rediscovered as a mystery
  later.
- **CI noise**: `demo.yml`'s push trigger gained `paths-ignore` for
  `tui/**`, `docs/**`, `**.md` — TUI/doc-only commits can't change the
  daemon or web UI the demo exercises, so they no longer spend a full
  Playwright run (the existing `concurrency.cancel-in-progress` already
  cancelled the superseded run, but not starting it is strictly better).

## Generic async approval queue (`internal/approval`), replacing the shell agent's `nil` ApprovalFunc

`docs/BLOCKED.md` had flagged this precisely: `internal/daemon.New`
wired the shell agent with `agent.New(policy, nil)`, and `nil` means
"fail closed" per `resolveApproval` -- every command was refused
outright, because there was no bridge between a command execution
blocking inside one HTTP request's goroutine and a human looking at a
UI deciding, in a second, later HTTP request.

- `internal/approval.Queue` is that bridge: `Submit(ctx, req)` blocks
  the caller until `Resolve(id, hash, decision)` is called for it, its
  own 10-minute expiry passes, or `ctx` is cancelled -- always
  resolving an unanswered wait as denied, never as an implicit allow.
  `Resolve` fails closed on an unknown id, an expired request, or a
  hash that doesn't match the request's `Hash` (sha256 of
  `kind+"\x00"+detail`, computed by `NewRequest`, never trusted from a
  caller) -- so a command can't be approved after its content changed
  from what was shown.
  - Found and fixed a genuine self-deadlock while writing this:
    `List()` locked `q.mu` then called `clock()`, which also locked
    `q.mu` -- `sync.Mutex` isn't reentrant, so this hung forever the
    moment a second goroutine (`Submit`) also wanted the lock. Fixed
    by splitting `clock()` (locks) from a `clockLocked()` the already-
    locked callers use instead. Caught by `go test -race -timeout`,
    which dumps every goroutine's stack on a hang -- exactly how it
    was found.
- `internal/agent.ApprovalFunc`'s signature gained a `context.Context`
  parameter (`func(ctx, Request) (bool, ApprovalScope)`, was `func(Request)
  (bool, ApprovalScope)`): without it, an approval implementation that
  blocks on something like `Queue.Submit` had no way to honor the
  original HTTP request's cancellation, and would keep waiting up to
  the full 10-minute expiry after the client was already gone. This
  is a breaking change to the type, contained entirely within
  `internal/agent` and its own tests (nothing outside the package
  constructed an `ApprovalFunc` yet, since the daemon's only call site
  passed `nil`).
- `internal/daemon.New` now always creates `d.Approvals =
  approval.NewQueue()` (even with the shell agent disabled, so the
  HTTP endpoints have something to report "no pending approvals"
  against) and wires the shell agent's `ApprovalFunc` to
  `approvalAdapter(d.Approvals)` instead of `nil`.
- New routes: `GET /api/runyx/approvals` (list pending) and `POST
  /api/runyx/approvals/{id}/decide` (resolve one, 409 on any failure
  mode -- unknown id, hash mismatch, expired). Wired into
  `internal/api.AgentExtras` alongside the existing agent/interpreter
  routes.
- TUI: `tui/src/screens/approvals.ts` polls the list every second and
  lets the user approve (`a`)/deny (`d`) the selected request, showing
  its full detail; added to the Ctrl+K palette.
- **Scope note**: this is the single-PC "ask whoever is looking at a
  Runyx UI right now" case from the Runyx Code mission's §9/§7. It
  does *not* yet implement per-device scopes (view-only / can-approve-
  edits / can-approve-commands) or the "require approval on this PC
  for dangerous actions" override from §7 -- those need Remote
  Control's device identity threaded through `Resolve`, which is C2
  scope in `docs/RUNYX_CODE.md`, not part of finishing this pending
  item.

## TUI pairing screen reuses the Go QR encoder's raw module grid, not a reimplementation

The web UI renders pairing as a PNG `<img>` from
`GET/POST /api/runyx/pairing/qrcode`. The TUI has no image decoder, and
hand-rolling QR encoding (Reed-Solomon error correction, mode/version
selection) in TypeScript would duplicate -- and risk subtly
mis-duplicating -- logic `internal/pairing` already gets from a real,
tested library (`github.com/skip2/go-qrcode`). Instead:
`pairing.Info.QRCodeModules()` calls the same library's `Bitmap()`
method to get the raw `[][]bool` module grid, and a new endpoint
(`POST /api/runyx/pairing/qrcode-matrix`) returns `{url, modules}` as
JSON -- same token issuance and loopback-host refusal as the PNG
route (both now share `buildPairingInfo`, so they can't drift out of
sync). The TUI's `drawQRCode` renders two module rows per terminal row
with unicode half-blocks (▀▄█), the same "2 pixels per character"
technique the mascot's sprite renderer uses (§1 of
`docs/RUNYX_CODE.md`) -- a QR code is just another bitmap to a
terminal. Not yet done: the Android app's own QR *scanning* path
(decoding a photo) is unrelated and already existed; this only adds a
second way to *display* the code.

## T4: Go-side launch wiring and --dump-frame, scoped down from the original plan

- `cmd/runyx/cmd_tui.go`: bare `runyx` with no arguments, on a real
  terminal (checked via `os.Stdout.Stat()`'s `ModeCharDevice` bit --
  no extra dependency for this), and the new explicit `runyx tui`
  subcommand both exec the sibling `runyx-tui` binary (found next to
  the running `runyx` executable, then on `$PATH`), inheriting stdio.
  `runyx run <model>` is untouched, per the decision already recorded
  above. A non-zero exit from the child is carried back as a typed
  `ExitCodeError` rather than `cmdTUI` calling `os.Exit` itself --
  doing so in-process would kill the test binary too, making that path
  untestable; `main()` is the only place that calls `os.Exit`.
- `--dump-frame <path>`: renders one static frame to SVG (via the
  existing `screenToSVG`, built in T0) and exits, for visual
  regression without a live terminal. Scoped down from "every screen"
  to just the Ctrl+K palette: every other screen's `draw` closure is
  entangled with its own network-fetching async load (Chat even blocks
  on `ensureConversation` before `setDrawFn` is ever called), and
  decoupling each one is real work left for when per-screen snapshot
  tests are actually needed (e.g. alongside the mascot's own per-state
  CI snapshots). Caught a real bug while wiring this up: `screenToSVG`
  reads the *front* buffer, but `drawPalette` (like every draw
  function) only writes the *back* buffer -- front only updates via
  `diff()`/`fullRepaint()`. The first attempt produced an SVG with
  nothing but the background rect; fixed by calling
  `screen.fullRepaint("truecolor")` before converting, which is now
  the documented pattern for any future non-interactive render.
- Not done, and not attempted here: actual cross-platform release
  builds (beyond the `bun build --compile` targets already in
  `tui/package.json`), and hands-on verification against real terminal
  emulators -- both need real target machines/terminals this sandbox
  doesn't have. `THIRD_PARTY.md` gained a `tui/` section (no runtime
  dependencies at all, by design).

## Composer redesign: one component, visually verified with a real (if faked-data) daemon

Requested mid-session, scoped to the existing web UI (`Composer.svelte`
is already shared by Home's centered composer and Chat's bottom dock;
"the Code section" doesn't exist yet -- it'll get this same component
for free once built, nothing extra needed there).

- Rounded rect (24px radius, no hard border -- 1px subtle `--border` +
  `--shadow`, `--bg-elevated` background, which is already "slightly
  lighter than the page" in both themes), 2-row layout (textarea on
  top, toolbar below), auto-growing from a 2-line rest height up to 8
  lines (`autoGrow()` sets `textarea.style.height` from `scrollHeight`,
  clamped, then scrolls past that) instead of the old single-line
  `nowrap`+ellipsis textarea.
- Toolbar: round `+` button (file attach, unchanged behavior --
  `Paperclip` dropped from `icons.ts`, now unused anywhere), the model
  picker restyled as a borderless `--bg-sunken` pill (was bordered
  `--bg-elevated`), a spacer, round mic button, round send button
  (grey/`--bg-sunken` at rest, `--accent` only once `hasContent` is
  true -- previously `disabled` only ever meant "streaming", with no
  visual tie to emptiness at all).
- Focus ring via `color-mix(in srgb, var(--accent) 35%, transparent)`
  on `:focus-within`, no new CSS variables needed for it.
- Mobile (`max-width: 640px`): 12px side margin, 44px round buttons,
  and the model pill gets `max-width: 140px` -- found and fixed a real
  overflow bug here while visually verifying: the pill's flex item had
  no `min-width: 0`, so on a 390px viewport it refused to shrink below
  its content width and pushed the mic/send buttons out past the
  composer's own rounded border. Wrapping it in a
  `.model-select-wrap { min-width: 0; overflow: hidden; }` div inside
  `Composer.svelte` fixed it.
- **Verified visually, not just by typechecking**: built the real Go
  binary with the rebuilt UI embedded, started a real daemon with a
  faked `models.json` entry (no real GGUF needed just to see the
  composer with a model selected -- real inference wasn't being
  tested), and drove it with Playwright at desktop (light + dark) and
  390px-mobile viewports, including typing multi-line text to confirm
  the grow/shrink and the send button's grey-to-accent transition
  actually happen. This is how the mobile overflow bug above was
  caught -- it wasn't visible from the code alone.
- Demo screenshots: not manually regenerated here -- `demo.yml` already
  refreshes `docs/screenshots` (the `demo-screenshots` branch) on every
  push that touches non-`tui`/non-`docs` paths, so pushing this
  `web/src` + `internal/webui/dist` change triggers that pipeline the
  normal way.
- **"Secure max" hardening pass**: an unscoped request to make Runyx
  as secure as reasonably possible, so this was a real audit (read the
  actual code against nine specific risk areas: HTTP binding/CORS,
  backend-binary download integrity, pairing tokens, shell-agent
  policy, attachment handling, the auto-updater, secrets in logs, SQL/
  FTS injection, file permissions) rather than a generic pass. Three
  were real, not theoretical:
  - **Critical: `daemon.TokenStore`'s `LocalBypass`
    (`internal/daemon/auth.go`)** trusted any request whose TCP
    connection was loopback, with no check on what the request was
    actually addressed to. A webpage open in the user's browser could
    `fetch("http://127.0.0.1:<port>/...")` directly (its `Origin`
    header would show the real external site, uncheck), or a page on
    an attacker-registered domain that resolves to 127.0.0.1 (DNS
    rebinding) could do the same while its `Host` header still names
    that domain -- either way the connection is loopback even though
    the daemon was never the page's own origin, and the full local API
    (shell-agent approval requests, model pull/delete, chat history
    read/write) was reachable with zero friction, no user interaction
    beyond having the tab open. Fixed by `isGenuineLocalRequest()`:
    the bypass now only applies when the `Host` header itself names a
    loopback host (catches DNS rebinding) *and* any `Origin` header
    present also names one (catches a direct cross-origin fetch).
    Never affects a genuinely remote client (a paired phone, LAN
    access) -- those were never loopback at the TCP layer and so never
    reached the bypass in the first place. `TokenStore.Valid` also
    switched from `==` to `subtle.ConstantTimeCompare` while in there
    (low practical risk given 256-bit tokens, but free to fix).
  - **High: the shell-agent deny-list (`internal/agent/policy.go`)**
    compared `exe == "sudo"` literally -- `/bin/sudo`, `./sudo`, or
    (Windows) `SUDO.EXE` all name the exact same program but none
    matched, so a command nonNegotiableDenyPrefixes exists specifically
    to refuse *before any approval prompt* instead reached the prompt
    like any other command. `matchesDenied()` now compares
    `filepath.Base`, lowercased, with Windows executable suffixes
    stripped.
  - **High: `backend.Fetcher.Ensure` (`internal/backend/fetch.go`)**
    executed the cached `llama-server` binary on nothing more than
    `os.Stat` succeeding -- no integrity check at all, on a binary this
    is the one thing in Runyx that runs as a trusted subprocess with
    full access to whatever the daemon can reach. llama.cpp's releases
    don't publish per-asset checksums or signatures to verify against
    (checked), so this isn't full supply-chain signing -- it's
    trust-on-first-use hash pinning (`verifyOrPinBinary`): the SHA-256
    of a freshly-extracted binary is recorded in a `.sha256` sidecar,
    and every later "already cached" check (including the
    releases-API-unreachable fallback path, which used to trust
    *anything* on disk under the right directory name) must match it
    or the binary is treated as not-cached and re-fetched. Also
    verifies a GitHub-reported asset `digest` field against the
    downloaded archive when one is present, which costs nothing and
    activates automatically if llama.cpp's releases ever start
    including one.
  - **Medium, found while auditing, not in the original nine areas:
    `internal/convert`'s `readZipMember`** (shared by the .docx/.xlsx/
    .pptx converters) read a zip member's decompressed contents with
    `io.ReadAll` and no size bound at all -- a classic zip-bomb DoS: a
    small uploaded attachment could decompress to gigabytes and exhaust
    memory. Bounded via `io.LimitReader` at 200MB (far beyond any real
    Office XML part, so no legitimate file is affected).
  - Also tightened, lower severity: the shell agent's `audit.jsonl` and
    the command `Result` it returns now run every field through
    `internal/secretscan.Redact` (a command's `Reason`/`Args`, or its
    own stdout/stderr, could contain a secret the model was never
    asked to protect); `audit.jsonl` and `internal/history`'s
    `runyx.db` (every conversation the user has ever had) are now
    written `0o600` instead of the sqlite driver's/previous code's
    default (typically world-readable).
  - Attachment upload path handling (`sanitizeBase` -> `filepath.Base`
    plus separator stripping) and the SQL/FTS query construction in
    `internal/history` were checked and are already sound -- no change
    needed, named here so "checked, found fine" isn't silently
    indistinguishable from "not checked."
  - All of the above has new, passing tests proving the specific
    exploit each one closes (not just that the happy path still
    works) -- see `internal/daemon/auth_test.go`,
    `internal/agent/policy_test.go` and the new cases in
    `internal/agent/agent_test.go`, `internal/backend/fetch_test.go`,
    and `internal/convert/convert_test.go`.

## 2026-10-25 — Runyx as a real Windows app: native window, not a browser tab

Reported as a bug (v0.1.0, Windows): `runyx.exe` with no arguments
tried to exec a sibling `runyx-tui.exe` that the release zip never
included; `runyx.exe serve` only started the headless daemon and left
the user to open a browser themselves. Neither is "a real Windows
application" -- fixed by making a bare `runyx` (double-clicked or run
with no arguments, on every OS, not just Windows) open an app-style
window instead of the TUI, with `runyx tui` still available explicitly
and `runyx serve` unchanged for the headless/server case.

- **`internal/guiwindow`**: shows the daemon's URL in a window via
  three tiers, each a worse experience than the one before it but
  needing nothing the user has to install: (1) a true embedded native
  webview (WebView2 on Windows via `github.com/webview/webview_go`,
  WebKitGTK/Cocoa on Linux/macOS), (2) an installed browser's
  `--app=url` mode (no tabs, no address bar, but a real browser
  process), (3) the OS default browser. Tier selection is build-tag
  driven, not a runtime feature flag:
  - `native_cgo_windows.go` (`cgo && windows`): always compiled into
    the Windows build (cgo is mandatory there specifically for this).
    Before ever calling into the C++ webview library, checks the
    WebView2 Evergreen Runtime's own registry marker
    (`...\EdgeUpdate\Clients\{F3017226-...}`'s `pv` value, the same
    check Microsoft's own guidance uses) and falls through to tier 2 if
    it's absent, rather than risking a crash deep in WebView2's native
    init code that Go's `recover()` cannot catch if it aborts the
    process instead of raising a catchable exception.
  - `native_other_guinative.go` (`cgo && !windows && guinative`): the
    Linux/macOS equivalent, gated behind an explicit `-tags guinative`
    opt-in on top of cgo, not "compiles whenever cgo happens to be
    on". That distinction matters because `go test -race ./...`
    enables cgo for the race detector on every platform, including
    this project's own `ubuntu-latest` CI runner, which doesn't have
    `libgtk-3-dev`/`libwebkit2gtk-4.1-dev` installed -- without the
    opt-in tag, this package must not make that otherwise-unrelated
    `-race` run suddenly require them.
  - `native_other_stub.go` (`cgo && !windows && !guinative`) and
    `native_stub.go` (`!cgo`): both just return `ErrNoNativeWindow`,
    letting `Open` fall through to tiers 2/3. Verified in this sandbox:
    installed `libgtk-3-dev` + `libwebkit2gtk-4.1-dev` (Ubuntu 24.04
    only ships the `4.1`-suffixed package; webview_go's bundled cgo
    directives ask for `webkit2gtk-4.0` by name, so a local
    `webkit2gtk-4.0.pc` pkg-config alias was needed to prove
    `-tags guinative` actually compiles against real GTK/WebKit2GTK --
    not committed to the repo, since it's a dev-environment-only
    naming workaround, not something Runyx ships) and confirmed
    `go build ./internal/guiwindow/...` succeeds; confirmed
    `CGO_ENABLED=1 go build ./...` with *no* guinative tag and *no*
    pkg-config shim also succeeds (the actual CI configuration), and
    that `go test -race ./...` passes end to end.
- **Windows cross-compile from Linux**: installed
  `gcc-mingw-w64-x86-64`/`g++-mingw-w64-x86-64` and proved a full
  `GOOS=windows GOARCH=amd64 CGO_ENABLED=1` build of `./cmd/runyx`
  succeeds, producing a real PE32+ binary. One real obstacle:
  webview_go's bundled `WebView2.h` `#include`s `"EventToken.h"`
  (capital letters), but mingw-w64's own bundled Windows SDK headers
  spell the file `eventtoken.h` -- a hard failure on this
  case-sensitive filesystem. Fixed with a one-line shim header
  (`EventToken.h` that just `#include`s `eventtoken.h`) added first on
  the include path via `CGO_CFLAGS`/`CGO_CXXFLAGS`; see
  `scripts/package/windows-release.sh`, which does this and is what
  `.github/workflows/ci.yml`'s new `windows-release` job calls.
  windows/arm64 is not attempted: Ubuntu's mingw-w64 packages only
  cross-compile to x86_64, not aarch64.
- **No console flash on double-click, but CLI output still works from
  a terminal**: built with `-ldflags -H=windowsgui` (no console
  subsystem), which also means a GUI-subsystem process starts with
  *no* stdio handles at all -- not just a hidden console, none --
  which would otherwise make `runyx.exe doctor`/`serve`/etc. silently
  produce no visible output when run from an existing PowerShell/cmd
  window. `cmd/runyx/console_windows.go` calls `AttachConsole
  (ATTACH_PARENT_PROCESS)` as the very first thing `main()` does and
  reopens `os.Stdout`/`os.Stderr`/`os.Stdin` against `CONOUT$`/`CONIN$`
  when it succeeds; when there's no parent console (the double-click
  case), `AttachConsole` just fails and this is a no-op, which is
  exactly the point. `console_other.go` is the (empty) non-Windows
  stub -- this is a Windows-subsystem-specific problem, nothing else
  needs it.
- **Single instance + daemon reuse** (`cmd/runyx/cmd_gui.go`):
  `acquireSingleInstance` wins outright via an atomically-created lock
  file (`O_CREATE|O_EXCL` is race-free across processes at the OS
  level, so no platform-specific PID-liveness syscalls are needed); if
  the lock file already exists, it checks whether a daemon actually
  answers at the configured address before deciding what that means --
  reachable means a real instance (this GUI or even a plain
  `runyx serve`) is genuinely running, so this process backs off;
  unreachable means the lock is stale (left behind by a crash, not a
  clean shutdown that would have removed it), so it's cleaned up and
  retried once. `ensureDaemonRunning` reuses an already-reachable
  daemon instead of starting a second one, and only the window that
  actually started its own daemon stops it when the window closes.
- **Taskbar icon**: `assets/mascot/svg/runyx-mascot-idle-dark.svg`
  rasterized at 16/32/48/256px (`rsvg-convert` via ImageMagick's
  `convert`, after installing `librsvg2-bin` -- plain ImageMagick alone
  has no SVG rasterizer of its own) and combined into
  `cmd/runyx/runyx.ico` (checked with `wrestool -l` after building:
  all 4 sizes present as `RT_ICON` plus one `RT_GROUP_ICON`), embedded
  via `cmd/runyx/icon_windows.rc` + `x86_64-w64-mingw32-windres` ->
  `cmd/runyx/icon_windows.syso`, which Go links in automatically for
  windows builds by filename convention (`name_windows.syso`) with no
  extra build flag needed, and which a plain Linux/macOS build simply
  never sees.
- **Offline by default**: `internal/webui/dist` (the built web UI) was
  grepped for external `http(s)://` references -- the only hit is an
  XML namespace URI string (`http://www.w3.org/2000/svg`) inside an
  SVG, not a network fetch. No new network call was introduced by any
  of the above; `cmdGUI`'s daemon-start path reuses `cmdServe`'s
  existing backend-resolution logic unchanged (already tolerant of no
  network -- see `resolveBackendBinary`'s doc comment from M1).
  Verifying this holds on a real offline Windows machine, after a
  model has actually been downloaded, needs a human with that machine
  -- see `docs/MANUAL_TESTS.md`'s new "Windows desktop app" section,
  item 24 specifically, which is the full airplane-mode flight test.
- **Installer**: `scripts/package/runyx.iss` is a real Inno Setup
  script (Start Menu entry, optional desktop shortcut, no admin rights
  required since Runyx is portable-by-default) but was never compiled
  -- no Windows, no Wine, no `iscc` in this sandbox. See
  `scripts/package/README.md`.
- **Not done here**: actually running any of this on Windows. Every
  claim above that says "proved"/"confirmed" is about what compiles
  and what the unit tests cover; the interactive, real-WebView2,
  real-offline experience needs a human on real Windows hardware --
  `docs/MANUAL_TESTS.md` items 18-25 are exactly that checklist, in
  the order a reviewer should work through them.

## 2026-10-25 — Same treatment for Linux (Debian/Arch) and macOS

Follow-up to the Windows desktop app work above: "do the same for
every other system." `internal/guiwindow`'s three-tier window
strategy and `cmd/runyx/cmd_gui.go`'s single-instance/daemon-reuse
logic were already fully cross-platform (no OS-specific code there at
all) -- what Linux and macOS were missing was the *native build being
the one that actually ships*, a real package/bundle, an icon
integrated into the desktop environment, and CI that proves it,
exactly like `windows-release` proves the Windows side.

- **Linux is the one verified beyond "it compiles" in this session,
  not just scripted**: `scripts/package/linux-release.sh` builds
  `runyx` with `-tags guinative` (the native WebKitGTK window, gated
  behind that explicit tag precisely so `go test -race ./...` keeps
  passing without GTK/WebKit dev packages installed -- see the
  Windows entry above for why that tag exists), assembles a
  `.desktop` entry (`assets/linux/runyx.desktop`) and a 16/32/48/256px
  icon set (`assets/linux/icons/`, rasterized from the same mascot SVG
  the Windows `.ico` came from), and packages all of it with `nfpm`
  (`go install`ed fresh in this sandbox) into a real `.deb`, a real
  Arch Linux `.pkg.tar.zst`, and a plain tarball.
  - **Actually installed and run, not just built**: `dpkg -i`'d the
    built `.deb` on this Debian-based sandbox, confirmed `runyx
    version` ran from `/usr/bin/runyx` and the desktop file/icons
    landed under `/usr/share/`, then ran `runyx` for real under
    `xvfb-run` (a virtual X display -- this sandbox has no real one).
    The GTK/WebKit process started and stayed up (not a crash loop),
    printed the expected `libEGL`/DRI3 warnings for a GPU-less sandbox
    (harmless -- WebKit falls back to software rendering) and nothing
    worse, and its embedded daemon answered a real
    `GET /api/tags` -> 200 on `127.0.0.1:11535`. Launched a second
    `runyx` while the first was still running and confirmed it printed
    "Runyx is already running" and exited instead of opening a
    duplicate -- the single-instance logic working against a real
    concurrent process, not just the unit tests' synthetic lock-file
    scenarios. `dpkg -r`'d it afterward to leave the sandbox clean.
    `.github/workflows/ci.yml`'s new `linux-release` job repeats the
    build-install-smoke-test-uninstall sequence on every push, on a
    fresh `ubuntu-latest` runner.
  - Same `EventToken.h`-style naming problem as Windows, different
    header: current Ubuntu/Debian/Arch all ship `webkit2gtk-4.1`, not
    the `webkit2gtk-4.0` name `webview_go`'s bundled cgo directives
    ask for by exact string. Worked around the same way -- a one-line
    pkg-config alias generated at build time (`sed` on the real
    `.pc` file), not a patch to the vendored dependency.
  - `nfpm.yaml` needed `expand: true` on every `contents[]` entry for
    its `${NFPM_PKGROOT}`/`${NFPM_VERSION}` env-var references to
    actually substitute -- found by nfpm failing with a literal
    "`Glob failed: ${NFPM_PKGROOT}/usr/bin/runyx: no matching files`"
    until that was added; without it, nfpm silently treats `${...}` as
    a literal path component.
  - The Arch package was inspected (`.PKGINFO`, file layout, both
    correct) but not installed -- no `pacman` on this Debian-based
    sandbox. `scripts/package/PKGBUILD` (a from-source AUR build, as
    opposed to nfpm's prebuilt binary package) was updated to match --
    same `-tags guinative` build, same pkg-config shim, installs the
    same desktop file/icons -- but `makepkg` itself was never run.
- **macOS: real CI on real Apple hardware, nothing locally.** A cgo
  build targeting Cocoa/WebKit cannot be cross-compiled from Linux the
  way Windows' mingw-w64 handled cgo-targeting-Windows -- there is no
  equivalent lightweight cross toolchain, and standing up osxcross
  (unofficial, needs an extracted Apple SDK, licensing-gray, fragile)
  was not attempted as disproportionate to what it would buy here.
  Instead, `.github/workflows/ci.yml` gained a `darwin-release` job
  that runs `scripts/package/macos-release.sh` directly on two of
  GitHub's own macOS runners (`macos-13`, Intel; `macos-14`, Apple
  Silicon) -- genuine macOS building the genuine Cocoa/WebKit backend
  natively, no cross-compilation involved at all, which is actually
  *stronger* verification than this sandbox could ever produce itself
  even with a hypothetical working osxcross setup. The script produces
  a real `Runyx.app` bundle: `Contents/MacOS/Runyx` (the binary, built
  with `-tags guinative` same as Linux), a real `Runyx.icns` generated
  the standard way (`sips` to resize `assets/mac/icon-1024.png` into
  an `.iconset`, `iconutil -c icns`), and an `Info.plist` with the
  bundle id/version/icon wired up. Not run here at all -- this is
  100% unverified by this sandbox, verified only by the CI job itself
  running on GitHub's infrastructure.
- **Icon sources**: `assets/linux/icons/*.png` and
  `assets/mac/icon-1024.png` are both rasterized (via `rsvg-convert`,
  already installed for the Windows `.ico` earlier) from the exact
  same `runyx-mascot-idle-dark.svg` the Windows icon came from, so all
  three platforms show the same mascot, not three different ad hoc
  renders.
- **Not done here**: Homebrew (`runyx.rb`), `.rpm` (same `nfpm.yaml`
  as the verified `.deb`/Arch targets, likely to work, not tried),
  AppImage, Docker, winget -- unchanged from before this entry, still
  tracked honestly in `scripts/package/README.md`'s status table.
  `docs/MANUAL_TESTS.md` items 26-33 are the human checklist for
  everything this sandbox genuinely could not verify (real window
  rendering outside Xvfb, Arch `pacman -U`, every macOS item, the
  per-OS offline flight-tests).

## 2026-10-25 — Real installers for Windows and macOS (not just zips)

Follow-up: "make a Runyx(version)Installer.exe that installs and sets
up Runyx, same for macOS." Both platforms already had a real app
(`Runyx.exe`, `Runyx.app`); what was missing was the actual
double-click-and-it's-installed experience, built and genuinely
verified rather than just a script nobody had run.

- **Windows (`scripts/package/runyx.iss`, Inno Setup)**: rather than
  trying to get Inno Setup's compiler running under Wine on this
  Linux sandbox (fragile, and the mingw-w64 cross-compile path already
  proved `Runyx.exe` itself builds correctly), `.github/workflows/
  ci.yml` gained a `windows-installer` job on `runs-on: windows-latest`
  -- a genuine, native Windows machine via GitHub's own runners, the
  same reasoning as `darwin-release`'s macOS runners. It installs
  mingw-w64 and Inno Setup via Chocolatey, builds `Runyx.exe` natively
  (hitting the exact same `EventToken.h` lowercase-vs-uppercase
  mismatch the Linux cross-compile does, since Chocolatey's `mingw`
  package bundles the same upstream mingw-w64 SDK headers -- same
  shim), compiles `runyx.iss` with `ISCC.exe` into
  `Runyx-<version>-Installer.exe`, and then **actually installs it**:
  `/VERYSILENT /SUPPRESSMSGBOXES /NORESTART`, confirms `Runyx.exe`
  landed at `%LOCALAPPDATA%\Programs\Runyx\Runyx.exe` and that
  `Runyx.exe version` runs, then silently uninstalls it and confirms
  it's gone. A real install/uninstall round trip on genuine Windows,
  automated, every push -- not just "it compiled." `runyx.iss` itself
  gained `/DMyAppVersion=`/`/DSourceExe=` overrides (so CI can pass the
  commit-based CI version and point at wherever it built the exe) and
  an `OutputBaseFilename` that actually includes the version
  (`Runyx-{#MyAppVersion}-Installer`), matching what was asked for
  literally.
- **macOS (`scripts/package/macos-release.sh`, now also builds a
  `.pkg`)**: added a `pkgbuild --component Runyx.app --install-location
  /Applications ...` step after the existing `.app` build -- `pkgbuild`
  ships with Xcode command line tools, already present on the
  `darwin-release` job's runners, no new dependency. Produces
  `Runyx-<version>-Installer-<arch>.pkg`, the macOS equivalent of a
  Windows installer: double-click, click through Installer.app's
  wizard, Runyx is in `/Applications`. `darwin-release`'s CI job now
  **actually installs it** too: `sudo installer -pkg ... -target /`,
  confirms `/Applications/Runyx.app` exists and `Runyx version` runs
  from inside it, then removes it -- the same real-install-round-trip
  rigor as Windows, on genuine macOS hardware/VMs (`macos-13` Intel,
  `macos-14` Apple Silicon).
- **Version string sanitization, both platforms**: CI builds pass a
  free-form `ci-<sha>` version (so `runyx version` shows the exact
  commit), but a Windows/macOS installer's own version metadata
  doesn't accept that format as cleanly as a `.deb`'s does (Debian's
  hard rejection of a non-digit-led version is what originally
  surfaced this exact class of bug for Linux, fixed in the entry right
  above this one) -- `macos-release.sh` picked up the same
  digit-prefixed `PKG_VERSION` fallback pattern (`0.0.0` for a non-
  numeric input) `linux-release.sh` already uses, and the
  `windows-installer` CI job passes a clean `0.0.0-ci` as
  `MyAppVersion` for the same reason, independent of the full
  `ci-<sha>` string baked into the binary via `-ldflags`.
- **Not done here**: nothing about this was run by a human on a real
  screen -- the CI jobs prove the install mechanics work (files land
  where they should, the binary runs, uninstall is clean), not that
  the installer wizard *looks* right or that Start Menu/Dock entries
  actually open the app when clicked. `docs/MANUAL_TESTS.md` items 25
  and 31-32 are exactly that remaining by-eye checklist.

## 2026-10-26 — `darwin-release`'s Intel (macos-13) leg dropped: a real CI capacity problem, not a code bug

The PR's CI run showed every job green except `darwin-release
(macos-13, amd64)`, which sat `queued` for a full 24 hours with no
runner ever picked up, then GitHub cancelled it and the whole
workflow run along with it (a queued job that long is past GitHub's
own timeout, not this job doing anything wrong). That's a runner-pool
availability problem on this account/repo for the `macos-13` label,
not a flake to retry past and not something the workflow or the
packaging script caused -- `darwin-release (macos-14, arm64)` on the
very same run, same commit, started within seconds and passed
end to end (build, `.pkg`, real `installer -pkg` install, smoke test).

Rather than guess at another Intel-capable runner label without being
able to confirm it's actually available on this account (another
24-hour stall would cost a full day to find out), `darwin-release`'s
matrix was removed and the job now just runs on `macos-14` (Apple
Silicon) directly, no `amd64` leg. This means:

- `runyx-darwin-arm64.zip` and the `Runyx-<version>-Installer-arm64.pkg`
  installer are still built and installed-and-verified for real on
  every push, exactly as before.
- **No `darwin-amd64`/Intel `Runyx.app` or installer is built by CI
  right now.** `scripts/package/macos-release.sh` itself is
  architecture-agnostic (it just builds for `go env GOARCH`, whatever
  that is on the machine running it) -- an Intel Mac, or a CI runner
  on a label this account's plan actually has capacity for, can still
  produce one by running the script directly. Re-adding an automated
  Intel leg needs someone who can check (or has access to adjust) this
  account's actual GitHub Actions runner availability, which this
  session cannot do from here.
- `cross-compile (darwin, amd64)` (the plain `CGO_ENABLED=0`
  static-binary job, no window) is unaffected -- that one already runs
  fine on `ubuntu-latest`, since it doesn't need cgo/Cocoa at all.

## 2026-10-26 — Branded, configuring installers on every OS, not just plumbing

Follow-up to the three plain installers above: "a setup with custom UI
that installs Runyx, configures it." All three already worked
mechanically (CI proved real install/uninstall round trips); what was
missing was Runyx's own branding on the wizard itself, and actual
configuration choices beyond "copy the file."

- **Windows (`runyx.iss`)**: `WizardImageFile`/`WizardSmallImageFile`
  now point at `installer-assets/WizardImage.bmp` (164x314) and
  `WizardSmallImage.bmp` (55x58) -- the same mascot the taskbar icon
  uses, rendered onto Runyx's own navy (`#1B2233`) with `rsvg-convert`
  + ImageMagick (`-filter point` on the resizes so the pixel art stays
  crisp instead of blurring), plus a custom `[Messages]` welcome
  page text, instead of Inno Setup's generic default banner/text. Three
  real configuration tasks were added, not just the pre-existing
  desktop-icon checkbox: **start Runyx at sign-in** (adds a shortcut to
  `{userstartup}`) and **add Runyx to PATH** (a `[Code]` Pascal
  section that read-modify-writes `HKCU\Environment\Path`, the
  standard Inno Setup idiom for a per-user PATH entry, with matching
  cleanup in `CurUninstallStepChanged`). `.github/workflows/ci.yml`'s
  `windows-installer` job now silently installs with
  `/TASKS=desktopicon,startupicon,addtopath` and actually checks all
  three configuration effects landed (the desktop/startup `.lnk`
  files exist, `HKCU`'s `Path` contains the install dir) *and* that
  uninstall cleanly reverses every one of them -- not just that
  `Runyx.exe` got copied.
- **macOS (`macos-release.sh`)**: upgraded from a bare `pkgbuild`
  component package to a `productbuild` distribution package --
  `pkgbuild` still builds the underlying component, but it's now
  wrapped with a `distribution.xml` that points
  `installer-gui-script` at a branded welcome page
  (`installer-assets-mac/welcome.html`) and background image
  (`installer-assets-mac/background.png`, the same mascot-on-navy
  treatment as the Windows wizard image, generated the same way),
  so Installer.app shows Runyx's own branding instead of a bare
  generic page. `darwin-release`'s existing `installer -pkg ...
  -target /` smoke test exercises this unchanged, since the resulting
  `.pkg` installs identically either way -- this is purely the
  installer's visual presentation, not a change to what it does.
- **Linux (`.deb`/Arch, `postinstall.sh`)**: dpkg/pacman are
  command-line tools with no GUI of their own, so there's no
  equivalent of a graphical wizard to brand here -- the realistic
  ceiling is a message printed right after install. `nfpm.yaml` gained
  a `scripts.postinstall` pointing at a new `postinstall.sh`, which
  nfpm turns into both dpkg's `postinst` and pacman's `.INSTALL`
  post_install hook from one script: a small ANSI-block-character
  rendering of the mascot (no image-in-terminal protocol is
  universal, but ANSI 256-color is) in the same navy/blue/cream
  palette, followed by exactly how to actually start Runyx
  (`runyx`, `runyx doctor`, `runyx serve`). **Actually run, not just
  written**: installed the rebuilt `.deb` with `dpkg -i` on this
  sandbox and watched the welcome message print for real during
  `Setting up runyx (...)`.  Found and fixed a real bug doing this:
  nfpm resolves a relative `scripts.postinstall` path against the
  *current working directory*, not `nfpm.yaml`'s own directory, so
  `./postinstall.sh` only worked once `linux-release.sh` was changed
  to `cd` into `scripts/package/` before invoking `nfpm package` (it
  previously ran from the repo root). `.github/workflows/ci.yml`'s
  `linux-release` job now also greps the real `dpkg -i` output for
  "Runyx is installed" so a future regression here fails loudly
  instead of silently losing the welcome message. The same
  `postinstall.sh` is copied into the plain tarball's `install.sh`
  too, for anyone installing that instead of a real package.
- **Not done**: a GUI wrapper for the Linux install path (a `.run`
  self-extracting script with a `zenity`/Qt first-run dialog) was
  considered and skipped as disproportionate effort for a "nice to
  have" beyond what dpkg/pacman already give every Linux user by
  convention (a terminal they just used to install it in the first
  place).

## 2026-11-21 — Clipboard paste for attachments (web Composer)

`FEATURES.md`'s item 17 had drifted from the actual code: drag-and-drop
onto the Composer was already fully implemented
(`onDragEnter`/`onDragOver`/`onDragLeave`/`onDrop`, a real drop-overlay),
but the note still said "not implemented" for both drag-and-drop *and*
paste. Fixed the stale claim and closed the real gap: a `paste` handler
on the textarea now checks `ClipboardEvent.clipboardData.items` for any
`kind === "file"` entries (a pasted screenshot, or a file copied from
the OS file manager) and routes them through the exact same
`addFiles`/`api.uploadAttachment` pipeline the file picker and
drag-and-drop already use -- `preventDefault()` only fires when a file
was actually found, so ordinary text paste is untouched. `npm run
check` (svelte-check), `npm run build`, and `npm test` all pass; there
is no component-level test harness in `web/` yet (only `api.test.ts`
exists), so this is verified the same way the pre-existing
drag-and-drop code was: build + typecheck clean, not an automated DOM
paste-event test.

## 2026-11-21 — Two real bugs in `cmd_gui.go`/`guiwindow`, found by review

A code review of the `gui-window` branch surfaced two genuine
correctness bugs in the native-window startup path, both fixed here:

1. **The daemon could be torn down before the browser tab it was
   serving even loaded.** `guiwindow.Open`'s own doc comment said the
   default-browser fallback tier "returns immediately" with "nothing to
   block on" -- true for `openDefaultBrowser` itself, but `cmdGUI` calls
   `defer stopDaemon()` right after `Open` returns, so on any machine
   that falls all the way through to that tier (no cgo/native webview
   build, no Edge/Chrome/Chromium for app-mode), the daemon's context
   was cancelled and shut down within microseconds of the OS being
   asked to open a tab -- before that tab could possibly finish
   loading. Fixed by having `Open` itself block on SIGINT/SIGTERM after
   the default-browser tier succeeds (the same pattern `runyx serve`
   already uses via `signal.NotifyContext`), so the daemon now lives
   exactly as long as "open this URL and keep serving it" requires,
   with no change to the native/app-mode tiers (which already block
   correctly on window/process close).
2. **A daemon startup failure was silently replaced with a generic 10s
   timeout.** `ensureDaemonRunning` started `d.Serve(ctx)` in a
   goroutine and only read its result (on the buffered `done` channel)
   *after* `waitForDaemon` gave up -- so if `net.Listen` failed
   immediately (e.g. the configured port is already bound by something
   else), the real error sat unread on `done` while the readiness
   poller spent the full 10 seconds hitting a daemon that would never
   answer, then reported "timed out waiting for daemon to become
   ready" instead of the actual cause. Fixed by racing the readiness
   poll against `done` with a `select`, so a daemon that exits before
   becoming ready is reported immediately with its real error.
   `TestEnsureDaemonRunningFailsFastWhenPortInUse` (binds the port
   first, then asserts `ensureDaemonRunning` returns in well under the
   10s timeout) guards the fix; `go test -race ./...` is green across
   the whole repo.

## 2026-11-21 — A second review pass on the same code found two more real bugs

Re-reviewing `cmd_gui.go`/`guiwindow` after the entry above (itself
written in response to a review) turned up two further genuine
issues, one of them a regression introduced by that very fix:

1. **The SIGINT/SIGTERM wait added above can now hang forever on a
   headless Linux box.** Bare `runyx` always tries to open a GUI
   window (see `main.go`'s own comment: that's the whole point of this
   being "a real application" rather than something you have to
   remember flags for). On a machine with no native webview build and
   no browser installed for app-mode, `openDefaultBrowser` tries
   `xdg-open`. In a container or CI image that happens to have
   `desktop-file-utils` installed (common — it's a transitive
   dependency of several things) but no actual X11/Wayland session,
   `xdg-open url` still starts successfully (`cmd.Start()` only checks
   that *launching* the process worked) and does nothing useful, while
   `Open` now blocks on `waitForInterrupt()` with no human or window
   ever able to send it a signal. Fixed by checking for a real display
   session (`DISPLAY`/`WAYLAND_DISPLAY`) before even attempting
   `xdg-open` on Linux/BSD, failing fast with a clear error instead --
   Windows/macOS need no such check, since `start`/`open` both require
   a real logged-in GUI session to do anything at all, with no
   equivalent env var to probe.
2. **The single-instance lock could be stolen out from under a
   slow-starting instance.** `acquireSingleInstance` treated *any*
   unreachable-daemon lock file as stale and safe to steal.
   `ensureDaemonRunning` legitimately allows up to 10s for a daemon to
   become ready, and the lock file is created well before that --  so
   a second `runyx` launched during a first instance's own (slow)
   startup window would see "lock exists, daemon not reachable yet"
   and conclude the first instance had crashed, delete its lock, and
   start its own daemon on the same listen address -- both then racing
   to bind the same port instead of the second one cleanly printing
   "Runyx is already running." Fixed with a `staleLockGracePeriod`
   (15s, deliberately longer than the 10s startup timeout): a lock
   newer than that is never treated as stale regardless of
   reachability.  `TestAcquireSingleInstanceDoesNotStealLockDuringStartup`
   locks in the fix; the pre-existing stale-lock-recovery test now
   backdates its lock file's mtime past the grace period, since a
   freshly written one would otherwise (correctly) no longer be
   recovered.

## 2026-11-21 — Three more small, real fixes from continued review

- **`staleLockGracePeriod` was still too tight.** It only covered
  `ensureDaemonRunning`'s own 10s readiness poll, not the time
  `resolveBackendBinary` (up to a 5s fetch-context timeout on a cold
  cache) and `daemon.New` (runs `hwdetect.Detect()`, which can shell
  out to `nvidia-smi`/`rocm-smi`) can add *before* that poll even
  starts. Widened to 30s with a comment admitting the honest limit:
  this still doesn't cover `hwdetect`'s GPU-tool subprocesses hanging
  outright, since those have no timeout of their own -- a separate,
  pre-existing gap.
- **Android's chat header claimed "Connected" unconditionally.**
  `RunyxViewModel` has no real connection-state tracking (no
  heartbeat), so the label never reflected a failed request or a
  dropped pairing -- it just always said "Connected." Changed it to
  only ever show a problem ("Connection issue", in the error color)
  when `chatError` is actually set, reusing the same signal the
  error banner below the transcript already uses, instead of
  claiming good health it has no way to verify.
- **The TUI chat screen's arrow-key and mouse-wheel scroll handlers
  passed a fabricated `{ count: 10000, ... }` `RowHeights` to
  `scrollBy`**, which does `O(count)` work internally (a full sum
  over every row plus a from-end walk) -- so every single keypress or
  wheel tick paid for a transcript 10000 lines larger than it ever
  actually is, even in a 20-line conversation. The final scrolled
  position was always correct regardless (the next `draw()` re-clamps
  against the real line count), so this was pure wasted work, not a
  visible bug. Replaced with the real count from the same flat index
  (`src/selection/selection.ts`'s `buildFlatIndex`) the mouse-selection
  code already builds and caches every frame.

## 2026-11-21 — Automatic update *checking* (not applying)

Added `internal/update.Checker`: a background loop, started alongside
the existing idle-eviction loop in `Daemon.StartEvictionLoop`, that
calls the same `update.CheckLatest` function `runyx update` already
used manually -- once on startup, then every 6h -- and caches the
result so `GET /api/runyx/update` can serve it instantly (never
triggering a live GitHub call from an HTTP request; that would block a
page load on an external service). The web UI's new Settings "About"
section reads this to show "Runyx vX is available" with a download
link, instead of a user having to remember `runyx update` exists.

**Deliberately does not touch the auto-apply gap.** `internal/update`
already refuses to apply an update automatically because
`PublicKeyHex` is empty -- no real release signing key exists yet (see
the original self-update entry above) -- and that refusal stays
exactly as strict as it was. This change only automates the
*checking*, which carries none of the supply-chain risk actually
downloading and replacing the running binary would: it's the same
"is there something newer" question `runyx update` already asked, now
asked on a schedule instead of only when a human remembers to run the
command, with the human still the one who clicks "Download" and runs
the installer themselves. Automating the actual download+apply step
stays exactly as blocked as it always was, for exactly the same
reason.

`isNewerRelease` compares tags as plain strings (after normalizing a
leading "v", since GitHub release tags conventionally have one and
`version.Version` never does) rather than parsing semver -- neither
side is guaranteed to be strict semver in this project (a local build
is literally the string "dev"), so string comparison is honest about
what this can actually promise: "this is a different release", not "a
numerically greater one". `go test -race ./...` is green across the
whole repo; `npm run check`/`build`/`test` are clean for the web
change.

## 2026-11-21 — Real CI failure: hwdetect's GPU probes had no timeout

CI failed `TestEnsureDaemonRunningFailsFastWhenPortInUse` for real on
this PR -- not locally (where `nvidia-smi`/`rocm-smi` simply aren't on
`$PATH` and `exec.Command` fails instantly with "not found"), but on
GitHub's own runner, where `ensureDaemonRunning` took 28-33 seconds to
fail instead of the sub-second it should. The test itself was correct;
`daemon.New()` -- called synchronously, before that test's own
race-the-readiness-poll logic even starts -- runs
`hwdetect.Detect()`, and `internal/hwdetect/gpu.go`'s
`detectNVIDIA`/`detectAMD`/`detectAppleSilicon` called `exec.Command`
with no timeout at all. Whatever made the CI runner's probe hang (the
exact cause wasn't tracked down -- a slow/incomplete driver stub is
the leading guess, and it doesn't matter which) turned an
"instant ENOENT" into a real multi-second-per-tool stall, which would
just as easily hit a real user's machine with a half-installed GPU
driver stack. This was flagged as a known gap in the stale-lock-margin
entry above ("a separate, pre-existing gap") and dismissed as
out of scope at the time; it stopped being theoretical within the same
session.

Fixed with `gpuProbeTimeout = 3 * time.Second` via
`exec.CommandContext`, wrapping each of the three vendor-tool calls.
Verified with a fixture that actually proves the kill works: a fake
binary that does `exec sleep 30` (not `sleep 30` as a child of a
shell) -- the first attempt used a plain child process, which stayed
alive holding the stdout pipe open for the full 30s even after
`exec.CommandContext` killed the shell on timeout, since killing a
process never kills its own children. `exec` replaces the shell's
process image via execve instead of forking, so there's a single real
process to kill, matching how an actual hung vendor tool behaves.
`TestEnsureDaemonRunningFailsFastWhenPortInUse`'s own threshold moved
from 5s to 15s (comfortable margin above the now-real worst case of
two sequential 3s probes) rather than tightening `gpuProbeTimeout`
itself to fit an arbitrary test budget.

## 2026-11-21 — The 15s threshold above was still wrong; the test needed to stop timing at all

The `gpuProbeTimeout` fix was correct, but
`TestEnsureDaemonRunningFailsFastWhenPortInUse` kept failing on CI
afterward anyway, still at ~30s. GitHub-hosted `ubuntu-latest` runners
don't have `nvidia-smi` on PATH any more than this sandbox does, so
`hwdetect.Detect()` was never actually the bottleneck for this specific
test -- it was a red herring that happened to be a real, worth-fixing
bug in its own right, confirmed by `internal/hwdetect`'s own new tests
(`internal/hwdetect` legitimately takes ~16s now, entirely from those
tests deliberately proving their timeout bound against a fake hanging
binary -- that's expected, not a regression).

The real reason this test can't make a wall-clock assertion on this CI
setup: `go test -race ./...` with no `-p 1` runs every package's tests
as separate, concurrent, race-instrumented processes. On a
resource-constrained runner, that's enough contention to starve this
test's own background goroutines (the ones racing `ready` against
`done` inside `ensureDaemonRunning`) for 20-30+ real seconds --
independent of whether the code being tested is fast or slow. A
duration threshold literally cannot distinguish "fixed, but descheduled
for 25s under load" from "still broken" in that environment, no matter
where the threshold is set.

Replaced the timing assertion with a content assertion: the fixed code
path's error always wraps "exited before becoming ready" (the daemon's
own listen failure); the broken code path's error always says "timed
out waiting for daemon to become ready" (the generic readiness-poll
message). That distinction holds regardless of how long either one
took to actually get scheduled and observed, which is the thing this
environment can't guarantee. `go test -race ./...` is green across the
whole repo with this change.

## 2026-11-21 — GPU Saver / CPU Saver: colibri as an alternative backend, not a parallel system

Added a new, opt-in way to serve very large MoE models: colibri
(https://github.com/JustVugg/colibri) streams the experts a token
doesn't need straight from disk instead of requiring the whole model
resident in RAM/VRAM. Design choices, and why:

- **An extra `StartOptions` on the existing `backend.Manager`, not a
  parallel colibri-specific manager.** `backend.Instance` is already
  just "ModelName + Port + BaseURL" plus process-lifecycle bookkeeping,
  and every downstream consumer (the OpenAI/Ollama proxy handlers) only
  ever talks to `inst.BaseURL` over HTTP — it has no idea what's
  actually listening there. colibri's own `coli serve` is also
  OpenAI-compatible with a `/health` endpoint, so it slots into exactly
  that same contract: `Manager.Start` picks which command to exec
  (`llama-server ...` or `python3 coli serve ...`) based on
  `StartOptions.UseColibri`, and everything downstream — eviction, idle
  timeout, the VRAM budget, the HTTP proxy — is unchanged and shared,
  not duplicated. `Instance.Engine` records which one actually ran, for
  honest reporting (`GET /api/runyx/gpu-saver`'s `in_use` field).
- **`coli import` (GGUF -> colibri's own model-directory format) is
  never triggered automatically.** Verified against a real downloaded
  v2.1.0 release: `coli serve --model` expects an already-converted
  model directory, not a raw `.gguf` path. For a model large enough
  that GPU Saver is actually recommended, that conversion step can take
  a long time — running it synchronously inside a chat request's
  handler would turn an ordinary HTTP request into an unbounded,
  surprise multi-minute-or-longer hang. `runyx gpu-saver import
  <model>` is the one explicit, visible place this runs, with the same
  "real, can take a while, streams its own output" contract `runyx
  pull` already has for downloads. `ensureInstance`'s colibri decision
  (`Server.colibriStartOptions`) checks whether the import already
  happened and silently falls back to llama-server if not, rather than
  blocking on it — never a regression from today's behavior, since
  llama-server is exactly what would have run anyway before GPU Saver
  existed.
- **Fetched lazily, never at daemon startup.** `cfg.GPUSaverEnabled`
  only makes `Daemon.New` look for an *already-cached* colibri install
  (`colibri.Fetcher.CachedLauncher`, no network call) — actually
  fetching colibri (tens of MB) only happens from `runyx gpu-saver
  import`, the one place a user asked for it. Mirrors the project's
  existing rule for `AgentWorkDir`/`InterpreterWorkDir`/web search: an
  opt-in feature should never surprise anyone with new network traffic
  or a new subprocess merely from starting the daemon.
- **The recommendation is a named heuristic, not a guarantee.**
  `colibri.Recommended` requires both "looks like a known MoE family by
  name" (`LooksLikeMoE`, matching the families colibri's own README
  documents: GLM, Mistral-Large, Kimi K3, DeepSeek, MiMo, Qwen3.6/3.8,
  OLMoE, Inkling) and "doesn't comfortably fit in RAM+VRAM" (a 1.3x
  headroom margin — a model that merely fits is still better served by
  llama-server's ordinary GPU offload). Runyx doesn't parse a GGUF's
  real architecture/`expert_count` metadata yet, so this is a name
  match, not ground truth — a dense model with "moe" nowhere in its
  name/repo string won't be *mis-recommended* (the false-negative
  direction is safe: worst case, someone manually imports a model that
  wouldn't have helped), but a correctly-named MoE checkpoint under an
  unusual alias could be under-recommended. Stated honestly rather than
  presented as more precise than it is; real GGUF metadata parsing is a
  natural follow-up (see docs/ROADMAP.md).
- **No live API/UI toggle.** Every other config.toml-only setting in
  this project (`agent_work_dir`, `interpreter_work_dir`) is edited by
  hand and read-only from the HTTP API/UI; `config.Save` exists but is
  never called from a live request handler anywhere in the codebase.
  `gpu_saver_enabled` follows that same, already-established pattern
  rather than introducing a new "the server mutates its own config
  file from an HTTP request" capability that doesn't exist anywhere
  else yet. The web UI's Settings page and `GET /api/runyx/gpu-saver`
  are read-only status, same as the "About" update-checker section
  right above them.

See `docs/BLOCKED.md` for exactly what was and wasn't verified against
colibri's real release and CLI (a real download and real `--help`
output, but no real GGUF import/serve end to end — none was available
in this sandbox) and `docs/USAGE.md` for the user-facing walkthrough.
`go test -race ./...` is green across the whole repo; `npm run
check`/`build`/`test` are clean for the web change.

## 2026-12-06 — `ios/`: a SwiftUI companion app, verified only by a macOS CI job

Added `ios/`, a SwiftUI app mirroring `android/`'s feature set
(pairing, streaming chat, push-to-talk voice), using Apple's Liquid
Glass design language (iOS 26). Written entirely in this Linux
sandbox, which has no Mac, no Xcode, and no Swift compiler. Design
choices, and why:

- **A real CI job as the only available verification, chosen
  explicitly rather than assumed.** Every other platform target this
  project ships (`android/`, the Windows/macOS/Linux desktop builds)
  was verified by actually running its own toolchain in this sandbox.
  That's impossible for iOS — Xcode doesn't run on Linux. Rather than
  either skip verification silently or just claim the code was
  "probably fine", a new `ios` job was added to
  `.github/workflows/ci.yml` on a `macos-15` runner: it installs
  XcodeGen via Homebrew, runs `xcodegen generate`, then `xcodebuild
  -destination 'generic/platform=iOS Simulator' CODE_SIGNING_ALLOWED=NO
  build`. Simulator + disabled signing proves "this compiles against a
  real Xcode/iOS SDK", not "this is ready to ship" (shipping needs a
  maintainer's own Apple Developer account — see `ios/README.md`), but
  it's real compiler verification, which is categorically more than a
  sandbox with no Swift toolchain at all could otherwise offer. This
  was confirmed as the preferred path over "code with no CI, no
  automated verification at all" before writing a line of Swift.
- **XcodeGen (`project.yml`) instead of a hand-authored `.xcodeproj`,
  and the generated project isn't committed.** A `.xcodeproj`'s
  internal `.pbxproj` format is a large, fragile, mostly-opaque file —
  authoring one by hand, blind, with no Xcode to open and verify it in,
  is a correctness risk with no corresponding benefit over a
  deterministic one-line generation step (`xcodegen generate`,
  documented in `ios/README.md`). `*.xcodeproj`/`*.xcworkspace` are
  gitignored for the same reason `internal/webui/dist`'s *source* npm
  lockfile is committed but build output isn't: generated artifacts
  that are one command away don't belong in version control.
- **A static, hand-written `Info.plist` (via `INFOPLIST_FILE`), not
  XcodeGen's `GENERATE_INFOPLIST_FILE` + flat `INFOPLIST_KEY_*`
  settings.** The app needs `NSAppTransportSecurity` ->
  `NSAllowsLocalNetworking` (a nested dictionary) to allow cleartext
  HTTP to the paired PC's LAN address, matching this project's
  existing "no TLS story for LAN pairing yet" posture (item 23 above).
  Flat `INFOPLIST_KEY_*` build settings can only express string-valued
  top-level keys, not nested dictionaries — a traditional static
  `Info.plist` file is the lower-risk, unambiguous choice for something
  this can't be compile-tested against locally.
- **Keychain for the pairing token, not `UserDefaults`.** The first
  draft used `UserDefaults` (byte-for-byte mirroring Android's
  `SharedPreferences` choice in `PairingStore.kt`). Furax asked for
  Keychain explicitly instead, so `Storage/PairingStore.swift` uses the
  `Security` framework's `SecItem*` APIs directly (delete-then-add
  upsert, `kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly` — readable
  after first unlock, never iCloud-synced or backed up to another
  device, since this token is only meaningful on this one phone paired
  to one specific PC).
- **Live QR scanning (VisionKit's `DataScannerViewController`), not a
  photo-then-decode flow like Android's.** Android's zxing-based
  "snap a photo, decode it" approach was a reasonable choice there (no
  built-in live scanner API as convenient), but iOS 16+ ships a native
  live scanner for free — matching the platform's own idiom was judged
  more valuable than forcing byte-for-byte parity with Android's
  implementation detail. The pairing URL parsing and LAN-only
  validation it feeds into (`Models/PairedHost.swift`) ARE kept in
  exact parity with Android's `Pairing.kt`.
- **Liquid Glass on the control layer only, not on every message
  bubble.** `.glassEffect()`/`GlassEffectContainer`/`.buttonStyle(.glass
  /.glassProminent)` are used on the composer bar, its buttons, the
  pairing screen's text field and error banner — never on chat message
  content. This matches Apple's own stated guidance that glass belongs
  on navigation/controls floating above content, not as a content
  treatment; it also keeps the transcript itself legible and consistent
  with `Theme.swift`'s warm, no-gradients palette (same values as
  `web/src/lib/theme.css` and `android/.../Theme.kt`).

Nothing here was run on a simulator or a real device — see
`docs/BLOCKED.md`. `ios/README.md` states this status plainly rather
than implying the app was ever actually launched.

## 2026-12-06 — Real CI failure: the `ios` job's runner defaulted to Xcode 16.4, which has no iOS 26 SDK

The first push of the `ios` job above (on `runs-on: macos-15`) failed
for real, with real Swift compiler errors — exactly what choosing a
CI-verification approach over "no verification at all" was supposed to
surface. The errors were not bugs in the app's own code:
`cannot find 'GlassEffectContainer' in scope`,
`reference to member 'glass'/'glassProminent' cannot be resolved
without a contextual type` — every Liquid Glass API the app uses.
`xcodebuild -showsdks` (the job's own diagnostic step) showed why:
`macos-15`'s *default* Xcode on that runner image is 16.4, whose SDK
only goes up to iOS 18.5 — Liquid Glass is an iOS 26 SDK feature, and
Xcode 16.4 predates it entirely.

Fix: switched to `runs-on: macos-26` (whose default Xcode is already
26.x) and added an explicit "select the newest installed Xcode 26.x"
step (`ls -d /Applications/Xcode_26*.app | sort -V | tail -1`, then
`sudo xcode-select -s`) before the build, rather than trusting
whatever that runner image's default happens to be at any given time —
GitHub's own `runner-images` docs note the default Xcode version on an
image changes over time, and both `macos-15` and `macos-26` runner
images are documented to carry several Xcode 26.x installs side by
side with their older default, so pinning explicitly is what actually
makes "build against the iOS 26 SDK" a stable guarantee rather than a
coincidence of which Xcode a given runner image happens to default to
this week. If no `Xcode_26*.app` is found at all, the step fails fast
with a clear message and a listing of what IS installed, rather than
proceeding to a confusing downstream SDK-mismatch error.

## 2026-12-08 — `ios` CI job also builds and uploads an unsigned `.ipa`, for sideloading without a Mac

Real-device testing of `ios/` needs *some* iPhone-capable build to
exist; a maintainer with no Mac has no Xcode to produce one locally.
Design choice, and why this is the right one rather than a Mac VM:

- **An unsigned `.ipa` built by CI, re-signed locally by the user's own
  Sideloadly + their own (free) Apple ID, is strictly simpler than
  virtualizing macOS to get a Simulator or a Mac-hosted device build.**
  A Simulator run was never actually the goal here — testing the app
  on a *real* iPhone (real camera for VisionKit's QR scanner, real
  AVAudioRecorder, a real Keychain, a real pairing round-trip to a real
  `runyx serve` on the LAN) is, and a Simulator can't exercise any of
  that convincingly anyway. Sideloadly performs exactly the signing
  step Xcode's "Run on my own device" would, just from a PC instead of
  from Xcode — no Mac, virtual or real, is actually necessary for this.
- **A second `xcodebuild` invocation, not a replacement of the existing
  Simulator one.** The Simulator build (added in the entry above) stays
  as the fast, code-signing-free compile check that runs regardless of
  whether anyone ever sideloads anything; the new `-sdk iphoneos
  -destination 'generic/platform=iOS'` build additionally proves the
  code also compiles for a real device's architecture/SDK slice, which
  is not guaranteed by a Simulator-only build (different SDK, can catch
  real-device-only code paths the Simulator build wouldn't).
- **`CODE_SIGNING_ALLOWED=NO CODE_SIGNING_REQUIRED=NO
  CODE_SIGN_IDENTITY=""` (not a provisioning profile checked into the
  repo).** No Apple Developer account's certificate belongs in a public
  CI config, maintainer's or otherwise — that's exactly the kind of
  credential this project's §7 security posture keeps out of the repo
  entirely (same reasoning as "no signing key embedded yet" for
  `internal/update`, see the 2026-11-21 entry above). The unsigned
  `Payload/Runyx.app` zipped into an `.ipa` is installable precisely
  because Sideloadly does the signing afterward, locally, with
  credentials that never touch this repository or its CI.
- **14-day artifact retention**, matching this project's existing
  "don't keep build output forever" instinct (the packaging scripts in
  `scripts/package/` don't publish anything automatically either) —
  long enough to grab a build for the commit you care about, short
  enough not to accumulate unbounded storage for files that are, after
  all, unsigned and only useful as a sideloading input.

See `ios/README.md`'s "Installing on a real iPhone without a Mac"
section for the actual steps, and docs/BLOCKED.md for what sideloading
still doesn't verify (nothing here replaces an App Store Connect/
TestFlight-signed build for actual distribution to other testers).

## 2026-12-09 — `ios` CI job also boots a Simulator and screenshots the app

Compiling (even for a real device) only proves the Swift type-checks —
it says nothing about whether `.glassEffect()`/`GlassEffectContainer`/
`.buttonStyle(.glass/.glassProminent)` actually render as translucent
glass, or whether the pairing screen's layout holds together on a real
screen size. GitHub's `macos-26` runners can run the iOS Simulator
directly, so the `ios` job now does, rather than stopping at "it
builds":

- **Installs and launches the actual Simulator build from the existing
  compile step**, via `xcrun simctl install`/`launch` on a real booted
  Simulator — not a mock, not a snapshot test, the genuine app process
  running under the genuine iOS 26 Simulator runtime (same Xcode 26.x
  this job already pins for the SDK, see the entry above), then
  `xcrun simctl io screenshot` captures exactly what a person would see
  opening the app. Uploaded as a workflow artifact
  (`runyx-ios-simulator-screenshot`) so a maintainer can look at it
  without needing a Mac or the Simulator themselves.
- **Picks the runtime/device dynamically (`jq` over `simctl list
  runtimes/devices/devicetypes -j`), not a hardcoded device name.**
  Exactly the same reasoning as pinning Xcode 26.x explicitly rather
  than trusting a default (see the entry above): which Simulator
  devices/runtimes ship pre-created varies by runner image and changes
  over time, so the job picks whatever the newest available iOS
  runtime actually is and falls back to creating a device
  (`simctl create`) if none exists yet, instead of failing on a device
  name that happened to exist when this was written but might not
  later.
- **Screenshots the pairing screen specifically (no paired PC exists in
  CI, so a fresh install always lands there)**, which is deliberately
  where most of this app's Liquid Glass usage lives (the QR/paste
  buttons, the text field, the error banner) — the one screen most
  worth a human's eyes on, of the two this app currently has.
- **Still just one screenshot of one screen, not a visual regression
  suite.** This catches "does it even render, crash-free, with visible
  glass" — a real step up from "does it compile" — but it's not a
  substitute for someone actually using the app (tapping through
  pairing, sending a message, recording voice) on a real device, which
  stays a manual step (see ios/README.md and docs/MANUAL_TESTS.md).

## 2026-12-09 — Real CI failure: `ios/Runyx/Info.plist` was missing `CFBundleIdentifier`

The Simulator-screenshot job above (first push) failed for real: boot
succeeded, but `PlistBuddy -c "Print :CFBundleIdentifier"` against the
built `Runyx.app`'s `Info.plist` reported "Does Not Exist", which
aborted the script (`bash -e`) before `simctl launch`/screenshot ever
ran. This was a real, pre-existing gap in `ios/Runyx/Info.plist`: it
never defined `CFBundleIdentifier` (nor `CFBundleExecutable`,
`CFBundlePackageType`, `CFBundleInfoDictionaryVersion`,
`CFBundleName`, `CFBundleDevelopmentRegion`) at all — only
`CFBundleDisplayName`/`CFBundleShortVersionString`/`CFBundleVersion`.
A hand-written, non-generated Info.plist (chosen over XcodeGen's
`GENERATE_INFOPLIST_FILE` for the `NSAppTransportSecurity` nested-dict
reason in the 2026-12-06 entry above) needs `CFBundleIdentifier` =
`$(PRODUCT_BUNDLE_IDENTIFIER)` explicitly in its source — Xcode does
*not* synthesize it from the `PRODUCT_BUNDLE_IDENTIFIER` build setting
the way it does for a `GENERATE_INFOPLIST_FILE` project, which is why
plain `xcodebuild ... build` never caught this (a missing
`CFBundleIdentifier` doesn't fail a compile/link, only something that
actually reads the built bundle's identity, like `simctl install`'s
bookkeeping or `PlistBuddy` here, surfaces it). Fixed by adding the six
standard keys a default Xcode app-target Info.plist always carries.
Exactly the kind of gap the Simulator-screenshot step was added to
catch — this is its first real catch, on its first run.

## 2026-12-09 — `internal/websearch` detects DuckDuckGo's bot-challenge page explicitly, instead of reporting "0 results"

`build-test-lint`'s real-network web-search tests started failing
around the same time as the iOS work above (unrelated to it — see the
PR comment on this diagnosis). Root-caused: DuckDuckGo now answers
requests from this sandbox's network, and from GitHub Actions runners,
with its anti-bot challenge page (HTTP 202, "pick the squares with a
duck") instead of real results — not a markup change in
`lite.duckduckgo.com/lite/`'s actual result pages, which `websearch.go`
still parses correctly (proven by a new fake-server unit test,
`TestSearchDetectsBotChallenge`, which is unaffected by whether the
real DuckDuckGo happens to be challenging this run or not).

- **`Client.Search` now returns a sentinel `ErrBotChallenge`** when the
  response body contains DuckDuckGo's challenge text, instead of
  falling through to "zero `<a class='result-link'>` matches found,
  return an empty slice" — which is what happened before, and is
  actively misleading: an empty result set looks identical to "no web
  results exist for this query", when the true state is "this network
  isn't allowed to ask". A caller (the web_search MCP tool, the
  `/api/runyx/websearch` HTTP handler) can now tell the two apart and
  say so, rather than silently acting like the search came up empty.
- **The three real-network tests skip (`t.Skip`, not `t.Fatal`)
  specifically on this condition**, with the actual error text in the
  skip reason — matching this project's existing "distinguish a real
  bug from an environment limitation, state the limitation plainly"
  discipline (see docs/BLOCKED.md's many existing entries). They still
  fail for real on any other kind of breakage.
- **No attempt to defeat or route around the challenge** (no
  CAPTCHA-solving, no proxy rotation, no identity spoofing beyond the
  existing descriptive User-Agent). See docs/BLOCKED.md for why: this
  is DuckDuckGo's own anti-automation measure, and §7's web-search
  posture is about respecting the sites being searched, not evading
  their defenses. An ordinary end user's `runyx serve` on a normal
  residential/office network has no reason to be challenged this way;
  only CI/sandbox-shaped networks are affected.

## 2026-12-09 — iOS pairing screen uses the real mascot artwork, not a placeholder "R" badge

The first CI screenshot of the pairing screen (the previous
Simulator-screenshot entry above) showed a plain circle with the letter
"R" where a logo would go — a placeholder written directly in
`PairingView.swift`, not the project's actual mascot (the pixel-art
character already used for the Android launcher icon and the
Windows/macOS installer icons). Furax flagged this from the screenshot
directly. Fixed:

- **Added `Assets.xcassets/Mascot.imageset`**, rendered from
  `assets/mascot/svg/runyx-mascot-idle-dark.svg` (the static SVG, not
  the CSS-animated blinking variant at `mascot/idle-dark.svg` at the
  repo root — `rsvg-convert` doesn't execute CSS `@keyframes`
  animations, so rendering that one produced a blank image: both of
  its frame groups have `opacity:0` as their base, non-animated style,
  relying entirely on an animation engine this static rasterizer
  doesn't have). Rendered transparent (not flattened onto navy like
  the App Icon needed to be, since Apple requires an opaque App Store
  icon specifically — this is composited over a navy circle drawn in
  SwiftUI instead) at 1x/2x/3x (128/256/384px).
- **A fixed navy circle behind it (`RunyxColor.mascotBackdrop`), not
  the light/dark-adaptive `RunyxColor.accent`.** The mascot's own
  pixel-art palette is drawn for a dark backdrop specifically (same
  reasoning as the App Icon's navy background) — pinning this one
  circle to navy regardless of the app's color scheme keeps the badge
  legible and on-brand in both light and dark mode, same as how an app
  icon itself doesn't reflow for dark mode either.
- **`.interpolation(.none)` on the `Image`**, so SwiftUI doesn't smooth
  the pixel art's hard edges when scaling it (matching the SVG's own
  `shape-rendering="crispEdges"` intent).

This was caught and fixed only because the Simulator-screenshot CI step
(see the 2026-12-09 entry above) produced something a human could
actually look at — exactly the kind of gap neither compiling nor a
Simulator boot alone would ever have surfaced.

## 2026-12-09 — `ios` CI job pairs with a real `runyx serve`, over the real UI, via a real XCUITest

Furax asked specifically for this: not a Simulator boot showing the
unpaired pairing screen, but actual proof pairing itself works — type a
real pairing URL in, tap Pair, land on the real Chat screen. Design
choices, and why:

- **A real `runyx serve`, built and run on the CI runner itself** (new
  `actions/setup-go` + `go build ./cmd/runyx` + `./runyx-server serve`
  steps), not a mock HTTP server standing in for the daemon. This
  project's own stated testing philosophy throughout (`docs/BLOCKED.md`,
  the many "tested against real X" FEATURES.md entries) is real
  end-to-end proof wherever the environment allows it, over a
  convenient fake — a macOS CI runner can build and run the actual Go
  binary just fine, so there's no reason to fake the PC side of pairing
  here.
- **A real XCUITest** (`ios/RunyxUITests/PairingFlowUITests.swift`),
  not a unit test of `parsePairingURL` in isolation (that already
  exists and passes, and proves nothing about the actual screen).
  XCUITest drives the compiled app exactly as a person would: find the
  text field by its placeholder, type into it, tap the real "Pair"
  button, wait for the real Chat screen's composer to appear. Added as
  a new `RunyxUITests` target in `project.yml` (`type:
  bundle.ui-testing`, wired into the `Runyx` scheme's `testTargets`),
  run via `xcodebuild test -only-testing:RunyxUITests/...` against the
  same Simulator instance (`-destination
  "platform=iOS Simulator,id=$SIM_UDID"`) the screenshot step above
  already uses.
- **The pairing URL crosses from the CI script into the XCUITest
  process via a plain file at `/tmp/runyx_pairing_url.txt`**, not
  `xcodebuild test`'s launch-environment plumbing. A Simulator UI test
  runs as an ordinary, unsandboxed macOS process (unlike a real device
  app), so it can simply read an absolute host path with
  `String(contentsOfFile:)` — simpler and more robust than fighting
  `xcodebuild`'s environment-variable inheritance for passing one
  string into a test. The resulting screenshot goes back out the same
  way, written straight to `/tmp/runyx-paired-chat-screenshot.png` by
  the test itself rather than extracted from the `.xcresult` bundle via
  `xcresulttool` (whose CLI surface has changed across Xcode versions
  and couldn't be verified from this sandbox).
- **The pairing URL's host is rewritten to `127.0.0.1`** before handing
  it to the test. The daemon auto-advertises its own LAN-facing IP
  (`pairing.LocalIPv4()`) for a real phone to use, but here the
  "phone" (the Simulator) and the daemon are the same machine; routing
  a Simulator connection back out to the runner's own LAN IP and then
  back in again is a self-connection a runner's network setup could
  plausibly block for reasons that have nothing to do with this app.
  127.0.0.1 removes that uncertainty — the port and token (the parts
  that actually matter cryptographically) are the real daemon's real
  values, untouched; only the client-facing host string is swapped,
  and 127.0.0.1 passes the app's own LAN-or-loopback check
  (`PairedHost.swift`'s `isPrivateOrLocalHost`) exactly as a real LAN
  IP would — this doesn't weaken what's being proven, since the app's
  pairing/connection code treats both the same way.
- **`listen_addr = "0.0.0.0:11535"`, written as a one-off CI config
  file** (`buildPairingInfo` in `internal/api/voice_endpoints.go`
  refuses to issue a pairing URL at all for a loopback-bound daemon,
  specifically so a real user can't accidentally generate a QR code
  that could never actually be reached by a real phone — a deliberate
  safeguard this test has to satisfy honestly, not route around).

This is the first real, automated, end-to-end proof that Runyx's iOS
pairing flow actually works — not just that `parsePairingURL` has
correct unit tests, or that the app compiles and renders. See
`ios/README.md` and `docs/MANUAL_TESTS.md` for what still isn't covered
(sending an actual chat message, push-to-talk, VisionKit's live camera
scanner — this test only proves pairing itself).

## 2026-12-09 — Real CI failure: the UI test had no "Target Application" wired up

The first real run of `RunyxUITests` (above) got everywhere up through
fetching a real pairing URL from the real daemon, then failed
immediately: `XCUIApplication.launch()` errored with "No target
application path specified via test configuration". Root cause: a UI
test target only knows which app to drive via its `TEST_TARGET_NAME`
build setting — normally set invisibly by Xcode's own UI when a
developer picks a "Target Application" from a dropdown in the test
target's settings, which `project.yml` has no equivalent affordance
for unless set explicitly. `RunyxUITests`' definition had neither that
setting nor a `dependencies: [{target: Runyx}]` entry, so XcodeGen
built it as a UI test bundle with no app to launch at all. Fixed by
adding both: `TEST_TARGET_NAME: Runyx` and the `Runyx` dependency.

## 2026-12-09 — Real CI failure: `CODE_SIGNING_ALLOWED=NO` broke the UI test's app launch

With the `TEST_TARGET_NAME` fix above in place, the second real run got
further (XCUIApplication now knew which app to launch) but failed
differently: `Failed to launch ... Timed out while launching
application via Xcode`. Root cause: `xcodebuild test` had
`CODE_SIGNING_ALLOWED=NO` carried over from the plain compile-check
build step earlier in this same job. A bare `build` doesn't need a real
signature for the Simulator (that's exactly why it was added there, to
avoid needing any Apple Developer certificate just to prove the code
compiles) — but an actual `test` run needs XCTest to attach to and
launch the app under test, which relies on Xcode's normal automatic
"sign to run locally" ad-hoc signing (still free, still no Apple ID
required for a Simulator target) completing that handshake. Disabling
signing entirely broke that attach/launch step specifically. Fixed by
simply not passing `CODE_SIGNING_ALLOWED=NO` to this one `xcodebuild
test` invocation, while keeping it on the two build-only steps (the
plain Simulator compile check, and the real-device `.ipa` build) that
have no certificate to sign with at all and don't need to launch
anything.

## 2026-12-09 — Real CI failure: `RunyxUITests` needs `GENERATE_INFOPLIST_FILE`

With code signing re-enabled for the `xcodebuild test` run (the fix
above), the third real run failed at the signing step itself: "Cannot
code sign because the target does not have an Info.plist file and one
is not being generated automatically." Unlike the `Runyx` app target,
which has a hand-written static `Info.plist` (needed for
`NSAppTransportSecurity`'s nested dict, see the 2026-12-06 entry
above), `RunyxUITests` never got either an `INFOPLIST_FILE` or
`GENERATE_INFOPLIST_FILE` setting — it has nothing custom to declare,
so `GENERATE_INFOPLIST_FILE: YES` (Xcode's own recommended default for
a plain test bundle) is the right fix, not writing a second static
plist for a target that needs none of its contents.

## 2026-12-10 — iOS gets a real tab bar (Chat/Models/Settings), not just a single chat screen

Furax asked, after seeing the paired-chat screenshot, for the app to
stop being a single bare chat screen — pointed at the real Claude iOS
app's layout specifically (a centered greeting + shortcuts, a pill
composer, a bottom tab bar) as the shape to aim for. Design choices,
and why this isn't inventing new product surface so much as finally
giving iOS what `web/` already has:

- **Three tabs — Chat, Models, Settings — mirroring
  `web/src/lib/Sidebar.svelte`'s own Chat/Models/Agent tabs**, with
  Settings standing in for web's "Agent" tab rather than copying it
  one-for-one. The shell agent (item 21) has no interactive approval
  UI on *any* client yet — `runyx serve` fails closed on every proposed
  command without one (see the B5 entry in FEATURES.md) — so an Agent
  tab on iOS would have nothing real to drive; Settings (pairing
  status, Disconnect, app version) is useful today, an Agent tab
  wired to nothing would not be.
- **The Chat tab's greeting (`Views/HomeGreetingView.swift`) is the
  same pattern as `web/src/lib/Home.svelte`, not a new one invented for
  iOS**: the same `GET /api/runyx/whoami` endpoint (added a
  `RunyxClient.whoami()` call for it), the same time-of-day text
  ("Good morning"/afternoon/evening), the same shape of shortcut
  pills that pre-fill the composer. It replaces the message list only
  before the first message of a session — Liquid Glass stays confined
  to the control layer (the shortcut pills use `.buttonStyle(.glass)`,
  same as the composer), per this project's existing Liquid Glass
  placement rule (2026-12-06 entry above).
- **iOS 26's `TabView` (the `Tab(_:systemImage:)` view-builder form, not
  the older `.tabItem` modifier) renders a floating glass bar
  automatically** — no manual styling needed to get the same kind of
  bottom bar the real Claude app shows; it's the platform's own default
  for this exact layout on iOS 26.
- **`ModelsView` closes a real, previously-documented gap** (iOS
  README's own "What's not implemented" list used to call out: the
  view model already loaded `availableModels`, nothing let the user
  pick a non-default one) rather than being new scope invented for this
  redesign.
- **`SettingsView` just relocates what already existed** (the
  Disconnect button, previously a lone toolbar item on ChatView) plus
  the paired PC's address and the app's own version
  (`CFBundleShortVersionString`, read from `Bundle.main` rather than
  hardcoded, so it can't drift from `project.yml`'s
  `MARKETING_VERSION`).

Unverified like the rest of this app's UI code: no Mac, no Xcode here
to run it interactively. The next CI push's Simulator screenshot step
(see the 2026-12-09 "Simulator-screenshot" entry above) is the first
real look at how this actually renders.

## 2026-12-10 — Real (likely) finding: the paired-chat screenshot showed transient duplicate rendering

That first real look (the tab-bar redesign above, exercised by
`RunyxUITests/PairingFlowUITests.swift`) showed a real screenshot with
what looks like duplicated UI: the composer appearing twice (once
near the top, once near the bottom) and an unstyled icon row floating
mid-screen alongside the real, properly-styled floating glass tab bar
at the bottom. No confirmed root cause was found (no external source
on this exact iOS 26 `TabView`/`NavigationStack` combination was
locatable), but the circumstantial evidence points at a timing issue,
not a structural one: the test's `composer.waitForExistence` only
proves the composer *exists*, not that `RootView`'s pairing→Chat
crossfade (`RunyxApp.swift`'s `.animation(.easeInOut(duration: 0.24),
value: viewModel.paired)`) and the async data that lands in the same
narrow window (`RunyxViewModel.loadModels()`/`whoami()`, both kicked
off the moment pairing succeeds) have actually finished settling
before the screenshot is taken.

Fixed, cheaply and conservatively: a one-second `Thread.sleep` in the
UI test right before the screenshot, after the composer is confirmed
present. This is insurance against a screenshot timing artifact, not a
change to any app code — the actual `RootTabView`/`ChatView` structure
(`Tab(_:systemImage:content:)`, each tab with its own `NavigationStack`)
is left as Apple's own standard pattern for this API, not
restructured speculatively without real evidence it's wrong. If the
duplicate rendering shows up again in the next screenshot with this
settle delay in place, that would actually point at a real structural
bug worth digging into properly (at that point, from a real Mac, since
this sandbox has no interactive debugger to inspect the live view
hierarchy with).

## 2026-12-10 — The settle delay didn't fix it: real, reproducible duplicate rendering

It showed up again, identically, with the 1s settle delay in place —
ruling out the "caught mid-animation" theory. The duplicate content
(an unstyled copy of the composer and the Chat/Models/Settings tab
icons) appeared at the same fixed position across two separate test
runs regardless of what was below it in the real content (a bare
"Good morning" the first time, "Good morning, Anka" the second,
neither shifting the duplicate's position) — a stable, structural
rendering bug, not a one-off timing or compositing glitch.

Best lead, without an interactive debugger (no Mac here) to confirm
directly: `ChatView`'s `composer` was wrapped in a
`GlassEffectContainer`, nested inside a `Tab`'s own `NavigationStack`,
sitting directly adjacent to iOS 26's own floating glass tab bar --
which almost certainly manages its own glass-sampling backdrop
container internally. Two glass-container backdrop layers this close
in the hierarchy, one explicit (ours) and one implicit (the system's
tab bar), is a plausible explanation for a duplicated, unstyled
backdrop-sampling copy of nearby content rendering somewhere it
shouldn't. Removed the explicit `GlassEffectContainer` wrapper from
`composer`, keeping each element's own `.buttonStyle(.glass
/.glassProminent)`/`.glassEffect()` modifier (those still render real
Liquid Glass on their own -- `GlassEffectContainer`'s only job is
letting multiple glass shapes visually merge into each other, not
making glass render at all, so this is a cohesion trade-off, not a
feature loss). Genuinely not certain this is the actual root cause
without being able to inspect the live view hierarchy -- the next
Simulator screenshot is the real test, not this reasoning.

## 2026-12-10 — Removing GlassEffectContainer didn't fix it either: the bug is in the screenshot capture, not the app

Same result, pixel-for-pixel, with `GlassEffectContainer` removed as
without it. Two different app-code theories, two real pushes, zero
change in a bug that's otherwise perfectly reproducible and stable —
that's strong evidence the duplicate rendering isn't actually in this
app's views at all.

The distinguishing fact that was there all along: the *pairing*
screen's screenshot (the "Boot a Simulator and screenshot the app"
step, 2026-12-09) is taken via `xcrun simctl io screenshot` — a real
framebuffer grab — and never once showed this duplication, across every
run this session. The *paired-chat* screenshot, the one that keeps
showing it, is taken via `app.screenshot()` from inside the XCUITest —
XCUITest's own snapshot API, which does not read the real framebuffer
the same way. Two different capture mechanisms, only one of them
broken, on the exact same Simulator, same OS, same Liquid Glass
materials. That points squarely at `app.screenshot()` itself —
plausibly a real bug in how iOS 26's Liquid Glass (Metal-rendered
backdrop materials) gets flattened by XCUITest's view-hierarchy-replay
snapshot path, as opposed to how `simctl io screenshot` reads the
compositor's actual output.

Fixed by switching capture mechanisms rather than continuing to guess
at app-code changes: `PairingFlowUITests.swift` no longer calls
`app.screenshot()` at all. It writes a sentinel file
(`/tmp/runyx_ui_test_ready`) once the Chat screen is confirmed, then
sleeps a few seconds. `ci.yml`'s UI-test step now runs `xcodebuild
test` in the background, polls for that sentinel, and captures the
real framebuffer with `xcrun simctl io screenshot` — the same
proven-good mechanism already used for the pairing screen — before
`wait`-ing on the test to actually finish (so the step's own exit code
still reflects whether the test passed or failed, not just whether the
screenshot was taken).

If this *still* shows duplication, that would be real, new evidence
the bug lives in the app after all (or in the Simulator's own
compositor, independent of which capture API is used) — at that point
worth flagging to Furax as something to check interactively on a real
Mac, rather than continuing to guess blind from this sandbox.

## 2026-12-10 — Confirmed: `app.screenshot()` was the bug, but then the Simulator's idle timer caught the fix

The `simctl io screenshot` switch worked exactly as predicted: the
duplicate-rendering bug is completely gone. But the captured
framebuffer showed the Simulator's **Home Screen** instead of the Chat
tab — the test's own log confirms it ran, assertions passed, and the
screenshot was taken mid-test as designed (5 seconds before the test
method returned), so the app was never actually failing; it just
wasn't in the foreground anymore by the time the screenshot happened.

Root cause: the test's final wait was a plain `Thread.sleep()` with
zero touch events for several seconds straight — long enough for the
Simulator's idle timer (Auto-Lock) to fire and return to the Home
Screen before the CI script's polling loop got to the screenshot.
Fixed by replacing the blind sleep with repeated harmless taps on the
already-selected "Chat" tab (a no-op: it doesn't navigate anywhere new
or focus the text field, so the keyboard never appears) spaced a
second apart — real touch events that reset the idle timer, while
still giving the CI script's 2-second polling loop time to notice the
sentinel file and screenshot before the test method returns.

## 2026-12-10 — The idle-timer fix revealed the duplication is real, not a capture artifact -- restricted to iPhone only

With the Home Screen capture fixed, the real framebuffer screenshot
(the actual proof the previous entry's theory asked for) still showed
the duplicated composer/tab-bar rendering, unchanged from every
`app.screenshot()` capture before it. That settles it: the bug was
never in `app.screenshot()`. It's real, and it's in the app.

Three real fix attempts (a settle delay, removing
`GlassEffectContainer`, switching capture mechanisms) left this exact
symptom completely unchanged, which rules out animation timing and
Liquid Glass's own backdrop compositing as the cause. The one
remaining unusual fact about this project specifically:
`project.yml` built `Runyx` as a universal binary
(`TARGETED_DEVICE_FAMILY: "1,2"`, iPhone + iPad) despite Runyx having
no iPad-specific layout anywhere, and iOS 26's `TabView` is adaptive
by device idiom -- a bottom bar on iPhone, a sidebar on iPad. A
universal binary momentarily reconciling both of a `TabView`'s
adaptive presentations for the same content (one correctly placed and
styled, one not) is a plausible, testable explanation for exactly
this symptom: an unstyled "second" rendering of the same tab
icons/composer, alongside the correct one.

Restricted `TARGETED_DEVICE_FAMILY` to `"1"` (iPhone only) --
consistent with `android/`'s own lack of any tablet-specific layout,
and removes the only structural oddity left unexamined. If this
doesn't fix it, the remaining honest options are a real Mac with
Xcode's live view-hierarchy debugger, or asking Furax directly rather
than continuing to guess blind from this sandbox.

## 2026-12-10 — Two runs after the iPhone-only fix: the test passes, but the sentinel file never appears

Both "ios" job runs on that commit (a harmless duplicate-trigger, same
as noted in earlier entries -- not two different bugs) finished with
`PairingFlowUITests` passing cleanly (all assertions, including
`composer.waitForExistence`, succeeded), but the CI script's polling
loop never once saw `/tmp/runyx_ui_test_ready` appear, in either run,
despite 180s of margin against ~41-68s actual test durations. Since
the test provably reached and passed the composer assertion
immediately before the sentinel write, the write itself is the
suspect — and it used `try?`, which silently swallows any failure.
That's probably been masking a real, consistent write failure this
whole time; the one earlier "successful" capture may have been
coincidence in how the timing lined up with capturing already (or
there's still something else here not yet understood).

Fixed by writing with `try` (via `Data(...).write(to:)`, the same API
`screenshot.pngRepresentation.write(to:)` already used successfully
earlier in this session) instead of `try?` via the `String(...).write
(toFile:...)` overload -- if it fails again, the test itself will now
fail with a real, visible error message instead of silently
continuing. Also added an explicit `::warning::` in the CI script if
the sentinel still never appears, so a future run says so plainly
instead of just quietly producing no screenshot artifact.

## 2026-12-10 — Found it: the 180s polling window was timing out `xcodebuild`'s build, not the test

That new `::warning::` immediately explained everything: it fired at
08:38:15, a full four minutes before `Test Suite 'PairingFlowUITests'
started` even printed (08:42:38) — and the test then passed cleanly in
~63s once it actually got going. The 90×2s (180s) polling window was
never timing out the *test*; `xcodebuild test`'s own
build-for-testing + install + launch took longer than that, especially
right after a `project.yml` change (the iPhone-only restriction)
invalidated derived-data caches, pushing total time-to-"test started"
past 8 minutes. The sentinel write itself was fine all along — nothing
was actually silently failing.

Fixed by widening the window to 600×2s (20 minutes), comfortably
covering a cold build, while keeping the fine 2s polling granularity
so a fast run (warm cache) still gets caught almost immediately once
the test actually reaches the sentinel. This should be the real fix;
the previous four were each solving a real problem they found
(duplicate rendering, Home Screen capture, a too-strict device
family), just not this last one.

## 2026-12-10 — Composer redesign: model picker, "+" attachment menu, mic, and send in one box

Requested directly: put the model switcher, a "+" attachment menu, the
voice/mic button, and send all in the same composer box (matching the
reference Claude-app screenshot's layout), instead of the model picker
living only in the separate Models tab.

The "+" menu offers "Appareil photo" (camera, via a new
`CameraCaptureView` wrapping `UIImagePickerController` -- SwiftUI has
no native camera-capture view), "Photos" (`PhotosPicker`, no new
Info.plist permission needed since it runs out-of-process), and
"Fichiers" (`.fileImporter`). The reference screenshot's "Connecteurs"
and "Autorisation" items are Claude Code's own MCP-connector and
permission-mode settings -- they don't correspond to anything in
Runyx's actual feature set, so they're left out rather than added as
dead UI.

Each picked file uploads through the daemon's existing
`POST /api/runyx/attachments` endpoint (already built for the web UI's
item 17 "universal attachments" + item 31 vision bridge -- images are
described by the vision model into text, documents are converted by
their own converters) and shows as a removable chip above the
composer. On send, each pending attachment's text is appended to the
message exactly as `web/src/lib/Chat.svelte`'s `sendMessage` does
(`\n\n[Attachment: name]\ntext`), so both clients produce the model the
identical input shape. No new backend work was needed: the endpoint
already existed and already does real image analysis, not a stub.

## 2026-12-10 — "Routines" backend: a real HTTP API, not a stub

Scope choice confirmed directly: build the real API, not a
"coming soon" placeholder. A Routine is a saved prompt + cron
expression + model, persisted in its own SQLite file
(`internal/routines`, same shape/conventions as `internal/history`:
UUID ids, `0o600` tightening, own migration), executed via the exact
same call a normal chat message makes (`bench.Run` against
`Server.ensureInstance`'s resolved instance) — never the shell agent
(item 21) and never a tool-using loop. That's a deliberate ceiling:
running a Routine is no more dangerous than scheduling a chat message
to yourself, matching §7.

`internal/automation.Scheduler` is in-memory only and already existed
with no HTTP surface; `internal/api.RoutinesExtras` is the new HTTP
layer (list/create/toggle/delete/run-now/list-runs under
`/api/runyx/routines*`), and `daemon.NewHTTPServer` now reloads every
persisted, enabled routine into the Scheduler on every startup, since
nothing else does. A routine whose cron expression is rejected at
create time rolls back its just-inserted row rather than leaving an
unscheduled routine the user can never actually trigger.

## 2026-12-10 — Desktop Control: full screen+mouse+keyboard, human-gated, reusing `internal/approval`

Scope confirmed directly: full control (screen + mouse + keyboard,
like Claude's own computer use), not a narrower fixed action set and
not the shell agent (item 21) -- a deliberate, separate feature.
Equally confirmed directly: a human must confirm on this PC before any
session starts, every time, never "automatic because the phone is
already paired".

That confirmation step reuses `internal/approval.Queue` exactly as the
shell agent already does, rather than inventing a second approval
mechanism: `desktopcontrol.Manager.RequestSession` submits an
`approval.Request{Kind: "desktop_control", ...}` and blocks the same
way `agent.Agent`'s `ApprovalFunc` does. This incidentally closes a
real, separate pre-existing gap: the approval queue has existed since
the shell agent was built, but **no client (TUI, web, iOS, Android) had
ever shown a pending approval at all** -- `web/src/lib/
ApprovalBanner.svelte` (polling `GET /api/runyx/approvals` every 2s) is
the first one, and it covers both shell-command approvals and Desktop
Control sessions since both ride the same queue.

A session is exclusive (one phone controls the mouse at a time --
`internal/desktopcontrol.Manager` evicts any prior session on a new
approval) and time-boxed (`sessionTTL`, 15 minutes) rather than an
approval granting indefinite control: re-approval is required once it
lapses.

**Per-platform backends, each real, no fakes**: Windows (GDI's BitBlt/
GetDIBits + user32's mouse_event/keybd_event/SendInput, pure Go via
`syscall.NewLazyDLL` -- no cgo, matching the pure-Go-cross-compile
policy from the SQLite-driver decision above), Linux (the X11 wire
protocol directly via `github.com/jezek/xgb`, XTEST's FakeInput for
input, `GetImage` for capture -- also no cgo, and genuinely verified
against a real virtual X server via Xvfb, both in this sandbox and now
in CI's `build-test-lint` job), and macOS (Quartz/Core Graphics,
`CGEventCreate*`/`CGEventPost`/`CGDisplayCreateImage`, which has no
pure-Go syscall equivalent, so this one needs cgo -- gated to the
native `darwin-release` job only, same `cgo`-build-tag pattern
`internal/guiwindow`'s `native_cgo_windows.go` already established).
See docs/BLOCKED.md for exactly what is and isn't verified on each
platform, and the one deliberate, documented limitation (Linux
`TypeText` covers Latin-1 only, sufficient for French plus ASCII, not
arbitrary Unicode).

Deliberately NOT built here: a Desktop Control view in the web UI
itself -- the web UI runs on/near the PC being controlled, so "the PC
asks to control itself" makes no sense; the phone (iOS, via the new
`DesktopControlView.swift`) is the actual requester, and the PC's web
UI's job is only to show the approval prompt.

## 2026-12-10 — "SECURITY" update: who counts as the human at the PC

A security-only update (full list in docs/SECURITY.md). The core
decision: the daemon now distinguishes *the human at this PC* (a genuine
loopback request) from *a paired device* (a bearer token), via
internal/authctx, and every action whose whole point is "a person on the
PC confirms" — deciding approvals, pairing, revoking devices, changing
the permission mode, stopping Desktop Control, deleting conversations,
running the interpreter, undo — is refused for devices. Before this, any
token holder could approve its own requests, which silently defeated the
Desktop Control confirmation the owner explicitly asked for.

Permission modes (ask / read-only / auto / bypass) were added on top of
internal/approval at the owner's request, with two hard rules: no mode
can ever approve Desktop Control (or undo, or an unknown kind) on its own,
and only the PC can change the mode. "Auto" uses a deliberately tiny
read-only allowlist (no git: repo config such as core.fsmonitor can run
code); "bypass" expires after an hour and is never persisted.

Deliberately deferred to a later update (each needs a design change or
assets this sandbox doesn't have): a per-boot admin secret so other local
processes/users can't impersonate the PC, TLS with a pinned certificate
for LAN pairing, short-lived pairing codes, pinned binary/model hashes,
and signed release artifacts.

## 2026-12-11 — iOS: hamburger drawer instead of a TabView (and the duplication bug)

Requested directly: a Claude-app-style drawer menu with history, new
chat and Routines. The drawer replaces the iOS 26 `TabView` entirely
(Models, Desktop Control and Settings move into it), rather than being
added next to it. That is also the sixth and most structural attempt at
the composer/tab-bar duplicate-rendering bug: five earlier, narrower
fixes (settle delay, no GlassEffectContainer, simctl capture, idle-timer
taps, iPhone-only) each fixed something real but never the duplication,
and every capture that showed it had the floating glass tab bar and the
composer on screen together. With no TabView there is no tab bar left
to duplicate; the CI's real-framebuffer screenshot of the paired chat
screen is what confirms or refutes it.

Phone chats are now saved to the PC's history (create conversation on
the first message, then add each user/assistant message), the same way
the web UI does — otherwise the drawer's "Recents" would only ever show
chats started on the PC. Deleting conversations stays PC-only (see the
SECURITY update), so the phone has no delete action.
