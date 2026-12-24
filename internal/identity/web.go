package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
)

// Refusals of this domain. The codes are the contract's.
var (
	errInvalidCredentials = apperr.New("invalid_credentials", http.StatusUnauthorized,
		"The email address or password is not correct.")
	errPasskeyRefused = apperr.New("invalid_credentials", http.StatusUnauthorized,
		"This passkey was not accepted.")
	errWrongPassword      = apperr.Unprocessable("invalid_credentials", "The password is not correct.")
	errPasskeyNotVerified = apperr.Unprocessable("invalid_credentials", "This passkey was not accepted.")
	errInvalidCode        = apperr.Unprocessable("invalid_code", "That code is not correct. Check it and try again.")
	errInvalidSignInCode  = apperr.New("invalid_code", http.StatusUnauthorized,
		"That code is not correct, or it was already used.")
	errCodeRequired = apperr.Unprocessable("code_required",
		"Enter the current code from your authenticator app as well.")
	errCodeExpired = apperr.Unprocessable("code_expired",
		"That code is no longer valid. Ask for a new one.")
	errInvalidToken = apperr.Unprocessable("invalid_token",
		"This link is not valid, or it was already used. Ask for a new one.")
	errTokenExpired = apperr.Unprocessable("token_expired",
		"This link has expired. Ask for a new one.")
	errChallengeExpired = apperr.Unprocessable("challenge_expired",
		"That took too long. Start again with your passkey.")
	errPasskeyVerification = apperr.Unprocessable("passkey_verification_failed",
		"The passkey could not be verified. Try adding it again.")

	errEmailTaken        = apperr.Conflict("email_taken", "An account with this email address already exists.")
	errEmailUnchanged    = apperr.Conflict("email_unchanged", "This is already the email address of your account.")
	errAlreadyVerified   = apperr.Conflict("already_verified", "Your email address is already confirmed.")
	errPhoneInUse        = apperr.Conflict("phone_in_use", "This mobile number is already verified on another account.")
	errPasswordNotSet    = apperr.Conflict("password_not_set", "This account has no password. Use a passkey instead.")
	errNoPasskeys        = apperr.Conflict("no_passkeys", "This account has no passkey.")
	errPasskeyLimit      = apperr.Conflict("passkey_limit_reached", "This account already has the most passkeys it can hold. Remove one first.")
	errPasskeyRegistered = apperr.Conflict("passkey_already_registered", "This passkey is already registered.")
	errLastSignInMethod  = apperr.Conflict("last_sign_in_method",
		"This passkey is the only way to sign in to your account. Set a password before you remove it.")
	errSecondFactorRequired = apperr.Conflict("second_factor_required",
		"A staff account must keep a second factor. Add another one before you remove this.")
	errTOTPEnrolled   = apperr.Conflict("totp_already_enrolled", "An authenticator app is already set up. Remove it before you add another.")
	errTOTPNotPending = apperr.Conflict("totp_not_pending", "There is no authenticator set-up to confirm. Start it again.")

	errForbidden   = apperr.Forbidden(apperr.CodeForbidden, "You do not have permission to do this.")
	errMFARequired = apperr.Forbidden("mfa_required", "Verify your second factor to change how this account signs in.")
	errReauth      = apperr.Forbidden("reauth_required", "Confirm your password or use a passkey to continue.")
)

// accountSuspended is the answer to a sign-in that would have succeeded on a
// suspended account. It is given only once the credential has been accepted, so
// the reason staff wrote for the account holder reaches nobody else.
func (m *Module) accountSuspended(reason *string) error {
	err := apperr.Forbidden("account_suspended",
		"This account has been suspended. Contact "+m.deps.Market.Brand.SupportEmail+" if you think this is a mistake.")
	if reason != nil && *reason != "" {
		err = err.WithExtra("reason", *reason)
	}
	return err
}

// problems collects field errors of one request.
type problems []apperr.FieldError

func (p *problems) add(field, code, message string) {
	*p = append(*p, apperr.Field(field, code, message))
}

