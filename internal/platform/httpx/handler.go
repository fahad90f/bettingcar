package httpx

import "net/http"

// HandlerFunc handles a request. It either writes a response and returns nil, or
// returns an error without writing; the router renders the error.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// ServeHTTP makes a HandlerFunc usable as an http.Handler outside a Router, for
// example in a test: a returned error is rendered as a problem document.
func (h HandlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := h(w, r); err != nil {
		WriteProblem(w, r, err)
	}
}

// Middleware wraps a handler. It may answer the request itself by returning an
// error, change the request it passes on, or act after the handler returns.
type Middleware func(HandlerFunc) HandlerFunc

// Adapt turns a standard handler into a HandlerFunc, so that it can be registered
// on a Router and wrapped by Middleware.
func Adapt(h http.Handler) HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		h.ServeHTTP(w, r)
		return nil
	}
}

// chain wraps h so that the first middleware is the outermost.
func chain(h HandlerFunc, mws []Middleware) HandlerFunc {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}
