package approval

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestSubmitBlocksUntilResolve(t *testing.T) {
	q := NewQueue()
	req := NewRequest("command", "rm -rf build/", "rm -rf build/")

	resultCh := make(chan Decision, 1)
	errCh := make(chan error, 1)
	go func() {
		d, err := q.Submit(context.Background(), req)
		resultCh <- d
		errCh <- err
	}()

	// Give Submit a moment to register before resolving.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(q.List()) == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(q.List()) != 1 {
		t.Fatal("expected the request to appear in List() before being resolved")
	}

	if err := q.Resolve(req.ID, req.Hash, Decision{Allow: true, Scope: ScopeOnce}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	d := <-resultCh
	if err := <-errCh; err != nil {
		t.Fatalf("Submit returned error: %v", err)
	}
	if !d.Allow || d.Scope != ScopeOnce {
		t.Errorf("Decision = %+v, want {Allow:true Scope:once}", d)
	}
	if len(q.List()) != 0 {
		t.Error("expected the request to be removed from List() after resolution")
	}
}

func TestResolveFailsOnHashMismatch(t *testing.T) {
	q := NewQueue()
	req := NewRequest("command", "echo hi", "echo hi")
	go q.Submit(context.Background(), req)

	time.Sleep(10 * time.Millisecond)
	err := q.Resolve(req.ID, "not-the-real-hash", Decision{Allow: true, Scope: ScopeOnce})
	if err == nil {
		t.Fatal("expected Resolve to fail when the hash does not match")
	}
}

func TestResolveFailsOnUnknownID(t *testing.T) {
	q := NewQueue()
	if err := q.Resolve("does-not-exist", "anything", Decision{Allow: true, Scope: ScopeOnce}); err == nil {
		t.Fatal("expected Resolve to fail for an unknown request id")
	}
}

func TestExpiredRequestIsDeniedNotLeftHanging(t *testing.T) {
	q := NewQueue()
	frozen := time.Now()
	q.setClock(func() time.Time { return frozen })

	req := NewRequest("command", "echo hi", "echo hi")
	// Simulate the clock advancing past the request's own expiry.
	q.setClock(func() time.Time { return frozen.Add(DefaultTTL + time.Second) })

	d, err := q.Submit(context.Background(), req)
	if err == nil {
		t.Fatal("expected Submit to report an error for an already-expired request")
	}
	if d.Allow {
		t.Error("an expired request must never resolve as allowed")
	}
}

func TestExpiredRequestIsExcludedFromList(t *testing.T) {
	q := NewQueue()
	frozen := time.Now()
	q.setClock(func() time.Time { return frozen })
	req := NewRequest("command", "echo hi", "echo hi")

	done := make(chan struct{})
	go func() {
		q.Submit(context.Background(), req)
		close(done)
	}()
	time.Sleep(10 * time.Millisecond)

	q.setClock(func() time.Time { return frozen.Add(DefaultTTL + time.Second) })

	if got := q.List(); len(got) != 0 {
		t.Errorf("List() = %v, want empty once the request is past its expiry", got)
	}
}

func TestResolveFailsAfterExpiry(t *testing.T) {
	q := NewQueue()
	frozen := time.Now()
	q.setClock(func() time.Time { return frozen })
	req := NewRequest("command", "echo hi", "echo hi")
	q.mu.Lock()
	q.pending[req.ID] = &pendingEntry{req: req, resultCh: make(chan Decision, 1)}
	q.mu.Unlock()

	q.setClock(func() time.Time { return frozen.Add(DefaultTTL + time.Second) })
	if err := q.Resolve(req.ID, req.Hash, Decision{Allow: true, Scope: ScopeOnce}); err == nil {
		t.Fatal("expected Resolve to fail for an expired request even with a correct hash")
	}
}

