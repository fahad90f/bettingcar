package identity_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/identity"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

const (
	rpID     = "localhost"
	rpOrigin = "http://localhost:3000"
)

// registerPasskey adds a passkey to the client's account with a new software
// authenticator and returns both.
func registerPasskey(t *testing.T, h *testkit.Harness, c *testkit.Client, name string) (*softAuthenticator, map[string]any) {
	t.Helper()
	device := newSoftAuthenticator(t, rpID, rpOrigin)
	options := obj(t, c.POST(t, "/v1/me/passkeys/register/options", nil).RequireStatus(t, http.StatusOK))
	body := map[string]any{"challenge_id": options["challenge_id"], "credential": device.register(t, options["public_key"].(map[string]any))}
	if name != "" {
		body["name"] = name
	}
	saved := obj(t, c.POST(t, "/v1/me/passkeys/register/verify", body).RequireStatus(t, http.StatusCreated))
	return device, saved
}

// loginOptions starts a passkey sign-in and returns the challenge id and the
// challenge.
func loginOptions(t *testing.T, c *testkit.Client, path string) (id any, challenge string, publicKey map[string]any) {
	t.Helper()
	options := obj(t, c.POST(t, path, nil).RequireStatus(t, http.StatusOK))
	publicKey = options["public_key"].(map[string]any)
	return options["challenge_id"], publicKey["challenge"].(string), publicKey
}

// passkeySignIn signs in with the device on a new client, advancing its counter.
func passkeySignIn(t *testing.T, h *testkit.Harness, device *softAuthenticator) (*testkit.Client, *testkit.Response) {
	t.Helper()
	client := h.NewClient()
	id, challenge, _ := loginOptions(t, client, "/v1/auth/passkeys/login/options")
	return client, client.POST(t, "/v1/auth/passkeys/login/verify", map[string]any{"challenge_id": id, "credential": device.assert(t, challenge, 1)})
}

