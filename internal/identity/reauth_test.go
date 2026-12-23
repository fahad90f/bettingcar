package identity_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/identity"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// staleSession makes the last verification of the account's sessions too old.
func staleSession(t *testing.T, h *testkit.Harness, userID any) {
	t.Helper()
	exec(t, h, `UPDATE sessions SET reauthenticated_at = now() - interval '11 minutes' WHERE user_id = $1`, userID)
}

func TestReauthenticateWithPassword(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	email := uniqueEmail("reauth")
	client := h.NewClient()
	created := client.POST(t, "/v1/auth/sign-up", map[string]any{"email": email, "password": goodPassword, "display_name": "Reauth"})
	created.RequireStatus(t, http.StatusCreated)
	original := cookieOf(created, h.Config.SessionCookieName)
	userID := scalar[[16]byte](t, h, `SELECT id FROM users WHERE email = $1`, email)
	csrfBefore := session(t, client)["csrf_token"]

	staleSession(t, h, userID)
	want(t, client.POST(t, "/v1/me/totp/enroll", nil), http.StatusForbidden, "reauth_required")

	// A wrong password changes nothing: the session stays valid and stale.
	want(t, client.POST(t, "/v1/auth/reauth", map[string]any{"password": "not the right password"}), http.StatusUnprocessableEntity, "invalid_credentials")
	client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK)
	want(t, client.POST(t, "/v1/me/totp/enroll", nil), http.StatusForbidden, "reauth_required")
	want(t, client.POST(t, "/v1/auth/reauth", map[string]any{}), http.StatusBadRequest, "validation_failed")
	want(t, h.NewClient().POST(t, "/v1/auth/reauth", map[string]any{"password": goodPassword}), http.StatusUnauthorized, "unauthenticated")

	before := dbNow(t, h)
	fresh := client.POST(t, "/v1/auth/reauth", map[string]any{"password": goodPassword}).RequireStatus(t, http.StatusOK)
	until, err := time.Parse(time.RFC3339Nano, obj(t, fresh)["fresh_until"].(string))
	if err != nil || until.Before(before.Add(identity.FreshWindow-time.Second)) || until.After(dbNow(t, h).Add(identity.FreshWindow)) {
		t.Errorf("fresh_until = %v (%v), want ten minutes from now", obj(t, fresh)["fresh_until"], err)
	}
	// The session was rotated: a new cookie and a new CSRF token, and the cookie
	// from before is worth nothing.
	rotated := cookieOf(fresh, h.Config.SessionCookieName)
	if rotated == nil || rotated.Value == original.Value {
		t.Fatal("re-authentication did not replace the session cookie")
	}
	if session(t, client)["csrf_token"] == csrfBefore {
		t.Error("the CSRF token survived the rotation")
	}
	old := h.NewClient().GET(t, "/v1/session", testkit.WithHeader("Cookie", original.Name+"="+original.Value))
	if obj(t, old)["authenticated"] != false {
		t.Error("the cookie from before the rotation still names a session")
	}
	client.POST(t, "/v1/me/totp/enroll", nil).RequireStatus(t, http.StatusOK)

	// An account without a password uses a passkey instead.
	passkeyOnly := h.SignIn(t, h.VerifiedUser(t))
	want(t, passkeyOnly.POST(t, "/v1/auth/reauth", map[string]any{"password": goodPassword}), http.StatusConflict, "password_not_set")
	want(t, passkeyOnly.POST(t, "/v1/me/password", map[string]any{"current_password": goodPassword, "new_password": otherPassword}), http.StatusConflict, "password_not_set")
}

