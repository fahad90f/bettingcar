package authn

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

// How a session was established, as stored in sessions.auth_method.
const (
	MethodPassword = "password"
	MethodPasskey  = "passkey"
	MethodRecovery = "recovery"
	MethodDemo     = "demo"
)

// Second factors, as stored in sessions.mfa_method.
const (
	MFATOTP         = "totp"
	MFAPasskey      = "passkey"
	MFARecoveryCode = "recovery_code"
	MFADemo         = "demo"
)

// Timeouts are the lifetime limits of a session.
type Timeouts struct {
	Idle     time.Duration // how long a session lasts without activity
	Absolute time.Duration // how long it lasts at most, whatever the activity
}

// Session lifetimes. Staff sessions are short because of what they can do.
var (
	MemberTimeouts = Timeouts{Idle: 14 * 24 * time.Hour, Absolute: 30 * 24 * time.Hour}
	StaffTimeouts  = Timeouts{Idle: 30 * time.Minute, Absolute: 12 * time.Hour}
)

const (
	tokenBytes      = 32
	csrfSecretBytes = 32
	maxUserAgentLen = 512

	// touchInterval bounds how often activity is written back: at most one UPDATE a
	// minute per session, however many requests it makes.
	touchInterval = time.Minute
)

var (
	// ErrNoSession means there is no live session: the token is unknown, or the
	// session is revoked or expired, or the account is not active.
	ErrNoSession = errors.New("authn: no valid session")
	// ErrAccountNotActive means a session cannot be created for the account.
	ErrAccountNotActive = errors.New("authn: account does not exist or is not active")
	// ErrDemoDisabled means a demo session was requested outside demo mode.
	ErrDemoDisabled = errors.New("authn: demo sessions are disabled")
)

// CreateParams describes a new session.
type CreateParams struct {
	UserID uuid.UUID
	// Method is how the user authenticated: one of the Method constants.
	Method string
	// IP and UserAgent are recorded so the user can recognise their sessions.
	IP        netip.Addr
	UserAgent string
	// MFAMethod is the second factor already verified during sign-in, or empty.
	MFAMethod string
}

// Session is a session as returned to the code that created or rotated it.
type Session struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	CSRFToken string
	CreatedAt time.Time
	// IdleExpiresAt moves forward with activity, up to AbsoluteExpiresAt.
	IdleExpiresAt     time.Time
	AbsoluteExpiresAt time.Time
}

// StoreOptions configures a SessionStore.
type StoreOptions struct {
	// DemoAllowed permits sessions established by the demo sign-in. Set it from
	// config.DemoEnabled; when false, demo sessions can be neither created nor used.
	DemoAllowed bool
}

// SessionStore reads and writes the sessions table. Its methods take the
// connection or transaction to use, so a session can be created in the same
// transaction as the sign-in that causes it.
type SessionStore struct {
	demoAllowed bool
}

// NewSessionStore returns a store.
func NewSessionStore(opts StoreOptions) *SessionStore {
	return &SessionStore{demoAllowed: opts.DemoAllowed}
}

// Create starts a session for an active account and returns the token to put in
// the cookie. The token is not stored and cannot be recovered later.
//
// The session counts as freshly authenticated, except when it was established
// through account recovery: no credential was presented, so sensitive changes wait
// until one is (see MarkReauthenticated).
func (s *SessionStore) Create(ctx context.Context, q pg.DBTX, p CreateParams) (token string, session Session, err error) {
	if (p.Method == MethodDemo || p.MFAMethod == MFADemo) && !s.demoAllowed {
		return "", Session{}, ErrDemoDisabled
	}
	token, tokenHash := secrets.NewToken(tokenBytes)
	csrfSecret := newCSRFSecret()

	session = Session{UserID: p.UserID, CSRFToken: csrfToken(csrfSecret)}
	err = q.QueryRow(ctx, `
		INSERT INTO sessions (user_id, token_hash, csrf_secret, auth_method, mfa_method, mfa_verified_at,
		                      reauthenticated_at, ip, user_agent, idle_expires_at, absolute_expires_at)
		SELECT u.id, $2::bytea, $3::bytea, $4::text, $5::text,
		       CASE WHEN $5::text IS NOT NULL THEN now() END,
		       CASE WHEN $6::boolean THEN now() END,
		       $7::inet, $8::text,
		       now() + CASE WHEN staff.yes THEN $9::interval ELSE $11::interval END,
		       now() + CASE WHEN staff.yes THEN $10::interval ELSE $12::interval END
		FROM users u,
		     LATERAL (SELECT EXISTS (SELECT 1 FROM staff_roles r WHERE r.user_id = u.id) AS yes) staff
		WHERE u.id = $1 AND u.status = 'active'
		RETURNING id, created_at, idle_expires_at, absolute_expires_at`,
		p.UserID, tokenHash, csrfSecret, p.Method, nullable(p.MFAMethod),
		p.Method != MethodRecovery,
		nullableAddr(p.IP), nullable(truncate(p.UserAgent, maxUserAgentLen)),
		StaffTimeouts.Idle, StaffTimeouts.Absolute, MemberTimeouts.Idle, MemberTimeouts.Absolute,
	).Scan(&session.ID, &session.CreatedAt, &session.IdleExpiresAt, &session.AbsoluteExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", Session{}, ErrAccountNotActive
	}
	if err != nil {
		return "", Session{}, fmt.Errorf("authn: creating session: %w", err)
	}
	return token, session, nil
}

