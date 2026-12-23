package identity_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/identity"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// signUpWithNext signs up and returns the member with the token of the
// confirmation link.
func signUpWithNext(t *testing.T, h *testkit.Harness, next string) (member, string) {
	t.Helper()
	client := h.NewClient()
	email := uniqueEmail("verify")
	body := map[string]any{"email": email, "password": goodPassword, "display_name": "Verify Me"}
	if next != "" {
		body["next"] = next
	}
	client.POST(t, "/v1/auth/sign-up", body).RequireStatus(t, http.StatusCreated)
	m := member{Email: email, Password: goodPassword, Client: client}
	m.ID = scalar[[16]byte](t, h, `SELECT id FROM users WHERE email = $1`, email)
	return m, linkToken(t, lastMessage(t, h, email, "email_verify"))
}

func TestEmailVerificationReturnsToTheLot(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	const lot = "/lots/024-2022-honda-civic-rs?tab=bids"
	m, token := signUpWithNext(t, h, lot)

	// The token is stored as its hash, bound to its purpose, with the return path.
	stored := scalar[string](t, h, `SELECT purpose || '|' || return_path || '|' || target FROM auth_tokens WHERE token_hash = sha256($1::bytea)`, []byte(token))
	if stored != "email_verify|"+lot+"|"+m.Email {
		t.Errorf("stored token = %q", stored)
	}
	if n := scalar[int](t, h, `SELECT count(*) FROM auth_tokens WHERE token_hash = $1::bytea`, []byte(token)); n != 0 {
		t.Error("the token itself is stored")
	}

	// The link may be opened in another browser: no session is needed, and none
	// is made.
	other := h.NewClient()
	verified := other.POST(t, "/v1/auth/email/verify", map[string]any{"token": token}).RequireStatus(t, http.StatusOK)
	if body := obj(t, verified); body["purpose"] != "email_verify" || body["email"] != m.Email || body["next"] != lot {
		t.Errorf("verification answer = %v", body)
	}
	if cookieOf(verified, h.Config.SessionCookieName) != nil || session(t, other)["authenticated"] != false {
		t.Error("confirming an address signed the caller in")
	}
	if s := session(t, m.Client); s["email_verified"] != true {
		t.Error("the account's address is not confirmed")
	}

	// Single use.
	want(t, other.POST(t, "/v1/auth/email/verify", map[string]any{"token": token}), http.StatusUnprocessableEntity, "invalid_token")
	// A token nobody issued, and one of the wrong shape.
	want(t, other.POST(t, "/v1/auth/email/verify", map[string]any{"token": strings.Repeat("a", 43)}), http.StatusUnprocessableEntity, "invalid_token")
	want(t, other.POST(t, "/v1/auth/email/verify", map[string]any{"token": "short"}), http.StatusBadRequest, "validation_failed")
	want(t, m.Client.POST(t, "/v1/auth/email/resend", nil), http.StatusConflict, "already_verified")

	// A sign-up without a return path gives none back.
	_, plain := signUpWithNext(t, h, "")
	if body := obj(t, other.POST(t, "/v1/auth/email/verify", map[string]any{"token": plain}).RequireStatus(t, http.StatusOK)); body["next"] != nil {
		t.Errorf("next = %v, want null", body["next"])
	}
}