func TestPasskeyRegistrationAndSignIn(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)

	options := obj(t, m.Client.POST(t, "/v1/me/passkeys/register/options", nil).RequireStatus(t, http.StatusOK))
	publicKey := options["public_key"].(map[string]any)
	selection := publicKey["authenticatorSelection"].(map[string]any)
	if publicKey["rp"].(map[string]any)["id"] != rpID || selection["residentKey"] != "required" || selection["userVerification"] != "required" ||
		selection["requireResidentKey"] != true || publicKey["attestation"] != "none" {
		t.Errorf("registration options = %s", toJSON(publicKey))
	}
	// The user handle is the account id, which says nothing about the person.
	if handle := unb64(t, publicKey["user"].(map[string]any)["id"].(string)); uuid.UUID(handle) != m.ID {
		t.Errorf("user handle = %x, want the account id", handle)
	}
	if options["expires_at"] == nil || len(unb64(t, publicKey["challenge"].(string))) < 16 {
		t.Errorf("options = %v", options)
	}

	csrfBefore := session(t, m.Client)["csrf_token"]
	device := newSoftAuthenticator(t, rpID, rpOrigin)
	saved := m.Client.POST(t, "/v1/me/passkeys/register/verify", map[string]any{
		"challenge_id": options["challenge_id"], "credential": device.register(t, publicKey), "name": "Phone",
	}).RequireStatus(t, http.StatusCreated)
	passkey := obj(t, saved)
	if passkey["name"] != "Phone" || passkey["synced"] != true || passkey["last_used_at"] != nil {
		t.Errorf("passkey = %v", passkey)
	}
	// The ceremony verified the user: the session has passed a second factor and
	// was rotated for it.
	s := session(t, m.Client)
	if mfa := s["mfa"].(map[string]any); mfa["enrolled"] != true || mfa["verified"] != true || s["csrf_token"] == csrfBefore {
		t.Errorf("session after registration = %v", s)
	}
	if cookieOf(saved, h.Config.SessionCookieName) == nil || !containsString(securityEvents(t, h, m.ID), "passkey_added") {
		t.Error("registration did not rotate the session or notify the account holder")
	}
	// A challenge is used once.
	want(t, m.Client.POST(t, "/v1/me/passkeys/register/verify", map[string]any{
		"challenge_id": options["challenge_id"], "credential": newSoftAuthenticator(t, rpID, rpOrigin).register(t, publicKey),
	}), http.StatusUnprocessableEntity, "challenge_expired")

	// Sign in with it: no address is given, and no second step follows.
	client := h.NewClient()
	id, challenge, loginKey := loginOptions(t, client, "/v1/auth/passkeys/login/options")
	if loginKey["userVerification"] != "required" || loginKey["rpId"] != rpID || loginKey["allowCredentials"] != nil {
		t.Errorf("login options = %s", toJSON(loginKey))
	}
	in := client.POST(t, "/v1/auth/passkeys/login/verify", map[string]any{"challenge_id": id, "credential": device.assert(t, challenge, 1)})
	in.RequireStatus(t, http.StatusOK)
	if obj(t, in)["status"] != "ok" || cookieOf(in, h.Config.SessionCookieName) == nil {
		t.Fatalf("passkey sign-in = %s", in.Body)
	}
	s = session(t, client)
	if s["user"].(map[string]any)["id"] != m.ID.String() || s["mfa"].(map[string]any)["verified"] != true {
		t.Errorf("session after a passkey sign-in = %v", s)
	}
	stored := scalar[string](t, h, `SELECT s.auth_method || '/' || s.mfa_method || '/' || c.sign_count || '/' || (c.last_used_at IS NOT NULL)
		FROM sessions s JOIN webauthn_credentials c ON c.user_id = s.user_id
		WHERE s.user_id = $1 AND s.revoked_at IS NULL ORDER BY s.created_at DESC LIMIT 1`, m.ID)
	if stored != "passkey/passkey/1/true" {
		t.Errorf("stored state = %s", stored)
	}

	// The same answer cannot be presented twice: its challenge is gone.
	replayed := h.NewClient().POST(t, "/v1/auth/passkeys/login/verify", map[string]any{"challenge_id": id, "credential": device.assert(t, challenge, 0)})
	want(t, replayed, http.StatusUnprocessableEntity, "challenge_expired")
	want(t, h.NewClient().POST(t, "/v1/auth/passkeys/login/verify", map[string]any{"challenge_id": uuid.NewString(), "credential": device.assert(t, challenge, 0)}),
		http.StatusUnprocessableEntity, "challenge_expired")
}

