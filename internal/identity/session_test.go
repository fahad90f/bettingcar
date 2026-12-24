package identity_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func TestSessionOfAVisitor(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	visitor := h.NewClient()

	answer := visitor.GET(t, "/v1/session").RequireStatus(t, http.StatusOK)
	s := obj(t, answer)
	if s["authenticated"] != false || s["user"] != nil || s["is_staff"] != false || s["bidder_status"] != nil {
		t.Errorf("visitor session = %v", s)
	}
	if roles, permissions := s["roles"].([]any), s["permissions"].([]any); len(roles) != 0 || len(permissions) != 0 {
		t.Errorf("a visitor has roles %v and permissions %v", roles, permissions)
	}
	if !strings.Contains(answer.Header.Get("Cache-Control"), "no-store") {
		t.Errorf("Cache-Control = %q, want no-store", answer.Header.Get("Cache-Control"))
	}

	// The visitor's CSRF pair: a cookie the page cannot read and the token that
	// belongs to it.
	cookie := cookieOf(answer, "alder_csrf")
	if cookie == nil {
		t.Fatal("GET /v1/session set no alder_csrf cookie for a visitor")
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Secure || cookie.Domain != "" {
		t.Errorf("alder_csrf cookie = %+v, want HttpOnly, SameSite=Lax, Path=/, host-only", cookie)
	}
	token := s["csrf_token"].(string)
	if token != h.Deps.Auth.CSRF.Token(cookie.Value) || token == cookie.Value {
		t.Errorf("csrf_token %q does not belong to the cookie", token)
	}
	// Asked again, the same visitor keeps the pair.
	again := visitor.GET(t, "/v1/session")
	if cookieOf(again, "alder_csrf") != nil || obj(t, again)["csrf_token"] != token {
		t.Error("a second GET /v1/session replaced the visitor's pair")
	}
	// The issued pair is what a state-changing request needs.
	bad := visitor.POST(t, "/v1/auth/sign-in", map[string]any{"email": "nobody@test.alder.example", "password": "x"},
		testkit.WithHeader(authn.HeaderCSRFToken, token))
	want(t, bad, http.StatusUnauthorized, "invalid_credentials")
}

func TestVisitorsNeedTheCSRFPair(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	body := map[string]any{"email": uniqueEmail("csrf"), "password": goodPassword, "display_name": "Csrf"}

	for name, opts := range map[string][]testkit.RequestOption{
		"without the token":  {testkit.WithoutCSRF()},
		"with a wrong token": {testkit.WithHeader(authn.HeaderCSRFToken, strings.Repeat("A", 43))},
	} {
		for _, path := range []string{"/v1/auth/sign-up", "/v1/auth/sign-in", "/v1/auth/recovery/start", "/v1/dev/demo-login"} {
			answer := h.NewClient().POST(t, path, body, append(opts, testkit.NoContract())...)
			if answer.Status != http.StatusForbidden || answer.Code() != "csrf_invalid" {
				t.Errorf("POST %s %s: %d %s, want 403 csrf_invalid", path, name, answer.Status, answer.Code())
			}
		}
	}
	// A token read by one visitor is of no use with another visitor's cookie.
	first, second := h.NewClient(), h.NewClient()
	token := session(t, first)["csrf_token"].(string)
	session(t, second)
	want(t, second.POST(t, "/v1/auth/sign-up", body, testkit.WithHeader(authn.HeaderCSRFToken, token)), http.StatusForbidden, "csrf_invalid")
	if n := scalar[int](t, h, `SELECT count(*) FROM users WHERE email = $1`, body["email"]); n != 0 {
		t.Errorf("a refused sign-up created %d account(s)", n)
	}

	// A browser on another site cannot make the request at all, token or not.
	crossSite := h.NewClient().POST(t, "/v1/auth/sign-up", body,
		testkit.WithHeader("Sec-Fetch-Site", "cross-site"), testkit.WithHeader("Origin", "https://evil.example"))
	want(t, crossSite, http.StatusForbidden, "cross_origin_forbidden")
	// The web application's own origin is the one that may.
	own := h.NewClient().POST(t, "/v1/auth/sign-up", body,
		testkit.WithHeader("Sec-Fetch-Site", "same-site"), testkit.WithHeader("Origin", h.Config.PublicWebOrigin))
	own.RequireStatus(t, http.StatusCreated)
}

func TestSessionCSRFProtectsEveryStateChange(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)
	other := signUp(t, h)
	otherToken := session(t, other.Client)["csrf_token"].(string)
	visitorToken := session(t, h.NewClient())["csrf_token"].(string)

	cases := map[string]testkit.RequestOption{
		"no token":                testkit.WithoutCSRF(),
		"a wrong token":           testkit.WithHeader(authn.HeaderCSRFToken, strings.Repeat("B", 43)),
		"another session's token": testkit.WithHeader(authn.HeaderCSRFToken, otherToken),
		"a visitor's token":       testkit.WithHeader(authn.HeaderCSRFToken, visitorToken),
	}
	for name, opt := range cases {
		for _, request := range []struct{ method, path string }{
			{"PATCH", "/v1/me"}, {"POST", "/v1/auth/sign-out"}, {"POST", "/v1/me/sessions/revoke-others"},
			{"DELETE", "/v1/me/totp"}, {"PUT", "/v1/me/bidder-profile"},
		} {
			answer := m.Client.Do(t, request.method, request.path, map[string]any{"city": "Lahore"}, opt, testkit.NoContract())
			if answer.Status != http.StatusForbidden || answer.Code() != "csrf_invalid" {
				t.Errorf("%s %s with %s: %d %s, want 403 csrf_invalid", request.method, request.path, name, answer.Status, answer.Code())
			}
		}
	}
	// Nothing was changed and the session is still there.
	if s := session(t, m.Client); s["authenticated"] != true {
		t.Error("a refused sign-out ended the session")
	}
	crossSite := m.Client.PATCH(t, "/v1/me", map[string]any{"city": "Lahore"},
		testkit.WithHeader("Sec-Fetch-Site", "cross-site"), testkit.WithHeader("Origin", "https://evil.example"))
	want(t, crossSite, http.StatusForbidden, "cross_origin_forbidden")
	if city := scalar[*string](t, h, `SELECT city FROM users WHERE id = $1`, m.ID); city != nil {
		t.Errorf("a refused request changed the city to %q", *city)
	}
	// With the session's own token the same request works.
	m.Client.PATCH(t, "/v1/me", map[string]any{"city": "Lahore"}).RequireStatus(t, http.StatusOK)
}