func TestContextCancelDeniesRatherThanHangs(t *testing.T) {
	q := NewQueue()
	req := NewRequest("command", "echo hi", "echo hi")
	ctx, cancel := context.WithCancel(context.Background())

	resultCh := make(chan Decision, 1)
	go func() {
		d, _ := q.Submit(ctx, req)
		resultCh <- d
	}()
	time.Sleep(10 * time.Millisecond)
	cancel()

	select {
	case d := <-resultCh:
		if d.Allow {
			t.Error("a cancelled wait must never resolve as allowed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Submit did not return promptly after context cancellation")
	}
}

func TestResolveOnlyOnce(t *testing.T) {
	q := NewQueue()
	req := NewRequest("command", "echo hi", "echo hi")
	go q.Submit(context.Background(), req)
	time.Sleep(10 * time.Millisecond)

	if err := q.Resolve(req.ID, req.Hash, Decision{Allow: true, Scope: ScopeOnce}); err != nil {
		t.Fatalf("first Resolve: %v", err)
	}
	// The entry is removed by Submit's own deferred cleanup shortly
	// after resolution; a second Resolve must not succeed either way.
	time.Sleep(10 * time.Millisecond)
	if err := q.Resolve(req.ID, req.Hash, Decision{Allow: true, Scope: ScopeOnce}); err == nil {
		t.Fatal("expected a second Resolve for the same request to fail")
	}
}

func TestHashOfBindsToExactContent(t *testing.T) {
	a := HashOf("command", "rm file.txt")
	b := HashOf("command", "rm file.txt ")
	if a == b {
		t.Error("HashOf must distinguish even a trailing-space difference in detail")
	}
	c := HashOf("write_file", "rm file.txt")
	if a == c {
		t.Error("HashOf must distinguish by kind too, not just detail")
	}
}

func waitPending(t *testing.T, q *Queue, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(q.List()) == n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("expected %d pending requests, got %d", n, len(q.List()))
}

func TestListIsOldestFirst(t *testing.T) {
	q := NewQueue()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	base := time.Now()
	var want []string
	for i := 0; i < 8; i++ {
		req := NewRequest("command", "x", fmt.Sprintf("cmd %d", i))
		req.CreatedAt = base.Add(time.Duration(i) * time.Second)
		want = append(want, req.ID)
		go q.Submit(ctx, req)
	}
	waitPending(t, q, 8)
	for round := 0; round < 20; round++ {
		got := q.List()
		for i := range want {
			if got[i].ID != want[i] {
				t.Fatalf("round %d: List()[%d] = %s, want %s (oldest first)", round, i, got[i].ID, want[i])
			}
		}
	}
}

func TestSubmitFailsClosedWhenQueueFull(t *testing.T) {
	q := NewQueue()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < MaxPending; i++ {
		go q.Submit(ctx, NewRequest("command", "x", fmt.Sprintf("cmd %d", i)))
	}
	waitPending(t, q, MaxPending)
	d, err := q.Submit(context.Background(), NewRequest("command", "x", "one too many"))
	if !errors.Is(err, ErrQueueFull) || d.Allow {
		t.Fatalf("Submit beyond MaxPending = (%+v, %v), want denied with ErrQueueFull", d, err)
	}
}

// A successful Resolve must always mean the submitter got that decision,
// even when the submitter's own wait ends at the same moment.
func TestResolveSuccessImpliesSubmitterAllowed(t *testing.T) {
	for i := 0; i < 300; i++ {
		q := NewQueue()
		req := NewRequest("command", "x", "x")
		ctx, cancel := context.WithCancel(context.Background())
		out := make(chan Decision, 1)
		go func() {
			d, _ := q.Submit(ctx, req)
			out <- d
		}()
		waitPending(t, q, 1)
		resErr := make(chan error, 1)
		go func() { resErr <- q.Resolve(req.ID, req.Hash, Decision{Allow: true, Scope: ScopeOnce}) }()
		cancel()
		d := <-out
		if err := <-resErr; err == nil && !d.Allow {
			t.Fatalf("iteration %d: Resolve reported success but Submit returned %+v", i, d)
		}
	}
}

func TestResolveRefusesEntryAlreadyGivenUp(t *testing.T) {
	q := NewQueue()
	req := NewRequest("command", "x", "x")
	q.pending[req.ID] = &pendingEntry{req: req, resultCh: make(chan Decision, 1), done: true}
	if err := q.Resolve(req.ID, req.Hash, Decision{Allow: true, Scope: ScopeOnce}); err == nil {
		t.Fatal("Resolve must fail for an entry its submitter already gave up on")
	}
	if len(q.List()) != 0 {
		t.Fatal("an entry already decided must not be listed")
	}
}
