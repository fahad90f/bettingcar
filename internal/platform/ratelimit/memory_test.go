package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock is a clock the test moves by hand.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newTestMemory(maxEntries int) (*Memory, *fakeClock) {
	clock := newFakeClock()
	return NewMemory(MemoryOptions{MaxEntries: maxEntries, Now: clock.Now}), clock
}

func allow(t *testing.T, l Limiter, p Policy, key string) Decision {
	t.Helper()
	d, err := l.Allow(context.Background(), p, key)
	if err != nil {
		t.Fatalf("Allow(%s, %q): %v", p.Name, key, err)
	}
	return d
}

var fivePerTenSeconds = Policy{Name: "test", Limit: 5, Window: 10 * time.Second}

func TestBurstThenRefusal(t *testing.T) {
	m, _ := newTestMemory(0)
	for want := 4; want >= 0; want-- {
		d := allow(t, m, fivePerTenSeconds, "203.0.113.7")
		if !d.Allowed || d.Remaining != want || d.RetryAfter != 0 {
			t.Fatalf("request within the burst: %+v, want allowed with %d remaining", d, want)
		}
	}
	d := allow(t, m, fivePerTenSeconds, "203.0.113.7")
	if d.Allowed || d.Remaining != 0 || d.RetryAfter != 2*time.Second {
		t.Errorf("sixth request: %+v, want refused with a 2s wait (one token's refill)", d)
	}
}

func TestRefill(t *testing.T) {
	m, clock := newTestMemory(0)
	for range 5 {
		allow(t, m, fivePerTenSeconds, "k")
	}

	clock.Advance(500 * time.Millisecond)
	if d := allow(t, m, fivePerTenSeconds, "k"); d.Allowed || d.RetryAfter != 1500*time.Millisecond {
		t.Errorf("half a second later: %+v, want refused with 1.5s left to wait", d)
	}
	// A refused request costs nothing: the wait keeps counting down.
	clock.Advance(1500 * time.Millisecond)
	if d := allow(t, m, fivePerTenSeconds, "k"); !d.Allowed || d.Remaining != 0 {
		t.Errorf("after one refill interval: %+v, want exactly one request allowed", d)
	}
	if d := allow(t, m, fivePerTenSeconds, "k"); d.Allowed {
		t.Errorf("only one token had refilled, but a second request was allowed: %+v", d)
	}

	clock.Advance(4 * time.Second)
	if d := allow(t, m, fivePerTenSeconds, "k"); !d.Allowed || d.Remaining != 1 {
		t.Errorf("after two more intervals: %+v, want allowed with one token left", d)
	}

	clock.Advance(time.Hour)
	if d := allow(t, m, fivePerTenSeconds, "k"); !d.Allowed || d.Remaining != 4 {
		t.Errorf("after a long idle period: %+v, want a full bucket, never more than the limit", d)
	}
}

func TestSteadyRateIsNeverRefused(t *testing.T) {
	m, clock := newTestMemory(0)
	for i := range 1000 {
		if d := allow(t, m, fivePerTenSeconds, "k"); !d.Allowed {
			t.Fatalf("request %d at exactly the refill rate was refused: %+v", i, d)
		}
		clock.Advance(2 * time.Second)
	}
}

func TestSustainedRateIsLimitPerWindow(t *testing.T) {
	// Hammering every 100ms from 0s to 100s inclusive, ten windows, must yield the
	// burst plus ten windows of refill and nothing more.
	m, clock := newTestMemory(0)
	allowed := 0
	for range 1001 {
		if allow(t, m, fivePerTenSeconds, "k").Allowed {
			allowed++
		}
		clock.Advance(100 * time.Millisecond)
	}
	if want := 5 + 5*10; allowed != want {
		t.Errorf("%d requests allowed over ten windows, want %d", allowed, want)
	}
}

func TestLimitThatDoesNotDivideTheWindow(t *testing.T) {
	m, clock := newTestMemory(0)
	p := Policy{Name: "sevens", Limit: 7, Window: time.Minute}
	for i := range 7 {
		if !allow(t, m, p, "k").Allowed {
			t.Fatalf("request %d of the burst refused", i+1)
		}
	}
	d := allow(t, m, p, "k")
	if d.Allowed {
		t.Fatal("eighth request allowed")
	}
	if want := time.Minute / 7; d.RetryAfter != want {
		t.Errorf("RetryAfter = %v, want %v", d.RetryAfter, want)
	}
	clock.Advance(d.RetryAfter)
	if !allow(t, m, p, "k").Allowed {
		t.Error("refused after waiting exactly RetryAfter")
	}
}

func TestKeysAndPoliciesAreIndependent(t *testing.T) {
	m, _ := newTestMemory(0)
	strict := Policy{Name: "strict", Limit: 1, Window: time.Hour}
	other := Policy{Name: "other", Limit: 1, Window: time.Hour}

	if !allow(t, m, strict, "a").Allowed || allow(t, m, strict, "a").Allowed {
		t.Fatal("limit of one not enforced")
	}
	if !allow(t, m, strict, "b").Allowed {
		t.Error("exhausting key a refused key b")
	}
	if !allow(t, m, other, "a").Allowed {
		t.Error("exhausting a key under one policy refused it under another")
	}
	// A key that happens to contain the separator must not reach another bucket.
	if !allow(t, m, Policy{Name: "strict\x00a", Limit: 1, Window: time.Hour}, "").Allowed {
		t.Error("policy name and key boundaries are ambiguous")
	}
}

