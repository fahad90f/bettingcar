package app_test

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/app"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func TestHealthIsLivenessOnly(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	// Even with the database gone the process is alive, and says so.
	h.Deps.Pool.Close()

	health := h.GET(t, "/healthz").RequireStatus(t, http.StatusOK)
	if got := string(health.Body); got != `{"status":"ok"}`+"\n" {
		t.Errorf("/healthz body = %s", got)
	}
	if health.Header.Get("Cache-Control") != "no-store" {
		t.Error("/healthz may be cached")
	}

	ready := h.GET(t, "/readyz").RequireStatus(t, http.StatusServiceUnavailable)
	if got := readiness(t, ready); got != "not_ready database=failed migrations=failed" {
		t.Errorf("/readyz without a database = %s", got)
	}
}

func TestReadinessFollowsTheSchema(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx := context.Background()

	ready := h.GET(t, "/readyz").RequireStatus(t, http.StatusOK)
	if got := readiness(t, ready); got != "ready database=ok migrations=ok" {
		t.Errorf("/readyz on a migrated database = %s", got)
	}

	// A database one migration behind this build is not ready for it.
	if _, err := h.Pool.Exec(ctx, `DELETE FROM goose_db_version WHERE version_id = (SELECT max(version_id) FROM goose_db_version)`); err != nil {
		t.Fatal(err)
	}
	behind := h.GET(t, "/readyz").RequireStatus(t, http.StatusServiceUnavailable)
	if got := readiness(t, behind); got != "not_ready database=ok migrations=failed" {
		t.Errorf("/readyz one migration behind = %s", got)
	}
	// The body gives no detail; the reason is in the log.
	if strings.Contains(string(behind.Body), "pending") {
		t.Errorf("/readyz explains itself to the public: %s", behind.Body)
	}

	// A database a newer release has migrated further is still current.
	if _, err := h.Pool.Exec(ctx, `
		INSERT INTO goose_db_version (version_id, is_applied)
		SELECT v, true FROM (SELECT max(version_id) + 1 FROM goose_db_version
		                     UNION ALL SELECT max(version_id) + 2 FROM goose_db_version) AS next(v)`); err != nil {
		t.Fatal(err)
	}
	if got := readiness(t, h.GET(t, "/readyz")); got != "ready database=ok migrations=ok" {
		t.Errorf("/readyz on a database that is ahead = %s", got)
	}

	// Before any migration there is no history to read.
	if _, err := h.Pool.Exec(ctx, `ALTER TABLE goose_db_version RENAME TO goose_db_version_gone`); err != nil {
		t.Fatal(err)
	}
	if got := readiness(t, h.GET(t, "/readyz")); got != "not_ready database=ok migrations=failed" {
		t.Errorf("/readyz without a migration history = %s", got)
	}
}

// readiness summarises a /readyz body.
func readiness(t *testing.T, response *testkit.Response) string {
	t.Helper()
	var body struct {
		Status string
		Checks []struct{ Name, Status string }
	}
	response.Decode(t, &body)
	summary := body.Status
	for _, check := range body.Checks {
		summary += " " + check.Name + "=" + check.Status
	}
	return summary
}

func TestEveryRequestPassesTheGlobalChain(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)

	for _, response := range []*testkit.Response{
		h.GET(t, "/healthz"),
		h.GET(t, "/v1/nothing-here"), // no route: the chain still applies
	} {
		for header, want := range map[string]string{
			"X-Content-Type-Options":  "nosniff",
			"X-Frame-Options":         "DENY",
			"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
			"Referrer-Policy":         "no-referrer",
		} {
			if got := response.Header.Get(header); got != want {
				t.Errorf("status %d: %s = %q, want %q", response.Status, header, got, want)
			}
		}
		if response.Header.Get("X-Request-Id") == "" {
			t.Errorf("status %d: no X-Request-Id", response.Status)
		}
		// Test cookies are not Secure, so the browser is not told to insist on HTTPS.
		if hsts := response.Header.Get("Strict-Transport-Security"); hsts != "" {
			t.Errorf("status %d: HSTS %q without secure cookies", response.Status, hsts)
		}
	}

	// A request id from the web server is kept, so a page view can be traced.
	if got := h.GET(t, "/healthz", testkit.WithHeader("X-Request-Id", "web-7f3a9c2e41d0")).Header.Get("X-Request-Id"); got != "web-7f3a9c2e41d0" {
		t.Errorf("X-Request-Id = %q, want the caller's", got)
	}

	missing := h.GET(t, "/v1/nothing-here").RequireStatus(t, http.StatusNotFound)
	if missing.Code() != "not_found" || missing.Header.Get("Content-Type") != "application/problem+json" {
		t.Errorf("unknown path: code %q as %s, want a not_found problem document", missing.Code(), missing.Header.Get("Content-Type"))
	}
	if id, _ := missing.JSON.(map[string]any)["request_id"].(string); id == "" || id != missing.Header.Get("X-Request-Id") {
		t.Errorf("the problem's request_id %q does not match the response header", id)
	}
}