func TestPasskeySignInRefusals(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)
	device, _ := registerPasskey(t, h, m.Client, "Laptop")
	if _, ok := passkeySignIn(t, h, device); ok.Status != http.StatusOK {
		t.Fatalf("the passkey does not sign in at all: %d %s", ok.Status, ok.Body)
	}

	// why is what the server recorded as the reason, which the caller is never
	// told: it shows that each answer was refused for the fault it was given.
	attempt := func(name, why string, answer func(challenge string) map[string]any) {
		t.Helper()
		client := h.NewClient()
		id, challenge, _ := loginOptions(t, client, "/v1/auth/passkeys/login/options")
		refused := client.POST(t, "/v1/auth/passkeys/login/verify", map[string]any{"challenge_id": id, "credential": answer(challenge)})
		if refused.Status != http.StatusUnauthorized || refused.Code() != "invalid_credentials" {
			t.Errorf("%s: %d %s, want 401 invalid_credentials\n%s", name, refused.Status, refused.Code(), refused.Body)
		}
		if cookieOf(refused, h.Config.SessionCookieName) != nil {
			t.Errorf("%s: a session cookie was set", name)
		}
		if strings.Contains(string(refused.Body), why) && why != "" {
			t.Errorf("%s: the answer says why: %s", name, refused.Body)
		}
		recorded := scalar[string](t, h, `SELECT COALESCE((SELECT detail->>'why' FROM auth_events WHERE kind = 'passkey_refused' ORDER BY id DESC LIMIT 1), '')`)
		if why != "" && !strings.Contains(recorded, why) {
			t.Errorf("%s: refused because %q, want a reason mentioning %q", name, recorded, why)
		}
	}
	bent := func(change func(*softAuthenticator)) *softAuthenticator {
		copied := *device
		change(&copied)
		return &copied
	}

	// A replayed assertion: the signature counter did not advance.
	attempt("the counter of the last assertion", "signature counter did not advance", func(challenge string) map[string]any {
		return device.assert(t, challenge, 0)
	})
	attempt("a counter that went backwards", "signature counter did not advance", func(challenge string) map[string]any {
		return bent(func(a *softAuthenticator) { a.counter = 0 }).assert(t, challenge, 0)
	})
	// Phished: the assertion was made for another origin.
	attempt("another origin", "Error validating origin", func(challenge string) map[string]any {
		return bent(func(a *softAuthenticator) { a.origin = "https://alder.evil.example" }).assert(t, challenge, 1)
	})
	attempt("another relying party", "authenticator response", func(challenge string) map[string]any {
		return bent(func(a *softAuthenticator) { a.rpID = "evil.example" }).assert(t, challenge, 1)
	})
	// An assertion over a challenge this server did not issue for this ceremony.
	attempt("another challenge", "Error validating challenge", func(string) map[string]any {
		_, other, _ := loginOptions(t, h.NewClient(), "/v1/auth/passkeys/login/options")
		return device.assert(t, other, 1)
	})
	attempt("no user verification", "authenticator response", func(challenge string) map[string]any {
		return bent(func(a *softAuthenticator) { a.flags = flagUserPresent | flagBackupElig | flagBackupState }).assert(t, challenge, 1)
	})
	attempt("a key that was never registered", "", func(challenge string) map[string]any {
		impostor := newSoftAuthenticator(t, rpID, rpOrigin)
		impostor.userHandle, impostor.credential = device.userHandle, device.credential
		return impostor.assert(t, challenge, 50)
	})
	attempt("an account that does not exist", "", func(challenge string) map[string]any {
		nobody := uuid.New()
		return bent(func(a *softAuthenticator) { a.userHandle = nobody[:] }).assert(t, challenge, 1)
	})
	attempt("a tampered signature", "", func(challenge string) map[string]any {
		answer := device.assert(t, challenge, 1)
		response := answer["response"].(map[string]any)
		signature := unb64(t, response["signature"].(string))
		signature[len(signature)-1] ^= 0x01
		response["signature"] = b64(signature)
		return answer
	})
	attempt("something that is not a credential", "", func(string) map[string]any {
		return map[string]any{"id": "x", "type": "public-key"}
	})
	// None of that moved the stored counter beyond what was really signed.
	if _, ok := passkeySignIn(t, h, device); ok.Status != http.StatusOK {
		t.Fatalf("the passkey stopped working after refused attempts: %d %s", ok.Status, ok.Body)
	}
	if n := scalar[int](t, h, `SELECT count(*) FROM auth_events WHERE kind = 'passkey_refused'`); n < 9 {
		t.Errorf("refused assertions recorded = %d", n)
	}

	// A suspended account is told so once the passkey was accepted; a closed one
	// answers like an unknown one.
	exec(t, h, `UPDATE users SET status = 'suspended', status_reason = 'Under review.' WHERE id = $1`, m.ID)
	_, suspended := passkeySignIn(t, h, device)
	want(t, suspended, http.StatusForbidden, "account_suspended")
	exec(t, h, `UPDATE users SET status = 'closed' WHERE id = $1`, m.ID)
	_, closed := passkeySignIn(t, h, device)
	want(t, closed, http.StatusUnauthorized, "invalid_credentials")
}

func TestPasskeyCompletesAPendingSignIn(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m, _, _ := withTOTP(t, h)
	device, _ := registerPasskey(t, h, m.Client, "")

	client, first := signIn(t, h, m.Email, m.Password)
	if body := obj(t, first); body["status"] != "mfa_required" || joined(toStrings(body["mfa_methods"])) != "totp,recovery_code,passkey" {
		t.Fatalf("sign-in answer = %v", body)
	}
	id, challenge, _ := loginOptions(t, client, "/v1/auth/passkeys/login/options")
	done := client.POST(t, "/v1/auth/passkeys/login/verify", map[string]any{"challenge_id": id, "credential": device.assert(t, challenge, 1)})
	done.RequireStatus(t, http.StatusOK)
	if cleared := cookieOf(done, "alder_mfa"); cleared == nil || cleared.MaxAge >= 0 {
		t.Error("the pending cookie was not cleared")
	}
	if open := scalar[int](t, h, `SELECT count(*) FROM auth_tokens WHERE user_id = $1 AND purpose = 'mfa_login' AND consumed_at IS NULL`, m.ID); open != 0 {
		t.Error("the pending sign-in was left open")
	}
	if s := session(t, client); s["authenticated"] != true || s["mfa"].(map[string]any)["verified"] != true {
		t.Errorf("session = %v", s)
	}
}

