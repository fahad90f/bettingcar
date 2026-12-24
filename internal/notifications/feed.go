package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/events"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
)

// userStreamBidStanding is the contract's UserStreamBidStanding, which bidding
// publishes on user_events. It has no member for a price or for another person.
type userStreamBidStanding struct {
	AuctionID uuid.UUID `json:"auction_id"`
	LotNumber int       `json:"lot_number"`
	Standing  string    `json:"standing"`
	Version   int64     `json:"version"`
}

// standings are the values of the contract's MyBidStanding.
var standings = map[string]bool{
	"leading": true, "outbid": true, "won": true, "lost": true, "closed_unsold": true, "cancelled": true,
}

// bridgeUserEvents carries NOTIFY user_events to the hub topic of the person each
// event is for, until ctx ends. NOTIFY is not a queue: what is sent while the
// connection is down is lost, so every time the listener (re)connects the open
// streams are told to read their state again.
func (m *Module) bridgeUserEvents(ctx context.Context) error {
	listener := &events.PGListener{
		ConnConfig: m.deps.Pool.Config().ConnConfig,
		Channel:    userEventsChannel,
		Logger:     m.deps.Logger,
	}
	return listener.Run(ctx, m.forwardUserEvent, m.resyncUserStreams)
}

// forwardUserEvent publishes one user_events payload to its person's topic.
//
// The data is decoded into the contract's shape and encoded again, so a stream can
// only ever carry the members the contract lists: anything else in the payload,
// whoever sent it, stops here. An event that does not fit is dropped and reported
// without its contents.
func (m *Module) forwardUserEvent(payload string) {
	var envelope userEvent
	if err := json.Unmarshal([]byte(payload), &envelope); err != nil || envelope.UserID == uuid.Nil {
		m.deps.Logger.Warn("user event dropped: the payload is not an event for a person")
		return
	}

	var (
		data []byte
		err  error
	)
	switch envelope.Event {
	case eventNotification:
		var event userStreamNotification
		if err = json.Unmarshal(envelope.Data, &event); err == nil && !event.valid() {
			err = errShape
		}
		if err == nil {
			data, err = encodeJSON(event)
		}
	case eventBidStanding:
		var event userStreamBidStanding
		if err = json.Unmarshal(envelope.Data, &event); err == nil && !event.valid() {
			err = errShape
		}
		if err == nil {
			data, err = encodeJSON(event)
		}
	default:
		err = errShape
	}
	if err != nil {
		m.deps.Logger.Warn("user event dropped: it does not have the contract's shape", "event", clean(envelope.Event, 40))
		return
	}
	m.deps.Events.Publish(userTopic(envelope.UserID), events.Event{Type: envelope.Event, Data: data})
}

// resyncUserStreams tells every open user stream that it may have missed events.
func (m *Module) resyncUserStreams() {
	for _, topic := range m.deps.Events.Topics() {
		if strings.HasPrefix(topic, "user:") {
			m.deps.Events.Publish(topic, events.Event{Type: events.TypeResync})
		}
	}
}

var errShape = errors.New("notifications: the event does not have the contract's shape")

func (e userStreamNotification) valid() bool {
	n := e.Notification
	return n.ID != uuid.Nil && notify.Type(n.Type).Valid() && n.Title != "" && !n.CreatedAt.IsZero() &&
		e.UnreadNotifications >= 0 && (n.LinkPath == nil || sitePath(n.LinkPath) != nil)
}

func (e userStreamBidStanding) valid() bool {
	return e.AuctionID != uuid.Nil && e.LotNumber >= 1 && standings[e.Standing] && e.Version >= 1
}
