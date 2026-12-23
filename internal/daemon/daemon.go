// Package daemon wires config, the model store, hardware detection and the
// backend process manager together behind an HTTP server exposing the
// Ollama- and OpenAI-compatible APIs (see internal/api).
package daemon

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/furaxdev/runyx/internal/account"
	"github.com/furaxdev/runyx/internal/agent"
	"github.com/furaxdev/runyx/internal/approval"
	"github.com/furaxdev/runyx/internal/automation"
	"github.com/furaxdev/runyx/internal/automode"
	"github.com/furaxdev/runyx/internal/backend"
	"github.com/furaxdev/runyx/internal/codesession"
	"github.com/furaxdev/runyx/internal/colibri"
	"github.com/furaxdev/runyx/internal/config"
	"github.com/furaxdev/runyx/internal/desktopcontrol"
	"github.com/furaxdev/runyx/internal/history"
	"github.com/furaxdev/runyx/internal/hwdetect"
	"github.com/furaxdev/runyx/internal/interpreter"
	"github.com/furaxdev/runyx/internal/modelstore"
	"github.com/furaxdev/runyx/internal/plugin"
	"github.com/furaxdev/runyx/internal/remote"
	"github.com/furaxdev/runyx/internal/routines"
	"github.com/furaxdev/runyx/internal/update"
	"github.com/furaxdev/runyx/internal/version"
	"github.com/furaxdev/runyx/internal/vision"
	"github.com/furaxdev/runyx/internal/voice"
)

// Daemon holds everything the HTTP API needs to serve requests.
type Daemon struct {
	Config  config.Config
	HW      hwdetect.Info
	Store   *modelstore.Store
	Manager *backend.Manager
	Auth    *TokenStore

	// TLSCert is the daemon's self-signed certificate for LAN clients,
	// which pin TLSFingerprint (carried in the pairing QR code).
	TLSCert        tls.Certificate
	TLSFingerprint string
	History        *history.Store

	// Routines persists item 13's scheduled automation (a saved prompt
	// run on a cron schedule against a model) across restarts; the
	// Scheduler itself is in-memory only, so NewHTTPServer re-schedules
	// every enabled routine from here each time the daemon starts.
	Routines *routines.Store

	// Code holds Runyx Code sessions (nil when agent_work_dir is unset).
	// Its Chat func is wired in NewHTTPServer, where the API server lives.
	Code *codesession.Manager

	// Transcriber and Vision are optional: nil when whisper.cpp / OCR
	// aren't available, in which case the corresponding API endpoints
	// degrade to a clear error instead of being wired up at all.
	Transcriber *voice.Transcriber
	Vision      *vision.Bridge

	// Agent and Interpreter are nil unless Config.AgentWorkDir /
	// InterpreterWorkDir are explicitly set — both are "off by
	// default, explicit opt-in" per §7.
	Agent       *agent.Agent
	Interpreter *interpreter.Interpreter

	// Approvals is the pending-approval queue every irreversible
	// action (shell commands today; Runyx Code's file/GitHub tools
	// later) blocks on until a human decides, from whichever client
	// is attached. Always set, even with Agent nil, so the HTTP API
	// never 500s on it; Agent.Approve is only wired to it when the
	// shell agent itself is enabled.
	Approvals *approval.Queue

	// Modes is the PC owner's permission mode (ask / plan / auto /
	// bypass), consulted before anything reaches Approvals.
	Modes *approval.ModeStore
	// Account is the optional Runyx cloud account ([cloud] in config.toml).
	Account *account.Manager

	// Desktop is "Desktop Control": full screen/mouse/keyboard control
	// from a paired device, gated by the same Approvals queue above.
	// Always set (never nil), so the HTTP API never 500s on it; its
	// underlying Controller is nil on a platform/build with no real
	// capture/input backend (see internal/desktopcontrol's
	// controller_*.go files), in which case every actual
	// screenshot/input call fails with a clear error instead of the
	// manager itself being unavailable.
	Desktop *desktopcontrol.Manager

	// Synthesizer is nil unless Piper is found on PATH.
	Synthesizer *voice.Synthesizer

	// Remote holds any configured remote-API fallback providers (item
	// 28); empty unless the user added one in config.toml. Never used
	// automatically — see internal/remote's package doc.
	Remote *remote.Router

	// Plugins and Scheduler back items 12/13. Both start empty: no
	// plugin or scheduled task runs unless explicitly added.
	Plugins   *plugin.Manager
	Scheduler *automation.Scheduler

	// UpdateChecker periodically checks GitHub for a newer release in
	// the background (item 30) and caches the result for the HTTP API
	// to serve instantly. It only ever checks and reports -- never
	// downloads or applies anything, same as `runyx update` -- see
	// docs/DECISIONS.md for why automatic apply stays refused until a
	// real release signing key exists.
	UpdateChecker *update.Checker

	stopEviction context.CancelFunc
}

