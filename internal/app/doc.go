// Package app wires the application together. It builds the platform dependencies,
// constructs the eight domains, connects the seams between them and assembles what
// a process runs: one HTTP handler, the worker loops and the live feeds. The alder
// binary and the test kit both start from [New], so tests exercise exactly the
// handler stack that is deployed.
//
// # Requests
//
// Every request, including one that matches no route, passes through this chain in
// order:
//
//	request id          X-Request-Id, kept from the web server when it sent one
//	access log          one line per request; renders any error below it
//	recover             a panic becomes an opaque 500 and a logged stack
//	security headers    nosniff, no framing, a locked-down CSP, HSTS with secure cookies
//	cross-origin        state-changing requests from another site are refused
//	rate limit          ratelimit.APIDefault per client address
//	body limit          MaxRequestBody bytes at most
//	authenticate        the session cookie becomes the request's Principal, if valid
//	CSRF                a state-changing request with a session needs X-CSRF-Token
//
// The rate and body limits come before authentication so that a flood is turned
// away before it costs a session lookup. A domain adds what its routes need on top:
// authn.RequireUser and its siblings, httpx.NoStore for private responses,
// httpx.RequireJSON for JSON endpoints and tighter rate limits such as
// ratelimit.Bid.
//
// JSON bodies are read with httpx.DecodeJSON, which takes its own, much smaller
// limit. MaxRequestBody is the ceiling for the one kind of request that streams its
// body: an upload.
//
// # Processes
//
// The API process serves [App.Handler] and runs [App.RunLiveFeeds]. The worker
// process runs [App.RunWorkers]. With RUN_WORKERS_IN_API=true one local process
// does both.
//
// # Seams
//
// Where one domain needs another, the consumer declares an interface and the owner
// implements it; connect (seams.go) joins them, and is the only place that knows
// about both. A domain connects to a seam by implementing a method in its own
// package, so wiring never needs a change here.
package app