func TestCrossOriginStateChangesAreRefused(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)

	// There is no POST /healthz: a request that gets past the cross-origin check
	// is answered 405, one that does not is answered 403.
	tests := []struct {
		name    string
		headers [][2]string
		want    string
	}{
		{"another site", [][2]string{{"Sec-Fetch-Site", "cross-site"}, {"Origin", "https://attacker.example"}}, "cross_origin_forbidden"},
		{"another site, older browser", [][2]string{{"Origin", "https://attacker.example"}}, "cross_origin_forbidden"},
		{"the web application's origin", [][2]string{{"Sec-Fetch-Site", "same-site"}, {"Origin", h.Config.PublicWebOrigin}}, "method_not_allowed"},
		{"the same origin", [][2]string{{"Sec-Fetch-Site", "same-origin"}}, "method_not_allowed"},
		{"not a browser", nil, "method_not_allowed"},
	}
	for _, tc := range tests {
		var options []testkit.RequestOption
		for _, header := range tc.headers {
			options = append(options, testkit.WithHeader(header[0], header[1]))
		}
		if got := h.POST(t, "/healthz", nil, options...).Code(); got != tc.want {
			t.Errorf("POST from %s: %s, want %s", tc.name, got, tc.want)
		}
	}
	// Reading is never a cross-origin concern.
	h.GET(t, "/healthz", testkit.WithHeader("Sec-Fetch-Site", "cross-site"), testkit.WithHeader("Origin", "https://attacker.example")).
		RequireStatus(t, http.StatusOK)
}

func TestDefaultRateLimitIsPerClientAddress(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithRealRateLimits())
	greedy, other := h.NewClient(), h.NewClient()

	// The default policy allows a burst of 600 and refills ten a second, so a
	// client that asks faster than that runs dry. The deadline only bounds the
	// test on a machine too slow to outrun the refill.
	const burst = 600
	allowed := 0
	var refused *testkit.Response
	for deadline := time.Now().Add(30 * time.Second); refused == nil && time.Now().Before(deadline); {
		if response := greedy.GET(t, "/healthz"); response.Status == http.StatusTooManyRequests {
			refused = response
		} else {
			allowed++
		}
	}
	if refused == nil {
		t.Fatalf("%d requests from one address were all allowed", allowed)
	}
	if allowed < burst {
		t.Errorf("refused after %d requests, want the full burst of %d first", allowed, burst)
	}
	if refused.Code() != "rate_limited" || refused.Header.Get("Retry-After") == "" {
		t.Errorf("refusal = %s with Retry-After %q, want rate_limited and a delay", refused.Code(), refused.Header.Get("Retry-After"))
	}
	if detail, _ := refused.JSON.(map[string]any)["detail"].(string); !strings.Contains(detail, "try again in") {
		t.Errorf("the refusal does not say when to try again: %q", detail)
	}
	// Another visitor is not affected.
	other.GET(t, "/healthz").RequireStatus(t, http.StatusOK)
}

func TestGenerousLimitsByDefault(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	for range 700 {
		if status := h.GET(t, "/healthz").Status; status != http.StatusOK {
			t.Fatalf("a test without WithRealRateLimits was rate limited (status %d)", status)
		}
	}
}

func TestRequestsLargerThanTheCeilingAreRefused(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)

	// Only the header is sent: the refusal must not wait for the body.
	declare := func(length int64) (int, string) {
		t.Helper()
		conn, err := net.DialTimeout("tcp", h.Server.Listener.Addr().String(), 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		// A visitor's CSRF pair, so that the request gets as far as the router.
		pair := h.Deps.Auth.CSRF.NewCookie()
		_, err = fmt.Fprintf(conn, "POST /v1/uploads/anything HTTP/1.1\r\nHost: api\r\nContent-Type: image/jpeg\r\n"+
			"Cookie: %s=%s\r\nX-CSRF-Token: %s\r\nContent-Length: %d\r\n\r\n",
			pair.Name, pair.Value, h.Deps.Auth.CSRF.Token(pair.Value), length)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatalf("reading the answer to a %d byte declaration: %v", length, err)
		}
		defer func() { _ = response.Body.Close() }()
		var body strings.Builder
		_, _ = bufio.NewReader(response.Body).WriteTo(&body)
		return response.StatusCode, body.String()
	}

	if status, body := declare(app.MaxRequestBody + 1); status != http.StatusRequestEntityTooLarge || !strings.Contains(body, `"payload_too_large"`) {
		t.Errorf("one byte over the ceiling: %d %s, want 413 payload_too_large", status, body)
	}
	// At the ceiling the limit does not object; the route does not exist.
	if status, _ := declare(app.MaxRequestBody); status != http.StatusNotFound {
		t.Errorf("exactly the ceiling: %d, want the 404 of the missing route", status)
	}
}

