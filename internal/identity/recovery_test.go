package identity_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/identity"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// recoveryToken asks for a recovery link and returns its token.
func recoveryToken(t *testing.T, h *testkit.Harness, email string) string {
	t.Helper()
	h.NewClient().POST(t, "/v1/auth/recovery/start", map[string]any{"email": email}).RequireStatus(t, http.StatusAccepted)
	h.RunJobs(t)
	return linkToken(t, lastMessage(t, h, email, "password_reset"))
}

func TestRecoveryStartNeverRevealsAnAccount(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)
	suspended := signUp(t, h)
	exec(t, h, `UPDATE users SET status = 'suspended' WHERE id = $1`, suspended.ID)
	unknown := uniqueEmail("nobody")

	shape := func(email string) string {
		answer := h.NewClient().POST(t, "/v1/auth/recovery/start", map[string]any{"email": email}).RequireStatus(t, http.StatusAccepted)
		body := obj(t, answer)
		if body["expires_at"] == nil {
			t.Errorf("no expiry for %s", email)
		}
		return body["channel"].(string) + "/" + body["delivery"].(string) + "/" + answer.Header.Get("Content-Type")
	}
	if a, b, c := shape(m.Email), shape(unknown), shape(suspended.Email); a != b || b != c || a != "email/captured/application/json" {
		t.Errorf("answers differ: %q, %q, %q", a, b, c)
	}
	// The request did the same work for each address: one job, whose payload
	// carries no address, and one event.
	if jobs := scalar[int](t, h, `SELECT count(*) FROM jobs WHERE kind = $1`, identity.JobRecoveryEmail); jobs != 3 {
		t.Errorf("recovery jobs = %d, want one per request", jobs)
	}
	if leaked := scalar[int](t, h, `SELECT count(*) FROM jobs WHERE kind = $1 AND payload::text LIKE '%@%'`, identity.JobRecoveryEmail); leaked != 0 {
		t.Error("a recovery job carries an email address")
	}
	if tokens := scalar[int](t, h, `SELECT count(*) FROM auth_tokens WHERE purpose = 'password_reset'`); tokens != 0 {
		t.Error("the link was made while the request was being answered")
	}

	h.RunJobs(t)
	// Only the active account got a link.
	if n := scalar[int](t, h, `SELECT count(*) FROM email_messages WHERE template = 'password_reset'`); n != 1 {
		t.Errorf("recovery emails = %d, want 1", n)
	}
	message := lastMessage(t, h, m.Email, "password_reset")
	link := message["links"].([]any)[0].(string)
	if !strings.HasPrefix(link, h.Config.PublicWebOrigin+"/recover/reset?token=") {
		t.Errorf("recovery link = %s", link)
	}
	token := linkToken(t, message)
	if n := scalar[int](t, h, `SELECT count(*) FROM auth_tokens WHERE purpose = 'password_reset' AND token_hash = sha256($1::bytea) AND expires_at > now() + interval '25 minutes' AND expires_at <= now() + interval '30 minutes'`, []byte(token)); n != 1 {
		t.Error("the recovery token is not stored as a hash that expires in thirty minutes")
	}
	want(t, h.NewClient().POST(t, "/v1/auth/recovery/start", map[string]any{"email": "nonsense"}), http.StatusBadRequest, "validation_failed")

	// A later request replaces the earlier link.
	second := recoveryToken(t, h, m.Email)
	want(t, h.NewClient().POST(t, "/v1/auth/recovery/complete", map[string]any{"token": token, "new_password": otherPassword}),
		http.StatusUnprocessableEntity, "invalid_token")
	h.NewClient().POST(t, "/v1/auth/recovery/complete", map[string]any{"token": second, "new_password": otherPassword}).RequireStatus(t, http.StatusOK)
}

