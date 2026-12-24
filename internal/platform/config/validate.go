package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// ValidationError lists everything that is wrong with a configuration.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	noun := "problems"
	if len(e.Problems) == 1 {
		noun = "problem"
	}
	return fmt.Sprintf("invalid configuration (%d %s):\n  - %s",
		len(e.Problems), noun, strings.Join(e.Problems, "\n  - "))
}

// Validate reports every problem with the configuration at once, or nil when the
// process may start with it. The error is a *ValidationError.
func (c Config) Validate() error {
	v := &validator{problems: slices.Clone(c.loadProblems)}
	c.checkServer(v)
	c.checkCookie(v)
	c.checkKeys(v)
	c.checkStorage(v)
	c.checkMessaging(v)
	c.checkPayments(v)
	c.checkScanner(v)
	c.checkPasswordHash(v)
	c.checkWebAuthn(v)
	if c.deployed() {
		c.checkDeployed(v)
	}
	if len(v.problems) == 0 {
		return nil
	}
	out := make([]string, len(v.problems))
	for i, p := range v.problems {
		out[i] = p.String()
	}
	return &ValidationError{Problems: out}
}

type validator struct {
	problems []problem
}

func (v *validator) addf(name, format string, args ...any) {
	v.problems = append(v.problems, problem{name: name, message: fmt.Sprintf(format, args...)})
}

// reported says whether name already has a problem, so that a value which could not
// be parsed is not also reported as missing.
func (v *validator) reported(name string) bool {
	return slices.ContainsFunc(v.problems, func(p problem) bool { return p.name == name })
}

// require reports a missing value and says whether the value is present.
func (v *validator) require(name, value string) bool {
	if value == "" && !v.reported(name) {
		v.addf(name, "is required")
	}
	return value != ""
}

func (v *validator) oneOf(name, value string, allowed ...string) {
	if v.require(name, value) && !slices.Contains(allowed, value) {
		v.addf(name, "must be one of %s (got %q)", strings.Join(allowed, ", "), value)
	}
}

func (c Config) checkServer(v *validator) {
	v.oneOf("APP_ENV", string(c.Env), string(EnvLocal), string(EnvTest), string(EnvStaging), string(EnvProduction))

	if _, port, err := net.SplitHostPort(c.HTTPAddr); err != nil || !isPort(port) {
		v.addf("HTTP_ADDR", "must be host:port or :port")
	}
	if v.require("PUBLIC_WEB_ORIGIN", c.PublicWebOrigin) {
		if _, err := parseOrigin(c.PublicWebOrigin); err != nil {
			v.addf("PUBLIC_WEB_ORIGIN", "%v", err)
		}
	}
	if v.require("API_PUBLIC_URL", c.APIPublicURL) {
		if _, err := parseHTTPURL(c.APIPublicURL); err != nil {
			v.addf("API_PUBLIC_URL", "%v", err)
		}
	}
	// URLs that can carry credentials are never echoed in a problem.
	if v.require("DATABASE_URL", c.DatabaseURL) && !hasScheme(c.DatabaseURL, "postgres", "postgresql") {
		v.addf("DATABASE_URL", "must be a postgres:// URL")
	}
	if c.RedisURL != "" && !hasScheme(c.RedisURL, "redis", "rediss", "unix") {
		v.addf("REDIS_URL", "must be a redis://, rediss:// or unix:// URL")
	}
	if c.MediaPublicBaseURL != "" {
		if _, err := parseHTTPURL(c.MediaPublicBaseURL); err != nil {
			v.addf("MEDIA_PUBLIC_BASE_URL", "%v", err)
		}
	}
}

