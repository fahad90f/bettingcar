package ratelimit

import "sync"

// ConnLimiter caps how many long-lived connections one key may hold at the same
// time in this process. The API uses it for event streams, where the cost is an open
// connection rather than a rate of requests.
type ConnLimiter struct {
	max int

	mu     sync.Mutex
	active map[string]int
}

// NewConnLimiter allows at most maxPerKey concurrent connections per key.
func NewConnLimiter(maxPerKey int) *ConnLimiter {
	return &ConnLimiter{max: maxPerKey, active: make(map[string]int)}
}

// Acquire reserves a connection slot for key. When ok is true the caller must call
// release exactly when the connection ends; calling it more than once is harmless.
// When ok is false the key is at its limit and release is nil.
func (l *ConnLimiter) Acquire(key string) (release func(), ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active[key] >= l.max {
		return nil, false
	}
	l.active[key]++
	return sync.OnceFunc(func() { l.release(key) }), true
}

// Active returns the number of connections key holds now.
func (l *ConnLimiter) Active(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.active[key]
}

func (l *ConnLimiter) release(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Idle keys are removed so the map only ever holds open connections.
	if l.active[key]--; l.active[key] <= 0 {
		delete(l.active, key)
	}
}
