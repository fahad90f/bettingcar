package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

// ProblemTypeBase prefixes the "type" member of problem documents. It follows the
// example in the API contract (api/src/_root.yaml).
const ProblemTypeBase = "https://alder.example/problems/"

// statusClientClosedRequest is the conventional status for a request whose client
// went away before the answer was ready. Nobody receives it; it is for the logs.
const statusClientClosedRequest = 499

// problemKinds gives the general kinds of problem a type and title. The type says
// what kind of failure it is; the document's "code" says exactly which one.
var problemKinds = map[int]struct{ slug, title string }{
	http.StatusBadRequest:          {"validation", "The request is not valid"},
	http.StatusUnauthorized:        {"unauthenticated", "Sign-in required"},
	http.StatusForbidden:           {"forbidden", "Not allowed"},
	http.StatusNotFound:            {"not-found", "Not found"},
	http.StatusConflict:            {"conflict", "Conflict with the current state"},
	http.StatusUnprocessableEntity: {"unprocessable", "The request could not be carried out"},
	http.StatusTooManyRequests:     {"rate-limited", "Too many requests"},
	http.StatusInternalServerError: {"internal", "Something went wrong"},
}

// problem is the fixed part of an RFC 9457 problem document, as defined by the
// Problem schema in the API contract.
type problem struct {
	Type      string              `json:"type"`
	Title     string              `json:"title"`
	Status    int                 `json:"status"`
	Code      string              `json:"code"`
	Detail    string              `json:"detail,omitempty"`
	RequestID string              `json:"request_id,omitempty"`
	Errors    []apperr.FieldError `json:"errors,omitempty"`
}

// WriteProblem answers the request with an application/problem+json document for
// err. An *apperr.Error supplies the status, code, detail, field errors and extra
// members. Any other error is logged with the request id and answered with an
// opaque 500, so internal details never reach the client. Routers call it for
// errors returned by handlers; handlers do not need to.
func WriteProblem(w http.ResponseWriter, r *http.Request, err error) {
	appErr, level, report := classify(r, err)
	if report {
		logProblem(r, appErr, err, level)
	}

	st := stateFrom(r.Context())
	if st != nil {
		st.problem = appErr.Code
		if st.recorder != nil && st.recorder.started() {
			// The status line is gone; a second document would corrupt the body.
			LoggerFrom(r.Context()).Warn("error after the response had started; the client received a partial response",
				slog.String("code", appErr.Code))
			return
		}
	}

	doc := problem{
		Type:   "about:blank",
		Title:  http.StatusText(appErr.Status),
		Status: appErr.Status,
		Code:   appErr.Code,
		Detail: appErr.Message,
		Errors: appErr.Fields,
	}
	if kind, ok := problemKinds[appErr.Status]; ok {
		doc.Type, doc.Title = ProblemTypeBase+kind.slug, kind.title
	}
	if st != nil {
		doc.RequestID = st.requestID
	}
	body, encodeErr := encodeProblem(doc, appErr.Extra)
	if encodeErr != nil {
		LoggerFrom(r.Context()).Error("problem extras could not be encoded", slog.String("error", encodeErr.Error()))
		body, _ = encodeProblem(doc, nil)
	}

	h := w.Header()
	h.Set("Content-Type", "application/problem+json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if retry, ok := appErr.RetryAfter(); ok {
		h.Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
	}
	w.WriteHeader(appErr.Status)
	_, _ = w.Write(body)
}

// classify decides how an error is presented and whether, and how loudly, it is
// logged. Expected refusals are not logged here: the access log carries their code.
func classify(r *http.Request, err error) (appErr *apperr.Error, level slog.Level, report bool) {
	if known, ok := apperr.As(err); ok {
		return known, slog.LevelError, known.Status >= http.StatusInternalServerError
	}
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		return errPayloadTooLarge, slog.LevelInfo, false
	}
	switch {
	case errors.Is(err, context.Canceled) && r.Context().Err() != nil:
		// The client went away. That is not a fault of ours and not worth an alert.
		return apperr.New("client_closed_request", statusClientClosedRequest, "The request was cancelled."), slog.LevelDebug, true
	case errors.Is(err, context.DeadlineExceeded):
		return apperr.New("timeout", http.StatusServiceUnavailable, "This took too long. Please try again."), slog.LevelWarn, true
	}
	return apperr.Internal(err), slog.LevelError, true
}

func logProblem(r *http.Request, appErr *apperr.Error, err error, level slog.Level) {
	attrs := []slog.Attr{
		slog.String("code", appErr.Code),
		slog.Int("status", appErr.Status),
		slog.String("method", r.Method),
		slog.String("route", routeOf(r.Context())),
		slog.String("error", err.Error()),
	}
	if p, ok := errors.AsType[*panicError](err); ok {
		attrs = append(attrs, slog.String("stack", string(p.stack)))
	}
	LoggerFrom(r.Context()).LogAttrs(r.Context(), level, "request failed", attrs...)
}

// reservedMembers cannot be replaced by an error's Extra.
var reservedMembers = []string{"type", "title", "status", "code", "detail", "request_id", "errors"}

// encodeProblem writes the fixed members first and the extra members after them, in
// a stable order, as one JSON object.
func encodeProblem(doc problem, extra map[string]any) ([]byte, error) {
	body, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	out := bytes.NewBuffer(body[:len(body)-1]) // reopen the object
	for _, key := range slices.Sorted(maps.Keys(extra)) {
		if slices.Contains(reservedMembers, key) {
			continue
		}
		name, _ := json.Marshal(key)
		value, err := json.Marshal(extra[key])
		if err != nil {
			return nil, fmt.Errorf("extra member %q: %w", key, err)
		}
		out.WriteByte(',')
		out.Write(name)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteString("}\n")
	return out.Bytes(), nil
}

// routeOf returns the path pattern of the matched route without its method, or ""
// when no route matched.
func routeOf(ctx context.Context) string {
	st := stateFrom(ctx)
	if st == nil {
		return ""
	}
	return patternPath(st.pattern)
}