func TestPasskeyReauthentication(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)

	want(t, m.Client.POST(t, "/v1/auth/passkeys/reauth/options", nil), http.StatusConflict, "no_passkeys")
	want(t, h.NewClient().POST(t, "/v1/auth/passkeys/reauth/options", nil), http.StatusUnauthorized, "unauthenticated")
	device, _ := registerPasskey(t, h, m.Client, "")
	staleSession(t, h, m.ID)
	exec(t, h, `UPDATE sessions SET mfa_verified_at = NULL, mfa_method = NULL WHERE user_id = $1`, m.ID)
	want(t, m.Client.POST(t, "/v1/me/sessions/revoke-others", nil), http.StatusForbidden, "reauth_required")

	// The options are limited to the account's own passkeys.
	id, challenge, publicKey := loginOptions(t, m.Client, "/v1/auth/passkeys/reauth/options")
	allowed := publicKey["allowCredentials"].([]any)
	if len(allowed) != 1 || allowed[0].(map[string]any)["id"] != b64(device.credential) || publicKey["userVerification"] != "required" {
		t.Errorf("reauth options = %s", toJSON(publicKey))
	}
	// Phished or replayed, the answer is refused and the session stays as it was.
	wrongOrigin := *device
	wrongOrigin.origin = "https://evil.example"
	want(t, m.Client.POST(t, "/v1/auth/passkeys/reauth/verify", map[string]any{"challenge_id": id, "credential": wrongOrigin.assert(t, challenge, 1)}),
		http.StatusUnprocessableEntity, "invalid_credentials")
	m.Client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK)
	want(t, m.Client.POST(t, "/v1/me/sessions/revoke-others", nil), http.StatusForbidden, "reauth_required")
	// The refused attempt used the challenge up.
	want(t, m.Client.POST(t, "/v1/auth/passkeys/reauth/verify", map[string]any{"challenge_id": id, "credential": device.assert(t, challenge, 1)}),
		http.StatusUnprocessableEntity, "challenge_expired")

	id, challenge, _ = loginOptions(t, m.Client, "/v1/auth/passkeys/reauth/options")
	csrfBefore := session(t, m.Client)["csrf_token"]
	fresh := m.Client.POST(t, "/v1/auth/passkeys/reauth/verify", map[string]any{"challenge_id": id, "credential": device.assert(t, challenge, 1)})
	fresh.RequireStatus(t, http.StatusOK)
	if obj(t, fresh)["fresh_until"] == nil || cookieOf(fresh, h.Config.SessionCookieName) == nil {
		t.Errorf("reauth answer = %s", fresh.Body)
	}
	s := session(t, m.Client)
	if s["mfa"].(map[string]any)["verified"] != true || s["csrf_token"] == csrfBefore {
		t.Errorf("session after passkey reauth = %v", s)
	}
	m.Client.POST(t, "/v1/me/sessions/revoke-others", nil).RequireStatus(t, http.StatusOK)

	// A counter that does not advance is a replay.
	id, challenge, _ = loginOptions(t, m.Client, "/v1/auth/passkeys/reauth/options")
	want(t, m.Client.POST(t, "/v1/auth/passkeys/reauth/verify", map[string]any{"challenge_id": id, "credential": device.assert(t, challenge, 0)}),
		http.StatusUnprocessableEntity, "invalid_credentials")

	// A challenge belongs to its ceremony and to its account.
	loginID, loginChallenge, _ := loginOptions(t, h.NewClient(), "/v1/auth/passkeys/login/options")
	want(t, m.Client.POST(t, "/v1/auth/passkeys/reauth/verify", map[string]any{"challenge_id": loginID, "credential": device.assert(t, loginChallenge, 1)}),
		http.StatusUnprocessableEntity, "challenge_expired")
	other := signUp(t, h)
	otherDevice, _ := registerPasskey(t, h, other.Client, "")
	otherID, otherChallenge, _ := loginOptions(t, other.Client, "/v1/auth/passkeys/reauth/options")
	want(t, m.Client.POST(t, "/v1/auth/passkeys/reauth/verify", map[string]any{"challenge_id": otherID, "credential": device.assert(t, otherChallenge, 1)}),
		http.StatusUnprocessableEntity, "challenge_expired")
	// Another account's passkey is not this account's passkey.
	id, challenge, _ = loginOptions(t, m.Client, "/v1/auth/passkeys/reauth/options")
	want(t, m.Client.POST(t, "/v1/auth/passkeys/reauth/verify", map[string]any{"challenge_id": id, "credential": otherDevice.assert(t, challenge, 1)}),
		http.StatusUnprocessableEntity, "invalid_credentials")
}

