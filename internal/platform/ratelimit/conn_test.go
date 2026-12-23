package ratelimit

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestConnLimiterCapsConnectionsPerKey(t *testing.T) {
	l := NewConnLimiter(2)

	first, ok1 := l.Acquire("user-1")
	second, ok2 := l.Acquire("user-1")
	if !ok1 || !ok2 {
		t.Fatal("the first two streams must be admitted")
	}
	if release, ok := l.Acquire("user-1"); ok || release != nil {
		t.Fatal("a third stream was admitted")
	}
	if _, ok := l.Acquire("user-2"); !ok {
		t.Error("one user's streams used up another user's allowance")
	}
	if got := l.Active("user-1"); got != 2 {
		t.Errorf("Active = %d, want 2", got)
	}

	first()
	third, ok := l.Acquire("user-1")
	if !ok {
		t.Fatal("a stream was refused after one had closed")
	}
	second()
	third()
	if got := l.Active("user-1"); got != 0 {
		t.Errorf("Active = %d after every stream closed, want 0", got)
	}
}

func TestConnLimiterReleaseIsIdempotent(t *testing.T) {
	l := NewConnLimiter(1)
	release, _ := l.Acquire("k")

	release()
	release() // a handler's deferred release after an explicit one
	if got := l.Active("k"); got != 0 {
		t.Fatalf("Active = %d after a double release, want 0", got)
	}
	// The double release must not have freed a slot it did not hold.
	held, ok := l.Acquire("k")
	if !ok {
		t.Fatal("refused although nothing is held")
	}
	release()
	if _, ok := l.Acquire("k"); ok {
		t.Error("releasing a closed stream again freed the slot of a live one")
	}
	held()
}

func TestConnLimiterForgetsIdleKeys(t *testing.T) {
	l := NewConnLimiter(3)
	for range 1000 {
		release, ok := l.Acquire("visitor")
		if !ok {
			t.Fatal("refused")
		}
		release()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.active) != 0 {
		t.Errorf("%d keys remembered with no open connections", len(l.active))
	}
}

func TestConnLimiterWithZeroAllowsNothing(t *testing.T) {
	if _, ok := NewConnLimiter(0).Acquire("k"); ok {
		t.Error("a limit of zero admitted a connection")
	}
}

func TestConnLimiterIsSafeForConcurrentUse(t *testing.T) {
	const limit = 5
	l := NewConnLimiter(limit)
	var open, peak, admitted atomic.Int64
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 200 {
				release, ok := l.Acquire("shared")
				if !ok {
					continue
				}
				admitted.Add(1)
				if n := open.Add(1); n > peak.Load() {
					peak.Store(n)
				}
				open.Add(-1)
				release()
			}
		})
	}
	wg.Wait()
	if peak.Load() > limit {
		t.Errorf("%d connections were open at once, limit is %d", peak.Load(), limit)
	}
	if admitted.Load() == 0 {
		t.Error("no connection was ever admitted")
	}
	if got := l.Active("shared"); got != 0 {
		t.Errorf("Active = %d after every connection closed, want 0", got)
	}
}
