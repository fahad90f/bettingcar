package events

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStreamWireFormat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream, err := NewStream(w, r)
		if err != nil {
			t.Errorf("NewStream: %v", err)
			return
		}
		steps := []func() error{
			func() error { return stream.Retry(3 * time.Second) },
			func() error { return stream.Comment("connected") },
			func() error { return stream.Send(Event{ID: "7", Type: "update", Data: []byte(`{"version":7}`)}) },
			func() error { return stream.Send(Event{Data: []byte("first\nsecond\r\nthird\rfourth")}) },
			func() error { return stream.Send(Event{Type: "empty"}) },
			func() error {
				return stream.Heartbeat(time.Date(2026, 12, 24, 23, 0, 0, 123_456_789, time.FixedZone("PKT", 5*3600)))
			},
		}
		for i, step := range steps {
			if err := step(); err != nil {
				t.Errorf("step %d: %v", i, err)
			}
		}
	}))
	defer srv.Close()

	resp, err := srv.Client().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for header, want := range map[string]string{
		"Content-Type":      "text/event-stream",
		"Cache-Control":     "no-cache, no-transform",
		"X-Accel-Buffering": "no",
	} {
		if got := resp.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}

	want := "retry: 3000\n\n" +
		": connected\n\n" +
		"id: 7\nevent: update\ndata: {\"version\":7}\n\n" +
		"data: first\ndata: second\ndata: third\ndata: fourth\n\n" +
		"event: empty\ndata: \n\n" +
		"event: heartbeat\ndata: {\"server_time\":\"2026-12-24T18:00:00.123Z\"}\n\n"
	if string(body) != want {
		t.Fatalf("body mismatch\n got: %q\nwant: %q", body, want)
	}
}

func TestStreamFlushesEachEventAndSeesTheClientLeave(t *testing.T) {
	firstRead := make(chan struct{})
	handlerDone := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream, err := NewStream(w, r)
		if err != nil {
			handlerDone <- err
			return
		}
		if err := stream.Send(Event{ID: "1", Data: []byte("one")}); err != nil {
			handlerDone <- err
			return
		}
		<-firstRead // the client has the first event although the handler is still running
		select {
		case <-stream.Done():
		case <-time.After(5 * time.Second):
			handlerDone <- errors.New("Done never fired after the client left")
			return
		}
		handlerDone <- stream.Send(Event{ID: "2", Data: []byte("two")})
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	reader := bufio.NewReader(resp.Body)
	var got strings.Builder
	for !strings.HasSuffix(got.String(), "\n\n") {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("reading the first event: %v", err)
		}
		got.WriteString(line)
	}
	if got.String() != "id: 1\ndata: one\n\n" {
		t.Fatalf("first event = %q", got.String())
	}

	cancel() // the client goes away
	close(firstRead)
	select {
	case err := <-handlerDone:
		if !errors.Is(err, ErrStreamClosed) {
			t.Fatalf("Send after disconnect = %v, want ErrStreamClosed", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("handler did not finish")
	}
}

func TestStreamOutlivesTheServerWriteTimeout(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream, err := NewStream(w, r)
		if err != nil {
			t.Errorf("NewStream: %v", err)
			return
		}
		_ = stream.Send(Event{ID: "1"})
		time.Sleep(300 * time.Millisecond) // well past the server's WriteTimeout
		if err := stream.Send(Event{ID: "2"}); err != nil {
			t.Errorf("Send after the write timeout: %v", err)
		}
	}))
	srv.Config.WriteTimeout = 100 * time.Millisecond
	srv.Start()
	defer srv.Close()

	resp, err := srv.Client().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading the stream: %v", err)
	}
	if want := "id: 1\ndata: \n\nid: 2\ndata: \n\n"; string(body) != want {
		t.Fatalf("body = %q, want %q", body, want)
	}
}

