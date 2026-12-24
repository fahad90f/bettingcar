package ratelimit

import (
	"container/list"
	"context"
	"sync"
	"time"
)

const (
	// DefaultMaxEntries bounds the buckets a Memory limiter keeps. One bucket is
	// on the order of 200 bytes, so the default is a few tens of megabytes at most.
	DefaultMaxEntries = 100_000

	// sweepEvery is how often expired buckets are removed in bulk.
	sweepEvery = time.Minute
)

// MemoryOptions configures a Memory limiter. The zero value is ready to use.
type MemoryOptions struct {
	// MaxEntries bounds the number of buckets. Zero means DefaultMaxEntries.
	MaxEntries int
	// Now replaces the clock, for tests. Nil means time.Now.
	Now func() time.Time
}

// Memory is an in-process Limiter.
type Memory struct {
	now        func() time.Time
	maxEntries int

	mu        sync.Mutex
	buckets   map[string]*list.Element // of *bucket
	recent    *list.List               // most recently used first
	nextSweep time.Time
}

type bucket struct {
	id  string
	tat time.Time
}

// NewMemory returns an empty in-process limiter.
func NewMemory(opts MemoryOptions) *Memory {
	m := &Memory{
		now:        opts.Now,
		maxEntries: opts.MaxEntries,
		buckets:    make(map[string]*list.Element),
		recent:     list.New(),
	}
	if m.now == nil {
		m.now = time.Now
	}
	if m.maxEntries <= 0 {
		m.maxEntries = DefaultMaxEntries
	}
	return m
}

// Allow implements Limiter. It never blocks and returns an error only for an
// invalid policy.
func (m *Memory) Allow(_ context.Context, policy Policy, key string) (Decision, error) {
	if err := policy.validate(); err != nil {
		return Decision{}, err
	}
	now := m.now()
	id := policy.Name + "\x00" + key

	m.mu.Lock()
	defer m.mu.Unlock()

	el, found := m.buckets[id]
	var tat time.Time
	if found {
		tat = el.Value.(*bucket).tat
	}
	next, decision := policy.take(tat, now)
	switch {
	case found:
		el.Value.(*bucket).tat = next
		// A refused request still counts as use: a key under attack must be the
		// last one evicted, or flooding the limiter would reset it.
		m.recent.MoveToFront(el)
	case decision.Allowed:
		m.insert(id, next, now)
	}
	return decision, nil
}

// Len returns the number of buckets currently held.
func (m *Memory) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.buckets)
}

func (m *Memory) insert(id string, tat, now time.Time) {
	if !now.Before(m.nextSweep) {
		m.sweep(now)
		m.nextSweep = now.Add(sweepEvery)
	}
	if len(m.buckets) >= m.maxEntries {
		m.sweep(now)
	}
	for len(m.buckets) >= m.maxEntries {
		m.remove(m.recent.Back())
	}
	m.buckets[id] = m.recent.PushFront(&bucket{id: id, tat: tat})
}

// sweep drops every bucket that has refilled completely: it is indistinguishable
// from a bucket that was never used.
func (m *Memory) sweep(now time.Time) {
	for el := m.recent.Back(); el != nil; {
		previous := el.Prev()
		if !el.Value.(*bucket).tat.After(now) {
			m.remove(el)
		}
		el = previous
	}
}

func (m *Memory) remove(el *list.Element) {
	delete(m.buckets, el.Value.(*bucket).id)
	m.recent.Remove(el)
}