func TestLocalFilesAreServedOnlyWithAValidLink(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx := context.Background()
	const key = "originals/2f6b9d3c/registration-book.pdf"
	content := "%PDF-1.7 private"
	if err := h.Deps.Blob.Put(ctx, storage.Private, key, strings.NewReader(content), int64(len(content)), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	link, err := h.Deps.Blob.SignedURL(ctx, key, time.Minute, storage.SignOptions{Filename: "registration-book.pdf"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(link, h.Config.APIPublicURL+platform.FilesPath+"/private/") {
		t.Errorf("signed link = %s, want an address under the API's %s", link, platform.FilesPath)
	}

	file := h.GET(t, link).RequireStatus(t, http.StatusOK)
	if string(file.Body) != content || !strings.HasPrefix(file.Header.Get("Content-Disposition"), "attachment") {
		t.Errorf("fetched %q with disposition %q", file.Body, file.Header.Get("Content-Disposition"))
	}
	if cache := file.Header.Get("Cache-Control"); !strings.Contains(cache, "no-store") {
		t.Errorf("a private file may be cached: %q", cache)
	}
	withoutSignature, _, _ := strings.Cut(link, "?")
	h.GET(t, withoutSignature).RequireStatus(t, http.StatusForbidden)
	h.GET(t, link+"x").RequireStatus(t, http.StatusForbidden)
}

func TestWorkersDeliverMailAndKeepHouse(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx := context.Background()
	requester := h.Staff(t, authz.RoleAuctionManager)

	queued, err := h.Deps.Mail.QueueEmail(ctx, h.Pool, mail.Message{
		To: requester.Email, Subject: "Queued", Text: "Delivered by the worker.", Template: "app_test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Enqueue(ctx, h.Pool, mail.JobDeliverEmail, mail.DeliverEmailJob{MessageID: queued}); err != nil {
		t.Fatal(err)
	}
	// A delivery whose message does not exist can never succeed.
	orphan, err := jobs.Enqueue(ctx, h.Pool, mail.JobDeliverSMS, mail.DeliverSMSJob{})
	if err != nil {
		t.Fatal(err)
	}
	// An approval request nobody decided in time.
	var approval uuid.UUID
	if err := h.Pool.QueryRow(ctx, `
		INSERT INTO dual_approvals (action, target_type, target_id, reason, requested_by, requested_at, expires_at)
		VALUES ('cancel_live_auction', 'auction', gen_random_uuid(), 'The seller reported the car stolen.', $1,
		        now() - interval '2 days', now() - interval '1 day')
		RETURNING id`, requester.ID).Scan(&approval); err != nil {
		t.Fatal(err)
	}

	workers, stop := context.WithCancel(ctx)
	stopped := make(chan error, 1)
	go func() { stopped <- h.App.RunWorkers(workers) }()

	eventually(t, "the queued email is captured", func() (bool, error) {
		message, err := h.Deps.Mail.GetEmail(ctx, h.Pool, queued)
		return message.Status == mail.StatusCaptured, err
	})
	eventually(t, "the impossible delivery is given up at once", func() (bool, error) {
		var status string
		var attempts int
		err := h.Pool.QueryRow(ctx, `SELECT status, attempts FROM jobs WHERE id = $1`, orphan).Scan(&status, &attempts)
		return status == "dead" && attempts == 1, err
	})
	eventually(t, "the overdue approval is expired and audited", func() (bool, error) {
		var expired, audited bool
		err := h.Pool.QueryRow(ctx, `
			SELECT (SELECT status = 'expired' FROM dual_approvals WHERE id = $1),
			       EXISTS (SELECT 1 FROM audit_log WHERE action = 'approval.expired' AND target_id = $1::text
			                 AND actor_kind = 'system' AND metadata ->> 'action' = 'cancel_live_auction')`, approval).
			Scan(&expired, &audited)
		return expired && audited, err
	})

	stop()
	select {
	case err := <-stopped:
		if err != nil {
			t.Errorf("RunWorkers after cancellation = %v, want nil", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("RunWorkers did not return after its context was cancelled")
	}
}

func TestLiveFeedsRunUntilCancelled(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() { finished <- h.App.RunLiveFeeds(ctx) }()

	select {
	case err := <-finished:
		t.Fatalf("RunLiveFeeds returned %v while its context was live", err)
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-finished:
		if err != nil {
			t.Errorf("RunLiveFeeds after cancellation = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunLiveFeeds did not return after its context was cancelled")
	}
}

func TestNewRefusesAnInvalidConfiguration(t *testing.T) {
	t.Parallel()
	db := testkit.NewDB(t)
	cfg := config.ForTest()
	cfg.DatabaseURL = db.URL
	cfg.StorageFSRoot = t.TempDir()
	cfg.PaymentsLiveEnabled = true
	cfg.URLSigningKey = nil

	_, err := app.New(context.Background(), cfg, quiet)
	invalid, ok := errors.AsType[*config.ValidationError](err)
	if !ok {
		t.Fatalf("New with an invalid configuration = %v, want a *config.ValidationError", err)
	}
	if len(invalid.Problems) != 2 {
		t.Errorf("problems = %q, want both mistakes reported together", invalid.Problems)
	}
}

func TestProductionRefusesADemoDatabase(t *testing.T) {
	t.Parallel()
	db := testkit.NewDB(t)
	ctx := context.Background()
	cfg := productionConfig(t, db.URL)

	// The production wiring itself is sound: against an ordinary database the
	// application is built (no storage or mail server is contacted to do so).
	application, err := app.New(ctx, cfg, quiet)
	if err != nil {
		t.Fatalf("New with a production configuration: %v", err)
	}
	if err := application.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}

	local := config.ForTest()
	if err := local.MarkDemoDatabase(ctx, db.Pool); err != nil {
		t.Fatal(err)
	}
	if _, err := app.New(ctx, cfg, quiet); !errors.Is(err, config.ErrDemoDatabase) {
		t.Errorf("New in production on a demo database = %v, want config.ErrDemoDatabase", err)
	}
	// The same database is fine for the environment it was seeded for.
	local.DatabaseURL, local.StorageFSRoot = db.URL, t.TempDir()
	demo, err := app.New(ctx, local, quiet)
	if err != nil {
		t.Fatalf("New in the test environment on a demo database: %v", err)
	}
	_ = demo.Close()
}

// quiet keeps applications built outside the harness from logging to the test
// binary's standard error.
var quiet = platform.WithLogger(slog.New(slog.DiscardHandler))

// productionConfig is a configuration that passes the production rules.
func productionConfig(t *testing.T, databaseURL string) config.Config {
	t.Helper()
	key := func() []byte {
		k := make([]byte, config.KeyLen)
		_, _ = rand.Read(k)
		return k
	}
	cfg := config.ForTest()
	cfg.Env, cfg.DemoMode = config.EnvProduction, false
	cfg.DatabaseURL = databaseURL
	cfg.PublicWebOrigin, cfg.APIPublicURL = "https://alder.example", "https://alder.example/api"
	cfg.SessionCookieName, cfg.CookieSecure = "__Host-alder_session", true
	cfg.DataEncryptionKeys, cfg.DataEncryptionActiveKey = map[string][]byte{"2026-12": key()}, "2026-12"
	cfg.BlindIndexKey, cfg.URLSigningKey = key(), key()
	cfg.StorageDriver = config.StorageS3
	cfg.S3Endpoint, cfg.S3Region = "s3.eu-central-1.amazonaws.com", "eu-central-1"
	cfg.S3AccessKeyID, cfg.S3SecretAccessKey = "AKIAEXAMPLE", "example-secret"
	cfg.S3PrivateBucket, cfg.S3PublicBucket = "alder-private", "alder-public"
	cfg.MediaPublicBaseURL = "https://media.alder.example"
	cfg.MailDriver, cfg.SMTPHost, cfg.MailFrom = config.MailSMTP, "smtp.alder.example", "Alder <no-reply@alder.example>"
	cfg.SMSDriver = config.SMSNone
	cfg.PaymentsProvider, cfg.SandboxWebhookSecret = config.PaymentsNone, ""
	cfg.Scanner, cfg.ClamAVAddr = config.ScannerClamAV, "clamav:3310"
	cfg.WebAuthnRPID, cfg.WebAuthnRPOrigins = "alder.example", []string{"https://alder.example"}
	// The cost of ForTest is refused in production.
	cfg.PasswordHashMemoryKiB = config.DefaultPasswordHashMemoryKiB
	cfg.PasswordHashIterations = config.DefaultPasswordHashIterations
	if err := cfg.Validate(); err != nil {
		t.Fatalf("the production configuration of this test is not valid: %v", err)
	}
	return cfg
}

// eventually polls until condition holds. It fails the test when the condition
// cannot be evaluated, or does not hold within ten seconds.
func eventually(t *testing.T, what string, condition func() (bool, error)) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		ok, err := condition()
		if err != nil {
			t.Fatalf("waiting until %s: %v", what, err)
		}
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