func TestInvalidPolicies(t *testing.T) {
	m, _ := newTestMemory(0)
	invalid := []Policy{
		{},
		{Name: "no limit", Window: time.Second},
		{Name: "no window", Limit: 1},
		{Name: "negative limit", Limit: -1, Window: time.Second},
		{Name: "negative window", Limit: 1, Window: -time.Second},
		{Limit: 1, Window: time.Second},
	}
	for _, p := range invalid {
		if _, err := m.Allow(context.Background(), p, "k"); !errors.Is(err, ErrInvalidPolicy) {
			t.Errorf("Allow(%+v): error = %v, want ErrInvalidPolicy", p, err)
		}
	}
}

func TestMemoryIsBounded(t *testing.T) {
	m, _ := newTestMemory(100)
	p := Policy{Name: "p", Limit: 1, Window: time.Hour}
	for i := range 5000 {
		allow(t, m, p, fmt.Sprintf("client-%d", i))
		if n := m.Len(); n > 100 {
			t.Fatalf("limiter holds %d buckets after %d keys, want at most 100", n, i+1)
		}
	}
	if n := m.Len(); n != 100 {
		t.Errorf("limiter holds %d buckets, want it full at 100", n)
	}
}

func TestExpiredBucketsAreSwept(t *testing.T) {
	m, clock := newTestMemory(1000)
	for i := range 500 {
		allow(t, m, fivePerTenSeconds, fmt.Sprintf("client-%d", i))
	}
	if n := m.Len(); n != 500 {
		t.Fatalf("limiter holds %d buckets, want 500", n)
	}
	// Every bucket has refilled; the next new key triggers the periodic sweep.
	clock.Advance(2 * time.Minute)
	allow(t, m, fivePerTenSeconds, "newcomer")
	if n := m.Len(); n != 1 {
		t.Errorf("limiter holds %d buckets after they all expired, want only the newcomer", n)
	}
}

func TestSweepKeepsBucketsThatStillOweTime(t *testing.T) {
	m, clock := newTestMemory(1000)
	slow := Policy{Name: "slow", Limit: 1, Window: time.Hour}
	allow(t, m, slow, "still-limited")
	allow(t, m, fivePerTenSeconds, "long-refilled")

	clock.Advance(2 * time.Minute)
	allow(t, m, fivePerTenSeconds, "newcomer")

	if d := allow(t, m, slow, "still-limited"); d.Allowed {
		t.Error("the sweep dropped a bucket that was still limited, resetting its limit")
	}
	if n := m.Len(); n != 2 {
		t.Errorf("limiter holds %d buckets, want the limited one and the newcomer", n)
	}
}

func TestFloodingDoesNotResetAKeyThatKeepsTrying(t *testing.T) {
	m, _ := newTestMemory(50)
	strict := Policy{Name: "auth_account", Limit: 3, Window: time.Hour}
	for range 3 {
		allow(t, m, strict, "victim@example.com")
	}
	// An attacker alternates guesses against the victim with requests for
	// throwaway keys, hoping to push the victim's bucket out of the limiter.
	for i := range 5000 {
		allow(t, m, strict, fmt.Sprintf("throwaway-%d", i))
		if i%40 == 0 {
			if d := allow(t, m, strict, "victim@example.com"); d.Allowed {
				t.Fatalf("after %d throwaway keys the victim's limit was reset", i+1)
			}
		}
	}
}

func TestMemoryIsSafeForConcurrentUse(t *testing.T) {
	m, _ := newTestMemory(0)
	p := Policy{Name: "concurrent", Limit: 100, Window: time.Hour}

	var allowed atomic.Int64
	var wg sync.WaitGroup
	for g := range 50 {
		wg.Go(func() {
			for i := range 200 {
				if d, _ := m.Allow(context.Background(), p, "shared"); d.Allowed {
					allowed.Add(1)
				}
				// Other keys keep the eviction list busy at the same time.
				_, _ = m.Allow(context.Background(), p, fmt.Sprintf("g%d-%d", g, i))
			}
		})
	}
	wg.Wait()
	if got := allowed.Load(); got != 100 {
		t.Errorf("%d requests allowed on the shared key, want exactly the limit of 100", got)
	}
}

func TestDefaultPolicies(t *testing.T) {
	want := []string{
		"auth_ip", "auth_account", "signup", "recovery", "verification", "upload",
		"bid", "quote", "sse_connect", "support_form", "api_default",
	}
	policies := Policies()
	if len(policies) != len(want) {
		t.Fatalf("%d default policies, want %d", len(policies), len(want))
	}
	for i, p := range policies {
		if p.Name != want[i] {
			t.Errorf("policy %d is %q, want %q", i, p.Name, want[i])
		}
		if err := p.validate(); err != nil {
			t.Errorf("%s: %v", p.Name, err)
		}
	}
	// Guessing a password must be far slower than ordinary browsing.
	if perHour(AuthAccount) >= perHour(APIDefault)/100 {
		t.Errorf("auth_account allows %v/h, api_default %v/h", perHour(AuthAccount), perHour(APIDefault))
	}
}

func perHour(p Policy) float64 {
	return float64(p.Limit) * float64(time.Hour) / float64(p.Window)
}
