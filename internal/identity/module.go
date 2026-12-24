// Package identity is the identity domain: accounts and how they prove who they are.
//
// It owns users, sessions, passkeys, TOTP factors and recovery codes, single-use
// tokens, authentication events, bidder profiles and staff roles, and these
// routes:
//
//	/v1/auth/...                   sign-up, sign-in, second factor, verification, recovery
//	/v1/session                    the session and its CSRF token
//	/v1/me/...                     profile and security settings, bidder profile
//	/v1/admin/users                account records, suspension
//	/v1/admin/bidder-profiles      bidder approval
//	/v1/admin/staff                staff roles
//	/v1/dev/...                    local mailbox and demo sign-in; registered only when
//	                               deps.Config.DemoEnabled()
//
// Sessions are created and read through deps.Auth (deps.Auth.Sessions,
// deps.Auth.Cookies). What this package adds is everything that decides whether a
// session may exist and what it has proved:
//
//   - Passwords are hashed with Argon2id at the configured cost (passwords.go) and
//     never leave the request that carries them.
//   - Links and codes are rows of auth_tokens (tokens.go): random, stored as a
//     hash, bound to one purpose, single use, expiring and attempt-limited.
//   - A staff account's session is of use in the staff console only once it has
//     passed a second factor. A staff account that already has one changes its
//     factors only in such a session (factors.go).
//   - A session is rotated whenever it gains something: at sign-in, at the second
//     step, at a fresh verification, when a factor is enrolled, at a password
//     change.
//
// Email and SMS are written here (messages.go) and leave through deps.Mail; what a
// response says about their delivery is what the configured driver will really do.
//
// The files:
//
//	module.go    the Module: construction, routes, jobs
//	queries/     SQL for sqlc; `sqlc generate -f internal/identity/sqlc.yaml`
//	             regenerates the store package from it
//	store/       generated query code (do not edit)
package identity

import (
	"context"
	"fmt"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
)

// FreshWindow is how long a fresh verification lasts: the time within which the
// operations that need one accept the session. Other domains that guard a route
// with authn.RequireFreshAuth should use the same window, because
// FreshAuth.fresh_until in the API is computed from it.
const FreshWindow = 10 * time.Minute

// Lifetimes of the links, codes and ceremonies this domain issues.
const (
	emailVerifyTTL   = 24 * time.Hour
	emailChangeTTL   = time.Hour
	passwordResetTTL = 30 * time.Minute
	phoneCodeTTL     = 10 * time.Minute
	pendingSignInTTL = 10 * time.Minute
	challengeTTL     = 5 * time.Minute
)

const (
	// maxTokenAttempts is how many wrong codes a phone code or a pending sign-in
	// survives.
	maxTokenAttempts = 5
	// A password sign-in is refused for lockoutWindow once lockoutThreshold
	// attempts on the address have failed within it.
	lockoutThreshold = 10
	lockoutWindow    = 15 * time.Minute
	// A network an account has been signed in to from within knownNetworkFor has
	// a count of its own, which failures from elsewhere do not add to.
	knownNetworkFor = 90 * 24 * time.Hour

	maxPasskeys       = 10
	recoveryCodeCount = 10

	defaultPageSize = 24
	maxPageSize     = 60

	// jsonLimit bounds the body of every JSON request here; the largest is a
	// WebAuthn attestation.
	jsonLimit = 32 << 10
)

// Module is the identity domain.
type Module struct {
	deps     platform.Deps
	q        *store.Queries
	hasher   *passwordHasher
	passkeys *webauthn.WebAuthn
	// pendingCookie is the name of the cookie that holds a sign-in waiting for its
	// second step.
	pendingCookie string
	// initErr is why the module could not be built. Construction cannot fail in
	// internal/app's wiring, so Register reports it by panicking, as the router
	// does for any other wiring mistake.
	initErr error
}

var _ platform.Module = (*Module)(nil)

// New builds the domain from the platform dependencies.
func New(deps platform.Deps) *Module {
	m := &Module{deps: deps, q: store.New(deps.Pool), pendingCookie: auxiliaryCookieName(deps.Config, "alder_mfa")}
	if m.hasher, m.initErr = newPasswordHasher(deps.Config); m.initErr != nil {
		return m
	}
	m.passkeys, m.initErr = newWebAuthn(deps)
	return m
}