func TestRecoveryIsRateLimited(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithRealRateLimits())
	nobody := uniqueEmail("nobody")
	// Per address asked about, from any client: five an hour, account or not.
	for i := range 5 {
		answer := h.NewClient().POST(t, "/v1/auth/recovery/start", map[string]any{"email": nobody})
		if answer.Status != http.StatusAccepted {
			t.Fatalf("request %d: %d %s", i+1, answer.Status, answer.Code())
		}
	}
	limited := h.NewClient().POST(t, "/v1/auth/recovery/start", map[string]any{"email": strings.ToUpper(nobody)})
	want(t, limited, http.StatusTooManyRequests, "rate_limited")
	if limited.Header.Get("Retry-After") == "" || !strings.Contains(obj(t, limited)["detail"].(string), "try again in") {
		t.Errorf("limit answer = %s (Retry-After %q)", limited.Body, limited.Header.Get("Retry-After"))
	}
	// Per client address.
	one := h.NewClient()
	for range 5 {
		one.POST(t, "/v1/auth/recovery/start", map[string]any{"email": uniqueEmail("spray")}).RequireStatus(t, http.StatusAccepted)
	}
	want(t, one.POST(t, "/v1/auth/recovery/start", map[string]any{"email": uniqueEmail("spray")}), http.StatusTooManyRequests, "rate_limited")
}

func TestRecoveryCompletion(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)
	elsewhere, _ := signIn(t, h, m.Email, m.Password)
	token := recoveryToken(t, h, m.Email)

	// A password the policy refuses leaves the token usable.
	weak := h.NewClient().POST(t, "/v1/auth/recovery/complete", map[string]any{"token": token, "new_password": "unbelievable"})
	want(t, weak, http.StatusBadRequest, "validation_failed")
	if fe := obj(t, weak)["errors"].([]any)[0].(map[string]any); fe["field"] != "new_password" || fe["code"] != "too_common" {
		t.Errorf("errors = %v", obj(t, weak)["errors"])
	}

	client := h.NewClient()
	done := client.POST(t, "/v1/auth/recovery/complete", map[string]any{"token": token, "new_password": otherPassword}).RequireStatus(t, http.StatusOK)
	if obj(t, done)["status"] != "ok" || cookieOf(done, h.Config.SessionCookieName) == nil {
		t.Fatalf("completion answer = %s", done.Body)
	}
	// Every session the account had is gone; the new one is all there is.
	want(t, m.Client.GET(t, "/v1/me"), http.StatusUnauthorized, "unauthenticated")
	want(t, elsewhere.GET(t, "/v1/me"), http.StatusUnauthorized, "unauthenticated")
	if s := session(t, client); s["authenticated"] != true || s["user"].(map[string]any)["id"] != m.ID.String() {
		t.Fatalf("session after recovery = %v", s)
	}
	if reasons := scalar[string](t, h, `SELECT string_agg(DISTINCT revoked_reason, ',') FROM sessions WHERE user_id = $1 AND revoked_at IS NOT NULL`, m.ID); reasons != "password_recovery" {
		t.Errorf("revocation reasons = %s", reasons)
	}
	// Opening a link in a mailbox is not a fresh verification: no credential was
	// presented, so sensitive changes wait for one.
	if method := scalar[string](t, h, `SELECT auth_method FROM sessions WHERE user_id = $1 AND revoked_at IS NULL`, m.ID); method != "recovery" {
		t.Errorf("auth_method = %s, want recovery", method)
	}
	want(t, client.POST(t, "/v1/me/totp/enroll", nil), http.StatusForbidden, "reauth_required")
	want(t, client.POST(t, "/v1/me/email-change", map[string]any{"new_email": uniqueEmail("taken.over")}), http.StatusForbidden, "reauth_required")

	// Single use, and the old password is dead.
	want(t, h.NewClient().POST(t, "/v1/auth/recovery/complete", map[string]any{"token": token, "new_password": goodPassword + " again"}),
		http.StatusUnprocessableEntity, "invalid_token")
	_, old := signIn(t, h, m.Email, m.Password)
	want(t, old, http.StatusUnauthorized, "invalid_credentials")
	_, in := signIn(t, h, m.Email, otherPassword)
	in.RequireStatus(t, http.StatusOK)
	if events := securityEvents(t, h, m.ID); !containsString(events, "password_reset") {
		t.Errorf("the account holder was not told: %v", events)
	}

	// Expired, unknown and malformed tokens.
	expired := recoveryToken(t, h, m.Email)
	exec(t, h, `UPDATE auth_tokens SET expires_at = now() - interval '1 second' WHERE user_id = $1 AND purpose = 'password_reset' AND consumed_at IS NULL`, m.ID)
	want(t, h.NewClient().POST(t, "/v1/auth/recovery/complete", map[string]any{"token": expired, "new_password": goodPassword + " again"}),
		http.StatusUnprocessableEntity, "token_expired")
	want(t, h.NewClient().POST(t, "/v1/auth/recovery/complete", map[string]any{"token": strings.Repeat("z", 43), "new_password": goodPassword + " again"}),
		http.StatusUnprocessableEntity, "invalid_token")
	want(t, h.NewClient().POST(t, "/v1/auth/recovery/complete", map[string]any{"token": "has spaces in it, not a token", "new_password": goodPassword + " again"}),
		http.StatusBadRequest, "validation_failed")
	_, still := signIn(t, h, m.Email, otherPassword)
	still.RequireStatus(t, http.StatusOK)
}