func TestSessionOfAMemberAndOfStaff(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)

	bidder := h.ApprovedBidder(t)
	exec(t, h, `INSERT INTO notifications (user_id, type, title, body, dedupe_key) VALUES ($1, 'outbid', 'Outbid', 'You were outbid.', 'a'), ($1, 'outbid', 'Outbid', 'Again.', 'b')`, bidder.ID)
	exec(t, h, `UPDATE notifications SET read_at = now() WHERE user_id = $1 AND dedupe_key = 'b'`, bidder.ID)
	client := h.SignIn(t, bidder)
	s := session(t, client)
	user := s["user"].(map[string]any)
	if s["authenticated"] != true || user["id"] != bidder.ID.String() || user["email"] != bidder.Email || user["display_name"] != bidder.DisplayName {
		t.Errorf("session user = %v", s)
	}
	if s["bidder_status"] != "approved" || s["seller_status"] != nil || s["email_verified"] != true || s["phone_verified"] != true {
		t.Errorf("session standing = %v", s)
	}
	if s["unread_notifications"].(interface{ String() string }).String() != "1" {
		t.Errorf("unread_notifications = %v, want 1", s["unread_notifications"])
	}
	if len(s["permissions"].([]any)) != 0 || s["is_staff"] != false {
		t.Errorf("a member has permissions: %v", s["permissions"])
	}
	mfa := s["mfa"].(map[string]any)
	if mfa["required"] != false || mfa["enrolled"] != false || mfa["verified"] != false {
		t.Errorf("member mfa = %v", mfa)
	}

	seller := session(t, h.SignIn(t, h.VerifiedSeller(t)))
	if seller["seller_status"] != "verified" || seller["bidder_status"] != nil {
		t.Errorf("seller session = %v", seller)
	}

	// Staff: the permissions are exactly what the roles grant together.
	staff := h.Staff(t, authz.RoleReviewer, authz.RoleSupport)
	st := session(t, h.SignIn(t, staff))
	var got []string
	for _, p := range st["permissions"].([]any) {
		got = append(got, p.(string))
	}
	var wantPermissions []string
	for _, p := range authz.Permissions(staff.Roles) {
		wantPermissions = append(wantPermissions, string(p))
	}
	if joined(got) != joined(wantPermissions) || len(got) == 0 {
		t.Errorf("permissions = %v, want %v", got, wantPermissions)
	}
	if containsString(got, string(authz.ManageStaff)) || containsString(got, string(authz.ReleasePayouts)) {
		t.Errorf("a reviewer with support is told it may manage staff or release payouts: %v", got)
	}
	if joined(toStrings(st["roles"])) != "reviewer,support" || st["is_staff"] != true {
		t.Errorf("staff roles = %v", st["roles"])
	}
	// The fixture session has passed a second factor but the account has none
	// enrolled: required, not enrolled, verified.
	if mfa := st["mfa"].(map[string]any); mfa["required"] != true || mfa["enrolled"] != false || mfa["verified"] != true {
		t.Errorf("staff mfa = %v", mfa)
	}
}