// Register adds the domain's routes.
func (m *Module) Register(r *httpx.Router) {
	if m.initErr != nil {
		panic(fmt.Sprintf("identity: %v", m.initErr))
	}
	limiter := m.deps.Limiter
	perIP := func(policy ratelimit.Policy) httpx.Middleware {
		return httpx.RateLimit(limiter, policy, httpx.KeyByIP)
	}
	perUser := func(policy ratelimit.Policy) httpx.Middleware {
		return httpx.RateLimit(limiter, policy, httpx.KeyByUser)
	}
	fresh := authn.RequireFreshAuth(FreshWindow)

	// Everything here is private or changes with the session: nothing is cached.
	api := r.Group(httpx.NoStore, httpx.RequireJSON)
	user := api.With(authn.RequireUser)

	// The session, and how it begins and ends.
	api.Handle("GET /v1/session", m.getSession)
	api.Handle("POST /v1/auth/sign-up", m.signUp, perIP(ratelimit.Signup))
	api.Handle("POST /v1/auth/sign-in", m.signIn, perIP(ratelimit.AuthIP))
	api.Handle("POST /v1/auth/mfa/totp", m.completeMFAWithTOTP, perIP(ratelimit.AuthIP))
	api.Handle("POST /v1/auth/mfa/recovery-code", m.completeMFAWithRecoveryCode, perIP(ratelimit.AuthIP))
	user.Handle("POST /v1/auth/sign-out", m.signOut)

	// Contact details.
	api.Handle("POST /v1/auth/email/verify", m.verifyEmail, perIP(ratelimit.Verification))
	user.Handle("POST /v1/auth/email/resend", m.resendEmailVerification, perUser(ratelimit.Verification))
	user.Handle("POST /v1/auth/phone/start", m.startPhoneVerification, perUser(ratelimit.Verification))
	user.Handle("POST /v1/auth/phone/verify", m.verifyPhone, perUser(ratelimit.Verification))
	user.Handle("POST /v1/me/email-change", m.requestEmailChange, fresh, perUser(ratelimit.Verification))

	// Recovery and fresh verification.
	api.Handle("POST /v1/auth/recovery/start", m.startPasswordRecovery, perIP(ratelimit.Recovery))
	api.Handle("POST /v1/auth/recovery/complete", m.completePasswordRecovery, perIP(ratelimit.AuthIP))
	user.Handle("POST /v1/auth/reauth", m.reauthenticate, perUser(ratelimit.AuthAccount))
	user.Handle("POST /v1/me/password", m.changePassword, perUser(ratelimit.AuthAccount))

	// Passkeys.
	api.Handle("POST /v1/auth/passkeys/login/options", m.beginPasskeyLogin, perIP(ratelimit.AuthIP))
	api.Handle("POST /v1/auth/passkeys/login/verify", m.finishPasskeyLogin, perIP(ratelimit.AuthIP))
	user.Handle("POST /v1/auth/passkeys/reauth/options", m.beginPasskeyReauth, perUser(ratelimit.AuthAccount))
	user.Handle("POST /v1/auth/passkeys/reauth/verify", m.finishPasskeyReauth, perUser(ratelimit.AuthAccount))
	user.Handle("POST /v1/me/passkeys/register/options", m.beginPasskeyRegistration, fresh)
	user.Handle("POST /v1/me/passkeys/register/verify", m.finishPasskeyRegistration)
	user.Handle("GET /v1/me/passkeys", m.listPasskeys)
	user.Handle("PATCH /v1/me/passkeys/{id}", m.renamePasskey)
	user.Handle("DELETE /v1/me/passkeys/{id}", m.deletePasskey, fresh)

	// Authenticator app.
	user.Handle("POST /v1/me/totp/enroll", m.enrollTOTP, fresh)
	user.Handle("POST /v1/me/totp/confirm", m.confirmTOTP, perUser(ratelimit.Verification))
	user.Handle("DELETE /v1/me/totp", m.disableTOTP, fresh)

	// Sessions.
	user.Handle("GET /v1/me/sessions", m.listSessions)
	user.Handle("DELETE /v1/me/sessions/{id}", m.revokeSession)
	user.Handle("POST /v1/me/sessions/revoke-others", m.revokeOtherSessions, fresh)

	// The account and bidder approval.
	user.Handle("GET /v1/me", m.getAccount)
	user.Handle("PATCH /v1/me", m.updateAccount)
	user.Handle("GET /v1/me/bidder-profile", m.getBidderProfile)
	user.Handle("PUT /v1/me/bidder-profile", m.saveBidderProfile)
	user.Handle("POST /v1/me/bidder-profile/submit", m.submitBidderProfile)

	// Staff.
	staff := func(permission authz.Permission) *httpx.Router {
		return api.With(authn.RequireStaff(permission))
	}
	staff(authz.ReviewBidders).Handle("GET /v1/admin/bidder-profiles", m.listAdminBidderProfiles)
	staff(authz.ReviewBidders).Handle("GET /v1/admin/bidder-profiles/{user_id}", m.getAdminBidderProfile)
	staff(authz.ReviewBidders).Handle("POST /v1/admin/bidder-profiles/{user_id}/decision", m.decideAdminBidderProfile)
	staff(authz.ViewUsers).Handle("GET /v1/admin/users", m.listAdminUsers)
	staff(authz.ViewUsers).Handle("GET /v1/admin/users/{user_id}", m.getAdminUser)
	staff(authz.SuspendUsers).Handle("POST /v1/admin/users/{user_id}/suspend", m.suspendAdminUser)
	staff(authz.SuspendUsers).Handle("POST /v1/admin/users/{user_id}/reinstate", m.reinstateAdminUser)
	staff(authz.ManageStaff).Handle("GET /v1/admin/staff", m.listAdminStaff)
	staff(authz.ManageStaff).Handle("PUT /v1/admin/staff/{user_id}/roles", m.setAdminStaffRoles, fresh)

	// Local development. Outside demo mode these routes are not registered at
	// all, so the router answers them like any other address that does not exist.
	if m.deps.Config.DemoEnabled() {
		api.Handle("GET /v1/dev/mailbox", m.listDevMailbox)
		api.Handle("GET /v1/dev/mailbox/{id}", m.getDevMailboxMessage)
		api.Handle("GET /v1/dev/demo-accounts", m.listDevDemoAccounts)
		api.Handle("POST /v1/dev/demo-login", m.signInAsDemoAccount, perIP(ratelimit.AuthIP))
	}
}

