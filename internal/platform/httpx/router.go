package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

// RouterOptions configures a Router.
type RouterOptions struct {
	// Logger receives the access log and the details of failed requests. Nil means
	// slog.Default().
	Logger *slog.Logger
	// TrustedProxies are the proxies whose X-Forwarded-For header is believed when
	// working out the client address. See ClientIP.
	TrustedProxies []netip.Prefix
}

// Router registers handlers on a ServeMux and applies middleware to them.
type Router struct {
	shared *routerCore
	mws    []Middleware // applied to routes registered through this router
}

// routerCore is the part of a router that its groups share.
type routerCore struct {
	mux     *http.ServeMux
	logger  *slog.Logger
	trusted []netip.Prefix
	entry   HandlerFunc // the router-wide middleware around dispatch
}

// NewRouter returns an empty router. The middleware given here wraps the whole
// router: it runs for every request, including requests that match no route, and
// before any middleware added by Group, With or Handle.
func NewRouter(opts RouterOptions, mws ...Middleware) *Router {
	core := &routerCore{
		mux:     http.NewServeMux(),
		logger:  opts.Logger,
		trusted: slices.Clone(opts.TrustedProxies),
	}
	if core.logger == nil {
		core.logger = slog.Default()
	}
	core.entry = chain(core.dispatch, mws)
	return &Router{shared: core}
}

// Handle registers h for a ServeMux pattern such as "GET /v1/lots/{lot_number}".
// The handler runs inside this router's middleware followed by mws. Like ServeMux,
// it panics when the pattern is invalid or conflicts with a registered one.
func (rt *Router) Handle(pattern string, h HandlerFunc, mws ...Middleware) {
	h = chain(h, slices.Concat(rt.mws, mws))
	rt.shared.mux.Handle(pattern, h)
}

// Group returns a router that registers on the same mux. Routes added through it
// run this router's middleware followed by mws. The receiver is not changed.
func (rt *Router) Group(mws ...Middleware) *Router {
	return &Router{shared: rt.shared, mws: slices.Concat(rt.mws, mws)}
}

// With is Group under the name that reads well for a single route:
//
//	r.With(authn.RequireUser).Handle("GET /v1/me", h.me)
//
// Like Group it returns a new router; calling it without using the result adds
// nothing.
func (rt *Router) With(mws ...Middleware) *Router {
	return rt.Group(mws...)
}

// ServeHTTP implements http.Handler.
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	core := rt.shared
	rec := &recorder{ResponseWriter: w}
	client, malformed := resolveClient(r, core.trusted)
	// The route is looked up before any middleware runs, so that the access log can
	// name it even when router-wide middleware refuses the request.
	_, pattern := core.mux.Handler(r)
	st := &requestState{
		logger:       core.logger,
		recorder:     rec,
		clientIP:     client,
		viaProxyOnly: !malformed && isTrusted(client, core.trusted),
		pattern:      pattern,
	}
	r = r.WithContext(context.WithValue(r.Context(), stateKey{}, st))
	if err := core.entry(rec, r); err != nil {
		WriteProblem(rec, r, err)
	}
}

// dispatch hands the request to the mux, or reports that nothing matches.
func (c *routerCore) dispatch(w http.ResponseWriter, r *http.Request) error {
	if stateFrom(r.Context()).pattern == "" {
		return c.unmatched(w, r)
	}
	c.mux.ServeHTTP(w, r)
	return nil
}

// unmatched converts the mux's plain-text "not found" and "method not allowed"
// answers into errors, so that they are rendered as problem documents like every
// other failure.
func (c *routerCore) unmatched(w http.ResponseWriter, r *http.Request) error {
	// Running the mux's own handler against a throwaway writer is the only way to
	// learn whether the path exists for another method, and which.
	fallback, _ := c.mux.Handler(r)
	probe := &probeWriter{header: make(http.Header)}
	fallback.ServeHTTP(probe, r)
	if probe.status == http.StatusMethodNotAllowed {
		w.Header().Set("Allow", probe.header.Get("Allow"))
		return apperr.New("method_not_allowed", http.StatusMethodNotAllowed,
			"This address does not support the "+r.Method+" method.")
	}
	return apperr.New(apperr.CodeNotFound, http.StatusNotFound, "There is nothing at this address.")
}

// probeWriter records the status and headers a handler would send.
type probeWriter struct {
	header http.Header
	status int
}

func (p *probeWriter) Header() http.Header { return p.header }

func (p *probeWriter) Write(b []byte) (int, error) { return len(b), nil }

func (p *probeWriter) WriteHeader(status int) {
	if p.status == 0 {
		p.status = status
	}
}