// With a confirmed authenticator a password alone is not a fresh verification.
func TestReauthenticateNeedsTheAuthenticatorCode(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m, secret, _ := withTOTP(t, h)
	staleSession(t, h, m.ID)
	exec(t, h, `UPDATE sessions SET mfa_verified_at = NULL, mfa_method = NULL WHERE user_id = $1`, m.ID)

	want(t, m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": m.Password}), http.StatusUnprocessableEntity, "code_required")
	want(t, m.Client.POST(t, "/v1/me/email-change", map[string]any{"new_email": uniqueEmail("x")}), http.StatusForbidden, "reauth_required")
	want(t, m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": m.Password, "code": "000000"}), http.StatusUnprocessableEntity, "invalid_code")
	want(t, m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": m.Password, "code": "12"}), http.StatusBadRequest, "validation_failed")
	// The right code with a wrong password is still a wrong password, and the
	// code is not spent on it.
	code := totpAt(t, h, secret, 0)
	want(t, m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": "not the right password", "code": code}), http.StatusUnprocessableEntity, "invalid_credentials")
	want(t, m.Client.DELETE(t, "/v1/me/totp"), http.StatusForbidden, "reauth_required")

	m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": m.Password, "code": code}).RequireStatus(t, http.StatusOK)
	if mfa := session(t, m.Client)["mfa"].(map[string]any); mfa["verified"] != true {
		t.Error("giving the code did not count as the session's second factor")
	}
	// The code is spent: it does not buy a second fresh verification.
	staleSession(t, h, m.ID)
	want(t, m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": m.Password, "code": code}), http.StatusUnprocessableEntity, "invalid_code")
	m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": m.Password, "code": nextCode(t, h, secret)}).RequireStatus(t, http.StatusOK)
	m.Client.DELETE(t, "/v1/me/totp").RequireStatus(t, http.StatusOK)
	// Without the authenticator the password is enough again.
	staleSession(t, h, m.ID)
	m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": m.Password}).RequireStatus(t, http.StatusOK)
}

func TestChangePassword(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)
	elsewhere, _ := signIn(t, h, m.Email, m.Password)
	csrfBefore := session(t, m.Client)["csrf_token"]
	recoveryToken(t, h, m.Email)

	want(t, m.Client.POST(t, "/v1/me/password", map[string]any{"current_password": "not the right password", "new_password": otherPassword}),
		http.StatusUnprocessableEntity, "invalid_credentials")
	for name, password := range map[string]string{"too short": "short", "too common": "motherfucker", "the current one": m.Password} {
		answer := m.Client.POST(t, "/v1/me/password", map[string]any{"current_password": m.Password, "new_password": password})
		if answer.Status != http.StatusBadRequest || obj(t, answer)["errors"].([]any)[0].(map[string]any)["field"] != "new_password" {
			t.Errorf("%s: %d %s", name, answer.Status, answer.Body)
		}
	}
	m.Client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK)
	elsewhere.GET(t, "/v1/me").RequireStatus(t, http.StatusOK)

	changed := m.Client.POST(t, "/v1/me/password", map[string]any{"current_password": m.Password, "new_password": otherPassword}).RequireStatus(t, http.StatusOK)
	if cookieOf(changed, h.Config.SessionCookieName) == nil {
		t.Error("the current session did not get a new cookie")
	}
	// The current session continues, with a new CSRF token; the others are gone.
	if s := session(t, m.Client); s["authenticated"] != true || s["csrf_token"] == csrfBefore {
		t.Errorf("session after the change = %v", s)
	}
	want(t, elsewhere.GET(t, "/v1/me"), http.StatusUnauthorized, "unauthenticated")
	_, old := signIn(t, h, m.Email, m.Password)
	want(t, old, http.StatusUnauthorized, "invalid_credentials")
	_, in := signIn(t, h, m.Email, otherPassword)
	in.RequireStatus(t, http.StatusOK)
	if events := securityEvents(t, h, m.ID); !containsString(events, "password_changed") {
		t.Errorf("the account holder was not told: %v", events)
	}
	// A recovery link that was waiting does not outlive the password it was for.
	if open := scalar[int](t, h, `SELECT count(*) FROM auth_tokens WHERE user_id = $1 AND purpose = 'password_reset' AND consumed_at IS NULL`, m.ID); open != 0 {
		t.Error("a recovery link survived the password change")
	}
	account := obj(t, m.Client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK))
	if account["security"].(map[string]any)["password_changed_at"] == nil {
		t.Error("password_changed_at is not set")
	}

	// The account holder may keep their other devices signed in.
	kept, _ := signIn(t, h, m.Email, otherPassword)
	m.Client.POST(t, "/v1/me/password", map[string]any{
		"current_password": otherPassword, "new_password": goodPassword + " once more", "revoke_other_sessions": false,
	}).RequireStatus(t, http.StatusOK)
	kept.GET(t, "/v1/me").RequireStatus(t, http.StatusOK)
	if strings.Contains(scalar[string](t, h, `SELECT password_hash FROM users WHERE id = $1`, m.ID), "once more") {
		t.Error("the password is stored in the clear")
	}
}

func TestTOTPEnrolment(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)

	staleSession(t, h, m.ID)
	want(t, m.Client.POST(t, "/v1/me/totp/enroll", nil), http.StatusForbidden, "reauth_required")
	want(t, m.Client.DELETE(t, "/v1/me/totp"), http.StatusForbidden, "reauth_required")
	want(t, h.NewClient().POST(t, "/v1/me/totp/enroll", nil), http.StatusUnauthorized, "unauthenticated")
	m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": m.Password}).RequireStatus(t, http.StatusOK)

	// Nothing to confirm yet.
	want(t, m.Client.POST(t, "/v1/me/totp/confirm", map[string]any{"code": "123456"}), http.StatusConflict, "totp_not_pending")

	first := obj(t, m.Client.POST(t, "/v1/me/totp/enroll", nil).RequireStatus(t, http.StatusOK))
	uri := first["otpauth_uri"].(string)
	for _, part := range []string{"otpauth://totp/", "secret=" + first["secret"].(string), "issuer=Alder%20Motor%20Auctions", "digits=6", "period=30", "algorithm=SHA1"} {
		if !strings.Contains(uri, part) {
			t.Errorf("otpauth_uri %q lacks %q", uri, part)
		}
	}
	// The secret is encrypted at rest.
	sealed := scalar[[]byte](t, h, `SELECT secret_encrypted FROM totp_factors WHERE user_id = $1`, m.ID)
	if strings.Contains(string(sealed), first["secret"].(string)) {
		t.Fatal("the authenticator secret is stored in the clear")
	}
	opened, err := h.Keyring.Decrypt(sealed, testkit.FieldAAD("totp_factors", "secret", m.ID))
	if err != nil || string(opened) != first["secret"].(string) {
		t.Errorf("the stored secret does not open with the row's additional data: %v", err)
	}
	// A pending factor does nothing: sign-in is not asked for a code.
	_, in := signIn(t, h, m.Email, m.Password)
	if obj(t, in)["status"] != "ok" {
		t.Fatalf("an unconfirmed authenticator changed sign-in: %s", in.Body)
	}

	// Starting again replaces the secret that was never confirmed.
	second := obj(t, m.Client.POST(t, "/v1/me/totp/enroll", nil).RequireStatus(t, http.StatusOK))
	secret := second["secret"].(string)
	if secret == first["secret"] {
		t.Fatal("a second enrolment returned the same secret")
	}
	want(t, m.Client.POST(t, "/v1/me/totp/confirm", map[string]any{"code": totpAt(t, h, first["secret"].(string), 0)}), http.StatusUnprocessableEntity, "invalid_code")
	want(t, m.Client.POST(t, "/v1/me/totp/confirm", map[string]any{"code": "abcdef"}), http.StatusBadRequest, "validation_failed")

	csrfBefore := session(t, m.Client)["csrf_token"]
	code := totpAt(t, h, secret, 0)
	confirmed := m.Client.POST(t, "/v1/me/totp/confirm", map[string]any{"code": code}).RequireStatus(t, http.StatusOK)
	codes := toStrings(obj(t, confirmed)["recovery_codes"])
	if len(codes) != identity.RecoveryCodes || len(codes[0]) != 11 || codes[0] == codes[1] {
		t.Errorf("recovery codes = %v", codes)
	}
	// The session has passed a second factor and was rotated for it.
	s := session(t, m.Client)
	if mfa := s["mfa"].(map[string]any); mfa["enrolled"] != true || mfa["verified"] != true || s["csrf_token"] == csrfBefore {
		t.Errorf("session after confirmation = %v", s)
	}
	if cookieOf(confirmed, h.Config.SessionCookieName) == nil {
		t.Error("confirmation did not rotate the session cookie")
	}
	account := obj(t, m.Client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK))["security"].(map[string]any)
	if account["totp_enabled"] != true || account["recovery_codes_remaining"].(interface{ String() string }).String() != "10" {
		t.Errorf("security = %v", account)
	}
	if events := securityEvents(t, h, m.ID); !containsString(events, "mfa_enabled") {
		t.Errorf("no notice: %v", events)
	}

	// Confirmed: enrolling again is refused, and there is nothing pending.
	want(t, m.Client.POST(t, "/v1/me/totp/enroll", nil), http.StatusConflict, "totp_already_enrolled")
	want(t, m.Client.POST(t, "/v1/me/totp/confirm", map[string]any{"code": totpAt(t, h, secret, 0)}), http.StatusConflict, "totp_not_pending")
	// The code that confirmed the app cannot also complete a sign-in.
	replay, pending := signIn(t, h, m.Email, m.Password)
	if obj(t, pending)["status"] != "mfa_required" {
		t.Fatalf("sign-in after confirmation = %s", pending.Body)
	}
	want(t, replay.POST(t, "/v1/auth/mfa/totp", map[string]any{"code": code}), http.StatusUnauthorized, "invalid_code")

	// Removal deletes the factor and its codes; removing nothing succeeds.
	m.Client.DELETE(t, "/v1/me/totp").RequireStatus(t, http.StatusOK)
	m.Client.DELETE(t, "/v1/me/totp").RequireStatus(t, http.StatusOK)
	if left := scalar[int](t, h, `SELECT (SELECT count(*) FROM totp_factors WHERE user_id = $1) + (SELECT count(*) FROM recovery_codes WHERE user_id = $1)`, m.ID); left != 0 {
		t.Errorf("%d factor or code rows are left", left)
	}
	if events := securityEvents(t, h, m.ID); strings.Count(joined(events), "mfa_disabled") != 1 {
		t.Errorf("want one mfa_disabled notice, got %v", events)
	}
	_, plain := signIn(t, h, m.Email, m.Password)
	if obj(t, plain)["status"] != "ok" {
		t.Errorf("sign-in after removal = %s", plain.Body)
	}
}

