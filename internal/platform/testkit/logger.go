package testkit

import (
	"io"
	"log/slog"
	"sync"
	"testing"
)

// newTestLogger returns a logger that writes to the test's own output, so the
// application's log appears with a failing test (or under -v) and nowhere else.
func newTestLogger(t testing.TB) *slog.Logger {
	out := &testOutput{w: t.Output()}
	// Registered before anything that logs, so it runs after everything else has
	// shut down: the testing package does not accept output from a finished test.
	t.Cleanup(out.close)
	return slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

// testOutput forwards to a test's output until the test is over, then discards.
type testOutput struct {
	mu     sync.Mutex
	w      io.Writer
	closed bool
}

func (o *testOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return len(p), nil
	}
	return o.w.Write(p)
}

func (o *testOutput) close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
}
