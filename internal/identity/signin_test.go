package identity_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/identity"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func TestSignUp(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	email := uniqueEmail("new.buyer")
	client := h.NewClient()

	created := client.POST(t, "/v1/auth/sign-up", map[string]any{
		"email": email, "password": goodPassword, "display_name": "  Danish Qureshi ", "next": "/lots/024-2022-honda-civic-rs",
	}).RequireStatus(t, http.StatusCreated)
	body := obj(t, created)
	user := body["user"].(map[string]any)
	if user["email"] != email || user["display_name"] != "Danish Qureshi" || body["verification_email"] != "captured" {
		t.Errorf("sign-up answer = %v", body)
	}
	// The caller is signed in, and nothing is verified yet.
	s := session(t, client)
	if s["authenticated"] != true || s["email_verified"] != false || s["phone_verified"] != false {
		t.Errorf("session after sign-up = %v", s)
	}
	// The confirmation link is in the local mailbox, marked as a demonstration.
	message := lastMessage(t, h, email, "email_verify")
	if !strings.HasPrefix(message["subject"].(string), "[Demo] ") {
		t.Errorf("subject = %q, want the demo marker", message["subject"])
	}
	full := obj(t, h.NewClient().GET(t, "/v1/dev/mailbox/"+message["id"].(string)).RequireStatus(t, http.StatusOK))
	text := full["body_text"].(string)
	for _, wantText := range []string{"Hello Danish Qureshi", h.Config.PublicWebOrigin + "/verify/email?token=", h.Market.Brand.Name, h.Market.Brand.SupportEmail, "demonstration"} {
		if !strings.Contains(text, wantText) {
			t.Errorf("the confirmation email does not mention %q:\n%s", wantText, text)
		}
	}
	if full["body_html"] != nil || strings.Contains(text, "<img") || strings.Count(text, "http") != 1 {
		t.Errorf("the email has an HTML part, an image or a second link, any of which could track:\n%s", text)
	}

	// The address is taken now, however it is capitalised.
	again := h.NewClient().POST(t, "/v1/auth/sign-up", map[string]any{
		"email": strings.ToUpper(email[:5]) + email[5:], "password": goodPassword, "display_name": "Someone Else"})
	want(t, again, http.StatusConflict, "email_taken")
}

