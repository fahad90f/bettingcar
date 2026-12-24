package app

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// untilCancelled is a well-behaved loop: it runs until told to stop.
func untilCancelled(stopped *atomic.Int32) func(context.Context) error {
	return func(ctx context.Context) error {
		<-ctx.Done()
		stopped.Add(1)
		return nil
	}
}

func TestRunLoopsStopsWithItsContext(t *testing.T) {
	var stopped atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() {
		finished <- runLoops(ctx, []loop{
			{"first", untilCancelled(&stopped)},
			{"second", untilCancelled(&stopped)},
			// A loop that passes the cancellation on has stopped, not failed.
			{"third", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }},
		})
	}()
	expectRunning(t, finished)

	cancel()
	if err := wait(t, finished); err != nil {
		t.Errorf("runLoops after cancellation = %v, want nil", err)
	}
	if stopped.Load() != 2 {
		t.Errorf("%d of 2 loops had stopped when runLoops returned", stopped.Load())
	}
}

func TestRunLoopsStopsEverythingWhenOneFails(t *testing.T) {
	var stopped atomic.Int32
	broken := errors.New("the database went away")
	finished := make(chan error, 1)
	go func() {
		finished <- runLoops(context.Background(), []loop{
			{"the steady loop", untilCancelled(&stopped)},
			{"the closing loop", func(context.Context) error { return broken }},
		})
	}()

	err := wait(t, finished)
	if !errors.Is(err, broken) || !strings.Contains(err.Error(), "the closing loop stopped") {
		t.Errorf("runLoops = %v, want the failure, naming the loop", err)
	}
	if stopped.Load() != 1 {
		t.Error("the other loop was still running when runLoops returned")
	}
}

func TestRunLoopsTurnsAPanicIntoAFailure(t *testing.T) {
	var stopped atomic.Int32
	finished := make(chan error, 1)
	go func() {
		finished <- runLoops(context.Background(), []loop{
			{"the steady loop", untilCancelled(&stopped)},
			{"the careless loop", func(context.Context) error { panic("index out of range") }},
		})
	}()
	err := wait(t, finished)
	if err == nil || !strings.Contains(err.Error(), "the careless loop stopped: panic: index out of range") {
		t.Errorf("runLoops = %v, want the panic reported as the loop's failure", err)
	}
	if stopped.Load() != 1 {
		t.Error("the other loop was still running when runLoops returned")
	}
}

func TestRunLoopsWithNothingToRunWaitsForItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() {
		// One loop that is done at once, and otherwise nothing.
		finished <- runLoops(ctx, []loop{{"a one-off", func(context.Context) error { return nil }}})
	}()
	expectRunning(t, finished)
	cancel()
	if err := wait(t, finished); err != nil {
		t.Errorf("runLoops = %v, want nil", err)
	}
}

func expectRunning(t *testing.T, finished <-chan error) {
	t.Helper()
	select {
	case err := <-finished:
		t.Fatalf("runLoops returned %v while its context was live", err)
	case <-time.After(30 * time.Millisecond):
	}
}

func wait(t *testing.T, finished <-chan error) error {
	t.Helper()
	select {
	case err := <-finished:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("runLoops did not return")
		return nil
	}
}