func TestRecoveryDoesNotBypassTheSecondFactor(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m, secret, _ := withTOTP(t, h)
	token := recoveryToken(t, h, m.Email)

	client := h.NewClient()
	done := client.POST(t, "/v1/auth/recovery/complete", map[string]any{"token": token, "new_password": otherPassword}).RequireStatus(t, http.StatusOK)
	if body := obj(t, done); body["status"] != "mfa_required" || joined(toStrings(body["mfa_methods"])) != "totp,recovery_code" {
		t.Fatalf("completion answer = %v", body)
	}
	if cookieOf(done, h.Config.SessionCookieName) != nil || session(t, client)["authenticated"] != false {
		t.Fatal("recovery signed in past the second factor")
	}
	// The password did change, and the old sessions are gone.
	want(t, m.Client.GET(t, "/v1/me"), http.StatusUnauthorized, "unauthenticated")
	want(t, client.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": "000000"}), http.StatusUnauthorized, "invalid_code")
	client.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": totpAt(t, h, secret, 0)}).RequireStatus(t, http.StatusOK)
	if methods := scalar[string](t, h, `SELECT auth_method || '/' || mfa_method FROM sessions WHERE user_id = $1 AND revoked_at IS NULL`, m.ID); methods != "recovery/totp" {
		t.Errorf("session methods = %s", methods)
	}
}

func TestRecoveryLiftsTheLockoutAndSuspensionWithdrawsLinks(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)
	for range identity.LockoutThreshold {
		signIn(t, h, m.Email, "not the right password")
	}
	_, locked := signIn(t, h, m.Email, m.Password)
	want(t, locked, http.StatusTooManyRequests, "rate_limited")

	// The way out the refusal names: a new password.
	h.NewClient().POST(t, "/v1/auth/recovery/complete", map[string]any{"token": recoveryToken(t, h, m.Email), "new_password": otherPassword}).RequireStatus(t, http.StatusOK)
	_, in := signIn(t, h, m.Email, otherPassword)
	in.RequireStatus(t, http.StatusOK)

	// A link issued before a suspension does not survive it.
	token := recoveryToken(t, h, m.Email)
	exec(t, h, `UPDATE users SET status = 'suspended' WHERE id = $1`, m.ID)
	want(t, h.NewClient().POST(t, "/v1/auth/recovery/complete", map[string]any{"token": token, "new_password": goodPassword + " again"}),
		http.StatusUnprocessableEntity, "invalid_token")
	if hash := scalar[string](t, h, `SELECT password_hash FROM users WHERE id = $1`, m.ID); hash == "" {
		t.Fatal("no password hash")
	}
}