func TestSignUpValidation(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	valid := func() map[string]any {
		return map[string]any{"email": uniqueEmail("valid"), "password": goodPassword, "display_name": "Valid Name"}
	}
	tests := []struct {
		name   string
		change func(body map[string]any)
		field  string
		code   string
	}{
		{"no @ in the address", func(b map[string]any) { b["email"] = "not-an-address" }, "email", "invalid"},
		{"a display name with the address", func(b map[string]any) { b["email"] = "A <a@test.alder.example>" }, "email", "invalid"},
		{"a host without a dot", func(b map[string]any) { b["email"] = "a@localhost" }, "email", "invalid"},
		{"eleven characters", func(b map[string]any) { b["password"] = "elevenchars" }, "password", "too_short"},
		{"129 characters", func(b map[string]any) { b["password"] = strings.Repeat("x", 129) }, "password", "too_long"},
		{"a common password", func(b map[string]any) { b["password"] = "unbelievable" }, "password", "too_common"},
		{"a common password with digits", func(b map[string]any) { b["password"] = "password1234" }, "password", "too_common"},
		{"a common password dressed up", func(b map[string]any) { b["password"] = "!!Unbelievable2024" }, "password", "too_common"},
		{"a common password twice", func(b map[string]any) { b["password"] = "PasswordPassword" }, "password", "too_common"},
		{"one key held down", func(b map[string]any) { b["password"] = "aaaaaaaaaaaaaa" }, "password", "too_common"},
		{"our name and a year", func(b map[string]any) { b["password"] = "AlderMotors2026" }, "password", "too_common"},
		{"a city and a car", func(b map[string]any) { b["password"] = "lahore-Civic-#24" }, "password", "too_common"},
		{"a run of digits", func(b map[string]any) { b["password"] = "123456789012" }, "password", "too_common"},
		{"a common password in capitals", func(b map[string]any) { b["password"] = "UnBelievable" }, "password", "too_common"},
		{"an empty name", func(b map[string]any) { b["display_name"] = "   " }, "display_name", "invalid"},
		{"a name of 81 characters", func(b map[string]any) { b["display_name"] = strings.Repeat("n", 81) }, "display_name", "invalid"},
		{"an absolute return address", func(b map[string]any) { b["next"] = "https://evil.example/lots/1" }, "next", "invalid"},
		{"a protocol-relative return address", func(b map[string]any) { b["next"] = "//evil.example" }, "next", "invalid"},
		{"a return address with a backslash", func(b map[string]any) { b["next"] = `/\evil.example` }, "next", "invalid"},
		{"a field the contract does not have", func(b map[string]any) { b["is_staff"] = true }, "is_staff", "unknown_field"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := valid()
			tt.change(body)
			answer := want(t, h.NewClient().POST(t, "/v1/auth/sign-up", body), http.StatusBadRequest, "validation_failed")
			errors, _ := obj(t, answer)["errors"].([]any)
			found := false
			for _, e := range errors {
				if fe := e.(map[string]any); fe["field"] == tt.field && fe["code"] == tt.code {
					found = true
				}
			}
			if !found {
				t.Errorf("errors = %v, want %s on %s", errors, tt.code, tt.field)
			}
			if n := scalar[int](t, h, `SELECT count(*) FROM users WHERE email = $1`, body["email"]); n != 0 {
				t.Error("a refused sign-up created an account")
			}
		})
	}

	// What the policy accepts: any characters, any length from 12 to 128, used
	// exactly as sent.
	accepted := map[string]string{
		"exactly twelve characters": "twelve chars",
		"128 characters":            strings.Repeat("quiet river ", 11)[:128],
		"no composition rules":      "onlylowercaseletters",
		"Unicode":                   "پاس ورڈ 密码 🔑 passphrase",
		"spaces at both ends":       "  padded pass phrase  ",
	}
	for name, password := range accepted {
		t.Run(name, func(t *testing.T) {
			body := valid()
			body["password"] = password
			h.NewClient().POST(t, "/v1/auth/sign-up", body).RequireStatus(t, http.StatusCreated)
			_, in := signIn(t, h, body["email"].(string), password)
			in.RequireStatus(t, http.StatusOK)
			// Never trimmed, folded or truncated: a near miss is not the password.
			for _, near := range []string{strings.TrimSpace(password) + "x", password[:len(password)-1] + "~", strings.ToUpper(password) + " "} {
				if near == password || len([]rune(near)) > 128 {
					continue
				}
				_, miss := signIn(t, h, body["email"].(string), near)
				want(t, miss, http.StatusUnauthorized, "invalid_credentials")
			}
		})
	}
	// Two long passwords that differ only in their last character are different
	// passwords: nothing is cut off at 72 bytes or anywhere else.
	long := strings.Repeat("long passphrase ", 7) // 112 characters
	body := valid()
	body["password"] = long + "A"
	h.NewClient().POST(t, "/v1/auth/sign-up", body).RequireStatus(t, http.StatusCreated)
	_, miss := signIn(t, h, body["email"].(string), long+"B")
	want(t, miss, http.StatusUnauthorized, "invalid_credentials")
}

func TestPasswordPolicy(t *testing.T) {
	t.Parallel()
	if n := identity.CommonPasswordCount(); n < 2000 {
		t.Fatalf("the embedded list has %d passwords, want the 8+ character entries of a top-10k list", n)
	}
	for password, code := range map[string]string{
		"":                              "too_short",
		"short":                         "too_short",
		"contortionist":                 "too_common",
		"CONTORTIONIST":                 "too_common",
		"contortionist1":                "too_common", // a listed word with a digit
		"contortionist river":           "",
		goodPassword:                    "",
		strings.Repeat("éàöüñ", 3)[:24]: "", // 12 characters, 24 bytes
		strings.Repeat("é", 11):         "too_short",
		strings.Repeat("éàöü", 32) + "": "too_common", // four characters repeated
		strings.Repeat("éàöüñçøå", 16):  "",
		strings.Repeat("é", 129):        "too_long",
		"valid until \xff\xfe 12":       "invalid",
	} {
		if got := identity.PasswordProblem(password); got != code {
			t.Errorf("PasswordProblem(%q) = %q, want %q", password, got, code)
		}
	}
}

