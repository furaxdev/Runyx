package automode

import "sync"

// After this many refusals in a row, or in total, a session's Auto mode
// pauses and Runyx asks the human again (same thresholds as Claude Code).
const (
	MaxConsecutive = 3
	MaxTotal       = 20
)

// Breaker counts one session's Auto refusals. Safe for concurrent use.
type Breaker struct {
	mu          sync.Mutex
	consecutive int
	total       int
}

// Paused reports whether Auto is paused for this session.
func (b *Breaker) Paused() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.consecutive >= MaxConsecutive || b.total >= MaxTotal
}

// Refused records a refusal and reports whether it just paused Auto.
func (b *Breaker) Refused() (justPaused bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	was := b.consecutive >= MaxConsecutive || b.total >= MaxTotal
	b.consecutive++
	b.total++
	return !was && (b.consecutive >= MaxConsecutive || b.total >= MaxTotal)
}

// Allowed records an action Auto let through (resets the streak).
func (b *Breaker) Allowed() {
	b.mu.Lock()
	b.consecutive = 0
	b.mu.Unlock()
}

// HumanApproved resumes Auto after the human approved a prompted action.
func (b *Breaker) HumanApproved() {
	b.mu.Lock()
	b.consecutive, b.total = 0, 0
	b.mu.Unlock()
}
