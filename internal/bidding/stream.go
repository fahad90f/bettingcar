package bidding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/bidding/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/events"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
)

// Live updates (docs/ARCHITECTURE.md section 5.4). Two halves meet at the event
// hub. The feed, below, turns committed auction_events rows into hub events: it
// hears of them through NOTIFY and finds what it missed by polling. The stream
// handler turns hub events into one browser's event stream and is the half that
// guarantees order: whatever the feed delivers, late, twice or out of order, a
// client receives each version once, in order, or a resync in its place.

const (
	// Event names of the stream, as the contract lists them.
	streamSnapshot = "snapshot"
	streamUpdate   = "update"
	streamResync   = "resync"

	resyncReplayUnavailable = "replay_unavailable"
	resyncEventsDropped     = "events_dropped"

	heartbeatInterval = 15 * time.Second

	// maxReplay bounds how many missed versions a stream replays one by one. A
	// client further behind than this gets the current state instead.
	maxReplay = 500

	// streamRetryAfter is what a client over its connection limit is told to wait.
	streamRetryAfter = 10 * time.Second

	notifyChannelAuctionEvents = "auction_events"
)

// feedPollInterval is how often the fallback poll compares the versions of the
// auctions being followed with what was last delivered.
const feedPollInterval = time.Second

// streamSnapshotData and streamResyncData are the contract's AuctionStreamSnapshot
// and AuctionStreamResync. An update's data is assembled by updateData.
type streamSnapshotData struct {
	State lotview.AuctionState `json:"state"`
}

type streamResyncData struct {
	Reason string               `json:"reason"`
	State  lotview.AuctionState `json:"state"`
}

func auctionTopic(id uuid.UUID) string { return auctionTopicPrefix + id.String() }

// updateData assembles the data of an update event from an auction_events row:
// the contract's AuctionStreamUpdate, {"type": ..., "state": ...}. The state is the
// stored payload, passed through as it is.
func updateData(eventType, payload string) []byte {
	var b bytes.Buffer
	b.Grow(len(payload) + len(eventType) + 24)
	b.WriteString(`{"type":"`)
	b.WriteString(eventType)
	b.WriteString(`","state":`)
	b.WriteString(payload)
	b.WriteString(`}`)
	return b.Bytes()
}

// terminalUpdate reports whether an update's data is one that ends an auction.
func terminalUpdate(data []byte) bool {
	return bytes.HasPrefix(data, []byte(`{"type":"`+eventClosed+`"`)) ||
		bytes.HasPrefix(data, []byte(`{"type":"`+eventCancelled+`"`))
}

func ended(state lotview.AuctionState) bool {
	return state.Status == lotview.StatusClosed || state.Status == lotview.StatusCancelled
}

// streamAuctionEvents handles GET /v1/auctions/{auction_id}/events.
func (m *Module) streamAuctionEvents(w http.ResponseWriter, r *http.Request) error {
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	ctx := r.Context()

	// Subscribed before the state is read: a change committed in between is then
	// either in the state or on the channel, never lost between the two.
	updates, unsubscribe := m.deps.Events.Subscribe(auctionTopic(auctionID))
	defer unsubscribe()

	state, err := m.lots.State(ctx, m.deps.Pool, auctionID)
	if err != nil {
		return err
	}
	if ended(state) {
		// Nothing more will ever happen to this auction. EventSource does not
		// reconnect after this status.
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return nil
	}

	release, ok := m.deps.Streams.Acquire(streamClientKey(r))
	if !ok {
		return apperr.TooManyRequests(streamRetryAfter, "Too many live connections are open from this address. Close one and try again.")
	}
	defer release()

	stream, err := events.NewStream(w, r)
	if err != nil {
		return fmt.Errorf("bidding: opening the event stream: %w", err)
	}
	s := &auctionStream{m: m, stream: stream, auctionID: auctionID}
	// The database clock, carried forward by this process's own: heartbeats then
	// tell the same time as the states around them.
	s.clockOffset = state.ServerTime.Sub(time.Now())

	if done := s.begin(ctx, state); done {
		return nil
	}
	heartbeat := time.NewTicker(heartbeatInterval)
	defer heartbeat.Stop()
	for {
		select {
		case <-stream.Done():
			return nil
		case event, open := <-updates:
			if !open {
				return nil // the hub was closed: the server is shutting down
			}
			if done := s.deliver(ctx, event); done {
				return nil
			}
		case <-heartbeat.C:
			if s.heartbeat() != nil {
				return nil
			}
		}
	}
}

// streamClientKey is what the connection limit counts by: the client's address.
func streamClientKey(r *http.Request) string {
	if ip := httpx.ClientIPFrom(r.Context()); ip.IsValid() {
		return "ip:" + ip.String()
	}
	return "ip:unknown"
}

// auctionStream is one client's event stream of one auction.
type auctionStream struct {
	m         *Module
	stream    *events.Stream
	auctionID uuid.UUID
	// sent is the highest version this client has been given.
	sent        int64
	clockOffset time.Duration
}

