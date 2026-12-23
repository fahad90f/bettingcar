package identity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// Account statuses, as stored in users.status.
const (
	statusActive    = authn.StatusActive
	statusSuspended = authn.StatusSuspended
	statusClosed    = authn.StatusClosed
)

// Reasons recorded on a revoked session.
const (
	revokedSignedOut    = "signed_out"
	revokedReplaced     = "replaced_by_new_sign_in"
	revokedByUser       = "revoked_by_user"
	revokedPassword     = "password_changed"
	revokedRecovery     = "password_recovery"
	revokedSuspended    = "account_suspended"
	revokedDemoReplaced = "replaced_by_demo_sign_in"
)

// issuedSession is a session token on its way to the browser. The cookie is
// written only after the transaction that made or rotated the session commits.
type issuedSession struct {
	token   string
	session authn.Session
}

// startSession creates a session for the account in tx. One browser holds one
// session: the session the request arrived with, if any, ends.
func (m *Module) startSession(ctx context.Context, tx pgx.Tx, r *http.Request, userID uuid.UUID, method, mfaMethod string) (issuedSession, error) {
	if previous, ok := authn.PrincipalFrom(ctx); ok {
		if err := m.deps.Auth.Sessions.Revoke(ctx, tx, previous.SessionID, revokedReplaced); err != nil {
			return issuedSession{}, err
		}
	}
	rm := metaOf(r)
	token, session, err := m.deps.Auth.Sessions.Create(ctx, tx, authn.CreateParams{
		UserID: userID, Method: method, IP: rm.ip, UserAgent: rm.userAgent, MFAMethod: mfaMethod,
	})
	if errors.Is(err, authn.ErrAccountNotActive) {
		// The account was suspended or closed while the request was being handled.
		return issuedSession{}, apperr.Unauthenticated()
	}
	if err != nil {
		return issuedSession{}, err
	}
	return issuedSession{token: token, session: session}, nil
}

// rotateSession gives the session a new token and CSRF secret in tx. It is called
// whenever the session has gained something, so that a token captured earlier is
// worth nothing afterwards.
func (m *Module) rotateSession(ctx context.Context, tx pgx.Tx, sessionID uuid.UUID) (issuedSession, error) {
	token, session, err := m.deps.Auth.Sessions.Rotate(ctx, tx, sessionID)
	if errors.Is(err, authn.ErrNoSession) {
		// The session ended while the request was being handled.
		return issuedSession{}, apperr.Unauthenticated()
	}
	if err != nil {
		return issuedSession{}, err
	}
	return issuedSession{token: token, session: session}, nil
}

func (m *Module) setSessionCookie(w http.ResponseWriter, issued issuedSession) {
	m.deps.Auth.Cookies.Set(w, issued.token, issued.session.AbsoluteExpiresAt)
}

// The cookie of a sign-in that waits for its second step has the attributes of
// the session cookie and the lifetime of the pending sign-in.
func (m *Module) setPendingCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, m.pendingCookieWith(token, int(pendingSignInTTL/time.Second)))
}

func (m *Module) clearPendingCookie(w http.ResponseWriter, r *http.Request) {
	if _, err := r.Cookie(m.pendingCookie); err == nil {
		http.SetCookie(w, m.pendingCookieWith("", -1))
	}
}

func (m *Module) pendingCookieWith(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     m.pendingCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   m.deps.Auth.Cookies.Secure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

func (m *Module) pendingToken(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(m.pendingCookie)
	if err != nil || len(cookie.Value) < 20 || len(cookie.Value) > 128 {
		return "", false
	}
	return cookie.Value, true
}

// sessionUser is the contract's SessionUser.
type sessionUser struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
}

type sessionMFA struct {
	Required bool `json:"required"`
	Enrolled bool `json:"enrolled"`
	Verified bool `json:"verified"`
}

// sessionView is the contract's Session.
type sessionView struct {
	Authenticated       bool               `json:"authenticated"`
	User                *sessionUser       `json:"user"`
	Roles               []string           `json:"roles"`
	Permissions         []authz.Permission `json:"permissions"`
	IsStaff             bool               `json:"is_staff"`
	EmailVerified       bool               `json:"email_verified"`
	PhoneVerified       bool               `json:"phone_verified"`
	MFA                 sessionMFA         `json:"mfa"`
	CSRFToken           string             `json:"csrf_token"`
	BidderStatus        *string            `json:"bidder_status"`
	SellerStatus        *string            `json:"seller_status"`
	UnreadNotifications int64              `json:"unread_notifications"`
}

