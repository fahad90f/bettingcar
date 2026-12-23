package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/notifications/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/events"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
)

const (
	eventReady = "ready"

	// sessionCheckTimeout bounds the look at the session that precedes a heartbeat.
	sessionCheckTimeout = 5 * time.Second
	// maxSessionCheckFailures is how many checks in a row may fail to reach the
	// database before a stream is closed. No heartbeat is sent meanwhile, so the
	// client already treats the connection as stale.
	maxSessionCheckFailures = 3

	streamRetryAfter = 30 * time.Second
)

// resyncData is the contract's UserStreamResync: events were discarded and the
// client must read its counts and lists again.
var resyncData = []byte(`{"reason":"events_dropped"}`)

// errTooManyStreams answers a connection beyond the limit. It is a rate limit by
// the contract's lights: the same status and code, with the time to wait.
var errTooManyStreams = apperr.TooManyRequests(streamRetryAfter,
	"Too many live connections are open. Close a tab that has this site open and try again.")

// testHeartbeat replaces heartbeatEvery in this package's own tests, which set it
// once before any application is built. It is zero in a running process.
var testHeartbeat time.Duration

func streamHeartbeat() time.Duration {
	if testHeartbeat > 0 {
		return testHeartbeat
	}
	return heartbeatEvery
}

// userStreamReady is the data of the "ready" event.
type userStreamReady struct {
	UnreadNotifications int64     `json:"unread_notifications"`
	ServerTime          time.Time `json:"server_time"`
}

// userTopic is the hub topic of one person's events. It is built from the session's
// account and from nothing a client sends.
func userTopic(userID uuid.UUID) string { return "user:" + userID.String() }

// streamMyEvents serves GET /v1/me/events: the private event stream of the
// signed-in account.
func (m *Module) streamMyEvents(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	principal, ok := authn.PrincipalFrom(ctx)
	if !ok {
		return apperr.Unauthenticated()
	}

	release, ok := m.userStreams.Acquire(principal.UserID.String())
	if !ok {
		return errTooManyStreams
	}
	defer release()
	// The platform's cap counts the streams of every domain per client address.
	if address := httpx.ClientIPFrom(ctx); address.IsValid() {
		releaseClient, ok := m.deps.Streams.Acquire(address.String())
		if !ok {
			return errTooManyStreams
		}
		defer releaseClient()
	}

	// Subscribe first, then read the counts: a notification that commits between
	// the two arrives as an event, and the client reads the list again after
	// "ready" in any case.
	updates, unsubscribe := m.deps.Events.Subscribe(userTopic(principal.UserID))
	defer unsubscribe()

	counts, err := store.New(m.deps.Pool).UnreadNotificationsNow(ctx, principal.UserID)
	if err != nil {
		return err
	}
	ready, err := json.Marshal(userStreamReady{UnreadNotifications: counts.Unread, ServerTime: counts.ServerTime.UTC()})
	if err != nil {
		return err
	}

	// From here on the response is a stream and failures end it quietly: there is
	// nobody left to render a problem document for.
	stream, err := events.NewStream(w, r)
	if err != nil {
		return err
	}
	if err := stream.Send(events.Event{Type: eventReady, Data: ready}); err != nil {
		return nil
	}

	token, _ := m.deps.Auth.Cookies.Token(r)
	heartbeat := time.NewTicker(m.heartbeat)
	defer heartbeat.Stop()
	failures := 0
	for {
		select {
		case <-stream.Done():
			return nil
		case event, open := <-updates:
			if !open {
				return nil // the hub closed: the server is shutting down
			}
			if event.Type == events.TypeResync {
				event = events.Event{Type: events.TypeResync, Data: resyncData}
			}
			if err := stream.Send(event); err != nil {
				return nil
			}
		case <-heartbeat.C:
			now, err := m.sessionTime(ctx, token)
			switch {
			case errors.Is(err, authn.ErrNoSession):
				// Signed out, expired, revoked or suspended: the stream ends with
				// the session, and the reconnection is answered with 401.
				return nil
			case err != nil:
				if failures++; failures >= maxSessionCheckFailures || ctx.Err() != nil {
					return nil
				}
				continue
			}
			failures = 0
			if err := stream.Heartbeat(now); err != nil {
				return nil
			}
		}
	}
}

// sessionTime checks that the session the stream was opened with is still good
// and returns the database's time, which the heartbeat reports. A stream outlives
// the request that authenticated it, so it has to ask again. The token is the one
// the request came with, and a token names one session for as long as it lives.
func (m *Module) sessionTime(ctx context.Context, token string) (time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, sessionCheckTimeout)
	defer cancel()
	current, err := m.deps.Auth.Sessions.Lookup(ctx, m.deps.Pool, token)
	if err != nil {
		return time.Time{}, err
	}
	return current.AsOf, nil
}
