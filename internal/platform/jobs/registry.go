package jobs

import (
	"cmp"
	"context"
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"sync"
	"time"
)

// Handler executes one job. It should honour ctx, which is cancelled when the
// job's time is up or the worker has to stop, and it must be idempotent because a
// job can run more than once. Returning an error schedules a retry.
type Handler func(ctx context.Context, job Job) error

// Registry collects what a worker can do: a handler per job kind and the
// periodic tasks. Register everything before the Runner starts. The zero value
// is ready to use.
type Registry struct {
	mu       sync.RWMutex
	handlers map[string]Handler
	periodic map[string]periodicTask
}

type periodicTask struct {
	name     string
	interval time.Duration
	fn       func(context.Context) error
	lockKey  int64
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{} }

// Register sets the handler for a job kind. Like http.ServeMux it panics on a
// wiring mistake: an empty kind, a nil handler or a kind registered twice.
func (r *Registry) Register(kind string, h Handler) {
	if kind == "" || h == nil {
		panic("jobs: Register needs a kind and a handler")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, taken := r.handlers[kind]; taken {
		panic(fmt.Sprintf("jobs: a handler for %q is already registered", kind))
	}
	if r.handlers == nil {
		r.handlers = make(map[string]Handler)
	}
	r.handlers[kind] = h
}

// Periodic schedules fn to run every interval on exactly one worker among all
// those that register the same name: the workers compete for a PostgreSQL
// advisory lock derived from the name, and the holder runs the task until it
// stops or loses its connection, when another takes over.
//
// The first run happens as soon as a worker holds the lock. Runs never overlap;
// one that takes longer than the interval delays the next. fn must be idempotent
// and honour ctx, and each run is limited by the Runner's JobTimeout. An error
// is logged and the task carries on at the next tick.
//
// Periodic panics on an empty name, a non-positive interval, a nil fn or a name
// registered twice.
func (r *Registry) Periodic(name string, interval time.Duration, fn func(ctx context.Context) error) {
	if name == "" || interval <= 0 || fn == nil {
		panic("jobs: Periodic needs a name, a positive interval and a function")
	}
	task := periodicTask{name: name, interval: interval, fn: fn, lockKey: lockKey(name)}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, taken := r.periodic[name]; taken {
		panic(fmt.Sprintf("jobs: periodic task %q is already registered", name))
	}
	for _, other := range r.periodic {
		if other.lockKey == task.lockKey {
			panic(fmt.Sprintf("jobs: periodic tasks %q and %q hash to the same lock; rename one", name, other.name))
		}
	}
	if r.periodic == nil {
		r.periodic = make(map[string]periodicTask)
	}
	r.periodic[name] = task
}

// Kinds lists the registered job kinds in sorted order.
func (r *Registry) Kinds() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Sorted(maps.Keys(r.handlers))
}

// snapshot copies the registrations so a running worker is unaffected by later
// changes to the registry.
func (r *Registry) snapshot() (map[string]Handler, []periodicTask) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	tasks := slices.SortedFunc(maps.Values(r.periodic), func(a, b periodicTask) int {
		return cmp.Compare(a.name, b.name)
	})
	return maps.Clone(r.handlers), tasks
}

// lockKey maps a task name into the 64-bit advisory lock space. The prefix keeps
// these keys apart from advisory locks taken elsewhere for other purposes.
func lockKey(name string) int64 {
	h := fnv.New64a()
	h.Write([]byte("alder/jobs/periodic/" + name))
	return int64(h.Sum64())
}
