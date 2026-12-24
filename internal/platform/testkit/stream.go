package testkit

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/fahad90f/bettingcar/internal/platform/events"
)

const (
	eventStreamType = "text/event-stream"
	// sseEventsExtension is where the contract lists a stream's events: under the
	// 200 response's text/event-stream content, event name to the schema of its data.
	sseEventsExtension = "x-sse-events"
	maxEventBytes      = 1 << 20
)

// Stream is an open event stream (Server-Sent Events), read one event at a time.
type Stream struct {
	// Header is the header of the stream's response.
	Header http.Header

	operation string
	// schemas gives the schema of each event's data by event name. It is nil for a
	// stream outside the contract, whose events are not checked.
	schemas map[string]*openapi3.Schema
	events  chan events.Event
	cancel  context.CancelFunc
}

// Stream opens the event stream at path and returns as soon as the application has
// begun to answer. It fails the test unless the answer is a 200 event stream; use
// GET for the other answers a stream endpoint can give. The stream is closed when
// the test ends, or by Close.
//
// The events the stream carries are checked against the contract as Next returns
// them: the operation must list each event's name under x-sse-events, and the
// event's data must match the schema given there.
func (c *Client) Stream(t testing.TB, path string, opts ...RequestOption) *Stream {
	t.Helper()
	o := requestOptions{header: make(http.Header)}
	for _, opt := range opts {
		opt(&o)
	}
	target, err := c.resolve(path)
	if err != nil {
		t.Fatalf("testkit: stream %s: %v", path, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		cancel()
		t.Fatalf("testkit: stream %s: %v", path, err)
	}
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("X-Forwarded-For", c.IP.String())
	request.Header.Set("Accept", eventStreamType)
	for name, values := range o.header {
		request.Header[name] = values
	}

	// A stream outlives the timeout that bounds an ordinary exchange.
	streaming := *c.http
	streaming.Timeout = 0
	answer, err := streaming.Do(request)
	if err != nil {
		cancel()
		t.Fatalf("testkit: stream %s: %v", path, err)
	}
	if mediaType, _, _ := strings.Cut(answer.Header.Get("Content-Type"), ";"); answer.StatusCode != http.StatusOK || mediaType != eventStreamType {
		body, _ := io.ReadAll(io.LimitReader(answer.Body, 4<<10))
		_ = answer.Body.Close()
		cancel()
		t.Fatalf("testkit: GET %s is not an open event stream: status %d, Content-Type %q\nbody: %s",
			target.RequestURI(), answer.StatusCode, answer.Header.Get("Content-Type"), body)
	}

	stream := &Stream{Header: answer.Header, events: make(chan events.Event, 64), cancel: cancel}
	if !o.noContract && !c.harness.outsideContract(target.Path) {
		stream.operation, stream.schemas, err = c.harness.contract.streamEvents(target.RequestURI())
		if err != nil {
			t.Errorf("contract violation: GET %s: %v", target.RequestURI(), err)
		}
	}
	go func() {
		defer close(stream.events)
		defer func() { _ = answer.Body.Close() }()
		readEvents(ctx, answer.Body, stream.events)
	}()
	t.Cleanup(stream.Close)
	return stream
}

// Next returns the next event of the stream. It fails the test when none arrives
// within timeout or the application ends the stream, and marks the test as failed
// when the event does not conform to the contract.
func (s *Stream) Next(t testing.TB, timeout time.Duration) events.Event {
	t.Helper()
	select {
	case event, open := <-s.events:
		if !open {
			t.Fatal("testkit: the event stream ended")
		}
		if violation := s.check(event); violation != "" {
			t.Error(violation)
		}
		return event
	case <-time.After(timeout):
		t.Fatalf("testkit: no event arrived within %s", timeout)
		return events.Event{}
	}
}

// Close ends the stream. Closing twice is harmless.
func (s *Stream) Close() { s.cancel() }

// check compares one event with what the contract says the stream carries.
func (s *Stream) check(event events.Event) string {
	if s.schemas == nil {
		return ""
	}
	schema, listed := s.schemas[event.Type]
	if !listed {
		return fmt.Sprintf("contract violation: %s sent an event named %q, which its %s does not list",
			s.operation, event.Type, sseEventsExtension)
	}
	var data any
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return fmt.Sprintf("contract violation: %s: the data of a %q event is not JSON: %v\ndata: %s",
			s.operation, event.Type, err, event.Data)
	}
	if err := schema.VisitJSON(data, openapi3.MultiErrors(), openapi3.VisitAsResponse()); err != nil {
		return report(fmt.Sprintf("%s: the data of a %q event does not match %s", s.operation, event.Type, contractFile),
			err, "event data", event.Data)
	}
	return ""
}

// streamEvents finds the event stream operation for a path and returns the schema
// of each of its events.
func (c *contract) streamEvents(target string) (operation string, schemas map[string]*openapi3.Schema, err error) {
	request, err := http.NewRequest(http.MethodGet, "http://contract.invalid"+target, nil)
	if err != nil {
		return "", nil, err
	}
	route, _, err := c.router.FindRoute(request)
	if err != nil {
		return "", nil, fmt.Errorf("the contract has no such operation (%s); describe it in api/src, or mark the path with testkit.OutsideContract", contractFile)
	}
	operation = fmt.Sprintf("GET %s (%s)", route.Path, route.Operation.OperationID)
	var listed map[string]any
	if ok := route.Operation.Responses.Status(http.StatusOK); ok != nil && ok.Value != nil {
		if content := ok.Value.Content.Get(eventStreamType); content != nil {
			listed, _ = content.Extensions[sseEventsExtension].(map[string]any)
		}
	}
	if len(listed) == 0 {
		return operation, nil, fmt.Errorf("%s does not document a %s response with its events under %s", operation, eventStreamType, sseEventsExtension)
	}
	schemas = make(map[string]*openapi3.Schema, len(listed))
	for name, entry := range listed {
		reference, _ := entry.(map[string]any)["$ref"].(string)
		schema := c.schemas[strings.TrimPrefix(reference, "#/components/schemas/")]
		if schema == nil || schema.Value == nil {
			return operation, nil, fmt.Errorf("%s: the %q event's schema %q is not one of components.schemas", operation, name, reference)
		}
		schemas[name] = schema.Value
	}
	return operation, schemas, nil
}

// readEvents parses a text/event-stream body and sends each event as it
// completes. It returns when the body ends or the stream is closed.
func readEvents(ctx context.Context, body io.Reader, out chan<- events.Event) {
	lines := bufio.NewScanner(body)
	lines.Buffer(make([]byte, 0, 64<<10), maxEventBytes)
	var (
		event   events.Event
		data    []string
		pending bool
	)
	for lines.Scan() {
		line := lines.Text()
		if line == "" {
			// A blank line ends the event.
			if pending {
				event.Data = []byte(strings.Join(data, "\n"))
				select {
				case out <- event:
				case <-ctx.Done():
					return
				}
			}
			event, data, pending = events.Event{}, nil, false
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "id":
			event.ID, pending = value, true
		case "event":
			event.Type, pending = value, true
		case "data":
			data, pending = append(data, value), true
		}
		// Comments (an empty field name) and retry hints are not events.
	}
}