func TestEmailVerificationTokensExpireAndAreBoundToTheirPurpose(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)

	m, token := signUpWithNext(t, h, "/watchlist")
	exec(t, h, `UPDATE auth_tokens SET expires_at = now() - interval '1 second' WHERE user_id = $1`, m.ID)
	want(t, h.NewClient().POST(t, "/v1/auth/email/verify", map[string]any{"token": token}), http.StatusUnprocessableEntity, "token_expired")
	if s := session(t, m.Client); s["email_verified"] != false {
		t.Fatal("an expired token confirmed the address")
	}

	// Resending withdraws the previous link and keeps the stored return path.
	exec(t, h, `UPDATE auth_tokens SET expires_at = now() + interval '1 hour' WHERE user_id = $1`, m.ID)
	sent := obj(t, m.Client.POST(t, "/v1/auth/email/resend", nil).RequireStatus(t, http.StatusAccepted))
	if sent["channel"] != "email" || sent["delivery"] != "captured" || sent["expires_at"] == nil {
		t.Errorf("resend answer = %v", sent)
	}
	want(t, h.NewClient().POST(t, "/v1/auth/email/verify", map[string]any{"token": token}), http.StatusUnprocessableEntity, "invalid_token")
	fresh := linkToken(t, lastMessage(t, h, m.Email, "email_verify"))
	if fresh == token {
		t.Fatal("the resent link carries the old token")
	}
	if body := obj(t, h.NewClient().POST(t, "/v1/auth/email/verify", map[string]any{"token": fresh}).RequireStatus(t, http.StatusOK)); body["next"] != "/watchlist" {
		t.Errorf("next after a resend = %v, want the stored path", body["next"])
	}
	want(t, h.NewClient().POST(t, "/v1/auth/email/resend", nil), http.StatusUnauthorized, "unauthenticated")

	// A recovery token is not a confirmation token, and the other way round.
	other, confirm := signUpWithNext(t, h, "")
	h.NewClient().POST(t, "/v1/auth/recovery/start", map[string]any{"email": other.Email}).RequireStatus(t, http.StatusAccepted)
	h.RunJobs(t)
	reset := linkToken(t, lastMessage(t, h, other.Email, "password_reset"))
	want(t, h.NewClient().POST(t, "/v1/auth/email/verify", map[string]any{"token": reset}), http.StatusUnprocessableEntity, "invalid_token")
	want(t, h.NewClient().POST(t, "/v1/auth/recovery/complete", map[string]any{"token": confirm, "new_password": otherPassword}),
		http.StatusUnprocessableEntity, "invalid_token")
	// Neither attempt spent the token it misused.
	h.NewClient().POST(t, "/v1/auth/email/verify", map[string]any{"token": confirm}).RequireStatus(t, http.StatusOK)

	// A suspended account's links do not work.
	gone, late := signUpWithNext(t, h, "")
	exec(t, h, `UPDATE users SET status = 'suspended' WHERE id = $1`, gone.ID)
	want(t, h.NewClient().POST(t, "/v1/auth/email/verify", map[string]any{"token": late}), http.StatusUnprocessableEntity, "invalid_token")
}

