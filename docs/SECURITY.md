# Security — "SECURITY" update (2026-12-10)

A security-only update: no new features beyond permission modes. Nine
read-only audits (daemon auth & network, code execution & approvals,
file parsing, supply chain, privacy, web UI, mobile apps, CI/release,
prompt injection) were run against `gui-window`; every finding they
could reproduce or that held up on reading was either fixed below or
listed under "Still open" with the reason.

## Trust model

| Who | What they can do |
|---|---|
| **The human at the PC** (a genuine loopback request — loopback TCP, loopback `Host`, no foreign `Origin`, `Sec-Fetch-Site` same-origin/none — that also carries this boot's admin secret; see the follow-up section) | Everything, including the actions that only a person on the PC may take: deciding approvals, pairing a new device, listing/revoking devices, changing the permission mode, stopping a Desktop Control session, deleting conversations, running the code interpreter, undoing agent snapshots. |
| **A paired device** (bearer token over pinned TLS: phone, remote CLI — or whoever stole that token) | Chat, models, attachments, routines, *requesting* actions that need approval (shell commands, Desktop Control). Never deciding them. |
| **The model** | Nothing on its own. No tool-calling loop is wired to any action; every action is an HTTP call made by a human-driven client. |
| **Untrusted content** (web pages, attachments, OCR text, model output) | Parsed under hard size/time limits; never rendered as HTML; stripped of terminal control sequences in the TUI. |

`internal/authctx` carries that distinction from the auth middleware to
every handler; `requireLocal` (internal/api/permissions.go) enforces it.

## Fixed

**Critical**
- A paired device could approve its own Desktop Control or shell-command
  request (`GET /approvals` exposes id+hash, which was all `decide`
  checked). Deciding/listing approvals is now PC-only; regression test
  reproduces the exploit.
- Model pull path traversal (`file: "x.gguf#/../../../.bashrc"`) wrote
  attacker content anywhere the user can write — RCE. Repo/file are now
  strictly validated, URL segments escaped, and the destination checked
  to stay inside the model store.
- The shell agent's workdir policy confined nothing (`env sudo`, `git -c
  core.pager=…`, sibling-dir prefix match, `--opt=/etc`). Real path
  containment, launcher/sudo detection, `git -c` refused, inline-code
  interpreters flagged "RISK" in the approval prompt.

**High**
- Paired devices could mint new pairing tokens and revoke other devices
  → PC-only. Revoking a device now also ends its Desktop Control session.
- Agent undo could `git reset --hard` a repository *enclosing* the
  workdir, and planted git hooks ran on every command → snapshots live
  in a private git dir under Runyx's data dir with hooks/fsmonitor off;
  undo only accepts snapshot IDs the agent issued, and is PC-only.
- The code interpreter ran arbitrary Python for any token holder → PC-only,
  per-run temp dir, whole process group killed on timeout.
- Archive extraction (llama.cpp, colibri, voice) could escape via
  symlinks or `..` → entries must be local, symlinks may not escape, files
  created with `O_EXCL`. Release tags validated.
- Untrusted-file DoS: a 1.4 KB xlsx produced 314 MB of text; an 80 KB
  xlsx used 4 GB RAM; a 400-byte cyclic PDF looped forever → output,
  chunk, member, element and page caps, streaming XML, a cycle-safe PDF
  page walk with a timeout backstop.
- Approval prompt could hide the real command (newlines pushed it out of
  view; overlapping banners swapped under the cursor) → one request at a
  time, oldest first, a large kind header ("CONTRÔLE TOTAL DU PC"),
  quoted arguments, invisible/bidi characters shown as ⍰ with a warning,
  buttons locked 1 s whenever the request changes.
- The binary embedded a stale web bundle with no approval UI at all →
  rebuilt; CI now fails if `internal/webui/dist` is out of date.
- Background update check phoned GitHub every 6h with no opt-out →
  opt-in (`update_check`).
- `RUNYX_PORTABLE=1` silently did nothing → works.
- Conversations could not be deleted → `DELETE /api/runyx/conversations/
  {id}` (PC-only) with SQLite `secure_delete`, WAL checkpoint, and a
  Delete action in the sidebar.
- Mobile: the "LAN only" pairing check accepted `10.0.0.1.attacker.com`
  and similar → strict parsing on iOS and Android.
- Go toolchain had 31 reachable stdlib vulnerabilities → `toolchain
  go1.26.12` (govulncheck: 0 reachable).

**Desktop Control**
- Sessions are bound to the authenticated device; a second request while
  one is active is refused (no silent eviction); the prompt names the
  device from the pairing record, not text the client chose; the PC shows
  a persistent red indicator with a Stop button; read-only mode refuses
  requests outright. (iOS: a cancelled request can no longer start a
  session later; the session ends when the app leaves the foreground.)

**Medium / low (selection)**
- Security headers on every response (CSP, `frame-ancestors 'none'`,
  `X-Frame-Options: DENY`, nosniff, no-referrer, COOP).
- Request body caps (2 MiB; 256 MiB on uploads), read/idle timeouts.
- Approval queue: oldest-first order, race-free resolve, 20 pending max.
- Routines: standard 5-field cron only, never more often than every 5
  minutes, no overlapping runs.
- Downloader: range responses bounded, single stream capped at the
  announced size, `.part` deleted on checksum mismatch.
- secretscan catches current key formats (`sk-proj-`, `sk-ant-`, `hf_`,
  `AIza`, `glpat-`, URL passwords, `FOO_API_KEY=`).
- Data/config dirs 0700, config and vision cache 0600, temp upload names
  no longer contain the original file name, generic web-search User-Agent.
- Android: `allowBackup=false` (the pairing token no longer goes to Google
  Drive), share-target only pre-fills (no auto-send), `FLAG_SECURE`,
  client refuses non-private hosts. iOS: app content covered in the app
  switcher; multipart filename sanitized; errors never echo the token.
- TUI: control characters stripped from model text, OSC 8 links only for
  clean http(s) URLs and shown with their domain (blocks OSC 52
  clipboard hijack and link phishing).
- CI: least-privilege `GITHUB_TOKEN`, pinned build tools, Android SDK zip
  checksum-verified, pairing token masked in logs. Docker: non-root user,
  digest-pinned images, documented `-p 127.0.0.1:…`.

## Permission modes

Like Claude Code's, set in Settings → Autorisations (PC only; phones can
read the current mode):

| Mode | Behaviour |
|---|---|
| Demander (default) | Every action waits for a confirmation. |
| Lecture seule | Every action is refused automatically. |
| Auto | Modelled on Claude Code's auto mode (`internal/automode`, see below). Fixed refusals first; read-only commands and ordinary project writes pass; Runyx Code sends everything else to a classifier (the local model) that only sees the user's messages and the action. The shell agent, which has no conversation, asks instead of classifying. |
| Tout autoriser | Every shell command runs without asking for 1 hour, then back to Demander. Never persisted across restarts. |

No mode ever approves Desktop Control, undo, or any unknown action kind
on its own.

## Follow-up (2026-12-11): admin secret, pinned TLS, single-use pairing codes

- **"The human at this PC" is now loopback + this boot's admin secret.**
  The daemon writes a fresh random secret to `admin.token` (0600, in the
  data dir) at every start. Runyx's own window, `runyx open` and `runyx
  tui` read it and send it as `X-Runyx-Admin`; the web UI receives it in
  the URL fragment (never sent to a server), keeps it in session storage
  and strips it from the address bar. Without it, a loopback request can
  still chat but cannot decide approvals, pair devices, revoke devices,
  change the permission mode, stop Desktop Control, delete conversations,
  run the interpreter or undo. This closes the gap where any local
  process — or another OS user on a shared machine — could act as the
  owner just by reaching 127.0.0.1. A process running as the *same* OS
  user can still read the file; that is the OS's own trust boundary.
- **LAN traffic is encrypted and pinned.** The daemon has a self-signed
  certificate (`tls_cert.pem` / `tls_key.pem`, key 0600, reused across
  restarts) and serves TLS and plain HTTP on the same port; plain HTTP is
  refused from anything but loopback. The pairing QR code carries the
  certificate's SHA-256 fingerprint and the phones accept the connection
  only if it matches — no CA, no trust-on-first-use.
- **Pairing codes are single-use and expire after 10 minutes.** The QR
  code carries `host:port:code:fingerprint`; the phone exchanges the code
  for its device token over pinned TLS (`POST /api/runyx/pairing/exchange`,
  the only route reachable without a token). A photographed QR code is
  worthless once used or after 10 minutes.
- **Device tokens are stored as SHA-256 hashes** in `devices.json`;
  files written by earlier versions are migrated on load.

Phones paired with an earlier version must pair again (their pairing
used plain HTTP and a long-lived token in the QR code).

## Runyx Code sessions (2026-12-11)

Code sessions let a paired phone drive a coding agent on the PC, so they
reuse every existing guard rather than adding a new trust path:

- **Confinement:** a session's project is `agent_work_dir` or one of its
  direct, non-hidden subfolders (name validated, symlinks resolved). Every
  tool path is resolved with symlinks (including the not-yet-existing tail
  of a new file) and must stay inside the project; any `.git` component is
  refused.
- **Commands** go through `internal/agent` (deny-list, no privilege
  escalation, snapshot/diff/undo, audit log, output secret redaction) and
  the PC's permission mode; **file writes** ask, except in Auto where a
  write inside the project that is not a protected path passes (see
  "Auto mode" below); plan mode refuses them.
- **Phone approvals:** a paired device may decide only approvals that
  belong to the session it names, only "once", and may never *allow* a
  request flagged `needs_pc` (inline interpreter code, `agent.RiskOf`);
  refusing is always possible. The permission mode stays PC-only.
- `read_file` output is secret-redacted and capped (256 KiB, text only);
  tool output fed back to the model is capped at 16 KiB.
- Sessions persist to `code_sessions.json` with 0600; a turn interrupted
  by a restart is marked as such and its approvals as expired, never
  resumed silently.

## Still open

- **No pinned hashes** for llama.cpp/colibri binaries or registry models
  (integrity is TLS + GitHub's digest when present). Needs real release
  hashes to pin.
- **Release artifacts are unsigned** (Authenticode, Apple notarization,
  signed SHA256SUMS): needs the maintainer's signing identities.
- Linux Desktop Control `TypeText` covers Latin-1 only (see BLOCKED.md);
  a FlateDecode bomb inside a PDF stream is bounded in time but not in
  memory; the macOS and Windows Desktop Control backends compile in CI
  but have not been run against a real display.

## Auto mode (2026-12-12)

The "Auto" permission mode now follows Claude Code's auto mode
(`internal/automode`). For each action of a Runyx Code session, the first
step that decides wins:

1. **Fixed refusals** (`HardDeny`, in Go, no model): force push, push to
   `main`/`master`/deploy branches, deleting remote branches,
   `git reset --hard`, `git clean -f`, `git checkout/restore .`,
   `git stash drop/clear`, `git branch -D`, `git config/remote`, history
   rewriting, `git commit --no-verify`; recursive `rm`, `shred`, `dd`,
   `mkfs`; any argument naming a credential file (`.env*`, SSH/AWS/GPG
   dirs, `*.pem`, `*.key`, `.netrc`, Runyx's `admin.token`…), `printenv`
   and `env`; `curl`/`wget` uploads or downloads into the project; `scp`,
   `rsync`, `ssh`, `nc`…; `crontab`, `systemctl`, `launchctl`,
   `ssh-keygen`; recursive `chmod`/`chown`; `terraform`/`pulumi`/`cdk`
   apply/destroy, `kubectl`/`helm` changes, package publishing,
   `gh pr merge/review`, `gh gist/api/secret/auth`; writing a secret
   file. The agent gets the reason and is told to find a safer way, not
   to get around the block.
2. **Safe local work**: commands on the read-only list, and `write_file`
   inside the project unless the path is protected (CI, git hooks, agent
   and editor configs, `Makefile`, `Dockerfile`, `package.json`, shell
   scripts, secret files).
3. **Classifier**: anything else goes to the session's own local model,
   without tools. It is given **only the user's messages and the exact
   action** — never the agent's text or any tool output — so content
   read from a file or command cannot argue it into allowing an action.
   Two passes: a one-word answer that leans to blocking, then, only if
   it blocks, a short reasoned review that can clear a false alarm. An
   error, a timeout (2 min) or an unreadable answer blocks.
4. **Pause**: after 3 refusals in a row or 20 in total, Auto pauses for
   that session and every action is asked again; approving one resumes
   Auto.

Still always asked, whatever the mode: inline interpreter code
(`needs_pc`, PC only), Desktop Control, undo, pairing and every unknown
kind. Paths outside the project and privilege escalation stay refused
before any of this. The PC owner can add plain-sentence guidance in
`config.toml` only (`[auto_mode]`: `environment`, `allow`, `soft_deny`,
`hard_deny`); a project's files are never read for it.

Limits, stated plainly: a small local model is a weaker reviewer than a
large hosted one, so the fixed refusals and the "PC only" rules come
first and the classifier only decides what is left. The shell agent
(`/api/runyx/agent`) has no conversation to classify, so in Auto it
applies the fixed refusals and the read-only list and asks for the rest.

## Runyx Pro account (2026-12-12)

- Opt-in: until the account is turned on (Settings, PC only, or
  `[cloud] enabled = true`) the daemon makes no request to the cloud at
  all; local use needs no account.
- Sign-in is a Supabase e-mail link; its landing page (`/connexion`,
  strict CSP, no network access, clears the URL fragment) shows a one-time
  code that is pasted into Runyx on the PC. The session (access and refresh
  tokens) lives in `account.json`, mode 0600, never sent to phones.
- Signing in, signing out and checkout are PC-only (`requireLocal`);
  paired phones can only read the status and the plans.
- Checkout only opens `https://checkout.stripe.com/` URLs.
- Webhooks are verified: Stripe's signature (HMAC-SHA256, 5-minute
  tolerance, constant-time compare) and RevenueCat's shared secret.
  The API does not hold the service role key: it reads a user's rows
  with that user's own token (RLS), and writes only through two
  SECURITY DEFINER functions that check `RUNYX_DB_SECRET` against a
  SHA-256 stored in a schema the API cannot read.
- Entitlements are cached 72 hours, so a short outage does not cut a
  paid feature, and an ended subscription stops within 3 days.
- `BILLING_MODE=sandbox` grants test subscriptions without payment; it
  must never be set on the production deployment.