// getSession describes the session behind the request. A visitor gets the CSRF
// pair that their state-changing requests must carry.
func (m *Module) getSession(w http.ResponseWriter, r *http.Request) error {
	p, signedIn := authn.PrincipalFrom(r.Context())
	if !signedIn {
		// A cookie that no longer names a session is of no use to the browser.
		if _, err := r.Cookie(m.deps.Auth.Cookies.Name); err == nil {
			m.deps.Auth.Cookies.Clear(w)
		}
		return httpx.JSON(w, http.StatusOK, sessionView{
			Roles:       []string{},
			Permissions: []authz.Permission{},
			CSRFToken:   m.deps.Auth.CSRF.Issue(w, r),
		})
	}
	extras, err := m.q.GetSessionExtras(r.Context(), p.UserID)
	if err != nil {
		return fmt.Errorf("identity: reading the session: %w", err)
	}
	roles := p.Roles
	if roles == nil {
		roles = []string{}
	}
	return httpx.JSON(w, http.StatusOK, sessionView{
		Authenticated: true,
		User:          &sessionUser{ID: p.UserID, DisplayName: p.DisplayName, Email: p.Email},
		Roles:         roles,
		Permissions:   authz.Permissions(roles),
		IsStaff:       p.IsStaff,
		EmailVerified: p.EmailVerified,
		PhoneVerified: p.PhoneVerified,
		MFA: sessionMFA{
			Required: p.IsStaff,
			Enrolled: extras.TOTPEnabled || extras.HasPasskey,
			Verified: p.MFAVerified(),
		},
		CSRFToken:           p.CSRFToken,
		BidderStatus:        extras.BidderStatus,
		SellerStatus:        extras.SellerStatus,
		UnreadNotifications: extras.UnreadNotifications,
	})
}

// signOut ends the session on the server, so that a copy of its cookie is worth
// nothing, and clears the cookie.
func (m *Module) signOut(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	if err := m.deps.Auth.Sessions.Revoke(r.Context(), m.deps.Pool, p.SessionID, revokedSignedOut); err != nil {
		return err
	}
	m.deps.Auth.Cookies.Clear(w)
	return httpx.OK(w)
}

// accountSession is the contract's AccountSession.
type accountSession struct {
	ID          uuid.UUID `json:"id"`
	Current     bool      `json:"current"`
	AuthMethod  string    `json:"auth_method"`
	MFAVerified bool      `json:"mfa_verified"`
	Device      string    `json:"device"`
	IPAddress   *string   `json:"ip_address"`
	CreatedAt   time.Time `json:"created_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

func (m *Module) listSessions(w http.ResponseWriter, r *http.Request) error {
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	p := principal(r)
	params := store.ListActiveSessionsParams{
		UserID:        p.UserID,
		StaffIdle:     authn.StaffTimeouts.Idle,
		StaffAbsolute: authn.StaffTimeouts.Absolute,
		DemoAllowed:   m.deps.Config.DemoEnabled(),
		PageLimit:     page.Limit(),
		PageOffset:    page.Offset(),
	}
	rows, err := m.q.ListActiveSessions(r.Context(), params)
	if err != nil {
		return fmt.Errorf("identity: listing sessions: %w", err)
	}
	var total int64
	items := make([]accountSession, 0, len(rows))
	for _, row := range rows {
		total = row.Total
		item := accountSession{
			ID:          row.ID,
			Current:     row.ID == p.SessionID,
			AuthMethod:  row.AuthMethod,
			MFAVerified: row.MFAVerifiedAt != nil,
			Device:      describeDevice(deref(row.UserAgent)),
			CreatedAt:   row.CreatedAt,
			LastSeenAt:  row.LastSeenAt,
			ExpiresAt:   row.ExpiresAt,
		}
		if row.IP != nil {
			address := row.IP.String()
			item.IPAddress = &address
		}
		items = append(items, item)
	}
	if len(rows) == 0 && page.Number > 1 {
		// Beyond the last page the window count has no row to travel on.
		params.PageLimit, params.PageOffset = 1, 0
		first, err := m.q.ListActiveSessions(r.Context(), params)
		if err != nil {
			return fmt.Errorf("identity: counting sessions: %w", err)
		}
		if len(first) > 0 {
			total = first[0].Total
		}
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// revokeSession signs one of the account's sessions out. Ending the current one
// is a sign-out; ending another needs a fresh verification, so that a borrowed
// session cannot throw the account holder out of their own devices.
func (m *Module) revokeSession(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	p := principal(r)
	if id == p.SessionID {
		return m.signOut(w, r)
	}
	if !p.FreshWithin(FreshWindow) {
		return errReauth
	}
	n, err := m.q.RevokeOwnSession(r.Context(), store.RevokeOwnSessionParams{ID: id, UserID: p.UserID, Reason: ptrTo(revokedByUser)})
	if err != nil {
		return fmt.Errorf("identity: revoking a session: %w", err)
	}
	if n == 0 {
		return apperr.NotFound("session")
	}
	return httpx.OK(w)
}

func (m *Module) revokeOtherSessions(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	var revoked int64
	err := pg.InTx(r.Context(), m.deps.Pool, func(tx pgx.Tx) error {
		var err error
		if revoked, err = m.deps.Auth.Sessions.RevokeAllForUser(r.Context(), tx, p.UserID, p.SessionID, revokedByUser); err != nil {
			return err
		}
		return recordEvent(r.Context(), m.q.WithTx(tx), "sessions_revoked", &p.UserID, "", metaOf(r), map[string]any{"count": revoked})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, struct {
		Revoked int64 `json:"revoked"`
	}{revoked})
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func ptrTo[T any](v T) *T { return &v }