// Lookup returns the principal for a session token. Every reason a session may not
// be used (unknown token, revoked, expired, account suspended or closed) gives
// ErrNoSession, so callers cannot tell them apart and neither can an attacker.
func (s *SessionStore) Lookup(ctx context.Context, q pg.DBTX, token string) (Principal, error) {
	var (
		p          Principal
		csrfSecret []byte
	)
	// A staff account is held to the staff limits from the roles it has now, even
	// if the session was created before the role was granted.
	err := q.QueryRow(ctx, `
		SELECT s.id, s.user_id, s.csrf_secret, s.auth_method, s.mfa_verified_at, s.reauthenticated_at,
		       s.last_seen_at, now(),
		       u.email::text, u.display_name, u.status,
		       u.email_verified_at IS NOT NULL, u.phone_verified_at IS NOT NULL,
		       staff.roles
		FROM sessions s
		JOIN users u ON u.id = s.user_id,
		     LATERAL (SELECT coalesce(array_agg(r.role ORDER BY r.role), '{}')::text[] AS roles
		              FROM staff_roles r WHERE r.user_id = s.user_id) staff
		WHERE s.token_hash = $1
		  AND s.revoked_at IS NULL
		  AND s.idle_expires_at > now()
		  AND s.absolute_expires_at > now()
		  AND u.status = 'active'
		  AND ($2::boolean OR s.auth_method <> 'demo')
		  AND (cardinality(staff.roles) = 0
		       OR (s.last_seen_at > now() - $3::interval AND s.created_at > now() - $4::interval))`,
		secrets.HashToken(token), s.demoAllowed, StaffTimeouts.Idle, StaffTimeouts.Absolute,
	).Scan(&p.SessionID, &p.UserID, &csrfSecret, &p.AuthMethod, &p.MFAVerifiedAt, &p.ReauthenticatedAt,
		&p.lastSeenAt, &p.AsOf,
		&p.Email, &p.DisplayName, &p.UserStatus,
		&p.EmailVerified, &p.PhoneVerified,
		&p.Roles)
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, ErrNoSession
	}
	if err != nil {
		return Principal{}, fmt.Errorf("authn: looking up session: %w", err)
	}
	p.IsStaff = len(p.Roles) > 0
	p.CSRFToken = csrfToken(csrfSecret)
	return p, nil
}

// Touch records activity on a session and pushes its idle expiry forward, never
// past the absolute expiry. It writes at most once a minute per session; calls in
// between do nothing.
func (s *SessionStore) Touch(ctx context.Context, q pg.DBTX, sessionID uuid.UUID) error {
	_, err := q.Exec(ctx, `
		UPDATE sessions s
		SET last_seen_at = now(),
		    idle_expires_at = LEAST(s.absolute_expires_at, now() + CASE
		        WHEN EXISTS (SELECT 1 FROM staff_roles r WHERE r.user_id = s.user_id) THEN $2::interval
		        ELSE $3::interval END)
		WHERE s.id = $1 AND s.revoked_at IS NULL AND s.last_seen_at <= now() - $4::interval`,
		sessionID, StaffTimeouts.Idle, MemberTimeouts.Idle, touchInterval)
	if err != nil {
		return fmt.Errorf("authn: touching session: %w", err)
	}
	return nil
}

