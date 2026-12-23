package events

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TypeHeartbeat is the event type written by Stream.Heartbeat.
const TypeHeartbeat = "heartbeat"

// DefaultWriteTimeout bounds a single write to a client that has stopped reading.
const DefaultWriteTimeout = 10 * time.Second

var (
	// ErrStreamClosed is returned by Stream methods once the client has gone or a
	// write has failed. The handler should return.
	ErrStreamClosed = errors.New("events: stream closed")

	// ErrInvalidEvent is returned for an event that cannot be framed: an ID or
	// Type containing a line break, or an ID containing a NUL.
	ErrInvalidEvent = errors.New("events: event id or type contains a line break or NUL")
)

// heartbeatTimeLayout is RFC 3339 in UTC with millisecond precision.
const heartbeatTimeLayout = "2006-01-02T15:04:05.000Z07:00"

// Stream writes Server-Sent Events to one HTTP response. Its methods are safe
// for concurrent use.
type Stream struct {
	w   http.ResponseWriter
	rc  *http.ResponseController
	ctx context.Context

	lastEventID string

	mu           sync.Mutex
	buf          bytes.Buffer
	writeTimeout time.Duration
	failed       bool
}

// NewStream turns the response into an event stream: it sets the streaming
// headers, lifts the server-wide write deadline (a stream outlives any
// WriteTimeout) and flushes the header so the client sees the connection open.
//
// It fails, leaving the response untouched, when the ResponseWriter cannot
// flush; middleware that wraps the writer must expose Unwrap for that to work.
func NewStream(w http.ResponseWriter, r *http.Request) (*Stream, error) {
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return nil, fmt.Errorf("events: lifting the write deadline: %w", err)
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no")
	if err := rc.Flush(); err != nil {
		h.Del("Content-Type")
		h.Del("Cache-Control")
		h.Del("X-Accel-Buffering")
		return nil, fmt.Errorf("events: the response cannot be streamed: %w", err)
	}

	return &Stream{
		w:            w,
		rc:           rc,
		ctx:          r.Context(),
		lastEventID:  r.Header.Get("Last-Event-ID"),
		writeTimeout: DefaultWriteTimeout,
	}, nil
}

// Done is closed when the client disconnects or the request is cancelled.
func (s *Stream) Done() <-chan struct{} { return s.ctx.Done() }

// LastEventID returns the Last-Event-ID header of the request: the ID of the last
// event a reconnecting client received, or "" on a first connection.
func (s *Stream) LastEventID() string { return s.lastEventID }

// SetWriteTimeout changes how long one write may block on a client that is not
// reading before the stream is abandoned. Zero or less removes the limit.
func (s *Stream) SetWriteTimeout(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writeTimeout = d
}

// Send writes one event and flushes it. Data is split on line breaks into
// several data lines, as the format requires; an event without data is sent
// with one empty data line so that browsers still dispatch it.
func (s *Stream) Send(e Event) error {
	if strings.ContainsAny(e.ID, "\r\n\x00") || strings.ContainsAny(e.Type, "\r\n") {
		return ErrInvalidEvent
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	s.buf.Reset()
	if e.ID != "" {
		s.buf.WriteString("id: ")
		s.buf.WriteString(e.ID)
		s.buf.WriteByte('\n')
	}
	if e.Type != "" {
		s.buf.WriteString("event: ")
		s.buf.WriteString(e.Type)
		s.buf.WriteByte('\n')
	}
	writeLines(&s.buf, "data: ", e.Data)
	s.buf.WriteByte('\n')
	return s.flushLocked()
}

// Comment writes a comment, which clients ignore. It keeps intermediaries from
// closing an idle connection.
func (s *Stream) Comment(text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.buf.Reset()
	writeLines(&s.buf, ": ", []byte(text))
	s.buf.WriteByte('\n')
	return s.flushLocked()
}

// Heartbeat sends a "heartbeat" event carrying now as server_time (RFC 3339,
// UTC, milliseconds). Clients use it to detect a stale connection and to
// estimate their clock offset; the caller chooses which clock to report.
func (s *Stream) Heartbeat(now time.Time) error {
	data := `{"server_time":"` + now.UTC().Format(heartbeatTimeLayout) + `"}`
	return s.Send(Event{Type: TypeHeartbeat, Data: []byte(data)})
}

// Retry tells the client how long to wait before reconnecting after the
// connection drops.
func (s *Stream) Retry(d time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.buf.Reset()
	s.buf.WriteString("retry: ")
	s.buf.WriteString(strconv.FormatInt(max(d.Milliseconds(), 0), 10))
	s.buf.WriteString("\n\n")
	return s.flushLocked()
}

// flushLocked writes the buffered frame in one piece. The write deadline is
// armed only for the duration of the write: an idle stream must have none,
// because HTTP/2 resets a stream when its deadline passes even between writes.
func (s *Stream) flushLocked() error {
	if s.failed || s.ctx.Err() != nil {
		return ErrStreamClosed
	}
	if s.writeTimeout > 0 {
		_ = s.rc.SetWriteDeadline(time.Now().Add(s.writeTimeout))
		defer func() { _ = s.rc.SetWriteDeadline(time.Time{}) }()
	}
	if _, err := s.w.Write(s.buf.Bytes()); err != nil {
		s.failed = true
		return fmt.Errorf("%w: %v", ErrStreamClosed, err)
	}
	if err := s.rc.Flush(); err != nil {
		s.failed = true
		return fmt.Errorf("%w: %v", ErrStreamClosed, err)
	}
	return nil
}

// writeLines writes text as one or more prefixed lines. CR, LF and CRLF all end
// a line in the event stream format, so each is treated as a break here; left
// alone, a stray CR in the payload would split the field on the client.
func writeLines(buf *bytes.Buffer, prefix string, text []byte) {
	for {
		i := bytes.IndexAny(text, "\r\n")
		if i < 0 {
			break
		}
		buf.WriteString(prefix)
		buf.Write(text[:i])
		buf.WriteByte('\n')
		if text[i] == '\r' && i+1 < len(text) && text[i+1] == '\n' {
			i++
		}
		text = text[i+1:]
	}
	buf.WriteString(prefix)
	buf.Write(text)
	buf.WriteByte('\n')
}