// New constructs a Daemon from config, ensuring directories exist and the
// llama-server backend binary is resolved. backendBinary is the path
// returned by backend.Fetcher.Ensure (resolved by the caller so New stays
// synchronous and testable without network access).
func New(cfg config.Config, backendBinary string) (*Daemon, error) {
	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	store, err := modelstore.New(cfg.ModelsDir)
	if err != nil {
		return nil, err
	}
	auth, err := NewTokenStore(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	tlsCert, tlsFingerprint, err := loadOrCreateCert(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("TLS certificate: %w", err)
	}
	hw := hwdetect.Detect()
	mgr := backend.NewManager(backendBinary, time.Duration(cfg.IdleUnloadSeconds)*time.Second, cfg.VRAMBudgetMB)

	hist, err := history.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}

	routinesStore, err := routines.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}

	d := &Daemon{
		Config:  cfg,
		HW:      hw,
		Store:   store,
		Manager: mgr,
		Auth:    auth,

		TLSCert:        tlsCert,
		TLSFingerprint: tlsFingerprint,
		History:        hist,
		Routines:       routinesStore,
	}

	if vision.Available() {
		d.Vision = &vision.Bridge{OCR: vision.OCR{Languages: "fra+eng"}, CachePath: cfg.DataDir + "/vision_cache.json"}
	}
	if whisperBin, err := exec.LookPath("whisper-cli"); err == nil {
		d.Transcriber = &voice.Transcriber{BinaryPath: whisperBin}
	}
	if piperBin, err := exec.LookPath("piper"); err == nil {
		d.Synthesizer = &voice.Synthesizer{BinaryPath: piperBin}
	}
	if cfg.GPUSaverEnabled {
		// Only ever resolve an already-cached colibri install here --
		// never fetch over the network from inside daemon startup; see
		// colibri.Fetcher.CachedLauncher's own doc comment for why.
		// Nothing found just means GPU Saver stays recommended-but-
		// unavailable until `runyx gpu-saver import` fetches it.
		fetcher := colibri.NewFetcher(filepath.Join(cfg.BackendsDir, "colibri"))
		if launcherPath, ok := fetcher.CachedLauncher(hw); ok {
			if pythonPath, err := colibri.FindPython(); err == nil {
				mgr.ColibriPython = pythonPath
				mgr.ColibriLauncher = launcherPath
			}
		}
	}
	d.Remote = &remote.Router{Providers: map[string]remote.Provider{}}
	d.Plugins = plugin.NewManager()
	d.Scheduler = automation.NewScheduler()
	d.UpdateChecker = update.NewChecker(version.Version)
	d.UpdateChecker.Disabled = !cfg.UpdateCheck

	d.Approvals = approval.NewQueue()
	modes, err := approval.OpenModeStore(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	d.Modes = modes
	if acct, err := account.Open(cfg.Cloud, cfg.DataDir); err != nil {
		log.Printf("runyx: cloud account unavailable: %v", err)
	} else {
		d.Account = acct
	}
	desktopCtrl, err := desktopcontrol.NewController()
	if err != nil {
		// No real backend for this platform/session (e.g. Linux with
		// no $DISPLAY) -- log.Printf, not a fatal New() error: every
		// other daemon feature still works, and Desktop/Apply/
		// Screenshot just fail with that same error once a session is
		// requested, same as Transcriber/Vision/Synthesizer degrading
		// above.
		log.Printf("runyx: desktop control has no backend on this platform/session: %v", err)
	}
	d.Desktop = desktopcontrol.NewManager(desktopCtrl, d.Approvals)
	d.Desktop.Modes = d.Modes
	if cfg.AgentWorkDir != "" {
		d.Agent = agent.New(agent.Policy{WorkDir: cfg.AgentWorkDir}, approvalAdapter(d.Approvals, d.Modes))
		d.Agent.AuditLogDir = cfg.DataDir
		code, err := codesession.Open(cfg.AgentWorkDir, cfg.DataDir, nil, d.Approvals, d.Modes)
		if code != nil {
			code.AutoRules = cfg.AutoMode
		}
		if err != nil {
			log.Printf("runyx: Runyx Code sessions disabled: %v", err)
		} else {
			d.Code = code
		}
	}
	if cfg.InterpreterWorkDir != "" {
		d.Interpreter = &interpreter.Interpreter{WorkDir: cfg.InterpreterWorkDir}
	}

	return d, nil
}