// Rotate gives a live session a new token and a new CSRF secret, invalidating the
// old ones. Call it whenever the session gains privileges (after a second factor,
// after re-authentication) so that a token captured earlier is worthless, then send
// the new token in the cookie.
func (s *SessionStore) Rotate(ctx context.Context, q pg.DBTX, sessionID uuid.UUID) (token string, session Session, err error) {
	token, tokenHash := secrets.NewToken(tokenBytes)
	csrfSecret := newCSRFSecret()

	session = Session{ID: sessionID, CSRFToken: csrfToken(csrfSecret)}
	err = q.QueryRow(ctx, `
		UPDATE sessions SET token_hash = $2, csrf_secret = $3
		WHERE id = $1 AND revoked_at IS NULL AND idle_expires_at > now() AND absolute_expires_at > now()
		RETURNING user_id, created_at, idle_expires_at, absolute_expires_at`,
		sessionID, tokenHash, csrfSecret,
	).Scan(&session.UserID, &session.CreatedAt, &session.IdleExpiresAt, &session.AbsoluteExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", Session{}, ErrNoSession
	}
	if err != nil {
		return "", Session{}, fmt.Errorf("authn: rotating session: %w", err)
	}
	return token, session, nil
}

// MarkMFA records that a second factor was verified in the session. Verifying a
// factor is also a fresh proof of identity.
func (s *SessionStore) MarkMFA(ctx context.Context, q pg.DBTX, sessionID uuid.UUID, method string) error {
	if method == MFADemo && !s.demoAllowed {
		return ErrDemoDisabled
	}
	return s.updateLive(ctx, q, "recording the second factor", `
		UPDATE sessions SET mfa_method = $2, mfa_verified_at = now(), reauthenticated_at = now()
		WHERE id = $1 AND revoked_at IS NULL`, sessionID, method)
}

// MarkReauthenticated records that the user has just proved who they are again,
// which RequireFreshAuth asks for before sensitive changes.
func (s *SessionStore) MarkReauthenticated(ctx context.Context, q pg.DBTX, sessionID uuid.UUID) error {
	return s.updateLive(ctx, q, "recording re-authentication", `
		UPDATE sessions SET reauthenticated_at = now() WHERE id = $1 AND revoked_at IS NULL`, sessionID)
}

// updateLive runs an UPDATE that must affect the one live session it names.
func (s *SessionStore) updateLive(ctx context.Context, q pg.DBTX, doing, sql string, args ...any) error {
	tag, err := q.Exec(ctx, sql, args...)
	if err != nil {
		return fmt.Errorf("authn: %s: %w", doing, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNoSession
	}
	return nil
}

// Revoke ends a session. Revoking a session that has already ended is not an error.
func (s *SessionStore) Revoke(ctx context.Context, q pg.DBTX, sessionID uuid.UUID, reason string) error {
	_, err := q.Exec(ctx, `
		UPDATE sessions SET revoked_at = now(), revoked_reason = $2
		WHERE id = $1 AND revoked_at IS NULL`, sessionID, reason)
	if err != nil {
		return fmt.Errorf("authn: revoking session: %w", err)
	}
	return nil
}

// RevokeAllForUser ends every session of a user except one, and returns how many
// were ended. Pass the current session as except after a password change, or
// uuid.Nil to end them all (suspension, account closure, "sign out everywhere").
func (s *SessionStore) RevokeAllForUser(ctx context.Context, q pg.DBTX, userID, except uuid.UUID, reason string) (int64, error) {
	tag, err := q.Exec(ctx, `
		UPDATE sessions SET revoked_at = now(), revoked_reason = $3
		WHERE user_id = $1 AND id <> $2 AND revoked_at IS NULL`, userID, except, reason)
	if err != nil {
		return 0, fmt.Errorf("authn: revoking sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}

func newCSRFSecret() []byte {
	secret := make([]byte, csrfSecretBytes)
	rand.Read(secret) // never fails; see crypto/rand
	return secret
}

// csrfToken is the form of the CSRF secret that clients send back.
func csrfToken(secret []byte) string {
	return base64.RawURLEncoding.EncodeToString(secret)
}

// nullable maps "" to NULL.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// nullableAddr maps the zero address to NULL.
func nullableAddr(addr netip.Addr) *netip.Addr {
	if !addr.IsValid() {
		return nil
	}
	return &addr
}

// truncate cuts s to at most n bytes without splitting a character.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !isRuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }
