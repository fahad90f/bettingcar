package authn

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// sessionRow is a session as stored.
type sessionRow struct {
	tokenHash, csrfSecret       []byte
	authMethod                  string
	mfaMethod                   *string
	mfaVerifiedAt, reauthAt     *time.Time
	ip                          *netip.Addr
	userAgent                   *string
	createdAt, lastSeenAt       time.Time
	idleExpiresAt, absExpiresAt time.Time
	revokedAt                   *time.Time
	revokedReason               *string
}

func readSession(t *testing.T, id uuid.UUID) sessionRow {
	t.Helper()
	var s sessionRow
	err := pool.QueryRow(context.Background(), `
		SELECT token_hash, csrf_secret, auth_method, mfa_method, mfa_verified_at, reauthenticated_at,
		       ip, user_agent, created_at, last_seen_at, idle_expires_at, absolute_expires_at, revoked_at, revoked_reason
		FROM sessions WHERE id = $1`, id).Scan(
		&s.tokenHash, &s.csrfSecret, &s.authMethod, &s.mfaMethod, &s.mfaVerifiedAt, &s.reauthAt,
		&s.ip, &s.userAgent, &s.createdAt, &s.lastSeenAt, &s.idleExpiresAt, &s.absExpiresAt, &s.revokedAt, &s.revokedReason)
	if err != nil {
		t.Fatalf("reading session: %v", err)
	}
	return s
}

func TestCreateStoresOnlyTheHashOfTheToken(t *testing.T) {
	userID := newUser(t, verifiedMember())
	token, session := signInWith(t, CreateParams{
		UserID: userID, Method: MethodPassword,
		IP: netip.MustParseAddr("203.0.113.7"), UserAgent: "Mozilla/5.0 (test)",
	})

	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != 32 {
		t.Fatalf("token %q is not 32 random bytes in base64url (%d bytes, %v)", token, len(raw), err)
	}
	row := readSession(t, session.ID)
	want := sha256.Sum256([]byte(token))
	if !bytes.Equal(row.tokenHash, want[:]) {
		t.Error("token_hash is not the SHA-256 of the token")
	}
	if bytes.Contains(row.tokenHash, []byte(token)) || bytes.Contains(row.csrfSecret, raw) {
		t.Error("the token itself is stored")
	}
	if len(row.csrfSecret) != 32 || session.CSRFToken != base64.RawURLEncoding.EncodeToString(row.csrfSecret) {
		t.Error("the CSRF token is not the base64url form of the stored secret")
	}
	if bytes.Equal(row.csrfSecret, raw) || session.CSRFToken == token {
		t.Error("the CSRF secret must be independent of the session token")
	}
	if session.UserID != userID || row.authMethod != MethodPassword || row.mfaMethod != nil || row.mfaVerifiedAt != nil {
		t.Errorf("session = %+v, row = %+v", session, row)
	}
	if row.ip == nil || row.ip.String() != "203.0.113.7" || row.userAgent == nil || *row.userAgent != "Mozilla/5.0 (test)" {
		t.Errorf("ip = %v, user agent = %v", row.ip, row.userAgent)
	}
	if row.reauthAt == nil || !row.reauthAt.Equal(row.createdAt) {
		t.Errorf("a new session should count as freshly authenticated: %v vs %v", row.reauthAt, row.createdAt)
	}

	other, _ := signIn(t, userID)
	if other == token {
		t.Error("two sessions received the same token")
	}
}

func TestCreateAppliesTheLifetimeForTheAccount(t *testing.T) {
	tests := []struct {
		name string
		user user
		want Timeouts
	}{
		{"member", verifiedMember(), Timeouts{Idle: 14 * 24 * time.Hour, Absolute: 30 * 24 * time.Hour}},
		{"staff", staff(authz.RoleSupport), Timeouts{Idle: 30 * time.Minute, Absolute: 12 * time.Hour}},
		{"admin", staff(authz.RoleAdmin), Timeouts{Idle: 30 * time.Minute, Absolute: 12 * time.Hour}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, session := signIn(t, newUser(t, tt.user))
			if got := session.IdleExpiresAt.Sub(session.CreatedAt); got != tt.want.Idle {
				t.Errorf("idle lifetime = %v, want %v", got, tt.want.Idle)
			}
			if got := session.AbsoluteExpiresAt.Sub(session.CreatedAt); got != tt.want.Absolute {
				t.Errorf("absolute lifetime = %v, want %v", got, tt.want.Absolute)
			}
			if time.Since(session.CreatedAt).Abs() > time.Minute {
				t.Errorf("created_at = %v is not the current time", session.CreatedAt)
			}
		})
	}
}

func TestCreateRecordsASecondFactorVerifiedAtSignIn(t *testing.T) {
	_, session := signInWith(t, CreateParams{UserID: newUser(t, staff(authz.RoleFinance)), Method: MethodPassword, MFAMethod: MFATOTP})
	row := readSession(t, session.ID)
	if row.mfaMethod == nil || *row.mfaMethod != MFATOTP || row.mfaVerifiedAt == nil {
		t.Errorf("mfa method = %v, verified at = %v", row.mfaMethod, row.mfaVerifiedAt)
	}
}

func TestCreateTruncatesALongUserAgent(t *testing.T) {
	// A multi-byte character sits across the limit; it must not be cut in half.
	agent := strings.Repeat("a", maxUserAgentLen-1) + "é" + strings.Repeat("b", 100)
	_, session := signInWith(t, CreateParams{UserID: newUser(t, verifiedMember()), Method: MethodPassword, UserAgent: agent})
	stored := *readSession(t, session.ID).userAgent
	if stored != strings.Repeat("a", maxUserAgentLen-1) {
		t.Errorf("stored user agent has %d bytes ending in %q", len(stored), stored[len(stored)-3:])
	}
}

func TestCreateRefusals(t *testing.T) {
	ctx := context.Background()
	store := testStore()
	active := newUser(t, verifiedMember())

	refusedBySchema := func(err error) bool { return pg.IsCheckViolation(err) }
	tests := []struct {
		name   string
		store  *SessionStore
		params CreateParams
		check  func(error) bool
	}{
		{"suspended account", store, CreateParams{UserID: newUser(t, user{status: StatusSuspended}), Method: MethodPassword},
			func(err error) bool { return errors.Is(err, ErrAccountNotActive) }},
		{"closed account", store, CreateParams{UserID: newUser(t, user{status: StatusClosed}), Method: MethodPassword},
			func(err error) bool { return errors.Is(err, ErrAccountNotActive) }},
		{"account that does not exist", store, CreateParams{UserID: uuid.New(), Method: MethodPassword},
			func(err error) bool { return errors.Is(err, ErrAccountNotActive) }},
		{"unknown method", store, CreateParams{UserID: active, Method: "magic"}, refusedBySchema},
		{"no method", store, CreateParams{UserID: active}, refusedBySchema},
		{"unknown second factor", store, CreateParams{UserID: active, Method: MethodPassword, MFAMethod: "sms"}, refusedBySchema},
		{"demo sign-in outside demo mode", NewSessionStore(StoreOptions{}), CreateParams{UserID: active, Method: MethodDemo},
			func(err error) bool { return errors.Is(err, ErrDemoDisabled) }},
		{"demo second factor outside demo mode", NewSessionStore(StoreOptions{}), CreateParams{UserID: active, Method: MethodPassword, MFAMethod: MFADemo},
			func(err error) bool { return errors.Is(err, ErrDemoDisabled) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token, _, err := tt.store.Create(ctx, pool, tt.params)
			if err == nil || !tt.check(err) || token != "" {
				t.Errorf("Create = %q, %v", token, err)
			}
		})
	}
}