func toStrings(v any) []string {
	var out []string
	for _, item := range v.([]any) {
		out = append(out, item.(string))
	}
	return out
}

func TestSessionCookieAttributes(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	email := uniqueEmail("cookie")
	created := h.NewClient().POST(t, "/v1/auth/sign-up", map[string]any{"email": email, "password": goodPassword, "display_name": "Cookie"})
	created.RequireStatus(t, http.StatusCreated)

	cookie := cookieOf(created, h.Config.SessionCookieName)
	if cookie == nil {
		t.Fatal("sign-up set no session cookie")
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Domain != "" || cookie.Secure {
		t.Errorf("session cookie = %+v, want HttpOnly, SameSite=Lax, Path=/, host-only, not Secure over plain HTTP", cookie)
	}
	if len(cookie.Value) != 43 || cookie.Expires.IsZero() {
		t.Errorf("session cookie value has %d characters and expires %v", len(cookie.Value), cookie.Expires)
	}
	// Only the hash of the token is stored.
	if n := scalar[int](t, h, `SELECT count(*) FROM sessions WHERE token_hash = sha256($1::bytea)`, []byte(cookie.Value)); n != 1 {
		t.Errorf("sessions with the SHA-256 of the cookie = %d, want 1", n)
	}
	if n := scalar[int](t, h, `SELECT count(*) FROM sessions WHERE token_hash = $1::bytea OR csrf_secret = $1::bytea`, []byte(cookie.Value)); n != 0 {
		t.Error("the session token itself is stored")
	}
	// The password is stored as an Argon2id hash with the configured cost.
	hash := scalar[string](t, h, `SELECT password_hash FROM users WHERE email = $1`, email)
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=256,t=1,p=1$") || strings.Contains(hash, goodPassword) {
		t.Errorf("password hash = %q", hash)
	}
	if strings.Contains(string(created.Body), cookie.Value) || strings.Contains(string(created.Body), goodPassword) {
		t.Error("the response body repeats the session token or the password")
	}

	// In a deployment with secure cookies every cookie of this domain is Secure
	// and carries the __Host- prefix.
	secure := testkit.NewApp(t, testkit.WithConfig(func(cfg *config.Config) {
		cfg.CookieSecure = true
		cfg.SessionCookieName = "__Host-alder_session"
	}))
	visitor := secure.NewClient().GET(t, "/v1/session")
	csrf := cookieOf(visitor, "__Host-alder_csrf")
	if csrf == nil || !csrf.Secure || !csrf.HttpOnly || csrf.SameSite != http.SameSiteLaxMode || csrf.Path != "/" {
		t.Fatalf("secure deployment CSRF cookie = %+v (headers %v)", csrf, visitor.Header["Set-Cookie"])
	}
	// The kit's client speaks plain HTTP and would not send a Secure cookie back,
	// so the sign-up is made with the pair given explicitly.
	signedUp := secure.NewClient().POST(t, "/v1/auth/sign-up",
		map[string]any{"email": uniqueEmail("secure"), "password": goodPassword, "display_name": "Secure"},
		testkit.WithHeader("Cookie", csrf.Name+"="+csrf.Value),
		testkit.WithHeader(authn.HeaderCSRFToken, obj(t, visitor)["csrf_token"].(string)))
	signedUp.RequireStatus(t, http.StatusCreated)
	sessionCookie := cookieOf(signedUp, "__Host-alder_session")
	if sessionCookie == nil || !sessionCookie.Secure || !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Path != "/" || sessionCookie.Domain != "" {
		t.Errorf("secure deployment session cookie = %+v", sessionCookie)
	}
}

