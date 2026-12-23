package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Policy is a token bucket: up to Limit requests at once, refilled evenly at Limit
// per Window. Name identifies the bucket family; the same key under two policies is
// counted separately.
type Policy struct {
	Name   string
	Limit  int
	Window time.Duration
}

// Decision is the outcome of one request against a policy.
type Decision struct {
	Allowed bool
	// Remaining is how many more requests would be allowed immediately.
	Remaining int
	// RetryAfter is how long to wait before the next request can succeed. It is
	// zero when Allowed.
	RetryAfter time.Duration
}

// Limiter applies a policy to a key. Implementations are safe for concurrent use.
type Limiter interface {
	Allow(ctx context.Context, policy Policy, key string) (Decision, error)
}

// ErrInvalidPolicy is returned for a policy without a name, limit or window.
var ErrInvalidPolicy = errors.New("ratelimit: policy needs a name, a positive limit and a positive window")

func (p Policy) validate() error {
	if p.Name == "" || p.Limit < 1 || p.Window <= 0 {
		return fmt.Errorf("%w (got %+v)", ErrInvalidPolicy, p)
	}
	return nil
}

// interval is the time one token takes to refill.
func (p Policy) interval() time.Duration {
	return max(p.Window/time.Duration(p.Limit), 1)
}

// take applies one request to a bucket using the generic cell rate algorithm. The
// whole state of a bucket is tat, its theoretical arrival time: the moment the bucket
// will be full again. A request is allowed when adding one token's interval to tat
// keeps it within one full bucket (limit × interval) of now.
func (p Policy) take(tat, now time.Time) (next time.Time, d Decision) {
	interval := p.interval()
	burst := interval * time.Duration(p.Limit)
	if tat.Before(now) {
		tat = now
	}
	next = tat.Add(interval)
	if allowAt := next.Add(-burst); allowAt.After(now) {
		return tat, Decision{RetryAfter: allowAt.Sub(now)}
	}
	return next, Decision{Allowed: true, Remaining: int((burst - next.Sub(now)) / interval)}
}
