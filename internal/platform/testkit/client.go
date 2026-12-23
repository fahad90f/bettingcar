package testkit

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/authn"
)

const (
	userAgent = "alder-testkit"
	// requestTimeout bounds one exchange. Event streams are opened with Stream,
	// which has no such limit.
	requestTimeout = 30 * time.Second
	// sessionPath is where a browser learns the CSRF token of its session.
	sessionPath = "/v1/session"
)

// Client talks to the application the way a browser behind the web server does: it
// keeps cookies, sends a CSRF token with every state-changing request (its
// session's, or a visitor's pair while it has no session) and arrives from its own
// address. Every exchange it makes is checked against the
// API contract, and a mismatch fails the test.
//
// A Client is one visitor; use Harness.NewClient or Harness.SignIn for another. It
// is safe for use by several goroutines.
type Client struct {
	// IP is the address the application sees the client at. It travels in
	// X-Forwarded-For, which the application believes because the harness connects
	// from a trusted proxy address, as the web server does.
	IP netip.Addr

	harness *Harness
	http    *http.Client
	base    *url.URL

	mu sync.Mutex
	// csrfToken is the token of the session whose cookie value is csrfFor. A
	// session's token changes whenever its cookie does.
	csrfToken string
	csrfFor   string
}

func newClient(h *Harness, ip netip.Addr) *Client {
	base, err := url.Parse(h.Server.URL)
	if err != nil {
		panic("testkit: " + err.Error()) // httptest always produces a valid URL
	}
	jar, _ := cookiejar.New(nil) // never fails without options
	return &Client{
		IP:      ip,
		harness: h,
		base:    base,
		http: &http.Client{
			Transport: h.Server.Client().Transport,
			Jar:       jar,
			Timeout:   requestTimeout,
			// A redirect is an answer to inspect, not something to follow.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// RawBody is a request body sent as it is, with its own content type: an upload.
// Any other body value is encoded as JSON.
type RawBody struct {
	ContentType string
	Data        []byte
}

// RequestOption adjusts one request.
type RequestOption func(*requestOptions)

type requestOptions struct {
	header      http.Header
	withoutCSRF bool
	noContract  bool
}

// WithHeader sets a request header. Setting X-CSRF-Token replaces the token the
// client would send by itself.
func WithHeader(name, value string) RequestOption {
	return func(o *requestOptions) { o.header.Set(name, value) }
}

// WithoutCSRF sends a state-changing request without a CSRF token, the session's
// or a visitor's, to test that the application refuses it.
func WithoutCSRF() RequestOption {
	return func(o *requestOptions) { o.withoutCSRF = true }
}

// NoContract marks this one request as deliberately outside the API contract, so
// that it is not checked. See OutsideContract for marking a path once.
func NoContract() RequestOption {
	return func(o *requestOptions) { o.noContract = true }
}

// Response is what the application answered.
type Response struct {
	Status int
	Header http.Header
	// Body is the response body as received.
	Body []byte
	// JSON is the decoded body of a JSON response, problem documents included:
	// a map[string]any, a []any or a scalar, with numbers kept as json.Number so
	// that amounts and identifiers stay exact. It is nil for any other body.
	JSON any
}

// Decode unmarshals the body into dst and fails the test when it cannot.
func (r *Response) Decode(t testing.TB, dst any) {
	t.Helper()
	if err := json.Unmarshal(r.Body, dst); err != nil {
		t.Fatalf("decoding the %d response: %v\nbody: %s", r.Status, err, r.Body)
	}
}

// Code returns the "code" of a problem response, or "" for anything else.
func (r *Response) Code() string {
	document, _ := r.JSON.(map[string]any)
	code, _ := document["code"].(string)
	return code
}

// RequireStatus fails the test, showing the body, unless the status is want. It
// returns the response so that calls can be chained.
func (r *Response) RequireStatus(t testing.TB, want int) *Response {
	t.Helper()
	if r.Status != want {
		t.Fatalf("status = %d, want %d\nbody: %s", r.Status, want, r.Body)
	}
	return r
}

// GET sends a GET request. path may carry a query string; an absolute URL, such
// as one the API returned for a stored file, is sent to the harness's server.
func (c *Client) GET(t testing.TB, path string, opts ...RequestOption) *Response {
	t.Helper()
	return c.Do(t, http.MethodGet, path, nil, opts...)
}

// POST sends body as JSON (or as it is, for a RawBody; nil sends none).
func (c *Client) POST(t testing.TB, path string, body any, opts ...RequestOption) *Response {
	t.Helper()
	return c.Do(t, http.MethodPost, path, body, opts...)
}

// PUT sends a PUT request; see POST for the body.
func (c *Client) PUT(t testing.TB, path string, body any, opts ...RequestOption) *Response {
	t.Helper()
	return c.Do(t, http.MethodPut, path, body, opts...)
}

// PATCH sends a PATCH request; see POST for the body.
func (c *Client) PATCH(t testing.TB, path string, body any, opts ...RequestOption) *Response {
	t.Helper()
	return c.Do(t, http.MethodPatch, path, body, opts...)
}

// DELETE sends a DELETE request.
func (c *Client) DELETE(t testing.TB, path string, opts ...RequestOption) *Response {
	t.Helper()
	return c.Do(t, http.MethodDelete, path, nil, opts...)
}

// Do sends one request through the full handler stack and returns the response.
// It fails the test when the request cannot be sent, and marks the test as failed,
// with a report of the differences, when the exchange does not conform to the API
// contract.
func (c *Client) Do(t testing.TB, method, path string, body any, opts ...RequestOption) *Response {
	t.Helper()
	o := requestOptions{header: make(http.Header)}
	for _, opt := range opts {
		opt(&o)
	}
	target, err := c.resolve(path)
	if err != nil {
		t.Fatalf("testkit: %s %s: %v", method, path, err)
	}
	payload, contentType, err := encodeBody(body)
	if err != nil {
		t.Fatalf("testkit: %s %s: encoding the body: %v", method, path, err)
	}

	header := make(http.Header)
	header.Set("User-Agent", userAgent)
	header.Set("X-Forwarded-For", c.IP.String())
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	if changesState(method) && !o.withoutCSRF {
		if token := c.csrf(t); token != "" {
			header.Set(authn.HeaderCSRFToken, token)
		}
	}
	for name, values := range o.header {
		header[name] = values
	}

	response := c.send(t, method, target, header, payload)
	if !o.noContract && !c.harness.outsideContract(target.Path) {
		violation := c.harness.contract.check(exchange{
			method: method, target: target.RequestURI(), requestHeader: header, requestBody: payload,
			status: response.Status, responseHeader: response.Header, responseBody: response.Body,
		})
		if violation != "" {
			t.Error(violation)
		}
	}
	return response
}

func (c *Client) send(t testing.TB, method string, target *url.URL, header http.Header, payload []byte) *Response {
	t.Helper()
	request, err := http.NewRequest(method, target.String(), bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("testkit: %s %s: %v", method, target.RequestURI(), err)
	}
	request.Header = header
	answer, err := c.http.Do(request)
	if err != nil {
		t.Fatalf("testkit: %s %s: %v", method, target.RequestURI(), err)
	}
	defer func() { _ = answer.Body.Close() }()
	body, err := io.ReadAll(answer.Body)
	if err != nil {
		t.Fatalf("testkit: %s %s: reading the response: %v", method, target.RequestURI(), err)
	}
	response := &Response{Status: answer.StatusCode, Header: answer.Header, Body: body}
	if isJSON(answer.Header.Get("Content-Type")) {
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		// A body that claims to be JSON and is not is left for the contract check
		// and the test's own assertions to report.
		_ = decoder.Decode(&response.JSON)
	}
	return response
}

// resolve turns a path, or an absolute URL from an API response, into an address
// on the harness's server.
func (c *Client) resolve(path string) (*url.URL, error) {
	u, err := url.Parse(path)
	if err != nil {
		return nil, err
	}
	u.Scheme, u.Host = c.base.Scheme, c.base.Host
	if !strings.HasPrefix(u.Path, "/") {
		u.Path = "/" + u.Path
	}
	return u, nil
}

// csrf returns the CSRF token to send with a state-changing request. With a
// session it is the session's token: like a browser, the client reads it from
// GET /v1/session, and reads it again whenever the session cookie has changed.
// Without one it is the token of the visitor's pair.
func (c *Client) csrf(t testing.TB) string {
	t.Helper()
	session := c.sessionCookie()
	if session == "" {
		return c.visitorCSRF()
	}
	c.mu.Lock()
	token, known := c.csrfToken, c.csrfFor == session
	c.mu.Unlock()
	if known {
		return token
	}

	answer := c.GET(t, sessionPath)
	document, _ := answer.JSON.(map[string]any)
	token, _ = document["csrf_token"].(string)
	if answer.Status != http.StatusOK || token == "" {
		t.Fatalf("testkit: the client has a session cookie, but GET %s did not give its csrf_token (status %d).\n"+
			"A browser reads the token there before any state-changing request.\nbody: %s",
			sessionPath, answer.Status, answer.Body)
	}
	c.mu.Lock()
	c.csrfToken, c.csrfFor = token, session
	c.mu.Unlock()
	return token
}

// visitorCSRF returns the token of the client's visitor pair. The pair is the one
// the application issued when the client has read GET /v1/session; otherwise the
// client mints it with the application's own settings (authn.AnonymousCSRF), as
// Harness.SignIn makes a session without the sign-in form. Either way the cookie
// is in the jar and the application checks the header against it.
func (c *Client) visitorCSRF() string {
	visitor := authn.NewAnonymousCSRF(c.harness.Config)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, cookie := range c.http.Jar.Cookies(c.base) {
		if cookie.Name == visitor.CookieName {
			return visitor.Token(cookie.Value)
		}
	}
	cookie := visitor.NewCookie()
	c.http.Jar.SetCookies(c.base, []*http.Cookie{cookie})
	return visitor.Token(cookie.Value)
}

// sessionCookie returns the value of the session cookie the client holds, or "".
func (c *Client) sessionCookie() string {
	for _, cookie := range c.http.Jar.Cookies(c.base) {
		if cookie.Name == c.harness.Config.SessionCookieName {
			return cookie.Value
		}
	}
	return ""
}

// encodeBody returns the bytes and content type of a request body.
func encodeBody(body any) ([]byte, string, error) {
	switch b := body.(type) {
	case nil:
		return nil, "", nil
	case RawBody:
		return b.Data, b.ContentType, nil
	}
	encoded, err := json.Marshal(body)
	return encoded, "application/json", err
}

func changesState(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return false
	}
	return true
}

func isJSON(contentType string) bool {
	mediaType, _, _ := strings.Cut(contentType, ";")
	mediaType = strings.TrimSpace(mediaType)
	return mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")
}