func TestSignIn(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)

	client, ok := signIn(t, h, strings.ToUpper(m.Email), m.Password)
	ok.RequireStatus(t, http.StatusOK)
	if body := obj(t, ok); body["status"] != "ok" || len(body["mfa_methods"].([]any)) != 0 {
		t.Errorf("sign-in answer = %v", body)
	}
	if s := session(t, client); s["authenticated"] != true || s["mfa"].(map[string]any)["verified"] != false {
		t.Errorf("session after sign-in = %v", s)
	}
	if scalar[*string](t, h, `SELECT last_login_at::text FROM users WHERE id = $1`, m.ID) == nil {
		t.Error("last_login_at was not recorded")
	}

	// A wrong password, an address nobody has, a closed account and an account
	// without a password are refused in exactly the same words.
	closed := signUp(t, h)
	exec(t, h, `UPDATE users SET status = 'closed' WHERE id = $1`, closed.ID)
	passkeyOnly := h.VerifiedUser(t)
	refusals := map[string]*testkit.Response{}
	_, refusals["wrong password"] = signIn(t, h, m.Email, "not the right password")
	_, refusals["unknown address"] = signIn(t, h, uniqueEmail("nobody"), m.Password)
	_, refusals["closed account"] = signIn(t, h, closed.Email, closed.Password)
	_, refusals["no password"] = signIn(t, h, passkeyOnly.Email, m.Password)
	var detail any
	for name, refusal := range refusals {
		want(t, refusal, http.StatusUnauthorized, "invalid_credentials")
		body := obj(t, refusal)
		if detail == nil {
			detail = body["detail"]
		}
		if body["detail"] != detail || cookieOf(refusal, h.Config.SessionCookieName) != nil {
			t.Errorf("%s: detail %q differs from %q, or a cookie was set", name, body["detail"], detail)
		}
	}

	// A suspended account is told so, but only once the password was right.
	suspended := signUp(t, h)
	exec(t, h, `UPDATE users SET status = 'suspended', status_reason = 'Two accounts with one identity number.' WHERE id = $1`, suspended.ID)
	_, wrong := signIn(t, h, suspended.Email, "not the right password")
	want(t, wrong, http.StatusUnauthorized, "invalid_credentials")
	_, right := signIn(t, h, suspended.Email, suspended.Password)
	want(t, right, http.StatusForbidden, "account_suspended")
	if body := obj(t, right); body["reason"] != "Two accounts with one identity number." || !strings.Contains(body["detail"].(string), h.Market.Brand.SupportEmail) {
		t.Errorf("suspension answer = %v", body)
	}
	if cookieOf(right, h.Config.SessionCookieName) != nil || scalar[int](t, h, `SELECT count(*) FROM sessions WHERE user_id = $1`, suspended.ID) != 1 {
		t.Error("a suspended account got a session")
	}
}

func TestSignInReplacesTheBrowsersSession(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	first, second := signUp(t, h), signUp(t, h)
	before := session(t, first.Client)["csrf_token"]

	// The same browser signs in to another account: the old session ends on the
	// server, and the CSRF token changes with the cookie.
	first.Client.POST(t, "/v1/auth/sign-in", map[string]any{"email": second.Email, "password": second.Password}).RequireStatus(t, http.StatusOK)
	s := session(t, first.Client)
	if s["user"].(map[string]any)["id"] != second.ID.String() || s["csrf_token"] == before {
		t.Errorf("session after signing in as someone else = %v", s)
	}
	if reason := scalar[*string](t, h, `SELECT revoked_reason FROM sessions WHERE user_id = $1`, first.ID); reason == nil {
		t.Error("the session the browser held before was left alive")
	}
}

