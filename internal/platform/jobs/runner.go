package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	mathrand "math/rand/v2"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fahad90f/bettingcar/internal/platform/events"
)

// Defaults for Runner settings left at zero.
const (
	DefaultConcurrency     = 4
	DefaultPollInterval    = time.Second
	DefaultJobTimeout      = 2 * time.Minute
	DefaultShutdownTimeout = 20 * time.Second
)

const (
	// bookkeepingTimeout bounds the short statements that claim and settle jobs.
	bookkeepingTimeout = 10 * time.Second
	// abandonTimeout is how long Run still waits once handler contexts have been
	// cancelled, before it reports handlers that ignore cancellation.
	abandonTimeout = 5 * time.Second
	// defaultLeaderRetry is how often a worker tries to take over periodic tasks
	// it does not lead, and checks the connection that holds the ones it does.
	defaultLeaderRetry = 2 * time.Second
)

// ErrShutdownTimeout is returned by Run when handlers were still running after
// the shutdown grace period and after their contexts were cancelled. Their jobs
// stay locked and are recovered by another worker after the visibility timeout.
var ErrShutdownTimeout = errors.New("jobs: handlers did not stop when the worker shut down")

// Runner executes the jobs and periodic tasks of a Registry. Set Pool and
// Registry, adjust what should differ from the defaults, and call Run.
type Runner struct {
	// Pool is used to claim and settle jobs; its configuration is also used to
	// open the worker's dedicated LISTEN and advisory-lock connections.
	Pool *pgxpool.Pool
	// Registry holds the handlers and periodic tasks. Only kinds registered in
	// it are claimed, so jobs of other kinds wait for a worker that knows them.
	Registry *Registry
	// Concurrency is the number of jobs run at the same time
	// (DefaultConcurrency when zero).
	Concurrency int
	// PollInterval is how often an idle worker looks for work when no
	// notification wakes it earlier (DefaultPollInterval when zero).
	PollInterval time.Duration
	// WorkerID is recorded in jobs.locked_by. It must differ between worker
	// processes; the default combines host name, process id and a random suffix.
	WorkerID string
	// JobTimeout limits one execution of a handler or periodic task
	// (DefaultJobTimeout when zero).
	JobTimeout time.Duration

	// VisibilityTimeout is how long a job may stay "running" before any worker
	// assumes its owner died and makes it available again. It must exceed
	// JobTimeout; the default is JobTimeout plus one minute.
	VisibilityTimeout time.Duration
	// ShutdownTimeout is how long running handlers may finish after Run's
	// context is cancelled before their own contexts are cancelled too
	// (DefaultShutdownTimeout when zero).
	ShutdownTimeout time.Duration
	// Backoff returns the delay before retrying after the given failed attempt
	// (1 for the first). DefaultBackoff when nil.
	Backoff func(attempt int) time.Duration
	// Logger receives job outcomes; slog.Default when nil. Payloads are never
	// logged.
	Logger *slog.Logger

	// Shortened by tests; see defaultLeaderRetry and abandonTimeout.
	leaderRetry  time.Duration
	abandonAfter time.Duration
}

// DefaultBackoff waits 10s, 20s, 40s and so on up to 15 minutes, each delay
// shortened at random by up to a quarter so that jobs which failed together do
// not all retry together.
func DefaultBackoff(attempt int) time.Duration {
	const (
		base    = 10 * time.Second
		ceiling = 15 * time.Minute
	)
	delay := ceiling
	if shift := max(attempt, 1) - 1; shift < 16 {
		delay = min(base<<shift, ceiling)
	}
	return delay - mathrand.N(delay/4+1)
}

// Run works until ctx is cancelled, then shuts down gracefully: it stops
// claiming, lets running handlers finish for up to ShutdownTimeout, cancels the
// contexts of those still running and releases their jobs for another worker.
//
// It returns nil after a clean shutdown, ErrShutdownTimeout when handlers
// ignored cancellation, and an error straight away when the Runner is unusable.
func (r *Runner) Run(ctx context.Context) error {
	w, err := r.newWorker(ctx)
	if err != nil {
		return err
	}
	defer w.stopJobs()

	var helpers sync.WaitGroup
	if len(w.kinds) > 0 {
		helpers.Go(func() { w.listen(ctx) })
		helpers.Go(func() { w.rescueLoop(ctx) })
	}
	if len(w.periodic) > 0 {
		helpers.Go(func() { w.lead(ctx) })
	}

	if len(w.kinds) > 0 {
		w.dispatch(ctx)
	} else {
		<-ctx.Done()
	}
	err = w.drain()
	helpers.Wait()
	return err
}

// worker is the state of one Run call: the Runner's settings with defaults
// applied, plus what the goroutines share.
type worker struct {
	pool *pgxpool.Pool
	log  *slog.Logger
	id   string

	handlers map[string]Handler
	kinds    []string
	periodic []periodicTask

	concurrency  int
	poll         time.Duration
	jobTimeout   time.Duration
	visibility   time.Duration
	shutdown     time.Duration
	abandonAfter time.Duration
	leaderRetry  time.Duration
	backoff      func(int) time.Duration

	wake     chan struct{} // capacity 1: a pending wake-up is enough
	slots    chan struct{} // semaphore of running jobs
	inflight sync.WaitGroup

	// jobsCtx is the parent of every handler context. It outlives Run's context
	// by the shutdown grace period.
	jobsCtx  context.Context
	stopJobs context.CancelFunc
}

