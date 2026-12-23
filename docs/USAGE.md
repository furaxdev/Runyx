# Usage (M0 + M1)

## Build

```bash
go build -o runyx ./cmd/runyx
```

## Hardware detection & recommendations

```bash
./runyx doctor       # CPU/RAM/GPU/VRAM report + best backend to use
./runyx recommend    # models from the default catalog that fit this machine
```

## Models

```bash
./runyx pull <owner/repo>[:file.gguf]   # download from Hugging Face
./runyx list                            # installed models
./runyx show <model>                    # size, source, tuning
./runyx tune <model>                    # (re)compute and cache tuning params
./runyx rm <model>                      # remove an installed model
```

`pull` also works with models already on disk from Ollama: point
`OLLAMA_MODELS` (or the default `~/.ollama/models`) and a future `runyx
import --ollama` scan will register them without re-downloading — the
scanning logic is in `internal/modelstore.ScanOllamaModels` today; wiring
it to a CLI subcommand is a short follow-up.

## GPU Saver / CPU Saver (colibri)

For very large MoE ("mixture of experts") models that don't comfortably
fit in this machine's RAM+VRAM — GLM, Mistral-Large, Kimi K3, DeepSeek,
MiMo, Qwen3.6/3.8, OLMoE, Inkling — Runyx can serve them via
[colibri](https://github.com/JustVugg/colibri) instead of llama-server:
colibri streams the experts a token doesn't need straight from disk,
instead of requiring the whole model resident. Off by default, and
never fetched or run unless you turn it on:

```toml
# config.toml
gpu_saver_enabled = true
```

```bash
./runyx gpu-saver status [model]   # is colibri fetched; is a model recommended
./runyx gpu-saver import <model>   # fetch colibri (first time only) and convert a model for it
```

`import` is a real, visible, potentially long-running step for a very
large model — the same contract `pull` already has for downloads — and
is never triggered automatically from inside a chat request. Once a
recommended model has been imported, the daemon serves it via colibri
automatically on its next load; `GET /api/runyx/gpu-saver?model=<name>`
reports whether a given model is recommended and already imported, and
the web UI's Settings page shows the same thing.

**Real requirements, stated plainly**: colibri needs Python 3.10+ on
PATH (its own launcher is a Python script; its inference engines are
native binaries, fetched like llama-server). Its prebuilt releases only
cover Linux/x86_64, Windows/x86_64 (with a separate CUDA add-on), and
macOS/Apple Silicon — Linux/arm64 and Intel Macs have no prebuilt asset
to fetch. `colibri.Recommended` (the "is this worth it" check) matches
known MoE model families by name, not real GGUF architecture metadata
Runyx doesn't parse yet — see docs/DECISIONS.md for the honest limits
of that heuristic.

## Chat

```bash
./runyx run <model>
```

Pulls the model if it isn't installed, loads `llama-server` with
hardware-tuned parameters, and opens an interactive chat loop. Type
`/exit` to quit.

## Daemon + APIs

```bash
./runyx serve
```

Starts the HTTP server on `127.0.0.1:11535` (configurable in
`~/.config/runyx/config.toml` on Linux, the OS-equivalent elsewhere):

- **Ollama-compatible**: `GET /api/tags`, `POST /api/show`, `DELETE
  /api/delete`, `POST /api/generate`, `POST /api/chat`.
- **OpenAI-compatible**: `GET /v1/models`, `POST /v1/chat/completions`,
  `POST /v1/completions`, `POST /v1/embeddings`.

Example with `curl`:

```bash
curl http://127.0.0.1:11535/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"<model-name-from-runyx-list>","messages":[{"role":"user","content":"Bonjour !"}]}'
```

Requests from `127.0.0.1`/`::1` are allowed without a token by default.
Reaching the API from another machine (an explicit opt-in — change
`listen_addr` in the config) requires a device token; issuing/revoking
tokens via the CLI is tracked as a short follow-up (the `daemon.TokenStore`
API already supports it).

## Vision bridge (item 31) — optional OCR dependency

Image attachments to non-vision models are analyzed by an optional
small auxiliary vision model (pulled like any other model) plus local
OCR via [Tesseract](https://github.com/tesseract-ocr/tesseract), which
Runyx does not bundle or auto-install (unlike the llama.cpp/whisper.cpp
binaries, Tesseract has no single official per-OS/arch release
artifact). Install it yourself if you want OCR:

- Debian/Ubuntu: `sudo apt install tesseract-ocr tesseract-ocr-fra`
- macOS: `brew install tesseract tesseract-lang`
- Windows: the [UB-Mannheim installer](https://github.com/UB-Mannheim/tesseract/wiki)

Without Tesseract and without an auxiliary vision model installed,
Runyx reports a clear error rather than silently skipping image
analysis.

## Agent & tools (M4)

Enable the safe shell agent and/or the sandboxed code interpreter by
setting their work directories in `config.toml` (both are off by
default — Runyx never runs commands out of the box):

```toml
agent_work_dir = "/home/you/runyx-agent-workspace"
interpreter_work_dir = "/home/you/runyx-interpreter-workspace"
```

- `POST /api/runyx/agent/execute` `{command, args, reason}` — runs a
  shell command inside `agent_work_dir`. Blocks until a human decides:
  the web UI's `ApprovalBanner` (shown globally, in every view) polls
  `GET /api/runyx/approvals` and lets a human Allow/Deny from
  `POST /api/runyx/approvals/{id}/decide` — the first client to actually
  show this (see docs/DECISIONS.md's 2026-12-10 Desktop Control entry).
  A request left unanswered expires after 10 minutes (refused, not
  allowed).
- `POST /api/runyx/agent/undo` `{snapshot_id}` — resets the work dir to
  a prior git snapshot.
- `POST /api/runyx/interpreter/run` `{code}` — runs Python inside
  `interpreter_work_dir` (see the package doc comment in
  `internal/interpreter` for what this restricted execution does and
  does not isolate against).
- `GET /api/runyx/permissions` — what's currently enabled (shell agent,
  vision, voice, web search) and the list of device tokens.
- `runyx mcp-serve` exposes Runyx's own tools (currently just
  `web_search`) to any MCP-aware client over stdio.

### Desktop Control

Full screen + mouse + keyboard control of this PC from a paired device
(like Claude's own computer use), always gated by a human confirmation
on this PC — never automatic just because a device is paired. Always
on (no config.toml flag): the approval step is the safety ceiling, same
posture as the shell agent above.

- `POST /api/runyx/desktop/request` — asks for a session for the
  calling device (the prompt shows the device's paired name; any
  client-supplied label is ignored); 409 if another session is active; blocks until a human approves it on the PC (same
  `ApprovalBanner` as the shell agent), denies it, or it expires (10
  min). Returns `{token}` on approval. A session is exclusive (starting
  a new one ends any other) and lasts 15 minutes, after which a fresh
  request (and a fresh approval) is needed.
- `POST /api/runyx/desktop/screenshot` `{Token}` — the PC's current
  screen, as PNG bytes.
- `POST /api/runyx/desktop/input` `{Token, Action, ...}` — one input
  event: `Action: "move"` (`X, Y`), `"click"` (`Button: "left"|"right"|
  "middle"`), `"scroll"` (`DY`, notches, positive = up), `"type"`
  (`Text`), or `"key"` (`Key`: `"enter"|"escape"|"tab"|"backspace"|
  "space"|"up"|"down"|"left"|"right"`).
- `POST /api/runyx/desktop/end` `{Token}` — ends the session early.

Linux's screen capture/input (`internal/desktopcontrol`) needs a real
X11 `$DISPLAY` (no Wayland support — see its package doc comment).
macOS needs two system permissions granted to Runyx once, in System
Settings > Privacy & Security: **Screen Recording** (capture, via
ScreenCaptureKit, macOS 14+) and **Accessibility** (mouse/keyboard
input) — the OS itself refuses both otherwise, independently of
Runyx's own approval step.
Windows and macOS backends are implemented against each platform's real
API but weren't run against a real display anywhere this was built —
see docs/BLOCKED.md.

### The mascot

The animated mascot belongs to **Runyx Code**: in a code session it shows
exactly what the session is doing, as the daemon reports it (`mascot`,
`mascot_tool`, `mascot_since` on each session) — thinking while the model
answers, working while a tool runs (the caption names it: reads a file,
runs a command…), a raised hand while an approval waits for you,
celebrating for 4 s when the turn is done, and frowning when it failed.
The simple chat keeps its plain typing dots; its home screen only shows
the mascot at rest (asleep when the PC can't be reached).
The TUI only shows it inside a Code session you opened or just launched
(Ctrl+K → Code), beside the transcript; the chat, the dashboard and the
other screens have none. `RUNYX_TUI_REDUCED_MOTION=1` freezes it. After editing
`mascot/*.svg`, run `go generate ./internal/mascot` and `scripts/build-ui.sh`.

### Runyx Code (sessions de code pilotables depuis le téléphone)

Set `agent_work_dir` in `config.toml` to the folder that holds your
projects. Each direct subfolder is a project; a session can never read or
write outside its project (symlinks resolved, `.git` off limits).

- iOS: drawer → **Code**. Pick a project and a model with "+", type what
  to do in "Nouvelle session". Sessions run on the PC, so they keep going
  when the phone sleeps; pinned sessions and "Vous attend" (an approval is
  pending) show in the list, like the Claude app.
- Web UI: sidebar → **Code** (list, "Nouvelle session" with project and
  model, live session, approvals, Stop). TUI: Ctrl+K → **Code** (`n` new,
  `p` pin, Enter open; in a session Ctrl+A allow, Ctrl+D deny, Ctrl+X
  stop). Both are the PC, so they can also allow inline-code commands.
- The model has four tools: `list_dir`, `read_file` (secrets redacted),
  `write_file` and `run_command` (no shell; snapshot + diff + audit through
  the shell agent).
- Writes and commands wait for an approval, which the phone can give from
  the session screen. Commands that run inline code (`python -c`,
  `node -e`…) can only be **allowed on the PC**; the phone can refuse them.
  The PC's own approvals screen lists every request too.
- API: `GET/POST /api/runyx/code/sessions`, `GET …/{id}?wait=1&version=V`
  (long poll), `POST …/{id}/messages|stop|pin`, `POST …/{id}/approvals/{aid}`,
  `DELETE …/{id}`, `GET /api/runyx/code/status`. Sessions are saved to
  `code_sessions.json` (0600) in the data dir.

#### Auto mode for code sessions

In Settings → Autorisations → **Auto** (PC only), a code session runs
without asking for reads, commands on the read-only list and writes
inside the project; destructive or secret-touching actions are refused
outright and the agent is told why; everything else is reviewed by the
local model, which only sees what you wrote and the action. After 3
refusals in a row (or 20 in total) the session asks you again until you
approve something. Optional guidance, in `config.toml` only:

```toml
[auto_mode]
environment = ["github.com/me is my own account"]
allow = ["running npm scripts defined in package.json"]
soft_deny = ["deleting test files"]
hard_deny = ["anything touching the prod/ folder"]
```

See docs/SECURITY.md ("Auto mode") for the exact rules.

### Admin access on this PC

The actions below need "the human at this PC": a loopback request that
also carries this boot's admin secret. Runyx's own window (`runyx`)
and `runyx tui` get it automatically; with `runyx serve`, run
`runyx open` to open the web UI with admin rights. A plain browser tab
on http://127.0.0.1:11535 can chat but shows a notice instead of
approval prompts.

Paired devices connect over HTTPS with the daemon's certificate pinned
(fingerprint in the pairing QR code), using a single-use pairing code
that expires after 10 minutes. `POST /api/runyx/pairing/exchange`
`{Code}` → `{token}` is the only route that needs no token.

### Permission modes & PC-only actions

- `GET /api/runyx/permission-mode` — current mode (`ask`, `plan`,
  `auto`, `bypass`; plus `bypass_until`). `PUT` with `{Mode}` changes it
  — **PC only**. See docs/SECURITY.md for what each mode does.
- PC-only (403 for a paired device): `GET /api/runyx/approvals`,
  `POST /api/runyx/approvals/{id}/decide`, pairing QR endpoints,
  `GET /api/runyx/permissions`, device revocation,
  `POST /api/runyx/interpreter/run`, `POST /api/runyx/agent/undo`,
  `DELETE /api/runyx/conversations/{id}`, `GET /api/runyx/desktop/status`,
  `POST /api/runyx/desktop/stop`.

## Voice, pairing & remote fallback (M5)

- `POST /api/runyx/voice/transcribe` (multipart `file`) and `POST
  /api/runyx/voice/synthesize` `{text}` — need `whisper-cli`/`piper` on
  PATH respectively; otherwise return a clear 503.
- `POST /api/runyx/pairing/qrcode` `{device_name}` returns a PNG QR
  code encoding a fresh device token + this machine's LAN address, for
  the Android or iOS app's pairing screen.
- `GET /api/runyx/remote/providers` / `POST /api/runyx/remote/chat`
  `{provider, ...rest is a normal chat completion body}` — opt-in
  remote-API fallback (item 28). No providers are configured by
  default; wiring one up currently means constructing a
  `remote.Router` with a real `Provider{BaseURL, APIKey}` (a config.toml
  section for this is a natural follow-up, not yet built).
- Android app: see `android/README.md`-equivalent instructions below —
  build it with Android Studio or `cd android && ./gradlew
  assembleDebug` (needs the Android SDK; this repo's CI installs it
  automatically).
- iOS app: see `ios/README.md` — `cd ios && xcodegen generate && open
  Runyx.xcodeproj` (needs a Mac with Xcode 26+; this repo's CI
  compiles it for the Simulator on a macOS runner, but has never run
  it — see docs/BLOCKED.md).

## Bench, plugins, automation (M6)

```bash
runyx bench <model> [prompt]   # tokens/sec and time-to-first-token
runyx update                   # checks GitHub for a newer release
```

- `GET /api/runyx/update` — the daemon's own background check (every
  6h, plus once on startup) for whether a newer release exists, cached
  so this never blocks on a live GitHub call. The web UI's Settings
  page reads this to show an "update available" notice. Same as
  `runyx update`, it only ever checks and reports — it never downloads
  or applies anything on its own.

- `POST /api/runyx/arena` `{models: [...], prompt}` runs the same
  prompt against 2+ loaded models concurrently for a blind A/B/...
  comparison.
- Plugins are MCP servers Runyx launches itself — construct a
  `plugin.Manager` and `Start` a `plugin.Spec{Name, Command, Args}`
  (any program speaking MCP over stdio, including `runyx mcp-serve`
  itself); `GET /api/runyx/plugins` lists what's running, `POST
  /api/runyx/plugins/{name}/call` invokes one of its tools. No
  plugins run by default.
- Automation (`internal/automation`) has a cron-style `Scheduler`, a
  `FolderWatcher`, and an HMAC-verified `WebhookRegistry` — none are
  wired into `runyx serve`'s default config yet; use them by
  constructing them directly in a custom build, or wait for the
  config.toml + CLI surface that's a natural follow-up.
- **Routines** — a saved prompt, run on a cron schedule against a
  model, persisted across restarts (`internal/routines`). No tools, no
  shell, no file access: each run is exactly one chat completion, the
  same call a normal chat message makes.
  - `GET /api/runyx/routines` — list all routines.
  - `POST /api/runyx/routines` `{Name, CronExpr, Prompt, Model}` —
    create one (enabled by default). An invalid `CronExpr` is rejected
    with 400 and nothing is persisted.
  - `POST /api/runyx/routines/{id}/toggle` `{Enabled}` — enable/disable
    (also adds/removes it from the live scheduler).
  - `DELETE /api/runyx/routines/{id}` — delete a routine and its run
    history.
  - `POST /api/runyx/routines/{id}/run-now` — trigger an out-of-band
    run immediately (202 Accepted; runs asynchronously).
  - `GET /api/runyx/routines/{id}/runs` — the routine's past runs
    (newest first), each with `Output` or `Error` and start/finish
    times.
- `RUNYX_PORTABLE=1 runyx serve` keeps config, data (conversations,
  device tokens, caches), models and backends in `runyx-data/` next to
  the binary (portable/USB-stick mode) — nothing is written to the
  host's user directories.
- `update_check = true` in config.toml opts in to a background check
  for new releases (GitHub, every 6h). Off by default.
- See `scripts/package/README.md` for packaging (Docker, Homebrew,
  AUR, deb/rpm, winget) — manifests exist but weren't built/published
  from this sandbox.

## Runyx Pro (optional subscription, foundations)

Running models on your PC is and stays free, with no account. Runyx Pro
is an opt-in subscription for the cloud services: remote relay, sync
between devices, big hosted models, cloud Code sessions and Code
sessions in disposable cloud containers. This first step ships the
account, the plans and the entitlement checks; the services themselves
come next. Prices are placeholders.

Nothing talks to the cloud until the PC's user turns the account on:
Settings > Runyx Pro > « Activer le compte Runyx » (PC only; it writes
`cloud-optin` next to `account.json`), or `enabled = true` in the
`[cloud]` section of `config.toml`. The official endpoints are built in;
`[cloud]` can point elsewhere (a self-hosted deployment):

```toml
[cloud]
enabled = true
api_url = "https://tryrunyx.vercel.app"
supabase_url = "https://<project>.supabase.co"
supabase_anon_key = "<public anon key>"
```

Then the same section signs in by e-mail link (paste the code its page shows) and offers the plans.
Signing in, signing out, subscribing and turning the account on or off
are PC-only; phones (drawer > Runyx Pro on iOS) can read the plan.
The daemon keeps the session in `account.json` (mode 0600), re-checks
the entitlements every 6 hours and trusts its cache for 72 hours.

### Deploying the backend

- The official deployment is the Supabase project `runyx` (Paris) and
  this repo's Vercel project; the daemon has their public values built in.
- `cloud/supabase/migrations/`: apply `0001_accounts.sql` (tables
  `subscriptions` and `keepalive`, row-level security) and
  `0002_api_functions.sql` (the two write functions), then store the
  SHA-256 of `RUNYX_DB_SECRET` in `private.api_secret` (see the file).
- Supabase Auth: Site URL `https://tryrunyx.vercel.app` and the redirect
  `https://tryrunyx.vercel.app/connexion` in the allow-list. Free
  projects cannot change the e-mail templates (that needs a custom SMTP
  or a paid plan), so sign-in uses the default link: the e-mail link
  lands on `/connexion` (`connexion.html`, which shows a one-time
  `rx-...` code and talks to nobody), and the code is pasted in
  Settings > Runyx Pro. With a custom SMTP, `cloud/supabase/email/magic_link.html`
  (Magic Link and Confirm sign up templates) sends a 6-digit code
  instead; the daemon accepts both.
- Vercel (the repo root, which also serves the site) runs `api/*`.
  Environment variables:
  - `SUPABASE_URL`, `SUPABASE_ANON_KEY` (public), `RUNYX_DB_SECRET`
    (random; the API never holds the service role key);
  - `STRIPE_SECRET_KEY`, `STRIPE_WEBHOOK_SECRET`, `STRIPE_PRICE_PRO`,
    `STRIPE_PRICE_MAX` (webhook: `/api/webhooks/stripe`);
  - `REVENUECAT_WEBHOOK_SECRET` (in-app purchases, webhook
    `/api/webhooks/revenuecat`);
  - `CRON_SECRET` (Vercel sends it to the cron);
  - `PUBLIC_SITE_URL` (optional);
  - `BILLING_MODE=sandbox` only for tests: "subscribing" then grants a
    30-day test subscription without payment. Never set it in production.
- `vercel.json` schedules `/api/cron/keepalive` daily: it writes one row
  so the free Supabase project is never paused for inactivity.

## Known limitations in this milestone

- `runyx pull` always re-downloads rather than consulting mirrors; mirror
  fallback is a follow-up.
- The llama.cpp backend binary is fetched from GitHub releases on first
  use; if that fetch fails (no network, GitHub unreachable), `runyx run`
  / `runyx serve` report a clear error rather than silently retrying.
- `/api/pull` (server-side pull over HTTP) only confirms models already
  installed via the CLI; true server-side pulling is deferred to M2 when
  the web UI needs it.
