package seed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/fahad90f/bettingcar/internal/platform/authn"
)

// Some of what the demo shows has to have happened a moment ago: a report just
// filed, a dispute just raised, a cancellation waiting for its second person. The
// seed has the product do these itself, by handing the application's own handler
// the request a person would have sent, so that the case, its timeline, the audit
// entry and the notifications are the real ones.

// actAs sends one request to the application as an account and decodes the answer
// into out, when out is not nil. It uses a demo session, which is removed again:
// nobody signed in, so the account must not say that somebody did.
func (s *seeder) actAs(ctx context.Context, who *account, method, path string, body, out any) (err error) {
	params := authn.CreateParams{UserID: who.id, Method: authn.MethodDemo, UserAgent: "alder seed"}
	if len(who.roles) > 0 {
		params.MFAMethod = authn.MFADemo
	}
	token, session, err := s.deps.Auth.Sessions.Create(ctx, s.deps.Pool, params)
	if err != nil {
		return fmt.Errorf("seed: opening a session for %s: %w", who.key, err)
	}
	defer func() {
		_, deleteErr := s.deps.Pool.Exec(context.WithoutCancel(ctx), `DELETE FROM sessions WHERE id = $1`, session.ID)
		if err == nil && deleteErr != nil {
			err = fmt.Errorf("seed: removing the session of %s: %w", who.key, deleteErr)
		}
	}()

	encoded, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("seed: encoding the request %s %s: %w", method, path, err)
	}
	request, err := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(encoded))
	if err != nil {
		return fmt.Errorf("seed: building the request %s %s: %w", method, path, err)
	}
	request.RequestURI, request.RemoteAddr = path, "127.0.0.1:0"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(authn.HeaderCSRFToken, session.CSRFToken)
	cookies := newRecorder()
	s.deps.Auth.Cookies.Set(cookies, token, session.AbsoluteExpiresAt)
	for _, cookie := range (&http.Response{Header: cookies.header}).Cookies() {
		request.AddCookie(cookie)
	}

	response := newRecorder()
	s.handler.ServeHTTP(response, request)
	if response.status >= http.StatusBadRequest {
		return fmt.Errorf("seed: %s %s as %s was answered with %d: %s", method, path, who.key, response.status, response.body.String())
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(response.body.Bytes(), out); err != nil {
		return fmt.Errorf("seed: reading the answer to %s %s: %w", method, path, err)
	}
	return nil
}

// recorder keeps a handler's answer in memory.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newRecorder() *recorder { return &recorder{header: http.Header{}, status: http.StatusOK} }

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) WriteHeader(status int)      { r.status = status }
func (r *recorder) Write(p []byte) (int, error) { return r.body.Write(p) }