func TestSignInLockout(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)
	unknown := uniqueEmail("nobody")

	for _, email := range []string{m.Email, unknown} {
		for range identity.LockoutThreshold {
			_, miss := signIn(t, h, email, "not the right password")
			want(t, miss, http.StatusUnauthorized, "invalid_credentials")
		}
	}
	// Locked: the right password does not help, and an address without an account
	// is throttled in exactly the same way.
	for _, attempt := range []struct{ email, password string }{{m.Email, m.Password}, {m.Email, "still wrong"}, {unknown, m.Password}} {
		_, locked := signIn(t, h, attempt.email, attempt.password)
		want(t, locked, http.StatusTooManyRequests, "rate_limited")
		retry, err := strconv.Atoi(locked.Header.Get("Retry-After"))
		if err != nil || retry < 1 || retry > 15*60 {
			t.Errorf("Retry-After = %q, want seconds within the lock", locked.Header.Get("Retry-After"))
		}
		body := obj(t, locked)
		if !strings.Contains(body["detail"].(string), "Try again in") || !strings.Contains(body["detail"].(string), "password") {
			t.Errorf("the refusal does not say how to recover: %q", body["detail"])
		}
		if body["retry_after_seconds"] == nil {
			t.Errorf("no retry_after_seconds in %v", body)
		}
	}
	if locked := scalar[bool](t, h, `SELECT locked_until > now() AND failed_login_count >= $2 FROM users WHERE id = $1`, m.ID, identity.LockoutThreshold); !locked {
		t.Error("the account record does not show the lock to staff")
	}
	// Refused attempts are not counted as further failures: the lock ends when
	// its window does.
	exec(t, h, `UPDATE auth_events SET occurred_at = occurred_at - interval '16 minutes' WHERE email = $1`, strings.ToLower(m.Email))
	_, in := signIn(t, h, m.Email, m.Password)
	in.RequireStatus(t, http.StatusOK)
	if left := scalar[int](t, h, `SELECT failed_login_count FROM users WHERE id = $1`, m.ID); left != 0 {
		t.Errorf("failed_login_count after a success = %d", left)
	}

	// A success starts the count again: nine failures, a success and nine more
	// never lock.
	fresh := signUp(t, h)
	for round := range 2 {
		for range identity.LockoutThreshold - 1 {
			_, miss := signIn(t, h, fresh.Email, "not the right password")
			want(t, miss, http.StatusUnauthorized, "invalid_credentials")
		}
		_, in := signIn(t, h, fresh.Email, fresh.Password)
		if in.Status != http.StatusOK {
			t.Fatalf("round %d: sign-in after nine failures = %d %s", round, in.Status, in.Code())
		}
	}
}

func TestSignInRateLimits(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithRealRateLimits())
	m := signUp(t, h)

	// Per account: ten attempts in a burst, whoever makes them and from wherever.
	for i := range 10 {
		_, in := signIn(t, h, m.Email, m.Password)
		if in.Status != http.StatusOK {
			t.Fatalf("attempt %d: %d %s", i+1, in.Status, in.Code())
		}
	}
	_, limited := signIn(t, h, m.Email, m.Password)
	want(t, limited, http.StatusTooManyRequests, "rate_limited")
	if retry, err := strconv.Atoi(limited.Header.Get("Retry-After")); err != nil || retry < 1 {
		t.Errorf("Retry-After = %q", limited.Header.Get("Retry-After"))
	}
	// An address nobody has is limited by the same counter.
	nobody := uniqueEmail("nobody")
	for range 10 {
		_, miss := signIn(t, h, nobody, m.Password)
		want(t, miss, http.StatusUnauthorized, "invalid_credentials")
	}
	_, limited = signIn(t, h, nobody, m.Password)
	want(t, limited, http.StatusTooManyRequests, "rate_limited")

	// Per client address: thirty attempts, whatever the accounts.
	one := h.NewClient()
	for i := range 30 {
		miss := one.POST(t, "/v1/auth/sign-in", map[string]any{"email": uniqueEmail("spray"), "password": "password spraying"})
		if miss.Status != http.StatusUnauthorized {
			t.Fatalf("attempt %d from one address: %d %s", i+1, miss.Status, miss.Code())
		}
	}
	limited = one.POST(t, "/v1/auth/sign-in", map[string]any{"email": uniqueEmail("spray"), "password": "password spraying"})
	want(t, limited, http.StatusTooManyRequests, "rate_limited")
	if limited.Header.Get("Retry-After") == "" {
		t.Error("no Retry-After on the per-address limit")
	}
}