func TestPasskeyRegistrationRefusals(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)

	staleSession(t, h, m.ID)
	want(t, m.Client.POST(t, "/v1/me/passkeys/register/options", nil), http.StatusForbidden, "reauth_required")
	want(t, h.NewClient().POST(t, "/v1/me/passkeys/register/options", nil), http.StatusUnauthorized, "unauthenticated")
	m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": m.Password}).RequireStatus(t, http.StatusOK)

	begin := func() (any, map[string]any) {
		t.Helper()
		options := obj(t, m.Client.POST(t, "/v1/me/passkeys/register/options", nil).RequireStatus(t, http.StatusOK))
		return options["challenge_id"], options["public_key"].(map[string]any)
	}
	verify := func(id any, credential map[string]any, more ...any) *testkit.Response {
		body := map[string]any{"challenge_id": id, "credential": credential}
		for i := 0; i+1 < len(more); i += 2 {
			body[more[i].(string)] = more[i+1]
		}
		return m.Client.POST(t, "/v1/me/passkeys/register/verify", body)
	}

	id, publicKey := begin()
	want(t, verify(id, newSoftAuthenticator(t, rpID, "https://evil.example").register(t, publicKey)), http.StatusUnprocessableEntity, "passkey_verification_failed")
	id, publicKey = begin()
	want(t, verify(id, newSoftAuthenticator(t, "evil.example", rpOrigin).register(t, publicKey)), http.StatusUnprocessableEntity, "passkey_verification_failed")
	id, publicKey = begin()
	unverified := newSoftAuthenticator(t, rpID, rpOrigin)
	unverified.flags = flagUserPresent
	want(t, verify(id, unverified.register(t, publicKey)), http.StatusUnprocessableEntity, "passkey_verification_failed")
	// An attestation made for an earlier challenge.
	_, stale := begin()
	id, _ = begin()
	want(t, verify(id, newSoftAuthenticator(t, rpID, rpOrigin).register(t, stale)), http.StatusUnprocessableEntity, "passkey_verification_failed")
	id, publicKey = begin()
	want(t, verify(id, map[string]any{"id": "x"}), http.StatusUnprocessableEntity, "passkey_verification_failed")
	id, publicKey = begin()
	want(t, verify(id, newSoftAuthenticator(t, rpID, rpOrigin).register(t, publicKey), "name", strings.Repeat("n", 61)), http.StatusBadRequest, "validation_failed")

	// An expired challenge.
	id, publicKey = begin()
	exec(t, h, `UPDATE webauthn_challenges SET expires_at = now() - interval '1 second' WHERE id = $1`, id)
	want(t, verify(id, newSoftAuthenticator(t, rpID, rpOrigin).register(t, publicKey)), http.StatusUnprocessableEntity, "challenge_expired")
	// Another account's challenge.
	other := signUp(t, h)
	theirs := obj(t, other.Client.POST(t, "/v1/me/passkeys/register/options", nil).RequireStatus(t, http.StatusOK))
	want(t, verify(theirs["challenge_id"], newSoftAuthenticator(t, rpID, rpOrigin).register(t, theirs["public_key"].(map[string]any))),
		http.StatusUnprocessableEntity, "challenge_expired")
	if n := scalar[int](t, h, `SELECT count(*) FROM webauthn_credentials`); n != 0 {
		t.Fatalf("%d passkeys were saved by refused registrations", n)
	}

	// The same authenticator is not registered twice: the options exclude it, and
	// an answer that ignores them is refused.
	id, publicKey = begin()
	device := newSoftAuthenticator(t, rpID, rpOrigin)
	verify(id, device.register(t, publicKey)).RequireStatus(t, http.StatusCreated)
	id, publicKey = begin()
	excluded := publicKey["excludeCredentials"].([]any)
	if len(excluded) != 1 || excluded[0].(map[string]any)["id"] != b64(device.credential) {
		t.Errorf("excludeCredentials = %v", excluded)
	}
	want(t, verify(id, device.register(t, publicKey)), http.StatusConflict, "passkey_already_registered")
	// The same credential cannot be claimed by another account either.
	theirs = obj(t, other.Client.POST(t, "/v1/me/passkeys/register/options", nil).RequireStatus(t, http.StatusOK))
	stolen := other.Client.POST(t, "/v1/me/passkeys/register/verify", map[string]any{
		"challenge_id": theirs["challenge_id"], "credential": device.register(t, theirs["public_key"].(map[string]any))})
	want(t, stolen, http.StatusConflict, "passkey_already_registered")

	// An account holds a limited number of passkeys.
	exec(t, h, `INSERT INTO webauthn_credentials (user_id, credential_id, public_key)
		SELECT $1, gen_random_bytes(32), gen_random_bytes(77) FROM generate_series(1, $2)`, m.ID, identity.MaxPasskeys-1)
	want(t, m.Client.POST(t, "/v1/me/passkeys/register/options", nil), http.StatusConflict, "passkey_limit_reached")
}