func (c Config) checkCookie(v *validator) {
	if !isCookieName(c.SessionCookieName) {
		v.addf("SESSION_COOKIE_NAME", "is not a valid cookie name")
	}
	// Browsers silently drop prefixed cookies that are not Secure.
	prefixed := strings.HasPrefix(c.SessionCookieName, "__Host-") || strings.HasPrefix(c.SessionCookieName, "__Secure-")
	if prefixed && !c.CookieSecure {
		v.addf("COOKIE_SECURE", "must be true when SESSION_COOKIE_NAME starts with __Host- or __Secure-")
	}
}

func (c Config) checkKeys(v *validator) {
	if len(c.DataEncryptionKeys) == 0 && !v.reported("DATA_ENCRYPTION_KEYS") {
		v.addf("DATA_ENCRYPTION_KEYS", "is required (id:base64 pairs of %d-byte keys)", KeyLen)
	}
	ids := sortedKeyIDs(c.DataEncryptionKeys)
	for _, id := range ids {
		if n := len(c.DataEncryptionKeys[id]); n != KeyLen {
			v.addf("DATA_ENCRYPTION_KEYS", "key %q must be exactly %d bytes (got %d)", id, KeyLen, n)
		}
	}
	if v.require("DATA_ENCRYPTION_ACTIVE_KEY", c.DataEncryptionActiveKey) && len(c.DataEncryptionKeys) > 0 {
		if _, ok := c.DataEncryptionKeys[c.DataEncryptionActiveKey]; !ok {
			v.addf("DATA_ENCRYPTION_ACTIVE_KEY", "names key %q, which is not in DATA_ENCRYPTION_KEYS", c.DataEncryptionActiveKey)
		}
	}
	checkKey(v, "BLIND_INDEX_KEY", c.BlindIndexKey)
	checkKey(v, "URL_SIGNING_KEY", c.URLSigningKey)

	// One key per purpose: a key that leaks through one use must not open another.
	for _, id := range ids {
		if sameKey(c.DataEncryptionKeys[id], c.BlindIndexKey) {
			v.addf("BLIND_INDEX_KEY", "must not reuse data encryption key %q", id)
		}
		if sameKey(c.DataEncryptionKeys[id], c.URLSigningKey) {
			v.addf("URL_SIGNING_KEY", "must not reuse data encryption key %q", id)
		}
	}
	if sameKey(c.BlindIndexKey, c.URLSigningKey) {
		v.addf("URL_SIGNING_KEY", "must not be the same key as BLIND_INDEX_KEY")
	}
}

func checkKey(v *validator, name string, key []byte) {
	switch {
	case len(key) == 0:
		if !v.reported(name) {
			v.addf(name, "is required (base64 of %d random bytes)", KeyLen)
		}
	case len(key) != KeyLen:
		v.addf(name, "must be exactly %d bytes (got %d)", KeyLen, len(key))
	}
}

func sameKey(a, b []byte) bool {
	return len(a) > 0 && bytes.Equal(a, b)
}

// sortedKeyIDs gives problems about keys a stable order.
func sortedKeyIDs(keys map[string][]byte) []string {
	return slices.Sorted(maps.Keys(keys))
}

func (c Config) checkStorage(v *validator) {
	v.oneOf("STORAGE_DRIVER", c.StorageDriver, StorageFS, StorageS3)
	switch c.StorageDriver {
	case StorageFS:
		v.require("STORAGE_FS_ROOT", c.StorageFSRoot)
	case StorageS3:
		if v.require("S3_ENDPOINT", c.S3Endpoint) && !isS3Endpoint(c.S3Endpoint) {
			v.addf("S3_ENDPOINT", "must be host[:port] or http(s)://host[:port]")
		}
		// Signed links are handed to browsers: an address they cannot parse or
		// reach would only surface when somebody opens a document.
		if c.S3PresignEndpoint != "" && !isS3Endpoint(c.S3PresignEndpoint) {
			v.addf("S3_PRESIGN_ENDPOINT", "must be host[:port] or http(s)://host[:port]")
		}
		v.require("S3_ACCESS_KEY_ID", c.S3AccessKeyID)
		v.require("S3_SECRET_ACCESS_KEY", c.S3SecretAccessKey)
		private := v.require("S3_PRIVATE_BUCKET", c.S3PrivateBucket)
		public := v.require("S3_PUBLIC_BUCKET", c.S3PublicBucket)
		// Originals and identity documents live in the private bucket only.
		if private && public && c.S3PrivateBucket == c.S3PublicBucket {
			v.addf("S3_PUBLIC_BUCKET", "must be a different bucket from S3_PRIVATE_BUCKET")
		}
		// Published renditions have no address without it: the driver has no
		// file server of its own to fall back on, as the fs driver has.
		v.require("MEDIA_PUBLIC_BASE_URL", c.MediaPublicBaseURL)
	}
}