// Somebody who knows a bidder's address must not be able to keep them out of an
// auction by failing to sign in as them: a network the account has been used from
// is counted by itself.
func TestFailuresFromElsewhereDoNotLockTheHolderOut(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithRealRateLimits())
	m := signUp(t, h)
	home, in := signIn(t, h, m.Email, m.Password)
	in.RequireStatus(t, http.StatusOK)
	attempt := func(c *testkit.Client, password string) *testkit.Response {
		return c.POST(t, "/v1/auth/sign-in", map[string]any{"email": m.Email, "password": password})
	}

	for i := 0; ; i++ {
		_, miss := signIn(t, h, m.Email, "guessing from elsewhere")
		if miss.Status == http.StatusTooManyRequests {
			break
		}
		want(t, miss, http.StatusUnauthorized, "invalid_credentials")
		if i > identity.LockoutThreshold {
			t.Fatal("guessing from ever new addresses is never refused")
		}
	}
	// The account stays closed to a new address, and open to the one it knows.
	_, elsewhere := signIn(t, h, m.Email, m.Password)
	want(t, elsewhere, http.StatusTooManyRequests, "rate_limited")
	attempt(home, m.Password).RequireStatus(t, http.StatusOK)

	// Knowing the account is no licence to guess: the same limit applies there.
	for i := 0; ; i++ {
		miss := attempt(home, "guessing from home")
		if miss.Status == http.StatusTooManyRequests {
			break
		}
		want(t, miss, http.StatusUnauthorized, "invalid_credentials")
		if i > identity.LockoutThreshold {
			t.Fatal("guessing from a known address is never refused")
		}
	}
	want(t, attempt(home, m.Password), http.StatusTooManyRequests, "rate_limited")
}

// withTOTP returns a member with a confirmed authenticator.
func withTOTP(t *testing.T, h *testkit.Harness) (m member, secret string, recoveryCodes []string) {
	t.Helper()
	m = signUp(t, h)
	secret, recoveryCodes = enrollTOTP(t, h, m.Client)
	// Tests present several codes within one thirty-second step; forgetting the
	// step last used lets each start from a clean factor.
	exec(t, h, `UPDATE totp_factors SET last_used_step = NULL WHERE user_id = $1`, m.ID)
	return m, secret, recoveryCodes
}