func (s *auctionStream) heartbeat() error {
	return s.stream.Heartbeat(time.Now().Add(s.clockOffset))
}

// begin sends what a connection starts with: a snapshot, or for a reconnection
// the versions it missed, or a resync when those cannot be replayed. It reports
// whether the stream is finished.
func (s *auctionStream) begin(ctx context.Context, state lotview.AuctionState) (done bool) {
	raw := strings.TrimSpace(s.stream.LastEventID())
	if raw == "" {
		return s.sendState(streamSnapshot, "", state)
	}
	last, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || last < 1 || last > state.Version {
		return s.sendState(streamResync, resyncReplayUnavailable, state)
	}
	s.sent = last
	if done := s.replay(ctx, state.Version); done {
		return true
	}
	// A replayed update tells the time of its commit, so the client is given the
	// present one before anything else.
	return s.heartbeat() != nil
}

// deliver forwards one hub event, keeping the client's versions strictly
// increasing and without gaps. It reports whether the stream is finished.
func (s *auctionStream) deliver(ctx context.Context, event events.Event) (done bool) {
	if event.Type == events.TypeResync {
		// This connection was too slow and the hub discarded events for it.
		return s.resync(ctx, resyncEventsDropped)
	}
	version, err := strconv.ParseInt(event.ID, 10, 64)
	if err != nil {
		return false
	}
	switch {
	case version <= s.sent:
		return false
	case version == s.sent+1:
		return s.sendUpdate(version, event.Data)
	default:
		// The feed skipped something. The table has it.
		return s.replay(ctx, version)
	}
}

// replay sends, from the table, every version after the last one sent up to at
// least through. When the rows are not all there it sends a resync instead.
func (s *auctionStream) replay(ctx context.Context, through int64) (done bool) {
	if through <= s.sent {
		return false
	}
	if through-s.sent > maxReplay {
		return s.resync(ctx, resyncReplayUnavailable)
	}
	rows, err := store.New(s.m.deps.Pool).ListAuctionEventsAfter(ctx, store.ListAuctionEventsAfterParams{
		AuctionID: s.auctionID, AfterVersion: s.sent, MaxRows: maxReplay + 1,
	})
	if err != nil {
		if ctx.Err() != nil {
			return true
		}
		s.m.deps.Logger.Error("bidding: reading missed auction events", "auction_id", s.auctionID, "error", err.Error())
		return s.resync(ctx, resyncReplayUnavailable)
	}
	// One row per version: anything else means the run cannot be replayed.
	for i, row := range rows {
		if row.Version != s.sent+int64(i)+1 {
			return s.resync(ctx, resyncReplayUnavailable)
		}
	}
	if len(rows) == 0 || rows[len(rows)-1].Version < through {
		return s.resync(ctx, resyncReplayUnavailable)
	}
	for _, row := range rows {
		if done := s.sendUpdate(row.Version, updateData(row.Type, row.Payload)); done {
			return true
		}
	}
	return false
}

// resync sends the current state in place of events this connection will not
// receive one by one.
func (s *auctionStream) resync(ctx context.Context, reason string) (done bool) {
	state, err := s.m.lots.State(ctx, s.m.deps.Pool, s.auctionID)
	if err != nil {
		return true
	}
	s.clockOffset = state.ServerTime.Sub(time.Now())
	return s.sendState(streamResync, reason, state)
}

func (s *auctionStream) sendUpdate(version int64, data []byte) (done bool) {
	err := s.stream.Send(events.Event{ID: strconv.FormatInt(version, 10), Type: streamUpdate, Data: data})
	if err != nil {
		return true
	}
	s.sent = version
	// closed and cancelled are final: the stream ends after sending one.
	return terminalUpdate(data)
}

func (s *auctionStream) sendState(name, reason string, state lotview.AuctionState) (done bool) {
	var payload any = streamSnapshotData{State: state}
	if name == streamResync {
		payload = streamResyncData{Reason: reason, State: state}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return true
	}
	if err := s.stream.Send(events.Event{ID: strconv.FormatInt(state.Version, 10), Type: name, Data: data}); err != nil {
		return true
	}
	s.sent = max(s.sent, state.Version)
	return ended(state)
}

// liveFeed carries committed auction events from PostgreSQL to the hub of this
// process.
type liveFeed struct {
	m *Module

	// notes are the announcements heard on the channel and not yet delivered.
	notes chan auctionEventNote
	// wake asks for a poll now: after a reconnect, or when notes overflowed.
	wake chan struct{}

	mu sync.Mutex
	// delivered is the highest version published to the hub per followed auction.
	delivered map[uuid.UUID]int64
}

func newLiveFeed(m *Module) *liveFeed {
	return &liveFeed{
		m:         m,
		notes:     make(chan auctionEventNote, 1024),
		wake:      make(chan struct{}, 1),
		delivered: make(map[uuid.UUID]int64),
	}
}

