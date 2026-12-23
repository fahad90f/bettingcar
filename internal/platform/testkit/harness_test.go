package testkit

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
)

func TestNewAppServesTheApplication(t *testing.T) {
	t.Parallel()
	h := NewApp(t)

	// Both probes are part of the contract, so these calls also check it.
	health := h.GET(t, "/healthz").RequireStatus(t, http.StatusOK)
	if got := health.JSON.(map[string]any)["status"]; got != "ok" {
		t.Errorf("/healthz status = %v, want ok", got)
	}
	var ready struct {
		Status string
		Checks []struct{ Name, Status string }
	}
	h.GET(t, "/readyz").RequireStatus(t, http.StatusOK).Decode(t, &ready)
	if ready.Status != "ready" || len(ready.Checks) != 2 {
		t.Errorf("/readyz = %+v, want ready with two checks", ready)
	}
	if health.Header.Get("X-Request-Id") == "" {
		t.Error("the response did not pass through the application's middleware: no X-Request-Id")
	}

	if h.Config.Env != config.EnvTest || h.Config.StorageDriver != config.StorageFS ||
		h.Config.MailDriver != config.MailCapture || h.Config.PaymentsProvider != config.PaymentsSandbox {
		t.Errorf("configuration = %v, want the test environment with local drivers", h.Config)
	}
	if h.Pool != h.Deps.Pool {
		t.Error("the fixtures do not share the application's pool")
	}
	// The harness and the application see one database.
	user := h.User(t)
	if n := countRows(t, h.DB, `SELECT count(*) FROM users WHERE id = $1`, user.ID); n != 1 {
		t.Errorf("a fixture's row is not visible through the application's pool")
	}
}

func TestWithConfigAdjustsTheConfiguration(t *testing.T) {
	t.Parallel()
	h := NewApp(t, WithConfig(func(cfg *config.Config) { cfg.SessionCookieName = "kit_session" }))
	if h.Deps.Config.SessionCookieName != "kit_session" {
		t.Errorf("cookie name = %q, want the adjusted one", h.Deps.Config.SessionCookieName)
	}
	// SignIn follows the configuration, so the session still works.
	client := h.SignIn(t, h.User(t))
	if client.sessionCookie() == "" {
		t.Error("the signed-in client holds no cookie under the configured name")
	}
}

func TestSignInGivesAWorkingSession(t *testing.T) {
	t.Parallel()
	h := NewApp(t)
	ctx := context.Background()
	member := h.VerifiedUser(t)
	client := h.SignIn(t, member)

	token := client.sessionCookie()
	principal, err := h.Deps.Auth.Sessions.Lookup(ctx, h.Pool, token)
	if err != nil {
		t.Fatalf("the cookie does not name a live session: %v", err)
	}
	if principal.UserID != member.ID || principal.MFAVerified() || principal.IsStaff {
		t.Errorf("principal = %+v, want the member without a second factor", principal)
	}

	// The application accepts the cookie: with a session, a state-changing request
	// must carry the CSRF token. There is no POST /healthz, so a request that
	// passes the CSRF check is told 405 and one that fails it is told 403.
	without := client.POST(t, "/healthz", nil, WithoutCSRF())
	if without.Status != http.StatusForbidden || without.Code() != "csrf_invalid" {
		t.Errorf("without the token: %d %s, want 403 csrf_invalid", without.Status, without.Code())
	}
	with := client.POST(t, "/healthz", nil)
	if with.Status != http.StatusMethodNotAllowed || with.Code() != "method_not_allowed" {
		t.Errorf("with the token sent automatically: %d %s, want 405 method_not_allowed", with.Status, with.Code())
	}
	wrong := client.POST(t, "/healthz", nil, WithHeader(authn.HeaderCSRFToken, "not-the-token"))
	if wrong.Code() != "csrf_invalid" {
		t.Errorf("with a wrong token: %d %s, want csrf_invalid", wrong.Status, wrong.Code())
	}
	// A visitor's state-changing request needs the visitor's pair, which the
	// client sends by itself.
	if visitor := h.POST(t, "/healthz", nil); visitor.Status != http.StatusMethodNotAllowed {
		t.Errorf("a visitor's POST: %d %s, want 405", visitor.Status, visitor.Code())
	}
	bare := h.NewClient().POST(t, "/healthz", nil, WithoutCSRF())
	if bare.Status != http.StatusForbidden || bare.Code() != "csrf_invalid" {
		t.Errorf("a visitor's POST without the pair: %d %s, want 403 csrf_invalid", bare.Status, bare.Code())
	}
	forged := h.NewClient().POST(t, "/healthz", nil, WithHeader(authn.HeaderCSRFToken, "not-the-token"))
	if forged.Code() != "csrf_invalid" {
		t.Errorf("a visitor's POST with a wrong token: %d %s, want csrf_invalid", forged.Status, forged.Code())
	}
	// Another client is another visitor: it does not share the session.
	if other := h.NewClient(); other.sessionCookie() != "" || other.IP == client.IP {
		t.Errorf("a new client shares state with the signed-in one (cookie %q, address %s)", other.sessionCookie(), other.IP)
	}
}