// signedLinksUseTLS reports whether the address signed links are issued for, the
// presign endpoint or else the service endpoint, is reached over TLS. An endpoint
// without a scheme follows S3_USE_TLS, as it does in the storage driver.
func (c Config) signedLinksUseTLS() bool {
	endpoint := c.S3PresignEndpoint
	if endpoint == "" {
		endpoint = c.S3Endpoint
	}
	if strings.Contains(endpoint, "://") {
		return hasScheme(endpoint, "https")
	}
	return c.S3UseTLS
}

// isS3Endpoint reports whether s names an S3 service the way the storage driver
// reads it: host[:port], or a URL with an http(s) scheme and nothing but a host.
// Credentials are refused so that they cannot end up in a signed link.
func isS3Endpoint(s string) bool {
	raw := s
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil &&
		strings.Trim(u.Path, "/") == "" && u.RawQuery == "" && u.Fragment == ""
}

func (c Config) checkMessaging(v *validator) {
	v.oneOf("MAIL_DRIVER", c.MailDriver, MailCapture, MailSMTP, MailNone)
	if c.MailDriver == MailSMTP {
		v.require("SMTP_HOST", c.SMTPHost)
		if c.SMTPPort < 1 || c.SMTPPort > 65535 {
			v.addf("SMTP_PORT", "must be between 1 and 65535")
		}
		if (c.SMTPUsername == "") != (c.SMTPPassword == "") {
			v.addf("SMTP_USERNAME", "and SMTP_PASSWORD must be set together")
		}
	}
	if c.MailDriver == MailSMTP || c.MailDriver == MailCapture {
		if v.require("MAIL_FROM", c.MailFrom) {
			if _, err := mail.ParseAddress(c.MailFrom); err != nil {
				v.addf("MAIL_FROM", "must be an email address, optionally with a display name")
			}
		}
	}
	v.oneOf("SMS_DRIVER", c.SMSDriver, SMSCapture, SMSNone)
}

func (c Config) checkPayments(v *validator) {
	v.oneOf("PAYMENTS_PROVIDER", c.PaymentsProvider, PaymentsSandbox, PaymentsNone)
	if c.PaymentsProvider == PaymentsSandbox {
		v.require("SANDBOX_WEBHOOK_SECRET", c.SandboxWebhookSecret)
	}
	if c.PaymentsLiveEnabled {
		v.addf("PAYMENTS_LIVE_ENABLED", "must be false: no live payment provider is integrated, "+
			"and live money movement stays disabled until one has been chosen and reviewed")
	}
}

func (c Config) checkScanner(v *validator) {
	v.oneOf("SCANNER", c.Scanner, ScannerClamAV, ScannerSignatureStub, ScannerNone)
	if c.Scanner == ScannerClamAV {
		v.require("CLAMAV_ADDR", c.ClamAVAddr)
	}
}