func (p problems) err() error {
	if len(p) == 0 {
		return nil
	}
	return apperr.Validation(p...)
}

// optional is a JSON property that may be absent, null or a value: the three mean
// different things to a PATCH.
type optional[T any] struct {
	Set   bool
	Null  bool
	Value T
}

func (o *optional[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		o.Null = true
		return nil
	}
	return json.Unmarshal(data, &o.Value)
}

// ptr returns the value to store: nil for null or absent.
func (o optional[T]) ptr() *T {
	if !o.Set || o.Null {
		return nil
	}
	return &o.Value
}

func decode(w http.ResponseWriter, r *http.Request, dst any) error {
	return httpx.DecodeJSON(w, r, dst, jsonLimit)
}

// principal returns the signed-in user of a route behind authn.RequireUser.
func principal(r *http.Request) authn.Principal {
	p, _ := authn.PrincipalFrom(r.Context())
	return p
}

// isNotFound reports whether a query for one row found none.
func isNotFound(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// normalizeEmail checks the shape of an address and returns it as it is stored.
// The database compares addresses without regard to case.
func normalizeEmail(raw string) (string, bool) {
	if len(raw) < 3 || len(raw) > 254 || strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", false
	}
	parsed, err := mail.ParseAddress(raw)
	if err != nil || parsed.Address != raw {
		return "", false
	}
	local, domain, _ := strings.Cut(raw, "@")
	if local == "" || !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return "", false
	}
	return raw, true
}

// emailKey is the form of an address that rate limits and the sign-in throttle
// are keyed by.
func emailKey(email string) string { return strings.ToLower(email) }

// cleanName trims a name and checks its length in characters.
func cleanName(raw string, minLen, maxLen int) (string, bool) {
	name := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(name)
	if n < minLen || n > maxLen || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return "", false
	}
	return name, true
}

var e164 = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

