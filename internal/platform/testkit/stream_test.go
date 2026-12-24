package testkit

import (
	"net/http"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/events"
)

// eventStream answers with the given events, then keeps the stream open.
func eventStream(lastEventID *string, frames ...events.Event) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if lastEventID != nil {
			*lastEventID = r.Header.Get("Last-Event-ID")
		}
		stream, err := events.NewStream(w, r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = stream.Comment("connected")
		for _, frame := range frames {
			if err := stream.Send(frame); err != nil {
				return
			}
		}
		<-stream.Done()
	})
}

const auctionEvents = "/v1/auctions/3f6c2a51-8d0e-4b7a-9c15-6e2f4a8b1d90/events"

func TestStreamReadsAndChecksEvents(t *testing.T) {
	t.Parallel()
	var lastEventID string
	h := fakeAPI(t, eventStream(&lastEventID,
		events.Event{Type: "heartbeat", Data: []byte(`{"server_time":"2026-12-23T11:00:15.000Z"}`)},
		events.Event{ID: "17", Type: "heartbeat", Data: []byte("{\"server_time\":\n\"2026-12-23T11:00:30.000Z\"}")},
		events.Event{Type: "heartbeat", Data: []byte(`{"server_time":"soon","mood":"calm"}`)},
		events.Event{Type: "gossip", Data: []byte(`{}`)},
		events.Event{Type: "heartbeat", Data: []byte(`not json`)},
	))

	stream := h.Stream(t, auctionEvents, WithHeader("Last-Event-ID", "16"))
	if lastEventID != "16" {
		t.Errorf("Last-Event-ID seen by the application = %q, want 16", lastEventID)
	}
	if got := stream.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("Content-Type = %q", got)
	}

	// Conforming events come back as they were sent; the comment is not an event.
	first := stream.Next(t, 5*time.Second)
	if first.Type != "heartbeat" || first.ID != "" || string(first.Data) != `{"server_time":"2026-12-23T11:00:15.000Z"}` {
		t.Errorf("first event = %+v", first)
	}
	// Data that was sent on several lines is put together again.
	if second := stream.Next(t, 5*time.Second); second.ID != "17" || string(second.Data) != "{\"server_time\":\n\"2026-12-23T11:00:30.000Z\"}" {
		t.Errorf("second event = %+v", second)
	}

	wantFailure(t, func(tb testing.TB) { stream.Next(tb, 5*time.Second) },
		`GET /v1/auctions/{auction_id}/events (streamAuctionEvents): the data of a "heartbeat" event does not match`,
		"at /server_time:", `property "mood" is unsupported`, "event data:")
	wantFailure(t, func(tb testing.TB) { stream.Next(tb, 5*time.Second) },
		`sent an event named "gossip"`, "x-sse-events")
	wantFailure(t, func(tb testing.TB) { stream.Next(tb, 5*time.Second) }, `the data of a "heartbeat" event is not JSON`)

	// Nothing more is coming: waiting is bounded, and so is a closed stream.
	wantFailure(t, func(tb testing.TB) { stream.Next(tb, 50*time.Millisecond) }, "no event arrived within 50ms")
	stream.Close()
	wantFailure(t, func(tb testing.TB) { stream.Next(tb, 5*time.Second) }, "the event stream ended")
}

func TestStreamNeedsAnEventStream(t *testing.T) {
	t.Parallel()
	// The other answers of a stream endpoint are ordinary responses, for GET.
	closed := fakeAPI(t, answer(http.StatusNoContent, "", ""))
	wantFailure(t, func(tb testing.TB) { closed.Stream(tb, auctionEvents) }, "is not an open event stream: status 204")
	if got := failuresOf(t, func(tb testing.TB) { closed.GET(tb, auctionEvents) }); got != "" {
		t.Errorf("the documented 204 of a stream endpoint was reported:\n%s", got)
	}

	// A stream the contract does not describe is a violation, unless marked.
	heartbeat := eventStream(nil, events.Event{Type: "heartbeat", Data: []byte(`{"anything":"goes"}`)})
	wantFailure(t, func(tb testing.TB) { fakeAPI(t, heartbeat).Stream(tb, "/v1/gossip/events") },
		"the contract has no such operation")
	wantFailure(t, func(tb testing.TB) { fakeAPI(t, heartbeat).Stream(tb, "/healthz") },
		"GET /healthz (getHealth) does not document a text/event-stream response")
	outside := fakeAPI(t, heartbeat, "/internal/").Stream(t, "/internal/events")
	if event := outside.Next(t, 5*time.Second); event.Type != "heartbeat" {
		t.Errorf("event from a stream outside the contract = %+v", event)
	}
}
