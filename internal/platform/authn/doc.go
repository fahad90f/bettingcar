// Package authn keeps server-side sessions and tells handlers who is making a
// request.
//
// # Sessions
//
// A session is a row in the sessions table. The browser holds an opaque random
// token in a cookie; the table holds only the token's SHA-256, so neither a database
// leak nor a log line can be replayed as a session. [SessionStore] creates, looks
// up, extends, rotates and revokes sessions with plain SQL on whatever connection or
// transaction the caller passes, and every expiry decision is made by the database
// clock.
//
// Members stay signed in for 14 days without activity and at most 30 days; staff
// for 30 minutes without activity and at most 12 hours. The staff limits are
// enforced when a session is read, from the roles the account holds at that moment,
// so granting a role never leaves an old long-lived session with staff powers.
// Suspended and closed accounts have no valid sessions.
//
// # The request principal
//
// [Authenticator.Authenticate] reads the cookie and, when it names a live session,
// attaches a [Principal] to the request context. It never rejects a request: public
// routes work with or without a session. The Require middleware then guard routes:
//
//	api := router.Group(auth.Authenticate, authn.VerifyCSRF)
//	api.Handle("GET  /v1/me", h.me, authn.RequireUser)
//	api.Handle("POST /v1/uploads", h.startUpload, authn.RequireVerifiedEmail)
//	api.Handle("POST /v1/auctions/{auction_id}/bids", h.bid, authn.RequireVerifiedContact)
//	api.Handle("POST /v1/admin/settlements/{id}/payout", h.payout,
//	    authn.RequireStaff(authz.ReleasePayouts), authn.RequireFreshAuth(10*time.Minute))
//
// They answer 401 unauthenticated without a session, and 403 with a specific code
// otherwise: verification_required, forbidden, mfa_required, reauth_required.
// Staff permissions always need a session that has passed a second factor.
//
// # CSRF
//
// Each session has a random secret. Its base64url form is the CSRF token, which the
// session endpoint returns in JSON and nothing else ever exposes; [VerifyCSRF]
// requires it in the X-CSRF-Token header on every state-changing request made with
// a session.
//
// A visitor without a session has a double-submit pair instead ([AnonymousCSRF]):
// the session endpoint sets a random HttpOnly cookie, alder_csrf, and returns the
// token derived from it with a key only the server holds. VerifyCSRF requires that
// token on every state-changing request without a session, so signing in, signing
// up and the public forms cannot be driven from another site either. The one
// exception is /v1/webhooks/, where a provider's signature takes the place of
// both. Together with httpx.CrossOrigin and the SameSite cookies this gives three
// independent defences.
package authn