func TestSignInGivesStaffASecondFactor(t *testing.T) {
	t.Parallel()
	h := NewApp(t)
	staff := h.Staff(t, authz.RoleReviewer)
	client := h.SignIn(t, staff)

	principal, err := h.Deps.Auth.Sessions.Lookup(context.Background(), h.Pool, client.sessionCookie())
	if err != nil {
		t.Fatal(err)
	}
	if !principal.IsStaff || !principal.MFAVerified() || !principal.Can(authz.ReviewListings) {
		t.Errorf("staff principal = %+v, want a reviewer whose session has passed a second factor", principal)
	}
	if principal.Can(authz.ReleasePayouts) {
		t.Error("a reviewer's session may release payouts")
	}
}

// A client that signs in over HTTP, rather than through SignIn, learns its CSRF
// token the way a browser does: from GET /v1/session, again after every change of
// the session cookie.
func TestClientReadsTheCSRFTokenLikeABrowser(t *testing.T) {
	t.Parallel()
	var (
		mu           sync.Mutex
		sessionReads int
		sentTokens   []string
	)
	api := http.NewServeMux()
	api.HandleFunc("POST /sign-in/{session}", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "alder_session", Value: r.PathValue("session"), Path: "/"})
		mu.Lock()
		sentTokens = append(sentTokens, r.Header.Get(authn.HeaderCSRFToken))
		mu.Unlock()
	})
	api.HandleFunc("GET /v1/session", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sessionReads++
		mu.Unlock()
		cookie, _ := r.Cookie("alder_session")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"csrf_token": "token-of-" + cookie.Value})
	})
	api.HandleFunc("POST /act", func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sentTokens = append(sentTokens, r.Header.Get(authn.HeaderCSRFToken))
		mu.Unlock()
	})
	h := fakeAPI(t, api, "/") // nothing here is in the contract

	h.POST(t, "/sign-in/first", nil) // no session yet: the visitor's pair
	h.POST(t, "/act", nil)
	h.POST(t, "/act", nil)
	h.POST(t, "/sign-in/second", nil) // the cookie changes: the token is read again
	h.POST(t, "/act", nil)

	// The visitor's token belongs to the cookie the client holds.
	visitor := authn.NewAnonymousCSRF(h.Config)
	var visitorToken string
	for _, cookie := range h.Client.http.Jar.Cookies(h.Client.base) {
		if cookie.Name == visitor.CookieName {
			visitorToken = visitor.Token(cookie.Value)
		}
	}
	if visitorToken == "" {
		t.Fatal("the client holds no visitor cookie after a state-changing request without a session")
	}
	want := []string{visitorToken, "token-of-first", "token-of-first", "token-of-first", "token-of-second"}
	if strings.Join(sentTokens, ",") != strings.Join(want, ",") {
		t.Errorf("tokens sent = %q, want %q", sentTokens, want)
	}
	// WithoutCSRF leaves the header out for a visitor as well.
	without := fakeAPI(t, api, "/")
	without.POST(t, "/act", nil, WithoutCSRF())
	if last := sentTokens[len(sentTokens)-1]; last != "" {
		t.Errorf("WithoutCSRF sent the token %q", last)
	}
	if sessionReads != 2 {
		t.Errorf("GET /v1/session was read %d times, want once per session cookie (2)", sessionReads)
	}

	// With a cookie but no way to learn the token the client says what is missing.
	broken := fakeAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "alder_session", Value: "orphan", Path: "/"})
		if r.URL.Path == sessionPath {
			http.NotFound(w, r)
		}
	}), "/")
	broken.GET(t, "/anything")
	wantFailure(t, func(tb testing.TB) { broken.POST(tb, "/act", nil) }, "GET /v1/session did not give its csrf_token")
}

func TestRunJobsDeliversQueuedMail(t *testing.T) {
	t.Parallel()
	h := NewApp(t)
	ctx := context.Background()
	user := h.User(t)

	id, err := h.Deps.Mail.QueueEmail(ctx, h.Pool, mail.Message{
		To: user.Email, Subject: "Kit", Text: "Queued by the test kit's own test.", Template: "testkit", UserID: &user.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Enqueue(ctx, h.Pool, mail.JobDeliverEmail, mail.DeliverEmailJob{MessageID: id}); err != nil {
		t.Fatal(err)
	}
	h.RunJobs(t)

	message, err := h.Deps.Mail.GetEmail(ctx, h.Pool, id)
	if err != nil {
		t.Fatal(err)
	}
	if message.Status != mail.StatusCaptured {
		t.Errorf("message status = %s, want captured by the local driver", message.Status)
	}
	if n := countRows(t, h.DB, `SELECT count(*) FROM jobs WHERE kind = $1 AND status = 'done'`, mail.JobDeliverEmail); n != 1 {
		t.Errorf("finished delivery jobs = %d, want 1", n)
	}
	// With nothing queued there is nothing to wait for.
	h.RunJobs(t)
}

func TestStoredFilesAreReachableThroughTheHarness(t *testing.T) {
	t.Parallel()
	h := NewApp(t)
	ctx := context.Background()
	content := "a public rendition"
	if err := h.Deps.Blob.Put(ctx, storage.Public, "lots/024/cover.webp", strings.NewReader(content), int64(len(content)), "image/webp"); err != nil {
		t.Fatal(err)
	}
	// The address is absolute, as an API response would carry it; the client
	// sends it to the harness's server. The path is outside the contract.
	address := h.Deps.Blob.PublicURL("lots/024/cover.webp")
	file := h.GET(t, address).RequireStatus(t, http.StatusOK)
	if string(file.Body) != content || file.Header.Get("Content-Type") != "image/webp" {
		t.Errorf("fetched %q as %s from %s", file.Body, file.Header.Get("Content-Type"), address)
	}
}