func TestSignOutEndsTheSession(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)
	stolen := cookieOf(m.Client.GET(t, "/v1/session"), "none") // no cookie is set on a read
	if stolen != nil {
		t.Fatal("unexpected cookie")
	}
	token := scalar[[]byte](t, h, `SELECT token_hash FROM sessions WHERE user_id = $1`, m.ID)

	out := m.Client.POST(t, "/v1/auth/sign-out", nil).RequireStatus(t, http.StatusOK)
	cleared := cookieOf(out, h.Config.SessionCookieName)
	if cleared == nil || cleared.Value != "" || cleared.MaxAge >= 0 {
		t.Errorf("sign-out did not clear the cookie: %+v", cleared)
	}
	if reason := scalar[*string](t, h, `SELECT revoked_reason FROM sessions WHERE token_hash = $1`, token); reason == nil || *reason != "signed_out" {
		t.Errorf("the session was not revoked on the server: %v", reason)
	}
	if s := session(t, m.Client); s["authenticated"] != false {
		t.Error("still authenticated after signing out")
	}
	// Signed out already: there is no session to end.
	want(t, m.Client.POST(t, "/v1/auth/sign-out", nil), http.StatusUnauthorized, "unauthenticated")
}

func TestARevokedOrExpiredSessionIsRefused(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)

	tests := map[string]string{
		"revoked":          `UPDATE sessions SET revoked_at = now(), revoked_reason = 'test' WHERE user_id = $1`,
		"idle too long":    `UPDATE sessions SET idle_expires_at = now() - interval '1 second' WHERE user_id = $1`,
		"past its maximum": `UPDATE sessions SET absolute_expires_at = now() - interval '1 second' WHERE user_id = $1`,
		"suspended":        `UPDATE users SET status = 'suspended' WHERE id = $1`,
		"closed":           `UPDATE users SET status = 'closed' WHERE id = $1`,
	}
	for name, statement := range tests {
		t.Run(name, func(t *testing.T) {
			m := signUp(t, h)
			m.Client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK)
			exec(t, h, statement, m.ID)

			want(t, m.Client.GET(t, "/v1/me"), http.StatusUnauthorized, "unauthenticated")
			want(t, m.Client.GET(t, "/v1/me/sessions"), http.StatusUnauthorized, "unauthenticated")
			// The session endpoint treats the dead cookie as no cookie and clears it.
			answer := m.Client.GET(t, "/v1/session").RequireStatus(t, http.StatusOK)
			if obj(t, answer)["authenticated"] != false {
				t.Error("the session endpoint still reports a session")
			}
			if cleared := cookieOf(answer, h.Config.SessionCookieName); cleared == nil || cleared.MaxAge >= 0 {
				t.Errorf("the dead cookie was not cleared: %+v", cleared)
			}
			// A state change is refused as well, whatever token is sent.
			want(t, m.Client.PATCH(t, "/v1/me", map[string]any{"city": "Lahore"}), http.StatusUnauthorized, "unauthenticated")
		})
	}

	// A staff session is held to the staff limits by the roles the account has now.
	staff := h.Staff(t, authz.RoleSupport)
	client := h.SignIn(t, staff)
	client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK)
	exec(t, h, `UPDATE sessions SET last_seen_at = now() - interval '31 minutes' WHERE user_id = $1`, staff.ID)
	want(t, client.GET(t, "/v1/me"), http.StatusUnauthorized, "unauthenticated")
}

