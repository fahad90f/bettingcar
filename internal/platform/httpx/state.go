package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
)

// requestState is the per-request record shared by the router, the middleware and
// the handlers of one request. It is created once, at the outermost point, and
// reached through the request context, so that what an inner layer learns (which
// route matched, who is signed in, which problem was written) is visible to the
// outer layers when the handler returns. A request is handled on one goroutine, so
// the fields need no lock.
type requestState struct {
	logger    *slog.Logger
	recorder  *recorder
	requestID string
	clientIP  netip.Addr
	// viaProxyOnly is true when the client address is itself a trusted proxy: the
	// request came from our own infrastructure and carries no browser address, not
	// even one that cannot be read.
	viaProxyOnly bool
	pattern      string // the ServeMux pattern that matched, "" if none
	userID       string
	problem      string // code of the problem document written, "" if none
}

type stateKey struct{}

func stateFrom(ctx context.Context) *requestState {
	st, _ := ctx.Value(stateKey{}).(*requestState)
	return st
}

// ensureState returns the request's state, attaching a new one when the handler
// runs outside a Router (in a unit test, say).
func ensureState(r *http.Request) (*requestState, *http.Request) {
	if st := stateFrom(r.Context()); st != nil {
		return st, r
	}
	st := &requestState{clientIP: ClientIP(r, nil)}
	return st, r.WithContext(context.WithValue(r.Context(), stateKey{}, st))
}

// RequestIDFrom returns the id assigned to the request by the RequestID middleware,
// or "" when there is none. Store it with audit entries and pass it to jobs so that
// a support case can be traced through the logs.
func RequestIDFrom(ctx context.Context) string {
	if st := stateFrom(ctx); st != nil {
		return st.requestID
	}
	return ""
}

// ClientIPFrom returns the address of the client that sent the request, as resolved
// by the Router through its trusted proxies. The zero Addr means it is unknown.
func ClientIPFrom(ctx context.Context) netip.Addr {
	if st := stateFrom(ctx); st != nil {
		return st.clientIP
	}
	return netip.Addr{}
}

// SetUserID records who is making the request, for the access log and for rate
// limits keyed by user. The session middleware calls it; it is not an
// authorization decision and nothing reads it back to make one.
func SetUserID(ctx context.Context, userID string) {
	if st := stateFrom(ctx); st != nil {
		st.userID = userID
	}
}

// LoggerFrom returns the logger for the request: the Router's logger with the
// request id attached. Outside a request it is slog.Default().
func LoggerFrom(ctx context.Context) *slog.Logger {
	st := stateFrom(ctx)
	if st == nil {
		return slog.Default()
	}
	logger := st.logger
	if logger == nil {
		logger = slog.Default()
	}
	if st.requestID != "" {
		logger = logger.With(slog.String("request_id", st.requestID))
	}
	return logger
}
