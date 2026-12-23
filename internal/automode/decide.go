package automode

import "context"

// Outcome is what Auto does with one action.
type Outcome int

const (
	// AskHuman: the usual approval prompt (Auto paused, risky inline
	// code, or no classifier available).
	AskHuman Outcome = iota
	// Allow: run it without asking.
	Allow
	// Refuse: do not run it; the reason goes back to the agent.
	Refuse
)

// Input is everything Decide looks at for one action.
type Input struct {
	Action Action
	// ReadOnly: the command is on the agent's read-only list.
	ReadOnly bool
	// Risky: the command runs inline interpreter code (agent.RiskOf);
	// those always wait for the human on the PC.
	Risky bool
	// UserMessages are the user's own messages in this session.
	UserMessages []string
	Project      string
}

// Result is Decide's answer.
type Result struct {
	Outcome Outcome
	Refusal *Refusal
	// JustPaused is set on the refusal that paused Auto for the session.
	JustPaused bool
}

// Decide runs the Auto steps for one action of a session whose Breaker
// is b. classifier may be nil (no model at hand): what would go to it is
// asked to the human instead.
func Decide(ctx context.Context, b *Breaker, classifier *Classifier, in Input) Result {
	if b.Paused() {
		return Result{Outcome: AskHuman}
	}
	refuse := func(r *Refusal) Result {
		return Result{Outcome: Refuse, Refusal: r, JustPaused: b.Refused()}
	}
	if r := HardDeny(in.Action); r != nil {
		return refuse(r)
	}
	if in.Risky {
		return Result{Outcome: AskHuman}
	}
	switch {
	case in.Action.Tool == "run_command" && in.ReadOnly,
		in.Action.Tool == "write_file" && !IsProtectedWrite(in.Action.Path):
		b.Allowed()
		return Result{Outcome: Allow}
	}
	if classifier == nil || classifier.Ask == nil {
		return Result{Outcome: AskHuman}
	}
	v := classifier.Review(ctx, in.UserMessages, in.Project, in.Action)
	if v.Allow {
		b.Allowed()
		return Result{Outcome: Allow}
	}
	return refuse(&Refusal{Category: "Relecture", Reason: v.Reason})
}