// listen holds the LISTEN connection. Announcements are only queued here: the
// listener's own goroutine must never wait on a query.
func (f *liveFeed) listen(ctx context.Context) error {
	listener := &events.PGListener{
		ConnConfig: f.m.deps.Pool.Config().ConnConfig,
		Channel:    notifyChannelAuctionEvents,
		Logger:     f.m.deps.Logger,
	}
	return listener.Run(ctx,
		func(payload string) {
			var note auctionEventNote
			if json.Unmarshal([]byte(payload), &note) != nil || note.AuctionID == uuid.Nil {
				return
			}
			select {
			case f.notes <- note:
			default:
				// Too many at once. The poll finds whatever was not queued.
				f.pollSoon()
			}
		},
		// Whatever was announced while nobody listened is found by polling.
		f.pollSoon,
	)
}

func (f *liveFeed) pollSoon() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// dispatch delivers queued announcements and runs the fallback poll.
func (f *liveFeed) dispatch(ctx context.Context) error {
	ticker := time.NewTicker(feedPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case note := <-f.notes:
			f.announce(ctx, note)
		case <-f.wake:
			f.poll(ctx)
		case <-ticker.C:
			f.poll(ctx)
		}
	}
}

// announce publishes the event a notification names, when somebody in this
// process follows its auction.
func (f *liveFeed) announce(ctx context.Context, note auctionEventNote) {
	hub := f.m.deps.Events
	if hub.Subscribers(auctionTopic(note.AuctionID)) == 0 {
		return
	}
	row, err := store.New(f.m.deps.Pool).GetAuctionEvent(ctx, store.GetAuctionEventParams{
		AuctionID: note.AuctionID, Version: note.Version,
	})
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
			f.m.deps.Logger.Warn("bidding: reading an announced auction event; the poll will deliver it",
				"auction_id", note.AuctionID, "version", note.Version, "error", err.Error())
		}
		return
	}
	f.publish(note.AuctionID, row.Version, row.Type, row.Payload)
}

func (f *liveFeed) publish(auctionID uuid.UUID, version int64, eventType, payload string) {
	f.m.deps.Events.Publish(auctionTopic(auctionID), events.Event{
		ID:   strconv.FormatInt(version, 10),
		Type: streamUpdate,
		Data: updateData(eventType, payload),
	})
	f.mu.Lock()
	f.delivered[auctionID] = max(f.delivered[auctionID], version)
	f.mu.Unlock()
}

// poll compares the version of every followed auction with what was delivered
// and publishes what is missing. It is the fallback for announcements that never
// arrived: a dropped connection, a full queue, a restart.
func (f *liveFeed) poll(ctx context.Context) {
	followed := f.followed()
	f.forget(followed)
	if len(followed) == 0 {
		return
	}
	q := store.New(f.m.deps.Pool)
	versions, err := q.ListAuctionVersions(ctx, followed)
	if err != nil {
		if ctx.Err() == nil {
			f.m.deps.Logger.Warn("bidding: polling auction versions", "error", err.Error())
		}
		return
	}
	for _, auction := range versions {
		f.mu.Lock()
		last, known := f.delivered[auction.ID]
		f.mu.Unlock()
		switch {
		case !known:
			// First sight of this auction: its followers have a state at least
			// this old, so the latest event is all that can be missing. A stream
			// that needs more fills the gap from the table itself.
			row, err := q.GetAuctionEvent(ctx, store.GetAuctionEventParams{AuctionID: auction.ID, Version: auction.Version})
			if err == nil {
				f.publish(auction.ID, row.Version, row.Type, row.Payload)
				continue
			}
			f.mu.Lock()
			f.delivered[auction.ID] = auction.Version
			f.mu.Unlock()
		case auction.Version > last:
			rows, err := q.ListAuctionEventsAfter(ctx, store.ListAuctionEventsAfterParams{
				AuctionID: auction.ID, AfterVersion: last, MaxRows: maxReplay,
			})
			if err != nil {
				continue
			}
			for _, row := range rows {
				f.publish(auction.ID, row.Version, row.Type, row.Payload)
			}
		}
	}
}

// followed lists the auctions that have a subscriber in this process.
func (f *liveFeed) followed() []uuid.UUID {
	var ids []uuid.UUID
	for _, topic := range f.m.deps.Events.Topics() {
		raw, isAuction := strings.CutPrefix(topic, auctionTopicPrefix)
		if !isAuction {
			continue
		}
		if id, err := uuid.Parse(raw); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// forget drops the bookkeeping of auctions nobody follows any more.
func (f *liveFeed) forget(followed []uuid.UUID) {
	keep := make(map[uuid.UUID]bool, len(followed))
	for _, id := range followed {
		keep[id] = true
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for id := range f.delivered {
		if !keep[id] {
			delete(f.delivered, id)
		}
	}
}