func TestPasskeyManagement(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)
	_, first := registerPasskey(t, h, m.Client, "Phone")
	_, second := registerPasskey(t, h, m.Client, "")
	other := signUp(t, h)
	_, theirs := registerPasskey(t, h, other.Client, "Theirs")

	list := obj(t, m.Client.GET(t, "/v1/me/passkeys").RequireStatus(t, http.StatusOK))
	items := list["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["id"] != second["id"] || items[0].(map[string]any)["name"] != "Passkey" || items[1].(map[string]any)["name"] != "Phone" {
		t.Errorf("passkeys, newest first = %s", toJSON(items))
	}
	if strings.Contains(toJSON(list), "public_key") || strings.Contains(toJSON(list), "credential_id") {
		t.Error("the list exposes key material")
	}
	paged := obj(t, m.Client.GET(t, "/v1/me/passkeys?page=2&page_size=1").RequireStatus(t, http.StatusOK))
	if len(paged["items"].([]any)) != 1 || paged["page"].(map[string]any)["total_pages"].(interface{ String() string }).String() != "2" {
		t.Errorf("second page = %v", paged)
	}
	want(t, h.NewClient().GET(t, "/v1/me/passkeys"), http.StatusUnauthorized, "unauthenticated")

	// Renaming: one's own, never another account's.
	renamed := obj(t, m.Client.PATCH(t, "/v1/me/passkeys/"+first["id"].(string), map[string]any{"name": " Work laptop "}).RequireStatus(t, http.StatusOK))
	if renamed["name"] != "Work laptop" {
		t.Errorf("renamed = %v", renamed)
	}
	want(t, m.Client.PATCH(t, "/v1/me/passkeys/"+theirs["id"].(string), map[string]any{"name": "Mine now"}), http.StatusNotFound, "not_found")
	want(t, m.Client.PATCH(t, "/v1/me/passkeys/"+first["id"].(string), map[string]any{"name": ""}), http.StatusBadRequest, "validation_failed")
	want(t, m.Client.PATCH(t, "/v1/me/passkeys/"+uuid.NewString(), map[string]any{"name": "Nothing"}), http.StatusNotFound, "not_found")
	if name := scalar[string](t, h, `SELECT name FROM webauthn_credentials WHERE id = $1`, theirs["id"]); name != "Theirs" {
		t.Errorf("another account's passkey was renamed to %q", name)
	}

	// Removing: with a fresh verification, and only one's own.
	want(t, m.Client.DELETE(t, "/v1/me/passkeys/"+theirs["id"].(string)), http.StatusNotFound, "not_found")
	staleSession(t, h, m.ID)
	want(t, m.Client.DELETE(t, "/v1/me/passkeys/"+first["id"].(string)), http.StatusForbidden, "reauth_required")
	m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": m.Password}).RequireStatus(t, http.StatusOK)
	m.Client.DELETE(t, "/v1/me/passkeys/"+first["id"].(string)).RequireStatus(t, http.StatusOK)
	want(t, m.Client.DELETE(t, "/v1/me/passkeys/"+first["id"].(string)), http.StatusNotFound, "not_found")
	if !containsString(securityEvents(t, h, m.ID), "passkey_removed") {
		t.Error("the account holder was not told")
	}
	// The account has a password, so its last passkey may go too.
	m.Client.DELETE(t, "/v1/me/passkeys/"+second["id"].(string)).RequireStatus(t, http.StatusOK)
	if n := scalar[int](t, h, `SELECT count(*) FROM webauthn_credentials WHERE id = $1`, theirs["id"]); n != 1 {
		t.Error("another account's passkey was removed")
	}

	// Without a password the only passkey is the only way in.
	passkeyOnly := h.SignIn(t, h.VerifiedUser(t))
	_, only := registerPasskey(t, h, passkeyOnly, "")
	want(t, passkeyOnly.DELETE(t, "/v1/me/passkeys/"+only["id"].(string)), http.StatusConflict, "last_sign_in_method")
	_, spare := registerPasskey(t, h, passkeyOnly, "Spare")
	passkeyOnly.DELETE(t, "/v1/me/passkeys/"+only["id"].(string)).RequireStatus(t, http.StatusOK)
	want(t, passkeyOnly.DELETE(t, "/v1/me/passkeys/"+spare["id"].(string)), http.StatusConflict, "last_sign_in_method")

	// A staff account keeps a second factor.
	staff := h.Staff(t, authz.RoleSupport)
	setPassword(t, h, staff.ID, goodPassword)
	console := h.SignIn(t, staff)
	_, factor := registerPasskey(t, h, console, "")
	want(t, console.DELETE(t, "/v1/me/passkeys/"+factor["id"].(string)), http.StatusConflict, "second_factor_required")
	enrollTOTP(t, h, console)
	console.DELETE(t, "/v1/me/passkeys/"+factor["id"].(string)).RequireStatus(t, http.StatusOK)
	want(t, console.DELETE(t, "/v1/me/totp"), http.StatusConflict, "second_factor_required")
}

