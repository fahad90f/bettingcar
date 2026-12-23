package authn

import (
	"errors"
	"net/http"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

// HeaderCSRFToken carries the session's CSRF token on state-changing requests.
const HeaderCSRFToken = "X-CSRF-Token"

// Refusals issued by the middleware. The codes and wording follow the API contract
// (api/src/identity.yaml, "Refusals that concern the session").
var (
	errForbidden      = apperr.Forbidden(apperr.CodeForbidden, "You do not have permission to do this.")
	errMFARequired    = apperr.Forbidden("mfa_required", "Verify your second factor to use the staff console.")
	errReauthRequired = apperr.Forbidden("reauth_required", "Confirm it is you to continue.")
	errCSRFInvalid    = apperr.Forbidden("csrf_invalid", "This page is out of date. Reload it and try again.")
)

const codeVerificationRequired = "verification_required"

// Authenticator ties the session store and the session cookie to a database. It
// provides the Authenticate middleware; handlers that sign users in and out use
// its Sessions and Cookies.
type Authenticator struct {
	Sessions *SessionStore
	Cookies  Cookies
	db       pg.DBTX
}

// New returns an Authenticator configured from cfg that reads sessions through db
// (normally the connection pool).
func New(cfg config.Config, db pg.DBTX) *Authenticator {
	return &Authenticator{
		Sessions: NewSessionStore(StoreOptions{DemoAllowed: cfg.DemoEnabled()}),
		Cookies:  NewCookies(cfg),
		db:       db,
	}
}

// Authenticate attaches the Principal to the request when its cookie names a live
// session. It never fails the request: without a valid session, including when the
// session could not be read, the request continues anonymously and the Require
// middleware decide what that means for the route.
func (a *Authenticator) Authenticate(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		token, ok := a.Cookies.Token(r)
		if !ok {
			return next(w, r)
		}
		ctx := r.Context()
		principal, err := a.Sessions.Lookup(ctx, a.db, token)
		if err != nil {
			if !errors.Is(err, ErrNoSession) && ctx.Err() == nil {
				httpx.LoggerFrom(ctx).Error("session lookup failed; continuing without a session", "error", err.Error())
			}
			return next(w, r)
		}
		if principal.touchDue() {
			if err := a.Sessions.Touch(ctx, a.db, principal.SessionID); err != nil && ctx.Err() == nil {
				httpx.LoggerFrom(ctx).Error("session activity could not be recorded", "error", err.Error())
			}
		}
		httpx.SetUserID(ctx, principal.UserID.String())
		return next(w, r.WithContext(WithPrincipal(ctx, principal)))
	}
}

// RequireUser admits only requests with a session (401 unauthenticated otherwise).
func RequireUser(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if _, ok := PrincipalFrom(r.Context()); !ok {
			return apperr.Unauthenticated()
		}
		return next(w, r)
	}
}

// RequireVerifiedEmail admits only users who have verified their email address
// (403 verification_required otherwise). It is the bar for taking part at all:
// asking questions, uploading documents, starting a listing.
func RequireVerifiedEmail(next httpx.HandlerFunc) httpx.HandlerFunc {
	return requireVerified(next, false)
}

// RequireVerifiedContact admits only users who have verified both their email
// address and their mobile number (403 verification_required otherwise). It is the
// bar for anything that commits money, such as applying to bid.
func RequireVerifiedContact(next httpx.HandlerFunc) httpx.HandlerFunc {
	return requireVerified(next, true)
}

// requireVerified refuses with a detail that names what is still to be verified;
// the problem's "missing" member lists the same ("email", "phone") for clients.
func requireVerified(next httpx.HandlerFunc, phoneToo bool) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		p, ok := PrincipalFrom(r.Context())
		if !ok {
			return apperr.Unauthenticated()
		}
		needEmail, needPhone := !p.EmailVerified, phoneToo && !p.PhoneVerified
		switch {
		case needEmail && needPhone:
			return verificationRequired("Verify your email address and mobile number to continue.", "email", "phone")
		case needEmail:
			return verificationRequired("Verify your email address to continue.", "email")
		case needPhone:
			return verificationRequired("Verify your mobile number to continue.", "phone")
		}
		return next(w, r)
	}
}

func verificationRequired(message string, missing ...string) error {
	return apperr.Forbidden(codeVerificationRequired, message).WithExtra("missing", missing)
}

// RequireStaff admits only staff whose roles grant the permission and whose session
// has passed a second factor. Lacking the permission is 403 forbidden; holding it
// without MFA is 403 mfa_required, so the console can ask for the second factor.
func RequireStaff(permission authz.Permission) httpx.Middleware {
	return func(next httpx.HandlerFunc) httpx.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			p, ok := PrincipalFrom(r.Context())
			switch {
			case !ok:
				return apperr.Unauthenticated()
			case !p.Can(permission):
				return errForbidden
			case !p.MFAVerified():
				return errMFARequired
			}
			return next(w, r)
		}
	}
}

// RequireFreshAuth admits only sessions whose user proved who they are within
// maxAge (403 reauth_required otherwise). Use it for changes an attacker with a
// borrowed session must not be able to make: credentials, payout details, payouts.
func RequireFreshAuth(maxAge time.Duration) httpx.Middleware {
	return func(next httpx.HandlerFunc) httpx.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			p, ok := PrincipalFrom(r.Context())
			switch {
			case !ok:
				return apperr.Unauthenticated()
			case !p.FreshWithin(maxAge):
				return errReauthRequired
			}
			return next(w, r)
		}
	}
}

// VerifyCSRF requires the session's CSRF token in the X-CSRF-Token header on every
// state-changing request made with a session (403 csrf_invalid otherwise). Safe
// methods and requests without a session pass: there is no session to abuse.
func VerifyCSRF(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if p, ok := PrincipalFrom(r.Context()); ok && changesState(r.Method) {
			if !secrets.ConstantTimeEqual(r.Header.Get(HeaderCSRFToken), p.CSRFToken) {
				return errCSRFInvalid
			}
		}
		return next(w, r)
	}
}

func changesState(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return false
	}
	return true
}
