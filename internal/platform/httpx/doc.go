// Package httpx is the HTTP layer shared by every domain: routing on the standard
// library's ServeMux, handlers that return errors, RFC 9457 problem responses, strict
// JSON decoding, parameter and pagination helpers, and the cross-cutting middleware.
//
// # Handlers and errors
//
// A [HandlerFunc] writes its response and returns nil, or returns an error and writes
// nothing. The router turns a returned error into a problem document with
// [WriteProblem]: an *apperr.Error is rendered with its code, status and safe
// message; anything else is logged with the request id and answered with an opaque
// 500. Handlers and middleware therefore never render errors themselves.
//
//	func (h *Handlers) getLot(w http.ResponseWriter, r *http.Request) error {
//	    number, err := httpx.PathInt[int32](r, "lot_number")
//	    if err != nil {
//	        return err
//	    }
//	    lot, err := h.lots.ByNumber(r.Context(), number)
//	    if err != nil {
//	        return err
//	    }
//	    return httpx.JSON(w, http.StatusOK, lot)
//	}
//
// # Routing
//
// [NewRouter] takes the middleware that must see every request, including those that
// match no route (request id, access log, panic recovery, security headers). Routes
// are registered with ServeMux patterns; [Router.Group] and [Router.With] derive
// routers that add middleware for some routes only:
//
//	r := httpx.NewRouter(httpx.RouterOptions{Logger: logger, TrustedProxies: cfg.TrustedProxies},
//	    httpx.RequestID, httpx.AccessLog, httpx.Recover, httpx.SecurityHeaders(cfg.CookieSecure))
//
//	api := r.Group(auth.Authenticate, authn.VerifyCSRF, httpx.NoStore)
//	api.Handle("GET /v1/lots/{lot_number}", h.getLot)
//	api.With(authn.RequireUser).Handle("POST /v1/auctions/{auction_id}/bids", h.placeBid,
//	    httpx.RateLimit(limiter, ratelimit.Bid, httpx.KeyByUser))
//
// Middleware runs in the order given: router-wide first, then the group's, then the
// route's own.
//
// # Request context
//
// The router keeps a small record for each request that middleware fills in and
// reads back: the request id ([RequestIDFrom]), the client address resolved through
// trusted proxies ([ClientIPFrom]), the signed-in user for the access log
// ([SetUserID]) and a logger that carries the request id ([LoggerFrom]).
//
// # Logging
//
// The access log records the method, the route pattern, the status, the duration,
// the response size, the request id, the user id and the problem code. It never
// records query strings, headers, cookies or bodies, and it records the raw path only
// for requests that matched no route.
package httpx