// A staff account whose only second factor is a passkey signs in with its
// password, but that session is no use in the console until the passkey has
// spoken.
func TestStaffWithAPasskeyOnly(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	staff := h.Staff(t, authz.RoleSupport)
	setPassword(t, h, staff.ID, goodPassword)
	device, _ := registerPasskey(t, h, h.SignIn(t, staff), "")

	client, in := signIn(t, h, staff.Email, goodPassword)
	if obj(t, in)["status"] != "ok" {
		t.Fatalf("a passkey added a second step to a password sign-in: %s", in.Body)
	}
	want(t, client.GET(t, "/v1/admin/users"), http.StatusForbidden, "mfa_required")
	// The password alone must not be able to add a factor of its holder's own.
	want(t, client.POST(t, "/v1/me/passkeys/register/options", nil), http.StatusForbidden, "mfa_required")
	want(t, client.POST(t, "/v1/me/totp/enroll", nil), http.StatusForbidden, "mfa_required")

	id, challenge, _ := loginOptions(t, client, "/v1/auth/passkeys/reauth/options")
	client.POST(t, "/v1/auth/passkeys/reauth/verify", map[string]any{"challenge_id": id, "credential": device.assert(t, challenge, 1)}).RequireStatus(t, http.StatusOK)
	client.GET(t, "/v1/admin/users").RequireStatus(t, http.StatusOK)

	// Signing in with the passkey passes the second factor in one step.
	direct, ok := passkeySignIn(t, h, device)
	ok.RequireStatus(t, http.StatusOK)
	direct.GET(t, "/v1/admin/users").RequireStatus(t, http.StatusOK)
}
