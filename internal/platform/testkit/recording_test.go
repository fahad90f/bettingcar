package testkit

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// recordingTB stands in for a test that is expected to fail: it records what the
// kit reports instead of failing the test that is watching. Everything else
// (Cleanup, TempDir, Output) goes to the real test.
type recordingTB struct {
	testing.TB

	mu       sync.Mutex
	failures []string
}

func (r *recordingTB) record(message string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failures = append(r.failures, message)
}

func (r *recordingTB) Helper()                           {}
func (r *recordingTB) Error(args ...any)                 { r.record(fmt.Sprint(args...)) }
func (r *recordingTB) Errorf(format string, args ...any) { r.record(fmt.Sprintf(format, args...)) }

func (r *recordingTB) Fatal(args ...any) {
	r.record(fmt.Sprint(args...))
	runtime.Goexit()
}

func (r *recordingTB) Fatalf(format string, args ...any) {
	r.record(fmt.Sprintf(format, args...))
	runtime.Goexit()
}

// failuresOf runs fn with a recording test and returns everything it reported,
// joined. Fatal ends fn, as it ends a test.
func failuresOf(t *testing.T, fn func(tb testing.TB)) string {
	t.Helper()
	recorder := &recordingTB{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(recorder)
	}()
	<-done
	return strings.Join(recorder.failures, "\n")
}

// wantFailure checks that fn failed its (recording) test with a message that
// contains every fragment.
func wantFailure(t *testing.T, fn func(tb testing.TB), fragments ...string) {
	t.Helper()
	got := failuresOf(t, fn)
	if got == "" {
		t.Fatalf("no failure was reported; want one containing %q", fragments)
	}
	for _, fragment := range fragments {
		if !strings.Contains(got, fragment) {
			t.Errorf("the failure does not mention %q:\n%s", fragment, got)
		}
	}
}