func (r *Runner) newWorker(ctx context.Context) (*worker, error) {
	if r.Pool == nil {
		return nil, errors.New("jobs: Runner needs a Pool")
	}
	if r.Registry == nil {
		return nil, errors.New("jobs: Runner needs a Registry")
	}
	handlers, periodic := r.Registry.snapshot()
	if len(handlers) == 0 && len(periodic) == 0 {
		return nil, errors.New("jobs: nothing is registered, so the worker would have nothing to do")
	}

	w := &worker{
		pool:         r.Pool,
		log:          r.Logger,
		id:           r.WorkerID,
		handlers:     handlers,
		kinds:        slices.Sorted(maps.Keys(handlers)),
		periodic:     periodic,
		concurrency:  positiveOr(r.Concurrency, DefaultConcurrency),
		poll:         positiveOr(r.PollInterval, DefaultPollInterval),
		jobTimeout:   positiveOr(r.JobTimeout, DefaultJobTimeout),
		shutdown:     positiveOr(r.ShutdownTimeout, DefaultShutdownTimeout),
		abandonAfter: positiveOr(r.abandonAfter, abandonTimeout),
		leaderRetry:  positiveOr(r.leaderRetry, defaultLeaderRetry),
		backoff:      r.Backoff,
		wake:         make(chan struct{}, 1),
	}
	w.visibility = positiveOr(r.VisibilityTimeout, w.jobTimeout+time.Minute)
	if w.visibility <= w.jobTimeout {
		return nil, fmt.Errorf("jobs: VisibilityTimeout (%s) must exceed JobTimeout (%s), or running jobs would be handed to a second worker",
			w.visibility, w.jobTimeout)
	}
	if w.log == nil {
		w.log = slog.Default()
	}
	if w.id == "" {
		w.id = defaultWorkerID()
	}
	if w.backoff == nil {
		w.backoff = DefaultBackoff
	}
	w.log = w.log.With("worker", w.id)
	w.slots = make(chan struct{}, w.concurrency)
	w.jobsCtx, w.stopJobs = context.WithCancel(context.WithoutCancel(ctx))
	return w, nil
}

// dispatch claims as many jobs as there are free slots and starts them. It
// polls, and wakes early when signalled.
func (w *worker) dispatch(ctx context.Context) {
	idle := time.NewTimer(w.poll)
	defer idle.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case w.slots <- struct{}{}:
		}
		free := 1
		for more := true; more && free < w.concurrency; {
			select {
			case w.slots <- struct{}{}:
				free++
			default:
				more = false
			}
		}

		var claimed []Job
		var err error
		if ctx.Err() == nil {
			claimed, err = w.claim(ctx, free)
		}
		for range free - len(claimed) {
			<-w.slots
		}
		for _, job := range claimed {
			w.start(job)
		}
		if err != nil {
			w.log.Error("claiming jobs failed", "error", err)
		} else if len(claimed) == free {
			// Every slot was filled, so more work may be waiting: claim again as
			// soon as a slot frees up.
			continue
		}

		idle.Reset(w.poll)
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		case <-idle.C:
		}
	}
}

func (w *worker) start(job Job) {
	w.inflight.Go(func() {
		defer func() { <-w.slots }()
		w.execute(job)
	})
}

// signal wakes the dispatcher without ever blocking the caller.
func (w *worker) signal() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// listen wakes the dispatcher when a job this worker can run becomes ready. It
// is an optimisation only: without the connection the worker still polls.
func (w *worker) listen(ctx context.Context) {
	listener := events.PGListener{
		ConnConfig: w.pool.Config().ConnConfig,
		Channel:    NotifyChannel,
		Logger:     w.log,
	}
	onNotify := func(kind string) {
		if _, mine := w.handlers[kind]; mine || kind == "" {
			w.signal()
		}
	}
	// Whatever was enqueued while nobody listened sent its notification into the
	// void, so look for work whenever the subscription (re)starts.
	if err := listener.Run(ctx, onNotify, w.signal); err != nil {
		w.log.Warn("job notifications unavailable; relying on polling", "error", err)
	}
}

// rescueLoop periodically returns jobs to the queue whose worker went away.
func (w *worker) rescueLoop(ctx context.Context) {
	every := min(max(w.visibility/2, w.poll), time.Minute)
	for {
		if requeued, err := w.rescue(ctx); err != nil {
			if ctx.Err() == nil {
				w.log.Error("recovering abandoned jobs failed", "error", err)
			}
		} else if requeued {
			w.signal()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// drain waits for running handlers after the worker has stopped claiming.
func (w *worker) drain() error {
	finished := make(chan struct{})
	go func() {
		w.inflight.Wait()
		close(finished)
	}()

	grace := time.NewTimer(w.shutdown)
	defer grace.Stop()
	select {
	case <-finished:
		return nil
	case <-grace.C:
	}

	w.log.Warn("shutdown grace period over; interrupting running jobs", "grace", w.shutdown)
	w.stopJobs()
	select {
	case <-finished:
		return nil
	case <-time.After(w.abandonAfter):
		return ErrShutdownTimeout
	}
}

func positiveOr[T int | time.Duration](v, fallback T) T {
	if v > 0 {
		return v
	}
	return fallback
}

func defaultWorkerID() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "worker"
	}
	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return fmt.Sprintf("%s-%d-%s", host, os.Getpid(), hex.EncodeToString(suffix))
}