// Job kinds and periodic tasks of this domain.
const (
	// jobRecoveryEmail issues a password recovery link after the request that
	// asked for it has been answered; see startPasswordRecovery.
	jobRecoveryEmail = "identity.recovery_email"

	taskPrune  = "identity.prune"
	pruneEvery = time.Hour
)

// RegisterJobs adds the domain's job handlers and periodic tasks.
func (m *Module) RegisterJobs(reg *jobs.Registry) {
	reg.Register(jobRecoveryEmail, m.sendRecoveryEmail)
	reg.Periodic(taskPrune, pruneEvery, m.prune)
}

// Background returns the loops the worker process runs for this domain. It has
// none: its housekeeping is a periodic task.
func (m *Module) Background() []func(ctx context.Context) error {
	return nil
}

// How long records that have served their purpose are kept before prune removes
// them. Ended sessions and authentication events stay long enough for staff to
// look into a complaint.
const (
	keepSpentTokens   = 7 * 24 * time.Hour
	keepEndedSessions = 90 * 24 * time.Hour
	keepAuthEvents    = 180 * 24 * time.Hour
)

// prune deletes spent tokens, stale ceremonies, long-ended sessions and old
// authentication events. It may run at any time and more than once.
func (m *Module) prune(ctx context.Context) error {
	if _, err := m.q.DeleteStaleAuthTokens(ctx, keepSpentTokens); err != nil {
		return fmt.Errorf("identity: pruning tokens: %w", err)
	}
	if _, err := m.q.DeleteStaleChallenges(ctx, time.Hour); err != nil {
		return fmt.Errorf("identity: pruning passkey challenges: %w", err)
	}
	if _, err := m.q.DeleteEndedSessions(ctx, keepEndedSessions); err != nil {
		return fmt.Errorf("identity: pruning sessions: %w", err)
	}
	if _, err := m.q.DeleteOldAuthEvents(ctx, keepAuthEvents); err != nil {
		return fmt.Errorf("identity: pruning authentication events: %w", err)
	}
	return nil
}