// checkPasswordHash refuses a cost Argon2id cannot run with. Whether the cost is
// strong enough is a rule for deployed environments (checkDeployed).
func (c Config) checkPasswordHash(v *validator) {
	if c.PasswordHashIterations < 1 {
		v.addf("PASSWORD_HASH_ITERATIONS", "must be 1 or more")
	}
	if c.PasswordHashParallelism < 1 || c.PasswordHashParallelism > 255 {
		v.addf("PASSWORD_HASH_PARALLELISM", "must be between 1 and 255")
	}
	// Argon2 needs eight blocks of memory for each thread.
	if c.PasswordHashMemoryKiB < 8*max(c.PasswordHashParallelism, 1) || c.PasswordHashMemoryKiB > 4*1024*1024 {
		v.addf("PASSWORD_HASH_MEMORY_KIB", "must be between 8 KiB per thread and 4 GiB")
	}
}

func (c Config) checkWebAuthn(v *validator) {
	if c.PublicWebOrigin == "" {
		return // both values default from it; its absence is already reported
	}
	if v.require("WEBAUTHN_RP_ID", c.WebAuthnRPID) && strings.ContainsAny(c.WebAuthnRPID, ":/") {
		v.addf("WEBAUTHN_RP_ID", "must be a bare domain such as example.com, without scheme or port")
	}
	if len(c.WebAuthnRPOrigins) == 0 {
		v.addf("WEBAUTHN_RP_ORIGINS", "is required")
	}
	for _, origin := range c.WebAuthnRPOrigins {
		u, err := parseOrigin(origin)
		if err != nil {
			v.addf("WEBAUTHN_RP_ORIGINS", "contains %q: %v", origin, err)
			continue
		}
		// A browser only accepts a relying party id that is the origin's host or a parent domain of it.
		host := u.Hostname()
		if c.WebAuthnRPID != "" && host != c.WebAuthnRPID && !strings.HasSuffix(host, "."+c.WebAuthnRPID) {
			v.addf("WEBAUTHN_RP_ORIGINS", "contains %q, which is outside the relying party domain %q", origin, c.WebAuthnRPID)
		}
	}
}

// checkDeployed applies the rules for staging and production: nothing that exists
// for demonstrations or local convenience may be switched on.
func (c Config) checkDeployed(v *validator) {
	env := c.Env
	if c.DemoMode {
		v.addf("DEMO_MODE", "must be false when APP_ENV is %s", env)
	}
	if c.PaymentsProvider == PaymentsSandbox {
		v.addf("PAYMENTS_PROVIDER", "must not be sandbox when APP_ENV is %s", env)
	}
	if c.MailDriver == MailCapture {
		v.addf("MAIL_DRIVER", "must not be capture when APP_ENV is %s: captured mail is never delivered", env)
	}
	if c.SMSDriver == SMSCapture {
		v.addf("SMS_DRIVER", "must not be capture when APP_ENV is %s: captured messages are never delivered", env)
	}
	if c.Scanner != ScannerClamAV && c.Scanner != "" {
		v.addf("SCANNER", "must be clamav when APP_ENV is %s", env)
	}
	if c.StorageDriver == StorageFS {
		v.addf("STORAGE_DRIVER", "must be s3 when APP_ENV is %s", env)
	}
	if !c.CookieSecure {
		v.addf("COOKIE_SECURE", "must be true when APP_ENV is %s", env)
	}
	if !strings.HasPrefix(c.SessionCookieName, "__Host-") {
		v.addf("SESSION_COOKIE_NAME", "must start with __Host- when APP_ENV is %s", env)
	}
	if hasScheme(c.PublicWebOrigin, "http") {
		v.addf("PUBLIC_WEB_ORIGIN", "must use https when APP_ENV is %s", env)
	}
	if hasScheme(c.APIPublicURL, "http") {
		v.addf("API_PUBLIC_URL", "must use https when APP_ENV is %s", env)
	}
	if hasScheme(c.MediaPublicBaseURL, "http") {
		v.addf("MEDIA_PUBLIC_BASE_URL", "must use https when APP_ENV is %s", env)
	}
	if c.MailDriver == MailSMTP && !c.SMTPStartTLS && !isLoopback(c.SMTPHost) {
		v.addf("SMTP_STARTTLS", "must be true when APP_ENV is %s, unless the relay is on this machine: "+
			"password links would travel in clear text", env)
	}
	// The address of a trusted proxy is the one thing that keeps a caller from
	// naming its own address in X-Forwarded-For.
	for _, prefix := range c.TrustedProxies {
		if prefix.Bits() == 0 {
			v.addf("TRUSTED_PROXY_CIDRS", "must not contain %s when APP_ENV is %s: "+
				"any caller could choose the address it is counted under", prefix, env)
		}
	}
	// A signed link is the permission to read a private document: it must not
	// travel in clear text between the browser and the storage service.
	if c.StorageDriver == StorageS3 && c.S3Endpoint != "" && !c.signedLinksUseTLS() {
		v.addf("S3_PRESIGN_ENDPOINT", "must be an https address when APP_ENV is %s: "+
			"signed links to private files are issued for it, or for S3_ENDPOINT when it is empty", env)
	}
	if slices.ContainsFunc(c.WebAuthnRPOrigins, func(o string) bool { return hasScheme(o, "http") }) {
		v.addf("WEBAUTHN_RP_ORIGINS", "must use https when APP_ENV is %s", env)
	}
	if c.RunWorkersInAPI {
		v.addf("RUN_WORKERS_IN_API", "must be false when APP_ENV is %s: run `alder worker` as its own process", env)
	}
	if c.WeakPasswordHash() && !v.reported("PASSWORD_HASH_MEMORY_KIB") && !v.reported("PASSWORD_HASH_ITERATIONS") {
		v.addf("PASSWORD_HASH_MEMORY_KIB", "and PASSWORD_HASH_ITERATIONS are too weak when APP_ENV is %s: "+
			"use at least %d KiB with %d iterations, or %d KiB with one", env,
			minPasswordHashMemoryKiB, minPasswordHashIterationsLowerMem, minPasswordHashMemoryOnePassKiB)
	}
	c.checkNoTestKeys(v)
}

