package events

import (
	"slices"
	"sync"
)

// Event is one message on a topic. The fields map onto the Server-Sent Events
// fields of the same names. Data is shared between subscribers and must be
// treated as read-only.
type Event struct {
	ID   string
	Type string
	Data []byte
}

// TypeResync is the type of the event a subscriber receives in place of the
// events it missed because its buffer was full. On reading it the subscriber
// must reload current state; events that follow it are delivered normally and
// are never older than the marker. The type is reserved: publishers should not
// use it for anything else.
const TypeResync = "resync"

// DefaultBuffer is the per-subscriber buffer used when NewHub is given none.
const DefaultBuffer = 64

// Hub is an in-process publish/subscribe fan-out keyed by topic. The zero value
// is not usable; create one with NewHub. All methods are safe for concurrent use.
type Hub struct {
	buffer int

	mu     sync.RWMutex
	topics map[string]map[*subscriber]struct{}
	closed bool
}

// NewHub returns a hub whose subscribers each buffer up to buffer events
// (DefaultBuffer when buffer is not positive).
func NewHub(buffer int) *Hub {
	if buffer <= 0 {
		buffer = DefaultBuffer
	}
	return &Hub{buffer: buffer, topics: make(map[string]map[*subscriber]struct{})}
}

// Subscribe registers interest in topic. Events arrive on the returned channel
// in publication order. The cancel function removes the subscription and closes
// the channel; it is idempotent and must be called when the subscriber is done.
// The channel is also closed when the hub is closed.
func (h *Hub) Subscribe(topic string) (<-chan Event, func()) {
	s := newSubscriber(h.buffer)

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		s.close()
		return s.ch, func() {}
	}
	subs := h.topics[topic]
	if subs == nil {
		subs = make(map[*subscriber]struct{})
		h.topics[topic] = subs
	}
	subs[s] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	return s.ch, func() {
		once.Do(func() {
			h.remove(topic, s)
			s.close()
		})
	}
}

// Publish delivers e to every current subscriber of topic without blocking.
func (h *Hub) Publish(topic string, e Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for s := range h.topics[topic] {
		s.deliver(e)
	}
}

// Topics lists the topics that currently have at least one subscriber, in
// sorted order. A fallback poller uses it to know what is being watched.
func (h *Hub) Topics() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	topics := make([]string, 0, len(h.topics))
	for topic := range h.topics {
		topics = append(topics, topic)
	}
	slices.Sort(topics)
	return topics
}

// Subscribers reports how many subscriptions topic currently has.
func (h *Hub) Subscribers(topic string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.topics[topic])
}

// Close ends every subscription by closing its channel, which is how streaming
// handlers learn that the server is shutting down. Later Subscribe calls return
// a closed channel and later Publish calls do nothing.
func (h *Hub) Close() {
	h.mu.Lock()
	topics := h.topics
	h.topics = make(map[string]map[*subscriber]struct{})
	h.closed = true
	h.mu.Unlock()

	for _, subs := range topics {
		for s := range subs {
			s.close()
		}
	}
}

func (h *Hub) remove(topic string, s *subscriber) {
	h.mu.Lock()
	defer h.mu.Unlock()
	subs := h.topics[topic]
	delete(subs, s)
	if len(subs) == 0 {
		delete(h.topics, topic)
	}
}

// subscriber owns a channel with room for limit events plus one slot that is
// reserved for a resync marker. Publishers only append and the subscriber only
// removes, so the subscriber always reads a gap-free run of events, then (if it
// fell behind) one marker, then newer events. Nothing is ever removed behind its
// back, which is what keeps the marker ahead of every event that follows a gap.
type subscriber struct {
	limit int

	mu           sync.Mutex // serialises publishers; the subscriber never takes it
	ch           chan Event
	resyncQueued bool // the newest queued event is a resync marker
	closed       bool
}

func newSubscriber(buffer int) *subscriber {
	return &subscriber{limit: buffer, ch: make(chan Event, buffer+1)}
}

// deliver queues e if the subscriber has room and otherwise drops it, making
// sure a resync marker stands for the dropped events. The sends cannot block:
// the length was checked under the mutex and can only shrink meanwhile.
func (s *subscriber) deliver(e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if len(s.ch) < s.limit {
		s.ch <- e
		s.resyncQueued = false
		return
	}
	// One marker covers every event dropped until the subscriber makes room
	// again. The buffer is full here, so the flag still describes its newest entry.
	if !s.resyncQueued {
		s.ch <- Event{Type: TypeResync}
		s.resyncQueued = true
	}
}

func (s *subscriber) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.ch)
	}
}