// approvalAdapter bridges internal/agent's ApprovalFunc to the
// generic internal/approval queue: it submits a Request describing
// the exact command, blocks until a human resolves it (or it expires,
// or ctx is cancelled), and translates the result back to
// agent.ApprovalScope. Scope is always "once" here (never "session"
// or "always") because the approval queue has no notion of "this
// reason, for the rest of the process" — agent.Agent itself already
// remembers those on top of whatever this returns.
func approvalAdapter(q *approval.Queue, modes *approval.ModeStore) agent.ApprovalFunc {
	return func(ctx context.Context, req agent.Request) (bool, agent.ApprovalScope) {
		// Auto's fixed refusals apply to the shell agent too; it has no
		// conversation for a classifier to read, so whatever Auto would
		// send to one is asked to the human instead.
		if modes.Get().Mode == approval.ModeAuto {
			if r := automode.HardDeny(automode.Action{Tool: "run_command", Command: req.Command, Args: req.Args}); r != nil {
				log.Printf("runyx: Auto mode refused command %q (%s: %s)", req.Command, r.Category, r.Reason)
				return false, agent.ApprovalDenied
			}
		}
		if allow, decided := modes.Policy("command", agent.IsReadOnly(req.Command, req.Args)); decided {
			log.Printf("runyx: permission mode %q %s command %q without asking", modes.Get().Mode, map[bool]string{true: "allowed", false: "refused"}[allow], req.Command)
			if allow {
				return true, agent.ApprovalOnce
			}
			return false, agent.ApprovalDenied
		}
		// Quoted so spaces, newlines and invisible/bidi characters can't
		// blur argument boundaries or forge extra lines in the prompt.
		args := make([]string, len(req.Args))
		for i, a := range req.Args {
			args[i] = strconv.Quote(a)
		}
		detail := fmt.Sprintf("command: %s\nargs: [%s]\nworkdir: %s\nreason: %s",
			strconv.Quote(req.Command), strings.Join(args, ", "),
			strconv.Quote(req.WorkDir), strconv.Quote(req.Reason))
		if req.Risky {
			detail = "RISK: " + strconv.Quote(req.RiskReason) + "\n" + detail
		}
		areq := approval.NewRequest("command", req.String(), detail)
		decision, err := q.Submit(ctx, areq)
		if err != nil || !decision.Allow {
			return false, agent.ApprovalDenied
		}
		return true, agent.ApprovalOnce
	}
}

// StartEvictionLoop begins periodically evicting idle models until ctx is
// cancelled or Stop is called. Also starts the background update
// checker (item 30) on the same lifecycle -- both are "run until
// Shutdown" background loops with nothing OS-request-specific about
// them, so they share this entry point rather than each needing their
// own Start call threaded through Serve.
func (d *Daemon) StartEvictionLoop(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	d.stopEviction = cancel
	d.Scheduler.Start()
	d.Account.Start(ctx)
	if !d.UpdateChecker.Disabled {
		d.UpdateChecker.Start(ctx)
	}
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if evicted := d.Manager.EvictIdle(); len(evicted) > 0 {
					log.Printf("runyx: evicted idle models: %v", evicted)
				}
			}
		}
	}()
}

// Shutdown stops the eviction loop, every running model backend, and
// closes the history database.
func (d *Daemon) Shutdown() {
	if d.stopEviction != nil {
		d.stopEviction()
	}
	d.UpdateChecker.Stop()
	d.Scheduler.Stop()
	d.Plugins.StopAll()
	d.Manager.StopAll()
	if d.History != nil {
		d.History.Close()
	}
	if d.Routines != nil {
		d.Routines.Close()
	}
}
