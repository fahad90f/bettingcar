package httpx

import (
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

// HeaderRequestID carries the request id in both directions.
const HeaderRequestID = "X-Request-Id"

// maxLoggedPath bounds the raw path logged for requests that matched no route.
const maxLoggedPath = 200

// RequestID gives every request an id, echoes it in the response and makes it
// available through RequestIDFrom and LoggerFrom. An id sent by the caller (the web
// server or an edge proxy) is kept when it looks like one, so a page view can be
// followed across services; anything else is replaced.
func RequestID(next HandlerFunc) HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		st, r := ensureState(r)
		id := r.Header.Get(HeaderRequestID)
		if !isRequestID(id) {
			id = rand.Text()
		}
		st.requestID = id
		w.Header().Set(HeaderRequestID, id)
		return next(w, r)
	}
}

// isRequestID accepts 8 to 64 letters, digits, dots, dashes and underscores: enough
// for UUIDs and trace ids, and nothing that could forge a log line.
func isRequestID(s string) bool {
	if len(s) < 8 || len(s) > 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		ok := c == '.' || c == '-' || c == '_' ||
			(c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !ok {
			return false
		}
	}
	return true
}

// AccessLog writes one line per request: method, route pattern, status, duration,
// response size, request id, and the user id and problem code when there are any.
// The query string, headers and bodies are never logged, and the raw path only when
// no route matched.
//
// It renders any error returned by the handlers it wraps, so the status and size it
// logs are the ones the client received. Place it outside Recover so that panics are
// logged as the 500 they become.
func AccessLog(next HandlerFunc) HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		st, r := ensureState(r)
		rec := st.recorder
		if rec == nil {
			// Outside a Router nothing has wrapped the writer yet.
			rec = &recorder{ResponseWriter: w}
			st.recorder, w = rec, rec
		}
		start := time.Now()

		// A panic that nothing below recovered still deserves its line.
		defer func() {
			if p := recover(); p != nil {
				logAccess(r, st, http.StatusInternalServerError, rec.bytes, time.Since(start))
				panic(p)
			}
		}()
		if err := next(w, r); err != nil {
			WriteProblem(w, r, err)
		}
		logAccess(r, st, rec.status, rec.bytes, time.Since(start))
		return nil
	}
}

func logAccess(r *http.Request, st *requestState, status int, size int64, elapsed time.Duration) {
	if status == 0 {
		status = http.StatusOK // the server sends 200 when a handler writes nothing
	}
	attrs := []slog.Attr{
		slog.String("method", r.Method),
		slog.String("route", patternPath(st.pattern)),
		slog.Int("status", status),
		slog.Float64("duration_ms", float64(elapsed.Microseconds())/1000),
		slog.Int64("bytes", size),
	}
	if st.pattern == "" {
		attrs = append(attrs, slog.String("path", truncate(r.URL.Path, maxLoggedPath)))
	}
	if st.userID != "" {
		attrs = append(attrs, slog.String("user_id", st.userID))
	}
	if st.problem != "" {
		attrs = append(attrs, slog.String("code", st.problem))
	}
	level := slog.LevelInfo
	if status >= http.StatusInternalServerError {
		level = slog.LevelError
	}
	LoggerFrom(r.Context()).LogAttrs(r.Context(), level, "request", attrs...)
}

// patternPath strips the method from a ServeMux pattern: "GET /v1/lots/{n}" becomes
// "/v1/lots/{n}".
func patternPath(pattern string) string {
	// ServeMux separates the method from the path with spaces or tabs.
	if i := strings.IndexAny(pattern, " \t"); i >= 0 {
		return strings.TrimLeft(pattern[i+1:], " \t")
	}
	return pattern
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// panicError carries a recovered panic to WriteProblem, which logs it with its
// stack and answers with an opaque 500.
type panicError struct {
	value any
	stack []byte
}

func (e *panicError) Error() string { return fmt.Sprintf("panic: %v", e.value) }

// Recover turns a panic in a handler into a 500 problem response and a log entry
// with the stack, and keeps the server running. http.ErrAbortHandler is passed on:
// it is how a handler deliberately aborts a response.
func Recover(next HandlerFunc) HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) (err error) {
		defer func() {
			p := recover()
			if p == nil {
				return
			}
			if p == http.ErrAbortHandler {
				panic(p)
			}
			err = apperr.Internal(&panicError{value: p, stack: debug.Stack()})
		}()
		return next(w, r)
	}
}
