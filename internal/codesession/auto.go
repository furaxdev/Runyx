package codesession

import (
	"context"
	"fmt"
	"log"

	"github.com/furaxdev/runyx/internal/approval"
	"github.com/furaxdev/runyx/internal/automode"
)

type autoAllowedKey struct{}

// withAutoAllowed marks a command Auto already let through, so the
// agent's approver does not ask again.
func withAutoAllowed(ctx context.Context) context.Context {
	return context.WithValue(ctx, autoAllowedKey{}, true)
}

func autoAllowed(ctx context.Context) bool {
	v, _ := ctx.Value(autoAllowedKey{}).(bool)
	return v
}

// autoOn reports whether the PC's permission mode is Auto right now.
func (m *Manager) autoOn() bool {
	return m.Modes != nil && m.Modes.Get().Mode == approval.ModeAuto
}

func (m *Manager) breaker(id string) *automode.Breaker {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.breakers[id]
	if !ok {
		b = &automode.Breaker{}
		m.breakers[id] = b
	}
	return b
}

// userMessages returns what the user wrote in session id, and nothing
// else: the classifier must never read the agent's words or tool output.
func (m *Manager) userMessages(id string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return nil
	}
	var out []string
	for _, msg := range s.History {
		if msg.Role == "user" {
			out = append(out, msg.Content)
		}
	}
	if len(out) > 20 {
		out = out[len(out)-20:]
	}
	return out
}

// classifier asks the session's own local model, without tools.
func (m *Manager) classifier(model string) *automode.Classifier {
	if m.Chat == nil {
		return nil
	}
	return &automode.Classifier{
		Rules: m.AutoRules,
		Ask: func(ctx context.Context, system, user string, maxTokens int) (string, error) {
			reply, err := m.Chat(WithMaxTokens(ctx, maxTokens), model, []Message{{Role: "system", Content: system}, {Role: "user", Content: user}}, nil)
			return reply.Content, err
		},
	}
}

// autoDecide runs Auto's steps for one action and shows refusals in the
// session's transcript.
func (m *Manager) autoDecide(ctx context.Context, id, dir, model string, in automode.Input) automode.Result {
	in.UserMessages = m.userMessages(id)
	in.Project = dir
	res := automode.Decide(ctx, m.breaker(id), m.classifier(model), in)
	if res.Outcome == automode.Refuse {
		log.Printf("runyx: Auto mode refused %s in code session %s (%s: %s)", in.Action.Describe(), id, res.Refusal.Category, res.Refusal.Reason)
	}
	if res.Outcome == automode.Refuse {
		m.emit(id, Event{Kind: KindTool, Tool: in.Action.Tool, Text: fmt.Sprintf("Bloqué par le mode Auto (%s) : %s — %s", res.Refusal.Category, in.Action.Describe(), res.Refusal.Reason)})
		if res.JustPaused {
			m.emit(id, Event{Kind: KindTool, Text: fmt.Sprintf("Mode Auto en pause pour cette session (%d refus d'affilée ou %d au total) : Runyx te redemande avant chaque action. Valider une demande le relance.", automode.MaxConsecutive, automode.MaxTotal)})
		}
	}
	return res
}

func refusalError(r *automode.Refusal) error {
	return fmt.Errorf("blocked by Runyx's Auto mode [%s]: %s. Do not try to get around this block: find a safer way to do what the user asked, or explain and ask the user", r.Category, r.Reason)
}

type maxTokensKey struct{}

// WithMaxTokens asks HTTPChat to cap the answer at n tokens.
func WithMaxTokens(ctx context.Context, n int) context.Context {
	return context.WithValue(ctx, maxTokensKey{}, n)
}

func maxTokensFrom(ctx context.Context) int {
	n, _ := ctx.Value(maxTokensKey{}).(int)
	return n
}