// validReturnPath reports whether next is a path on this site: one that starts
// with a single slash and cannot be read by a browser as another host.
func validReturnPath(next string) bool {
	if next == "" || len(next) > 512 || next[0] != '/' || strings.HasPrefix(next, "//") || strings.Contains(next, `\`) {
		return false
	}
	if strings.ContainsFunc(next, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return false
	}
	u, err := url.Parse(next)
	return err == nil && u.Scheme == "" && u.Host == "" && u.User == nil
}

// auxiliaryCookieName names a cookie of this domain like the session cookie: with
// the __Host- prefix wherever the session cookie carries it.
func auxiliaryCookieName(cfg config.Config, name string) string {
	const hostPrefix = "__Host-"
	if strings.HasPrefix(cfg.SessionCookieName, hostPrefix) {
		return hostPrefix + name
	}
	return name
}

// throttle applies a rate limit that is keyed by what the request says rather
// than by who sent it, which the route's middleware cannot know.
func (m *Module) throttle(ctx context.Context, policy ratelimit.Policy, key string) error {
	decision, err := m.deps.Limiter.Allow(ctx, policy, key)
	if err != nil {
		return fmt.Errorf("identity: rate limit %s: %w", policy.Name, err)
	}
	if !decision.Allowed {
		return apperr.TooManyRequests(decision.RetryAfter,
			"Too many attempts. Please try again in "+waitText(decision.RetryAfter)+".")
	}
	return nil
}

// waitText phrases a delay for a person, rounded up.
func waitText(d time.Duration) string {
	seconds := max(int(math.Ceil(d.Seconds())), 1)
	switch {
	case seconds == 1:
		return "1 second"
	case seconds <= 90:
		return fmt.Sprintf("%d seconds", seconds)
	}
	return fmt.Sprintf("%d minutes", (seconds+59)/60)
}

// describeDevice turns a User-Agent header into the few words a person
// recognises their own browser by.
func describeDevice(userAgent string) string {
	ua := strings.ToLower(userAgent)
	browser := ""
	switch {
	case strings.Contains(ua, "edg/"), strings.Contains(ua, "edga/"), strings.Contains(ua, "edgios/"):
		browser = "Edge"
	case strings.Contains(ua, "opr/"), strings.Contains(ua, "opera"):
		browser = "Opera"
	case strings.Contains(ua, "firefox/"), strings.Contains(ua, "fxios/"):
		browser = "Firefox"
	case strings.Contains(ua, "chrome/"), strings.Contains(ua, "crios/"):
		browser = "Chrome"
	case strings.Contains(ua, "safari/"):
		browser = "Safari"
	}
	system := ""
	switch {
	case strings.Contains(ua, "iphone"), strings.Contains(ua, "ipad"):
		system = "iOS"
	case strings.Contains(ua, "android"):
		system = "Android"
	case strings.Contains(ua, "windows"):
		system = "Windows"
	case strings.Contains(ua, "mac os x"), strings.Contains(ua, "macintosh"):
		system = "macOS"
	case strings.Contains(ua, "linux"), strings.Contains(ua, "x11"):
		system = "Linux"
	}
	switch {
	case browser != "" && system != "":
		return browser + " on " + system
	case browser != "":
		return browser
	case system != "":
		return "A browser on " + system
	}
	return "Unknown device"
}

// requestMeta is what is recorded about where a request came from.
type requestMeta struct {
	ip        netip.Addr
	userAgent string
}

func metaOf(r *http.Request) requestMeta {
	return requestMeta{ip: httpx.ClientIPFrom(r.Context()), userAgent: r.UserAgent()}
}

// network is the part of the address that stays with one customer: all of an IPv4
// address, and the /64 of an IPv6 one.
func (rm requestMeta) network() (netip.Prefix, bool) {
	addr := rm.ipPtr()
	if addr == nil {
		return netip.Prefix{}, false
	}
	bits := 32
	if addr.Is6() {
		bits = 64
	}
	return netip.PrefixFrom(*addr, bits).Masked(), true
}

func (rm requestMeta) ipPtr() *netip.Addr {
	if !rm.ip.IsValid() {
		return nil
	}
	addr := rm.ip.Unmap().WithZone("")
	return &addr
}

func (rm requestMeta) userAgentPtr() *string {
	if rm.userAgent == "" {
		return nil
	}
	ua := rm.userAgent
	if len(ua) > 512 {
		ua = strings.ToValidUTF8(ua[:512], "")
	}
	return &ua
}

// recordEvent appends to auth_events, this domain's own trail of what happened to
// an account's credentials. detail carries facts, never secrets.
func recordEvent(ctx context.Context, q *store.Queries, kind string, userID *uuid.UUID, email string, rm requestMeta, detail map[string]any) error {
	body := []byte("{}")
	if len(detail) > 0 {
		encoded, err := json.Marshal(detail)
		if err != nil {
			return fmt.Errorf("identity: encoding the %s event: %w", kind, err)
		}
		body = encoded
	}
	var address *string
	if email != "" {
		key := emailKey(email)
		address = &key
	}
	err := q.RecordAuthEvent(ctx, store.RecordAuthEventParams{
		UserID: userID, Email: address, Kind: kind, IP: rm.ipPtr(), UserAgent: rm.userAgentPtr(), Detail: body,
	})
	if err != nil {
		return fmt.Errorf("identity: recording the %s event: %w", kind, err)
	}
	return nil
}

// notifySecurity tells the account holder that something changed about how the
// account is protected. The notice names the event; the notifications domain
// words it.
func notifySecurity(ctx context.Context, tx pgx.Tx, userID uuid.UUID, event string, rm requestMeta) error {
	data := map[string]any{"event": event, "device": describeDevice(rm.userAgent)}
	if rm.ip.IsValid() {
		data["ip"] = rm.ip.Unmap().WithZone("").String()
	}
	return notify.Enqueue(ctx, tx, notify.Notice{
		UserID:    userID,
		Type:      notify.AccountSecurity,
		DedupeKey: event + ":" + uuid.NewString(),
		Link:      "/account/security",
		Data:      data,
	})
}

// pageOf reads the page parameters the contract gives every list here.
func pageOf(r *http.Request) (httpx.Page, error) {
	return httpx.ParsePage(r, defaultPageSize, maxPageSize)
}