// Over HTTP/2 an expired write deadline resets the stream even when nothing is
// being written, so the per-write deadline must not stay armed while idle.
func TestStreamIdlesSafelyOverHTTP2(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			t.Errorf("request used %s, want HTTP/2", r.Proto)
		}
		stream, err := NewStream(w, r)
		if err != nil {
			t.Errorf("NewStream: %v", err)
			return
		}
		stream.SetWriteTimeout(50 * time.Millisecond)
		_ = stream.Send(Event{ID: "1"})
		time.Sleep(250 * time.Millisecond) // idle for several write timeouts
		if err := stream.Send(Event{ID: "2"}); err != nil {
			t.Errorf("Send after idling: %v", err)
		}
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	resp, err := srv.Client().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading the stream: %v", err)
	}
	if want := "id: 1\ndata: \n\nid: 2\ndata: \n\n"; string(body) != want {
		t.Fatalf("body = %q, want %q", body, want)
	}
}

func TestStreamRejectsEventsThatWouldBreakFraming(t *testing.T) {
	rec := httptest.NewRecorder()
	stream, err := NewStream(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	for name, e := range map[string]Event{
		"newline in id":   {ID: "1\nevent: forged"},
		"return in id":    {ID: "1\rdata: forged"},
		"nul in id":       {ID: "1\x00"},
		"newline in type": {Type: "update\ndata: forged"},
	} {
		if err := stream.Send(e); !errors.Is(err, ErrInvalidEvent) {
			t.Errorf("%s: err = %v, want ErrInvalidEvent", name, err)
		}
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("invalid events were partly written: %q", rec.Body.String())
	}
}

func TestStreamReportsLastEventID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Last-Event-ID", "41")
	stream, err := NewStream(httptest.NewRecorder(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got := stream.LastEventID(); got != "41" {
		t.Fatalf("LastEventID = %q", got)
	}
}

// plainWriter is a ResponseWriter that cannot flush, like one hidden behind
// middleware that does not expose Unwrap.
type plainWriter struct {
	header http.Header
	status int
}

func (p *plainWriter) Header() http.Header         { return p.header }
func (p *plainWriter) Write(b []byte) (int, error) { return len(b), nil }
func (p *plainWriter) WriteHeader(status int)      { p.status = status }

func TestNewStreamRefusesAWriterThatCannotFlush(t *testing.T) {
	w := &plainWriter{header: http.Header{}}
	_, err := NewStream(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if !errors.Is(err, http.ErrNotSupported) {
		t.Fatalf("err = %v, want one wrapping http.ErrNotSupported", err)
	}
	if w.status != 0 || len(w.header) != 0 {
		t.Fatalf("response was touched: status %d, headers %v", w.status, w.header)
	}
}

// brokenPipe is a flushable writer whose connection dies after a few writes.
type brokenPipe struct {
	plainWriter
	writesLeft int
}

func (b *brokenPipe) Write(p []byte) (int, error) {
	if b.writesLeft == 0 {
		return 0, errors.New("write: broken pipe")
	}
	b.writesLeft--
	return len(p), nil
}

func (b *brokenPipe) Flush() {}

func TestStreamStaysClosedAfterAFailedWrite(t *testing.T) {
	w := &brokenPipe{plainWriter: plainWriter{header: http.Header{}}, writesLeft: 1}
	stream, err := NewStream(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(Event{ID: "1"}); err != nil {
		t.Fatalf("first Send: %v", err)
	}
	if err := stream.Send(Event{ID: "2"}); !errors.Is(err, ErrStreamClosed) {
		t.Fatalf("Send on a dead connection: err = %v, want ErrStreamClosed", err)
	}
	// Later calls fail at once instead of writing into a dead connection.
	w.writesLeft = 10
	for name, call := range map[string]func() error{
		"Send":      func() error { return stream.Send(Event{ID: "3"}) },
		"Comment":   func() error { return stream.Comment("still there?") },
		"Heartbeat": func() error { return stream.Heartbeat(time.Now()) },
		"Retry":     func() error { return stream.Retry(time.Second) },
	} {
		if err := call(); !errors.Is(err, ErrStreamClosed) {
			t.Errorf("%s after a failed write: err = %v, want ErrStreamClosed", name, err)
		}
	}
	if w.writesLeft != 10 {
		t.Fatal("the stream kept writing after a failure")
	}
}