func TestPhoneVerification(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)
	const phone = "+923001234567"

	want(t, m.Client.POST(t, "/v1/auth/phone/start", map[string]any{"phone": "0300 1234567"}), http.StatusBadRequest, "validation_failed")
	want(t, h.NewClient().POST(t, "/v1/auth/phone/start", map[string]any{"phone": phone}), http.StatusUnauthorized, "unauthenticated")
	// Nothing was asked for yet.
	want(t, m.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": "123456"}), http.StatusUnprocessableEntity, "code_expired")

	sent := obj(t, m.Client.POST(t, "/v1/auth/phone/start", map[string]any{"phone": phone}).RequireStatus(t, http.StatusAccepted))
	if sent["channel"] != "sms" || sent["delivery"] != "captured" || sent["expires_at"] == nil {
		t.Errorf("start answer = %v", sent)
	}
	account := obj(t, m.Client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK))
	if account["phone"] != phone || account["phone_verified"] != false {
		t.Errorf("account after start = %v", account)
	}
	message := lastMessage(t, h, phone, "phone_otp")
	code := messageCode(t, message)
	if message["subject"] != nil || !strings.Contains(message["preview"].(string), h.Market.Brand.ShortName+" verification code is "+code) ||
		!strings.HasPrefix(message["preview"].(string), "[Demo] ") {
		t.Errorf("text message = %v", message)
	}
	// A six-digit code is never stored under a hash that can be searched.
	if n := scalar[int](t, h, `SELECT count(*) FROM auth_tokens WHERE user_id = $1 AND (token_hash = sha256($2::bytea) OR token_hash = $2::bytea)`, m.ID, []byte(code)); n != 0 {
		t.Error("the phone code is stored in the clear or under a plain hash")
	}

	wrong := "000000"
	if wrong == code {
		wrong = "111111"
	}
	want(t, m.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": wrong}), http.StatusUnprocessableEntity, "invalid_code")
	want(t, m.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": "12345"}), http.StatusBadRequest, "validation_failed")
	m.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": code}).RequireStatus(t, http.StatusOK)
	if s := session(t, m.Client); s["phone_verified"] != true {
		t.Error("the number is not verified")
	}
	// The code worked once.
	want(t, m.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": code}), http.StatusUnprocessableEntity, "code_expired")
}

func TestPhoneCodesExpireAndAreAttemptLimited(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)

	start := func(m member, phone string) string {
		t.Helper()
		m.Client.POST(t, "/v1/auth/phone/start", map[string]any{"phone": phone}).RequireStatus(t, http.StatusAccepted)
		return messageCode(t, lastMessage(t, h, phone, "phone_otp"))
	}
	other := func(code string) string {
		if code == "000000" {
			return "111111"
		}
		return "000000"
	}

	// Expired.
	m := signUp(t, h)
	code := start(m, "+923001110001")
	exec(t, h, `UPDATE auth_tokens SET expires_at = now() - interval '1 second' WHERE user_id = $1 AND purpose = 'phone_otp'`, m.ID)
	want(t, m.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": code}), http.StatusUnprocessableEntity, "code_expired")

	// Starting again withdraws the previous code.
	first := start(m, "+923001110001")
	second := start(m, "+923001110001")
	if first != second {
		want(t, m.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": first}), http.StatusUnprocessableEntity, "invalid_code")
	}
	m.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": second}).RequireStatus(t, http.StatusOK)

	// Five wrong guesses and the code is gone, right or not.
	guesser := signUp(t, h)
	right := start(guesser, "+923001110002")
	for range identity.MaxTokenAttempts {
		want(t, guesser.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": other(right)}), http.StatusUnprocessableEntity, "invalid_code")
	}
	want(t, guesser.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": right}), http.StatusUnprocessableEntity, "code_expired")
	if s := session(t, guesser.Client); s["phone_verified"] != false {
		t.Error("a number was verified after the attempts ran out")
	}

	// Another account's code does not verify this account's number.
	a, b := signUp(t, h), signUp(t, h)
	codeA := start(a, "+923001110003")
	codeB := start(b, "+923001110004")
	if codeA != codeB {
		want(t, b.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": codeA}), http.StatusUnprocessableEntity, "invalid_code")
	}

	// A number belongs to one account. The second claimant learns of the first
	// only after proving control of the number.
	claimant := signUp(t, h)
	sent := claimant.Client.POST(t, "/v1/auth/phone/start", map[string]any{"phone": "+923001110001"})
	sent.RequireStatus(t, http.StatusAccepted)
	taken := messageCode(t, lastMessage(t, h, "+923001110001", "phone_otp"))
	want(t, claimant.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": taken}), http.StatusConflict, "phone_in_use")
	want(t, claimant.Client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": taken}), http.StatusUnprocessableEntity, "code_expired")
	if s := session(t, claimant.Client); s["phone_verified"] != false {
		t.Error("a number held by another account was verified again")
	}
}

func TestReplacingAVerifiedPhoneNeedsFreshVerification(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)
	setPassword(t, h, user.ID, goodPassword)
	client := h.SignIn(t, user)
	const replacement = "+923009998877"

	exec(t, h, `UPDATE sessions SET reauthenticated_at = now() - interval '11 minutes' WHERE user_id = $1`, user.ID)
	want(t, client.POST(t, "/v1/auth/phone/start", map[string]any{"phone": replacement}), http.StatusForbidden, "reauth_required")
	// Sending a new code to the number that is already verified changes nothing
	// and needs no fresh proof.
	client.POST(t, "/v1/auth/phone/start", map[string]any{"phone": user.Phone}).RequireStatus(t, http.StatusAccepted)

	client.POST(t, "/v1/auth/reauth", map[string]any{"password": goodPassword}).RequireStatus(t, http.StatusOK)
	client.POST(t, "/v1/auth/phone/start", map[string]any{"phone": replacement}).RequireStatus(t, http.StatusAccepted)
	// Until the new number is verified the old one stays in force.
	account := obj(t, client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK))
	if account["phone"] != user.Phone || account["phone_verified"] != true {
		t.Errorf("account while the new number is unverified = %v", account)
	}
	client.POST(t, "/v1/auth/phone/verify", map[string]any{"code": messageCode(t, lastMessage(t, h, replacement, "phone_otp"))}).RequireStatus(t, http.StatusOK)
	account = obj(t, client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK))
	if account["phone"] != replacement || account["phone_verified"] != true {
		t.Errorf("account after verifying the new number = %v", account)
	}
}

func TestEmailChange(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)
	other := signUp(t, h)
	newAddress := uniqueEmail("changed")

	exec(t, h, `UPDATE sessions SET reauthenticated_at = now() - interval '11 minutes' WHERE user_id = $1`, m.ID)
	want(t, m.Client.POST(t, "/v1/me/email-change", map[string]any{"new_email": newAddress}), http.StatusForbidden, "reauth_required")
	m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": m.Password}).RequireStatus(t, http.StatusOK)

	want(t, m.Client.POST(t, "/v1/me/email-change", map[string]any{"new_email": strings.ToUpper(m.Email)}), http.StatusConflict, "email_unchanged")
	want(t, m.Client.POST(t, "/v1/me/email-change", map[string]any{"new_email": other.Email}), http.StatusConflict, "email_taken")
	want(t, m.Client.POST(t, "/v1/me/email-change", map[string]any{"new_email": "nonsense"}), http.StatusBadRequest, "validation_failed")

	// A first request that is then replaced by a second.
	m.Client.POST(t, "/v1/me/email-change", map[string]any{"new_email": uniqueEmail("abandoned")}).RequireStatus(t, http.StatusAccepted)
	abandoned := scalar[string](t, h, `SELECT target FROM auth_tokens WHERE user_id = $1 AND purpose = 'email_change' AND consumed_at IS NULL`, m.ID)
	abandonedToken := linkToken(t, lastMessage(t, h, abandoned, "email_change"))
	sent := obj(t, m.Client.POST(t, "/v1/me/email-change", map[string]any{"new_email": newAddress}).RequireStatus(t, http.StatusAccepted))
	if sent["channel"] != "email" || sent["delivery"] != "captured" || sent["expires_at"] == nil {
		t.Errorf("email-change answer = %v", sent)
	}
	want(t, h.NewClient().POST(t, "/v1/auth/email/verify", map[string]any{"token": abandonedToken}), http.StatusUnprocessableEntity, "invalid_token")

	// Nothing has changed yet; the account shows what is pending, and the current
	// address was told.
	account := obj(t, m.Client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK))
	if account["email"] != m.Email || account["pending_email"] != newAddress {
		t.Errorf("account while the change is pending = %v", account)
	}
	notice := lastMessage(t, h, m.Email, "email_change_notice")
	if len(notice["links"].([]any)) != 1 || strings.Contains(toJSON(notice), newAddress) {
		t.Errorf("the notice to the current address = %v; it must not name the new address or carry the token", notice)
	}

	token := linkToken(t, lastMessage(t, h, newAddress, "email_change"))
	changed := obj(t, h.NewClient().POST(t, "/v1/auth/email/verify", map[string]any{"token": token}).RequireStatus(t, http.StatusOK))
	if changed["purpose"] != "email_change" || changed["email"] != newAddress {
		t.Errorf("verification answer = %v", changed)
	}
	account = obj(t, m.Client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK))
	if account["email"] != newAddress || account["email_verified"] != true || account["pending_email"] != nil {
		t.Errorf("account after the change = %v", account)
	}
	_, old := signIn(t, h, m.Email, m.Password)
	want(t, old, http.StatusUnauthorized, "invalid_credentials")
	_, in := signIn(t, h, newAddress, m.Password)
	in.RequireStatus(t, http.StatusOK)
	if events := securityEvents(t, h, m.ID); !containsString(events, "email_changed") {
		t.Errorf("no notice of the change: %v", events)
	}

	// The address was taken while the link waited: the link is void.
	racer := signUp(t, h)
	wanted := uniqueEmail("wanted")
	racer.Client.POST(t, "/v1/me/email-change", map[string]any{"new_email": wanted}).RequireStatus(t, http.StatusAccepted)
	late := linkToken(t, lastMessage(t, h, wanted, "email_change"))
	h.NewClient().POST(t, "/v1/auth/sign-up", map[string]any{"email": wanted, "password": goodPassword, "display_name": "Quicker"}).RequireStatus(t, http.StatusCreated)
	want(t, h.NewClient().POST(t, "/v1/auth/email/verify", map[string]any{"token": late}), http.StatusUnprocessableEntity, "invalid_token")
}

func TestMessagesAreReportedHonestlyWithoutASender(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithConfig(func(cfg *config.Config) {
		cfg.MailDriver, cfg.SMSDriver = config.MailNone, config.SMSNone
	}))
	client := h.NewClient()
	email := uniqueEmail("unsent")
	created := obj(t, client.POST(t, "/v1/auth/sign-up", map[string]any{"email": email, "password": goodPassword, "display_name": "Unsent"}).RequireStatus(t, http.StatusCreated))
	if created["verification_email"] != "unavailable" {
		t.Errorf("verification_email = %v, want unavailable", created["verification_email"])
	}
	for path, body := range map[string]any{
		"/v1/auth/email/resend":   nil,
		"/v1/auth/phone/start":    map[string]any{"phone": "+923001234567"},
		"/v1/me/email-change":     map[string]any{"new_email": uniqueEmail("elsewhere")},
		"/v1/auth/recovery/start": map[string]any{"email": email},
	} {
		sent := obj(t, client.POST(t, path, body).RequireStatus(t, http.StatusAccepted))
		if sent["delivery"] != "unavailable" || sent["expires_at"] != nil {
			t.Errorf("%s = %v, want unavailable with no expiry", path, sent)
		}
	}
	h.RunJobs(t)
	// No link or code exists, and nothing waits in an outbox pretending to be on its way.
	if n := scalar[int](t, h, `SELECT (SELECT count(*) FROM auth_tokens) + (SELECT count(*) FROM email_messages) + (SELECT count(*) FROM sms_messages)`); n != 0 {
		t.Errorf("%d tokens or messages exist in a deployment that cannot send any", n)
	}
}