func TestTOTPCodeWindow(t *testing.T) {
	t.Parallel()
	const secret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	h := testkit.NewApp(t)
	now := time.Unix(1_800_000_015, 0)
	codeAt := func(offset int) string {
		t.Helper()
		step := now.Add(time.Duration(offset) * 30 * time.Second)
		code, err := identityCode(secret, step)
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	_ = h
	current := now.Unix() / 30
	for offset, wantStep := range map[int]int64{0: current, -1: current - 1, 1: current + 1} {
		if step, ok := identity.MatchTOTP(secret, codeAt(offset), now); !ok || step != wantStep {
			t.Errorf("offset %d: step %d, %v; want %d", offset, step, ok, wantStep)
		}
	}
	for _, offset := range []int{-2, 2, 10} {
		if _, ok := identity.MatchTOTP(secret, codeAt(offset), now); ok && codeAt(offset) != codeAt(0) && codeAt(offset) != codeAt(1) && codeAt(offset) != codeAt(-1) {
			t.Errorf("a code %d periods away was accepted", offset)
		}
	}
	if _, ok := identity.MatchTOTP(secret, "", now); ok {
		t.Error("an empty code matched")
	}
}

// A staff account's second factor is not something a password can replace.
func TestStaffFactorsAreChangedOnlyBehindASecondFactor(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	admin := h.Staff(t, authz.RoleAdmin)
	setPassword(t, h, admin.ID, goodPassword)
	enrolling := h.SignIn(t, admin) // a session that has passed a second factor
	secret, _ := enrollTOTP(t, h, enrolling)
	exec(t, h, `UPDATE totp_factors SET last_used_step = NULL WHERE user_id = $1`, admin.ID)

	// Staff must keep a second factor.
	want(t, enrolling.DELETE(t, "/v1/me/totp"), http.StatusConflict, "second_factor_required")

	// Somebody with the password, and a session that never passed the second
	// factor (made here directly, as nothing in the API would hand one out).
	exec(t, h, `UPDATE sessions SET mfa_verified_at = NULL, mfa_method = NULL WHERE user_id = $1`, admin.ID)
	for _, attempt := range []struct{ method, path string }{
		{"POST", "/v1/me/totp/enroll"}, {"DELETE", "/v1/me/totp"}, {"POST", "/v1/me/passkeys/register/options"},
	} {
		answer := enrolling.Do(t, attempt.method, attempt.path, nil)
		if answer.Status != http.StatusForbidden || answer.Code() != "mfa_required" {
			t.Errorf("%s %s without a second factor: %d %s, want 403 mfa_required", attempt.method, attempt.path, answer.Status, answer.Code())
		}
	}
	// A fresh verification with password and code restores it.
	enrolling.POST(t, "/v1/auth/reauth", map[string]any{"password": goodPassword, "code": totpAt(t, h, secret, 0)}).RequireStatus(t, http.StatusOK)
	enrolling.POST(t, "/v1/me/passkeys/register/options", nil).RequireStatus(t, http.StatusOK)
}