// checkNoTestKeys refuses the keys returned by ForTest, which are public.
func (c Config) checkNoTestKeys(v *validator) {
	published := func(key []byte) bool {
		return slices.ContainsFunc(testKeys(), func(k []byte) bool { return sameKey(k, key) })
	}
	for _, id := range sortedKeyIDs(c.DataEncryptionKeys) {
		if published(c.DataEncryptionKeys[id]) {
			v.addf("DATA_ENCRYPTION_KEYS", "key %q is a published test key; generate a new one", id)
		}
	}
	if published(c.BlindIndexKey) {
		v.addf("BLIND_INDEX_KEY", "is a published test key; generate a new one")
	}
	if published(c.URLSigningKey) {
		v.addf("URL_SIGNING_KEY", "is a published test key; generate a new one")
	}
}

// parseOrigin accepts exactly scheme://host[:port] with an http or https scheme,
// the form browsers send in the Origin header.
func parseOrigin(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("must be an origin such as https://example.com")
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, errors.New("must be an origin only (scheme, host and optional port; no path or trailing slash)")
	}
	return u, nil
}

func parseHTTPURL(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("must be an absolute http or https URL")
	}
	if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, errors.New("must not contain credentials, a query or a fragment")
	}
	return u, nil
}

// isLoopback reports whether host is this machine.
func isLoopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func hasScheme(raw string, schemes ...string) bool {
	u, err := url.Parse(raw)
	return err == nil && slices.Contains(schemes, u.Scheme)
}

func isPort(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n >= 0 && n <= 65535
}

// isCookieName reports whether s is an RFC 6265 cookie name (an HTTP token).
func isCookieName(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if c := s[i]; c <= ' ' || c >= 0x7f || strings.IndexByte(`()<>@,;:\"/[]?={}`, c) >= 0 {
			return false
		}
	}
	return true
}
