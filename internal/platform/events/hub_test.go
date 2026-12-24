package events

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func receive(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case e, ok := <-ch:
		if !ok {
			t.Fatal("channel closed while an event was expected")
		}
		return e
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for an event")
		return Event{}
	}
}

func expectNothing(t *testing.T, ch <-chan Event) {
	t.Helper()
	select {
	case e, ok := <-ch:
		if ok {
			t.Fatalf("unexpected event %q", e.ID)
		}
		t.Fatal("channel closed unexpectedly")
	case <-time.After(20 * time.Millisecond):
	}
}

func TestHubFansOutPerTopic(t *testing.T) {
	hub := NewHub(8)
	var lot24 [3]<-chan Event
	for i := range lot24 {
		ch, cancel := hub.Subscribe("auction:24")
		defer cancel()
		lot24[i] = ch
	}
	other, cancel := hub.Subscribe("auction:25")
	defer cancel()

	hub.Publish("auction:24", Event{ID: "1", Type: "update", Data: []byte("a")})
	hub.Publish("auction:24", Event{ID: "2", Type: "update", Data: []byte("b")})
	hub.Publish("auction:99", Event{ID: "x"}) // nobody listens; must not panic or block

	for i, ch := range lot24 {
		for _, want := range []string{"1", "2"} {
			if got := receive(t, ch); got.ID != want || got.Type != "update" {
				t.Fatalf("subscriber %d: got %+v, want id %s", i, got, want)
			}
		}
	}
	expectNothing(t, other)

	if got := hub.Subscribers("auction:24"); got != 3 {
		t.Fatalf("Subscribers = %d, want 3", got)
	}
	if got, want := strings.Join(hub.Topics(), ","), "auction:24,auction:25"; got != want {
		t.Fatalf("Topics = %s, want %s", got, want)
	}
}

func TestHubSlowSubscriberNeverBlocksAndIsToldToResync(t *testing.T) {
	const buffer = 4
	hub := NewHub(buffer)
	slow, cancelSlow := hub.Subscribe("t")
	defer cancelSlow()
	fast, cancelFast := hub.Subscribe("t")
	defer cancelFast()

	published := make(chan struct{})
	go func() {
		defer close(published)
		for i := 1; i <= 100; i++ {
			hub.Publish("t", Event{ID: strconv.Itoa(i)})
			// The fast subscriber keeps up, so it sees every event in order.
			select {
			case got := <-fast:
				if got.ID != strconv.Itoa(i) {
					t.Errorf("fast subscriber got %q at position %d", got.ID, i)
					return
				}
			case <-time.After(2 * time.Second):
				t.Errorf("fast subscriber received nothing at position %d", i)
				return
			}
		}
	}()
	select {
	case <-published:
	case <-time.After(5 * time.Second):
		t.Fatal("Publish blocked on the slow subscriber")
	}

	// The slow subscriber read nothing: it holds the four events that fitted and
	// one marker standing for the other ninety-six.
	want := []Event{{ID: "1"}, {ID: "2"}, {ID: "3"}, {ID: "4"}, {Type: TypeResync}}
	for i, w := range want {
		got := receive(t, slow)
		if got.Type != w.Type || got.ID != w.ID {
			t.Fatalf("slow subscriber event %d = %+v, want %+v", i, got, w)
		}
	}
	expectNothing(t, slow)

	// Having caught up, it receives new events again.
	hub.Publish("t", Event{ID: "101"})
	if got := receive(t, slow); got.ID != "101" {
		t.Fatalf("after catching up got %+v, want event 101", got)
	}
}

// Whatever the interleaving of publishers, a subscriber that misses an event
// must see a resync marker before the next event it does receive.
func TestHubGapsAreAlwaysAnnounced(t *testing.T) {
	const publishers, perPublisher = 4, 2000
	hub := NewHub(3)
	ch, cancel := hub.Subscribe("t")

	var wg sync.WaitGroup
	for p := range publishers {
		wg.Go(func() {
			for seq := 1; seq <= perPublisher; seq++ {
				hub.Publish("t", Event{ID: fmt.Sprintf("%d:%d", p, seq)})
			}
		})
	}
	go func() {
		wg.Wait()
		cancel()
	}()

	last := make([]int, publishers)
	resynced := make([]bool, publishers)
	var received, resyncs int
	var trail []string
	for e := range ch {
		trail = append(trail, e.Type+e.ID)
		if e.Type == TypeResync {
			resyncs++
			for p := range resynced {
				resynced[p] = true
			}
			continue
		}
		var p, seq int
		if _, err := fmt.Sscanf(e.ID, "%d:%d", &p, &seq); err != nil {
			t.Fatalf("unexpected event id %q", e.ID)
		}
		if seq <= last[p] {
			t.Fatalf("publisher %d went backwards: %d after %d", p, seq, last[p])
		}
		if seq != last[p]+1 && !resynced[p] {
			t.Fatalf("publisher %d jumped from %d to %d without a resync; last events: %v",
				p, last[p], seq, trail[max(0, len(trail)-25):])
		}
		last[p], resynced[p] = seq, false
		received++
	}
	if resyncs == 0 {
		t.Fatalf("expected the tiny buffer to overflow at least once (received %d events)", received)
	}
}

func TestHubCancelEndsTheSubscription(t *testing.T) {
	hub := NewHub(2)
	ch, cancel := hub.Subscribe("t")
	hub.Publish("t", Event{ID: "1"})
	cancel()
	cancel() // idempotent

	if e := receive(t, ch); e.ID != "1" {
		t.Fatalf("buffered event lost: %+v", e)
	}
	if _, open := <-ch; open {
		t.Fatal("channel should be closed after cancel")
	}
	hub.Publish("t", Event{ID: "2"}) // must not panic on the closed channel
	if hub.Subscribers("t") != 0 || len(hub.Topics()) != 0 {
		t.Fatalf("topic not released: %d subscribers, topics %v", hub.Subscribers("t"), hub.Topics())
	}
}

func TestHubCloseEndsEverySubscription(t *testing.T) {
	hub := NewHub(2)
	a, cancelA := hub.Subscribe("a")
	b, cancelB := hub.Subscribe("b")
	hub.Close()

	for name, ch := range map[string]<-chan Event{"a": a, "b": b} {
		if _, open := <-ch; open {
			t.Fatalf("subscription %s still open after Close", name)
		}
	}
	cancelA()
	cancelB()
	hub.Publish("a", Event{ID: "late"})

	late, cancelLate := hub.Subscribe("a")
	defer cancelLate()
	if _, open := <-late; open {
		t.Fatal("Subscribe after Close must return a closed channel")
	}
}

func TestHubConcurrentUse(t *testing.T) {
	hub := NewHub(4)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					hub.Publish("t", Event{Type: "tick"})
				}
			}
		})
	}
	for range 8 {
		wg.Go(func() {
			for range 300 {
				ch, cancel := hub.Subscribe("t")
				select {
				case <-ch:
				default:
				}
				cancel()
			}
		})
	}
	time.Sleep(50 * time.Millisecond)
	close(stop)
	wg.Wait()
	if n := hub.Subscribers("t"); n != 0 {
		t.Fatalf("%d subscriptions leaked", n)
	}
}

func TestNewHubDefaultsItsBuffer(t *testing.T) {
	hub := NewHub(0)
	ch, cancel := hub.Subscribe("t")
	defer cancel()
	for i := range DefaultBuffer {
		hub.Publish("t", Event{ID: strconv.Itoa(i)})
	}
	if got := receive(t, ch); got.Type == TypeResync {
		t.Fatal("a buffer of DefaultBuffer events overflowed")
	}
}