func TestSecondStepWithTOTP(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m, secret, _ := withTOTP(t, h)

	client, first := signIn(t, h, m.Email, m.Password)
	first.RequireStatus(t, http.StatusOK)
	if body := obj(t, first); body["status"] != "mfa_required" || joined(toStrings(body["mfa_methods"])) != "totp,recovery_code" {
		t.Fatalf("sign-in answer = %v", body)
	}
	// No session yet: only a short-lived cookie that holds the pending sign-in.
	if cookieOf(first, h.Config.SessionCookieName) != nil {
		t.Fatal("a session cookie was set before the second step")
	}
	pending := cookieOf(first, "alder_mfa")
	if pending == nil || !pending.HttpOnly || pending.SameSite != http.SameSiteLaxMode || pending.Path != "/" || pending.MaxAge != 600 {
		t.Fatalf("pending cookie = %+v", pending)
	}
	if n := scalar[int](t, h, `SELECT count(*) FROM auth_tokens WHERE purpose = 'mfa_login' AND token_hash = sha256($1::bytea)`, []byte(pending.Value)); n != 1 {
		t.Error("the pending sign-in is not stored as the hash of its cookie")
	}
	if s := session(t, client); s["authenticated"] != false {
		t.Fatal("authenticated before the second step")
	}
	want(t, client.GET(t, "/v1/me"), http.StatusUnauthorized, "unauthenticated")

	want(t, client.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": "000000"}), http.StatusUnauthorized, "invalid_code")
	want(t, client.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": "12345"}), http.StatusBadRequest, "validation_failed")
	code := totpAt(t, h, secret, 0)
	done := client.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": code}).RequireStatus(t, http.StatusOK)
	if obj(t, done)["status"] != "ok" || cookieOf(done, h.Config.SessionCookieName) == nil {
		t.Fatalf("second step answer = %s, cookies %v", done.Body, done.Header["Set-Cookie"])
	}
	if cleared := cookieOf(done, "alder_mfa"); cleared == nil || cleared.MaxAge >= 0 {
		t.Error("the pending cookie was not cleared")
	}
	s := session(t, client)
	if s["authenticated"] != true || s["mfa"].(map[string]any)["verified"] != true || s["mfa"].(map[string]any)["enrolled"] != true {
		t.Errorf("session after the second step = %v", s)
	}
	if method := scalar[string](t, h, `SELECT auth_method || '/' || mfa_method FROM sessions WHERE user_id = $1 AND revoked_at IS NULL ORDER BY created_at DESC LIMIT 1`, m.ID); method != "password/totp" {
		t.Errorf("session methods = %s", method)
	}

	// The code that was just accepted is spent: replayed in a new sign-in it fails.
	replay, again := signIn(t, h, m.Email, m.Password)
	again.RequireStatus(t, http.StatusOK)
	want(t, replay.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": code}), http.StatusUnauthorized, "invalid_code")
	// The code of the next step is a new code and is accepted.
	replay.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": nextCode(t, h, secret)}).RequireStatus(t, http.StatusOK)
	// A pending sign-in is used up by completing it: its cookie, kept by someone
	// who watched, completes nothing more.
	exec(t, h, `UPDATE totp_factors SET last_used_step = NULL WHERE user_id = $1`, m.ID)
	thief := h.NewClient()
	pair := h.Deps.Auth.CSRF.NewCookie()
	stolen := thief.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": totpAt(t, h, secret, 0)},
		testkit.WithHeader("Cookie", "alder_mfa="+pending.Value+"; "+pair.Name+"="+pair.Value),
		testkit.WithHeader("X-CSRF-Token", h.Deps.Auth.CSRF.Token(pair.Value)))
	want(t, stolen, http.StatusUnauthorized, "unauthenticated")
}

func TestSecondStepRefusals(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m, secret, _ := withTOTP(t, h)

	// Without a pending sign-in there is nothing to complete.
	want(t, h.NewClient().POST(t, "/v1/auth/mfa/totp", map[string]any{"code": totpAt(t, h, secret, 0)}), http.StatusUnauthorized, "unauthenticated")
	want(t, h.NewClient().POST(t, "/v1/auth/mfa/recovery-code", map[string]any{"code": "K7QMX-R2D9T"}), http.StatusUnauthorized, "unauthenticated")

	// An expired one is gone.
	expired, _ := signIn(t, h, m.Email, m.Password)
	exec(t, h, `UPDATE auth_tokens SET expires_at = now() - interval '1 second' WHERE user_id = $1 AND purpose = 'mfa_login'`, m.ID)
	want(t, expired.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": totpAt(t, h, secret, 0)}), http.StatusUnauthorized, "unauthenticated")
	if spent := scalar[*int64](t, h, `SELECT last_used_step FROM totp_factors WHERE user_id = $1`, m.ID); spent != nil {
		t.Error("a code presented to an expired sign-in was spent")
	}

	// Five wrong codes use the pending sign-in up; after that even the right code
	// is too late, and the caller starts again.
	guesser, _ := signIn(t, h, m.Email, m.Password)
	for range identity.MaxTokenAttempts {
		want(t, guesser.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": "111111"}), http.StatusUnauthorized, "invalid_code")
	}
	want(t, guesser.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": totpAt(t, h, secret, 0)}), http.StatusUnauthorized, "unauthenticated")
	if n := scalar[int](t, h, `SELECT count(*) FROM auth_events WHERE user_id = $1 AND kind = 'mfa_failed'`, m.ID); n != identity.MaxTokenAttempts {
		t.Errorf("recorded second-step failures = %d, want %d", n, identity.MaxTokenAttempts)
	}

	// Suspended between the password and the code: the pending sign-in is void,
	// and starting again is told why.
	late, _ := signIn(t, h, m.Email, m.Password)
	exec(t, h, `UPDATE users SET status = 'suspended', status_reason = 'Under review.' WHERE id = $1`, m.ID)
	answer := late.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": totpAt(t, h, secret, 0)})
	want(t, answer, http.StatusUnauthorized, "unauthenticated")
	if cookieOf(answer, h.Config.SessionCookieName) != nil {
		t.Error("a suspended account got a session at the second step")
	}
	_, refused := signIn(t, h, m.Email, m.Password)
	want(t, refused, http.StatusForbidden, "account_suspended")
}

func TestSecondStepWithRecoveryCode(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m, _, codes := withTOTP(t, h)
	if len(codes) != identity.RecoveryCodes {
		t.Fatalf("recovery codes = %d, want %d", len(codes), identity.RecoveryCodes)
	}
	// Only keyed hashes are stored.
	if n := scalar[int](t, h, `SELECT count(*) FROM recovery_codes WHERE user_id = $1 AND (code_hash = sha256($2::bytea) OR code_hash = $2::bytea)`, m.ID, []byte(codes[0])); n != 0 {
		t.Error("a recovery code is stored in the clear or under a plain hash")
	}

	client, _ := signIn(t, h, m.Email, m.Password)
	want(t, client.POST(t, "/v1/auth/mfa/recovery-code", map[string]any{"code": "AAAAA-AAAAA"}), http.StatusUnauthorized, "invalid_code")
	// Spaces, dashes and letter case are ignored.
	typed := strings.ToLower(strings.ReplaceAll(codes[0], "-", " "))
	client.POST(t, "/v1/auth/mfa/recovery-code", map[string]any{"code": typed}).RequireStatus(t, http.StatusOK)
	if s := session(t, client); s["authenticated"] != true || s["mfa"].(map[string]any)["verified"] != true {
		t.Errorf("session after a recovery code = %v", s)
	}
	if method := scalar[string](t, h, `SELECT mfa_method FROM sessions WHERE user_id = $1 AND revoked_at IS NULL ORDER BY created_at DESC LIMIT 1`, m.ID); method != "recovery_code" {
		t.Errorf("mfa_method = %s", method)
	}
	if events := securityEvents(t, h, m.ID); !containsString(events, "recovery_code_used") {
		t.Errorf("the account holder was not told a recovery code was used: %v", events)
	}
	account := obj(t, client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK))
	if left := account["security"].(map[string]any)["recovery_codes_remaining"].(interface{ String() string }).String(); left != "9" {
		t.Errorf("recovery_codes_remaining = %s, want 9", left)
	}

	// Each code works once.
	replay, _ := signIn(t, h, m.Email, m.Password)
	want(t, replay.POST(t, "/v1/auth/mfa/recovery-code", map[string]any{"code": codes[0]}), http.StatusUnauthorized, "invalid_code")
	replay.POST(t, "/v1/auth/mfa/recovery-code", map[string]any{"code": codes[1]}).RequireStatus(t, http.StatusOK)

	// Another account's code is not this account's code.
	other, _, otherCodes := withTOTP(t, h)
	stranger, _ := signIn(t, h, other.Email, other.Password)
	want(t, stranger.POST(t, "/v1/auth/mfa/recovery-code", map[string]any{"code": codes[2]}), http.StatusUnauthorized, "invalid_code")
	stranger.POST(t, "/v1/auth/mfa/recovery-code", map[string]any{"code": otherCodes[0]}).RequireStatus(t, http.StatusOK)
}

func TestStaffNeedASecondFactor(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	admin := h.Staff(t, authz.RoleAdmin)
	setPassword(t, h, admin.ID, goodPassword)

	// A staff account without a second factor signs in, but its session is good
	// for nothing in the staff console.
	client, in := signIn(t, h, admin.Email, goodPassword)
	in.RequireStatus(t, http.StatusOK)
	s := session(t, client)
	if mfa := s["mfa"].(map[string]any); mfa["required"] != true || mfa["enrolled"] != false || mfa["verified"] != false {
		t.Fatalf("mfa = %v", mfa)
	}
	for _, path := range []string{"/v1/admin/users", "/v1/admin/staff", "/v1/admin/bidder-profiles", "/v1/admin/users/" + admin.ID.String()} {
		want(t, client.GET(t, path), http.StatusForbidden, "mfa_required")
	}
	want(t, client.PUT(t, "/v1/admin/staff/"+h.VerifiedUser(t).ID.String()+"/roles",
		map[string]any{"roles": []string{"support"}, "reason": "Covering the support queue."}), http.StatusForbidden, "mfa_required")

	// Enrolment is what the session can do. Once the authenticator is confirmed
	// the same session has passed a second factor.
	secret, _ := enrollTOTP(t, h, client)
	if mfa := session(t, client)["mfa"].(map[string]any); mfa["enrolled"] != true || mfa["verified"] != true {
		t.Fatalf("mfa after enrolment = %v", mfa)
	}
	client.GET(t, "/v1/admin/staff").RequireStatus(t, http.StatusOK)

	// From now on the password alone gets no session at all.
	exec(t, h, `UPDATE totp_factors SET last_used_step = NULL WHERE user_id = $1`, admin.ID)
	next, again := signIn(t, h, admin.Email, goodPassword)
	if obj(t, again)["status"] != "mfa_required" {
		t.Fatalf("sign-in of staff with an authenticator = %s", again.Body)
	}
	want(t, next.GET(t, "/v1/admin/staff"), http.StatusUnauthorized, "unauthenticated")
	next.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": totpAt(t, h, secret, 0)}).RequireStatus(t, http.StatusOK)
	next.GET(t, "/v1/admin/staff").RequireStatus(t, http.StatusOK)
}
