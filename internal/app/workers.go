package app

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// loop is one long-running function and the name it is reported under.
type loop struct {
	name string
	run  func(ctx context.Context) error
}

// RunWorkers runs the job runner and every domain's background loops. It returns
// nil once ctx is cancelled and all of them have stopped; the job runner lets
// running jobs finish first. If one of them fails, the others are stopped and the
// failure is returned, so that the process ends and its supervisor starts a fresh
// one rather than limp on without part of its work.
func (a *App) RunWorkers(ctx context.Context) error {
	runner := &jobs.Runner{Pool: a.deps.Pool, Registry: a.deps.Jobs, Logger: a.deps.Logger}
	loops := []loop{{name: "the job runner", run: runner.Run}}
	for _, d := range a.domains.all() {
		for i, run := range d.module.Background() {
			loops = append(loops, loop{name: fmt.Sprintf("%s background loop %d", d.name, i+1), run: run})
		}
	}
	return runLoops(ctx, loops)
}

// RunLiveFeeds runs the loops that keep this process's event streams current
// (platform.LiveFeeder). Every process that serves Handler must run it. It returns
// like RunWorkers: nil after ctx is cancelled, or the first failure.
func (a *App) RunLiveFeeds(ctx context.Context) error {
	var loops []loop
	for _, d := range a.domains.all() {
		feeder, ok := d.module.(platform.LiveFeeder)
		if !ok {
			continue
		}
		for i, run := range feeder.LiveFeeds() {
			loops = append(loops, loop{name: fmt.Sprintf("%s live feed %d", d.name, i+1), run: run})
		}
	}
	return runLoops(ctx, loops)
}

// runLoops runs the loops until ctx is cancelled and each has returned. The first
// loop to fail cancels the rest, and its error is the result.
func runLoops(ctx context.Context, loops []loop) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		running sync.WaitGroup
		once    sync.Once
		failure error
	)
	for _, l := range loops {
		running.Go(func() {
			err := runLoop(ctx, l)
			// A loop that reports the cancellation it was asked to honour has
			// simply stopped.
			if err == nil || (ctx.Err() != nil && errors.Is(err, context.Canceled)) {
				return
			}
			once.Do(func() {
				failure = fmt.Errorf("app: %s stopped: %w", l.name, err)
				cancel()
			})
		})
	}
	running.Wait()
	if failure != nil {
		return failure
	}
	// With nothing left running there is still nothing to report until the caller
	// decides to stop.
	<-ctx.Done()
	return nil
}

// runLoop turns a panic in a loop into an error, so that the process can shut down
// in order instead of dying with its connections open.
func runLoop(ctx context.Context, l loop) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return l.run(ctx)
}