func TestSessionsListAndRevocation(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := signUp(t, h)
	second, answer := signIn(t, h, m.Email, m.Password)
	answer.RequireStatus(t, http.StatusOK)
	stranger := signUp(t, h)

	list := obj(t, m.Client.GET(t, "/v1/me/sessions").RequireStatus(t, http.StatusOK))
	items := list["items"].([]any)
	if len(items) != 2 || list["page"].(map[string]any)["total"].(interface{ String() string }).String() != "2" {
		t.Fatalf("sessions = %s", joinedJSON(items))
	}
	var currentID, otherID string
	for _, item := range items {
		s := item.(map[string]any)
		if s["auth_method"] != "password" || s["mfa_verified"] != false || s["device"] == "" || s["ip_address"] == nil {
			t.Errorf("session = %v", s)
		}
		if s["current"] == true {
			currentID = s["id"].(string)
		} else {
			otherID = s["id"].(string)
		}
	}
	if currentID == "" || otherID == "" {
		t.Fatalf("want one current and one other session, got %v", items)
	}
	strangerSession := scalar[string](t, h, `SELECT id::text FROM sessions WHERE user_id = $1`, stranger.ID)

	// Another account's session is not found, with or without fresh verification.
	want(t, m.Client.DELETE(t, "/v1/me/sessions/"+strangerSession), http.StatusNotFound, "not_found")
	if revoked := scalar[bool](t, h, `SELECT revoked_at IS NOT NULL FROM sessions WHERE id = $1`, strangerSession); revoked {
		t.Fatal("a member revoked another account's session")
	}
	want(t, m.Client.DELETE(t, "/v1/me/sessions/not-a-uuid"), http.StatusBadRequest, "validation_failed")

	// Ending another of one's own sessions needs a fresh verification.
	exec(t, h, `UPDATE sessions SET reauthenticated_at = now() - interval '11 minutes' WHERE user_id = $1`, m.ID)
	want(t, m.Client.DELETE(t, "/v1/me/sessions/"+otherID), http.StatusForbidden, "reauth_required")
	want(t, m.Client.POST(t, "/v1/me/sessions/revoke-others", nil), http.StatusForbidden, "reauth_required")
	// Without it, a stranger's id is not distinguishable from one's own.
	want(t, m.Client.DELETE(t, "/v1/me/sessions/"+strangerSession), http.StatusForbidden, "reauth_required")
	second.GET(t, "/v1/me").RequireStatus(t, http.StatusOK)

	m.Client.POST(t, "/v1/auth/reauth", map[string]any{"password": m.Password}).RequireStatus(t, http.StatusOK)
	m.Client.DELETE(t, "/v1/me/sessions/"+otherID).RequireStatus(t, http.StatusOK)
	want(t, second.GET(t, "/v1/me"), http.StatusUnauthorized, "unauthenticated")
	// Gone is gone.
	want(t, m.Client.DELETE(t, "/v1/me/sessions/"+otherID), http.StatusNotFound, "not_found")

	// "Everywhere except here".
	third, _ := signIn(t, h, m.Email, m.Password)
	fourth, _ := signIn(t, h, m.Email, m.Password)
	revoked := obj(t, m.Client.POST(t, "/v1/me/sessions/revoke-others", nil).RequireStatus(t, http.StatusOK))
	if revoked["revoked"].(interface{ String() string }).String() != "2" {
		t.Errorf("revoked = %v, want 2", revoked["revoked"])
	}
	want(t, third.GET(t, "/v1/me"), http.StatusUnauthorized, "unauthenticated")
	want(t, fourth.GET(t, "/v1/me"), http.StatusUnauthorized, "unauthenticated")
	m.Client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK)
	stranger.Client.GET(t, "/v1/me").RequireStatus(t, http.StatusOK)

	// Ending the current session needs no fresh verification: it is a sign-out.
	exec(t, h, `UPDATE sessions SET reauthenticated_at = NULL WHERE user_id = $1`, m.ID)
	current := scalar[string](t, h, `SELECT id::text FROM sessions WHERE user_id = $1 AND revoked_at IS NULL`, m.ID)
	m.Client.DELETE(t, "/v1/me/sessions/"+current).RequireStatus(t, http.StatusOK)
	want(t, m.Client.GET(t, "/v1/me"), http.StatusUnauthorized, "unauthenticated")

	// Paging.
	want(t, stranger.Client.GET(t, "/v1/me/sessions?page=0"), http.StatusBadRequest, "validation_failed")
	empty := obj(t, stranger.Client.GET(t, "/v1/me/sessions?page=3&page_size=1").RequireStatus(t, http.StatusOK))
	if len(empty["items"].([]any)) != 0 || empty["page"].(map[string]any)["total"].(interface{ String() string }).String() != "1" {
		t.Errorf("page beyond the end = %v", empty)
	}
}

func joinedJSON(items []any) string {
	var parts []string
	for _, item := range items {
		parts = append(parts, strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(toJSON(item), "\n", ""), "  ", "")))
	}
	return strings.Join(parts, "\n")
}