func TestCreateInsideATransaction(t *testing.T) {
	ctx := context.Background()
	store := testStore()
	userID := newUser(t, verifiedMember())
	rollback := errors.New("sign-in aborted")

	var token string
	err := pg.InTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		if token, _, err = store.Create(ctx, tx, CreateParams{UserID: userID, Method: MethodPassword}); err != nil {
			return err
		}
		if _, err := store.Lookup(ctx, tx, token); err != nil {
			t.Errorf("the session is not visible inside its own transaction: %v", err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if _, err := store.Lookup(ctx, pool, token); !errors.Is(err, ErrNoSession) {
		t.Errorf("a session created in a rolled-back sign-in is usable: %v", err)
	}
}

func TestSessionsExpire(t *testing.T) {
	a := newApp(t)
	tests := []struct {
		name   string
		expire string
	}{
		{"idle expiry passed", `UPDATE sessions SET idle_expires_at = now() - interval '1 second' WHERE id = $1`},
		{"absolute expiry passed", `UPDATE sessions SET absolute_expires_at = now() - interval '1 second' WHERE id = $1`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token, session := signIn(t, newUser(t, verifiedMember()))
			a.want(a.get("/user", token), 200, "")
			exec(t, tt.expire, session.ID)
			a.want(a.get("/user", token), http.StatusUnauthorized, "unauthenticated")
			if r := a.get("/whoami", token); r.body["authenticated"] != false {
				t.Errorf("an expired session still authenticates: %v", r.body)
			}
		})
	}
}

func TestMemberSessionLastsTwoWeeksIdle(t *testing.T) {
	a := newApp(t)
	token, session := signIn(t, newUser(t, verifiedMember()))
	// Thirteen days without a request: still signed in. (The expiry columns are
	// untouched; only the clock position relative to them is simulated.)
	exec(t, `UPDATE sessions SET created_at = created_at - interval '13 days', last_seen_at = last_seen_at - interval '13 days',
	                              idle_expires_at = idle_expires_at - interval '13 days',
	                              absolute_expires_at = absolute_expires_at - interval '13 days' WHERE id = $1`, session.ID)
	a.want(a.get("/user", token), 200, "")
}

func TestStaffLimitsApplyToTheRolesHeldNow(t *testing.T) {
	a := newApp(t)

	// A member signs in and is later made staff: the old session keeps its long
	// stored expiry, but must be held to the staff limits from then on.
	userID := newUser(t, verifiedMember())
	token, session := signIn(t, userID)
	grant(t, userID, authz.RoleSupport)
	a.want(a.get("/user", token), 200, "")

	exec(t, `UPDATE sessions SET last_seen_at = now() - interval '31 minutes' WHERE id = $1`, session.ID)
	a.want(a.get("/user", token), http.StatusUnauthorized, "unauthenticated")

	exec(t, `UPDATE sessions SET last_seen_at = now() - interval '29 minutes' WHERE id = $1`, session.ID)
	a.want(a.get("/user", token), 200, "")

	exec(t, `UPDATE sessions SET created_at = now() - interval '12 hours 1 minute', last_seen_at = now() WHERE id = $1`, session.ID)
	a.want(a.get("/user", token), http.StatusUnauthorized, "unauthenticated")

	// The same idle gap is fine for a member.
	memberToken, memberSession := signIn(t, newUser(t, verifiedMember()))
	exec(t, `UPDATE sessions SET last_seen_at = now() - interval '31 minutes' WHERE id = $1`, memberSession.ID)
	a.want(a.get("/user", memberToken), 200, "")
}

func TestStaffSessionExpiresAfterThirtyMinutesIdle(t *testing.T) {
	a := newApp(t)
	token, session := signInWith(t, CreateParams{UserID: newUser(t, staff(authz.RoleFinance)), Method: MethodPassword, MFAMethod: MFATOTP})
	a.want(a.get("/staff/payouts", token), 200, "")

	// Thirty-one minutes pass without a request.
	exec(t, `UPDATE sessions SET last_seen_at = last_seen_at - interval '31 minutes',
	                              idle_expires_at = idle_expires_at - interval '31 minutes' WHERE id = $1`, session.ID)
	a.want(a.get("/staff/payouts", token), http.StatusUnauthorized, "unauthenticated")
}

func TestRevocation(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()
	store := a.auth.Sessions

	userID := newUser(t, verifiedMember())
	laptop, laptopSession := signIn(t, userID)
	phone, phoneSession := signIn(t, userID)
	tablet, _ := signIn(t, userID)
	stranger, _ := signIn(t, newUser(t, verifiedMember()))

	if err := store.Revoke(ctx, pool, phoneSession.ID, "signed out"); err != nil {
		t.Fatal(err)
	}
	a.want(a.get("/user", phone), http.StatusUnauthorized, "unauthenticated")
	a.want(a.get("/user", laptop), 200, "")
	row := readSession(t, phoneSession.ID)
	if row.revokedAt == nil || row.revokedReason == nil || *row.revokedReason != "signed out" {
		t.Errorf("revocation not recorded: %+v", row)
	}
	// Revoking again changes nothing, including the recorded reason.
	if err := store.Revoke(ctx, pool, phoneSession.ID, "again"); err != nil {
		t.Errorf("second Revoke: %v", err)
	}
	if again := readSession(t, phoneSession.ID); *again.revokedReason != "signed out" || !again.revokedAt.Equal(*row.revokedAt) {
		t.Error("revoking a revoked session overwrote the record")
	}

	// A password change keeps the session that made it and ends the others.
	n, err := store.RevokeAllForUser(ctx, pool, userID, laptopSession.ID, "password changed")
	if err != nil || n != 1 {
		t.Fatalf("RevokeAllForUser = %d, %v; want 1 (the tablet; the phone was already revoked)", n, err)
	}
	a.want(a.get("/user", laptop), 200, "")
	a.want(a.get("/user", tablet), http.StatusUnauthorized, "unauthenticated")
	a.want(a.get("/user", stranger), 200, "")

	// Suspension ends every session.
	if n, err := store.RevokeAllForUser(ctx, pool, userID, uuid.Nil, "account suspended"); err != nil || n != 1 {
		t.Fatalf("RevokeAllForUser(all) = %d, %v; want 1", n, err)
	}
	a.want(a.get("/user", laptop), http.StatusUnauthorized, "unauthenticated")
	a.want(a.get("/user", stranger), 200, "")
}

func TestInactiveAccountsHaveNoSessions(t *testing.T) {
	a := newApp(t)
	for _, status := range []string{StatusSuspended, StatusClosed} {
		t.Run(status, func(t *testing.T) {
			userID := newUser(t, verifiedMember())
			token, _ := signIn(t, userID)
			a.want(a.get("/user", token), 200, "")

			exec(t, `UPDATE users SET status = $2 WHERE id = $1`, userID, status)
			a.want(a.get("/user", token), http.StatusUnauthorized, "unauthenticated")
			if r := a.get("/whoami", token); r.body["authenticated"] != false {
				t.Errorf("a %s account still authenticates", status)
			}
		})
	}
}

func TestTouchWritesAtMostOnceAMinute(t *testing.T) {
	a := newApp(t)
	token, session := signIn(t, newUser(t, verifiedMember()))

	// Requests right after sign-in do not write.
	a.get("/user", token)
	if row := readSession(t, session.ID); !row.lastSeenAt.Equal(session.CreatedAt) {
		t.Errorf("last_seen_at moved within the first minute: %v -> %v", session.CreatedAt, row.lastSeenAt)
	}

	// Ten days later the next request records the activity and extends the session.
	exec(t, `UPDATE sessions SET last_seen_at = now() - interval '10 days', idle_expires_at = now() + interval '4 days' WHERE id = $1`, session.ID)
	before := time.Now()
	a.get("/user", token)
	touched := readSession(t, session.ID)
	if touched.lastSeenAt.Before(before.Add(-time.Minute)) {
		t.Fatalf("last_seen_at = %v was not updated", touched.lastSeenAt)
	}
	if got := touched.idleExpiresAt.Sub(touched.lastSeenAt); got != MemberTimeouts.Idle {
		t.Errorf("idle expiry is %v after the activity, want %v", got, MemberTimeouts.Idle)
	}

	// And the request after that, seconds later, writes nothing.
	a.get("/user", token)
	if again := readSession(t, session.ID); !again.lastSeenAt.Equal(touched.lastSeenAt) || !again.idleExpiresAt.Equal(touched.idleExpiresAt) {
		t.Error("the session was written again within a minute")
	}
}

func TestTouchNeverExtendsPastTheAbsoluteExpiry(t *testing.T) {
	ctx := context.Background()
	store := testStore()

	_, session := signIn(t, newUser(t, verifiedMember()))
	exec(t, `UPDATE sessions SET last_seen_at = now() - interval '2 minutes', absolute_expires_at = now() + interval '3 days' WHERE id = $1`, session.ID)
	if err := store.Touch(ctx, pool, session.ID); err != nil {
		t.Fatal(err)
	}
	if row := readSession(t, session.ID); !row.idleExpiresAt.Equal(row.absExpiresAt) {
		t.Errorf("idle expiry %v, absolute expiry %v: activity must not outlive the absolute limit", row.idleExpiresAt, row.absExpiresAt)
	}

	// Staff activity buys thirty minutes, not two weeks.
	_, staffSession := signIn(t, newUser(t, staff(authz.RoleSupport)))
	exec(t, `UPDATE sessions SET last_seen_at = now() - interval '2 minutes' WHERE id = $1`, staffSession.ID)
	if err := store.Touch(ctx, pool, staffSession.ID); err != nil {
		t.Fatal(err)
	}
	if row := readSession(t, staffSession.ID); row.idleExpiresAt.Sub(row.lastSeenAt) != StaffTimeouts.Idle {
		t.Errorf("staff idle expiry is %v after activity, want %v", row.idleExpiresAt.Sub(row.lastSeenAt), StaffTimeouts.Idle)
	}

	// A revoked session is not revived.
	if err := store.Revoke(ctx, pool, session.ID, "signed out"); err != nil {
		t.Fatal(err)
	}
	exec(t, `UPDATE sessions SET last_seen_at = now() - interval '2 minutes' WHERE id = $1`, session.ID)
	before := readSession(t, session.ID)
	if err := store.Touch(ctx, pool, session.ID); err != nil {
		t.Fatal(err)
	}
	if after := readSession(t, session.ID); !after.lastSeenAt.Equal(before.lastSeenAt) {
		t.Error("Touch updated a revoked session")
	}
}

func TestRotate(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()
	store := a.auth.Sessions

	userID := newUser(t, verifiedMember())
	oldToken, session := signIn(t, userID)

	newToken, rotated, err := store.Rotate(ctx, pool, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if newToken == oldToken || rotated.CSRFToken == session.CSRFToken {
		t.Error("the token and the CSRF token must both change")
	}
	if rotated.ID != session.ID || rotated.UserID != userID || !rotated.AbsoluteExpiresAt.Equal(session.AbsoluteExpiresAt) || !rotated.CreatedAt.Equal(session.CreatedAt) {
		t.Errorf("rotated session = %+v, want the same session with its original lifetime", rotated)
	}

	a.want(a.get("/user", oldToken), http.StatusUnauthorized, "unauthenticated")
	r := a.get("/whoami", newToken)
	if r.body["session_id"] != session.ID.String() || r.body["csrf_token"] != rotated.CSRFToken {
		t.Errorf("after rotation: %v", r.body)
	}
	// The old CSRF token no longer works with the new session token.
	a.want(a.request("POST", "/user", newToken, session.CSRFToken), http.StatusForbidden, "csrf_invalid")
	a.want(a.request("POST", "/user", newToken, rotated.CSRFToken), 200, "")
}

func TestOperationsOnSessionsThatAreGone(t *testing.T) {
	ctx := context.Background()
	store := testStore()

	_, revoked := signIn(t, newUser(t, verifiedMember()))
	if err := store.Revoke(ctx, pool, revoked.ID, "signed out"); err != nil {
		t.Fatal(err)
	}
	_, expired := signIn(t, newUser(t, verifiedMember()))
	exec(t, `UPDATE sessions SET idle_expires_at = now() - interval '1 second' WHERE id = $1`, expired.ID)

	for name, id := range map[string]uuid.UUID{"revoked": revoked.ID, "unknown": uuid.New()} {
		if err := store.MarkMFA(ctx, pool, id, MFATOTP); !errors.Is(err, ErrNoSession) {
			t.Errorf("MarkMFA on a %s session: %v, want ErrNoSession", name, err)
		}
		if err := store.MarkReauthenticated(ctx, pool, id); !errors.Is(err, ErrNoSession) {
			t.Errorf("MarkReauthenticated on a %s session: %v, want ErrNoSession", name, err)
		}
		if _, _, err := store.Rotate(ctx, pool, id); !errors.Is(err, ErrNoSession) {
			t.Errorf("Rotate on a %s session: %v, want ErrNoSession", name, err)
		}
		if err := store.Revoke(ctx, pool, id, "again"); err != nil {
			t.Errorf("Revoke on a %s session: %v, want no error", name, err)
		}
	}
	if _, _, err := store.Rotate(ctx, pool, expired.ID); !errors.Is(err, ErrNoSession) {
		t.Errorf("Rotate on an expired session: %v, want ErrNoSession", err)
	}
	if err := NewSessionStore(StoreOptions{}).MarkMFA(ctx, pool, revoked.ID, MFADemo); !errors.Is(err, ErrDemoDisabled) {
		t.Errorf("MarkMFA(demo) outside demo mode: %v, want ErrDemoDisabled", err)
	}
	if err := store.MarkMFA(ctx, pool, expired.ID, "sms"); !pg.IsCheckViolation(err) {
		t.Errorf("MarkMFA with an unknown method: %v, want the schema to refuse it", err)
	}
}

func TestDemoSessionsWorkOnlyInDemoMode(t *testing.T) {
	ctx := context.Background()
	userID := newUser(t, verifiedMember())
	token, _ := signInWith(t, CreateParams{UserID: userID, Method: MethodDemo, MFAMethod: MFADemo})

	if p, err := NewSessionStore(StoreOptions{DemoAllowed: true}).Lookup(ctx, pool, token); err != nil || p.AuthMethod != MethodDemo {
		t.Errorf("demo mode: %+v, %v", p, err)
	}
	// The same row in a database opened by a process without demo mode.
	if _, err := NewSessionStore(StoreOptions{}).Lookup(ctx, pool, token); !errors.Is(err, ErrNoSession) {
		t.Errorf("outside demo mode a demo session was honoured: %v", err)
	}
	// Ordinary sessions are unaffected.
	ordinary, _ := signIn(t, userID)
	if _, err := NewSessionStore(StoreOptions{}).Lookup(ctx, pool, ordinary); err != nil {
		t.Errorf("an ordinary session outside demo mode: %v", err)
	}
}

func TestLookupReturnsDatabaseTime(t *testing.T) {
	ctx := context.Background()
	token, session := signIn(t, newUser(t, verifiedMember()))
	p, err := testStore().Lookup(ctx, pool, token)
	if err != nil {
		t.Fatal(err)
	}
	if p.AsOf.Before(session.CreatedAt) || time.Since(p.AsOf).Abs() > time.Minute {
		t.Errorf("AsOf = %v, session created %v", p.AsOf, session.CreatedAt)
	}
	if !p.FreshWithin(time.Minute) || p.FreshWithin(-time.Second) {
		t.Error("FreshWithin disagrees with a session created a moment ago")
	}
	if p.MFAVerified() || p.Can(authz.ViewUsers) || p.IsStaff {
		t.Errorf("a new member session has privileges: %+v", p)
	}
}
