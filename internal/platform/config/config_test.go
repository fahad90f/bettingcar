package config

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// Keys for the tests that build a deployed configuration. They are not the keys
// returned by ForTest, which a deployed environment refuses.
var (
	keyA = bytes.Repeat([]byte{0xA1}, KeyLen)
	keyB = bytes.Repeat([]byte{0xB2}, KeyLen)
	keyC = bytes.Repeat([]byte{0xC3}, KeyLen)
	keyD = bytes.Repeat([]byte{0xD4}, KeyLen)
)

func b64(key []byte) string { return base64.StdEncoding.EncodeToString(key) }

// localVars is what a developer's .env looks like.
func localVars() map[string]string {
	return map[string]string{
		"DEMO_MODE":                  "true",
		"PUBLIC_WEB_ORIGIN":          "http://localhost:3000",
		"API_PUBLIC_URL":             "http://localhost:8080",
		"DATABASE_URL":               "postgres://alder:alder_local_only@127.0.0.1:5432/alder_dev?sslmode=disable",
		"COOKIE_SECURE":              "false",
		"DATA_ENCRYPTION_KEYS":       "k1:" + b64(keyA) + ",k2:" + b64(keyB),
		"DATA_ENCRYPTION_ACTIVE_KEY": "k2",
		"BLIND_INDEX_KEY":            b64(keyC),
		"URL_SIGNING_KEY":            b64(keyD),
		"STORAGE_DRIVER":             "fs",
		"MAIL_DRIVER":                "capture",
		"MAIL_FROM":                  "Alder Motor Auctions <no-reply@alder.example>",
		"SMS_DRIVER":                 "capture",
		"PAYMENTS_PROVIDER":          "sandbox",
		"SANDBOX_WEBHOOK_SECRET":     "local-webhook-secret",
		"SCANNER":                    "signature-stub",
	}
}

// productionVars is a configuration a production process may start with.
func productionVars() map[string]string {
	return map[string]string{
		"APP_ENV":                    "production",
		"PUBLIC_WEB_ORIGIN":          "https://alder.example",
		"API_PUBLIC_URL":             "https://alder.example/api",
		"DATABASE_URL":               "postgres://alder_app:s3cret@db.internal:5432/alder?sslmode=verify-full",
		"SESSION_COOKIE_NAME":        "__Host-alder_session",
		"DATA_ENCRYPTION_KEYS":       "2026-01:" + b64(keyA),
		"DATA_ENCRYPTION_ACTIVE_KEY": "2026-01",
		"BLIND_INDEX_KEY":            b64(keyC),
		"URL_SIGNING_KEY":            b64(keyD),
		"STORAGE_DRIVER":             "s3",
		"S3_ENDPOINT":                "s3.eu-central-1.amazonaws.com",
		"S3_REGION":                  "eu-central-1",
		"S3_ACCESS_KEY_ID":           "AKIAEXAMPLE",
		"S3_SECRET_ACCESS_KEY":       "s3-secret-access-key",
		"S3_PRIVATE_BUCKET":          "alder-private",
		"S3_PUBLIC_BUCKET":           "alder-public",
		"MEDIA_PUBLIC_BASE_URL":      "https://media.alder.example",
		"MAIL_DRIVER":                "smtp",
		"SMTP_HOST":                  "smtp.alder.example",
		"SMTP_USERNAME":              "mailer",
		"SMTP_PASSWORD":              "smtp-password",
		"MAIL_FROM":                  "Alder Motor Auctions <no-reply@alder.example>",
		"SMS_DRIVER":                 "none",
		"PAYMENTS_PROVIDER":          "none",
		"SCANNER":                    "clamav",
		"CLAMAV_ADDR":                "clamav.internal:3310",
		"REDIS_URL":                  "rediss://:redis-password@redis.internal:6379/0",
	}
}

// localS3Vars is a developer's .env pointed at the MinIO of docker-compose.yml,
// which the API reaches under one name and the browser under another.
func localS3Vars() map[string]string {
	return with(localVars(), map[string]string{
		"STORAGE_DRIVER":        "s3",
		"S3_ENDPOINT":           "minio:9000",
		"S3_USE_TLS":            "false",
		"S3_PATH_STYLE":         "true",
		"S3_PRESIGN_ENDPOINT":   "http://localhost:9000",
		"S3_ACCESS_KEY_ID":      "alder_local",
		"S3_SECRET_ACCESS_KEY":  "alder_local_only",
		"S3_PRIVATE_BUCKET":     "alder-private",
		"S3_PUBLIC_BUCKET":      "alder-public",
		"MEDIA_PUBLIC_BASE_URL": "http://localhost:9000/alder-public",
	})
}

func with(base map[string]string, overrides map[string]string) map[string]string {
	vars := maps.Clone(base)
	maps.Copy(vars, overrides)
	return vars
}

func problemsOf(t *testing.T, err error) []string {
	t.Helper()
	if err == nil {
		return nil
	}
	var invalid *ValidationError
	if !errors.As(err, &invalid) {
		t.Fatalf("Validate returned %T, want *ValidationError", err)
	}
	return invalid.Problems
}

func TestParseDefaults(t *testing.T) {
	c := parse(map[string]string{}, false)

	if c.Env != EnvLocal || c.HTTPAddr != ":8080" || c.SessionCookieName != "alder_session" {
		t.Errorf("env=%q addr=%q cookie=%q", c.Env, c.HTTPAddr, c.SessionCookieName)
	}
	if !c.CookieSecure || !c.S3UseTLS || !c.SMTPStartTLS {
		t.Error("COOKIE_SECURE, S3_USE_TLS and SMTP_STARTTLS must default to true")
	}
	if c.DemoMode || c.PaymentsLiveEnabled || c.RunWorkersInAPI || c.S3PathStyle {
		t.Error("DEMO_MODE, PAYMENTS_LIVE_ENABLED, RUN_WORKERS_IN_API and S3_PATH_STYLE must default to false")
	}
	if c.S3PresignEndpoint != "" {
		t.Errorf("S3_PRESIGN_ENDPOINT defaults to %q, want none", c.S3PresignEndpoint)
	}
	if c.StorageFSRoot != "./var/storage" || c.SMTPPort != 587 || c.LogLevel != slog.LevelInfo {
		t.Errorf("fs root=%q smtp port=%d log level=%v", c.StorageFSRoot, c.SMTPPort, c.LogLevel)
	}
	wantProxies := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}
	if !slices.Equal(c.TrustedProxies, wantProxies) {
		t.Errorf("trusted proxies = %v, want %v", c.TrustedProxies, wantProxies)
	}
	if len(c.loadProblems) != 0 {
		t.Errorf("defaults produced problems: %v", c.loadProblems)
	}
}

func TestParseReadsEveryVariable(t *testing.T) {
	c := parse(with(productionVars(), map[string]string{
		"HTTP_ADDR":              "0.0.0.0:9000",
		"TRUSTED_PROXY_CIDRS":    "10.0.0.0/8, 192.168.1.7 ,fd00::/8",
		"DATA_ENCRYPTION_KEYS":   "old:" + b64(keyB) + ", new:" + base64.RawURLEncoding.EncodeToString(keyA),
		"S3_USE_TLS":             "false",
		"S3_PATH_STYLE":          "true",
		"S3_PRESIGN_ENDPOINT":    "https://files.alder.example",
		"SMTP_PORT":              "2525",
		"SMTP_STARTTLS":          "off",
		"WEBAUTHN_RP_ID":         "alder.example",
		"WEBAUTHN_RP_NAME":       "Alder Motor Auctions",
		"WEBAUTHN_RP_ORIGINS":    "https://alder.example,https://www.alder.example",
		"LOG_LEVEL":              "debug",
		"RUN_WORKERS_IN_API":     "YES",
		"SANDBOX_WEBHOOK_SECRET": "whsec",
	}), false)

	if len(c.loadProblems) != 0 {
		t.Fatalf("unexpected problems: %v", c.loadProblems)
	}
	wantProxies := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.168.1.7/32"), netip.MustParsePrefix("fd00::/8"),
	}
	if !slices.Equal(c.TrustedProxies, wantProxies) {
		t.Errorf("trusted proxies = %v, want %v", c.TrustedProxies, wantProxies)
	}
	if !bytes.Equal(c.DataEncryptionKeys["old"], keyB) || !bytes.Equal(c.DataEncryptionKeys["new"], keyA) {
		t.Errorf("data keys not decoded: %d keys", len(c.DataEncryptionKeys))
	}
	if !bytes.Equal(c.BlindIndexKey, keyC) || !bytes.Equal(c.URLSigningKey, keyD) {
		t.Error("blind index or URL signing key not decoded")
	}
	checks := map[string]bool{
		"env":         c.Env == EnvProduction && c.IsProduction() && !c.IsLocal(),
		"addr":        c.HTTPAddr == "0.0.0.0:9000",
		"s3":          c.S3Endpoint == "s3.eu-central-1.amazonaws.com" && c.S3Region == "eu-central-1" && !c.S3UseTLS && c.S3PrivateBucket == "alder-private" && c.S3PublicBucket == "alder-public",
		"s3 secrets":  c.S3AccessKeyID == "AKIAEXAMPLE" && c.S3SecretAccessKey == "s3-secret-access-key",
		"s3 browsers": c.S3PathStyle && c.S3PresignEndpoint == "https://files.alder.example",
		"media":       c.MediaPublicBaseURL == "https://media.alder.example",
		"smtp":        c.SMTPHost == "smtp.alder.example" && c.SMTPPort == 2525 && !c.SMTPStartTLS && c.SMTPUsername == "mailer" && c.SMTPPassword == "smtp-password",
		"drivers":     c.MailDriver == MailSMTP && c.SMSDriver == SMSNone && c.PaymentsProvider == PaymentsNone && c.Scanner == ScannerClamAV && c.StorageDriver == StorageS3,
		"clamav":      c.ClamAVAddr == "clamav.internal:3310",
		"redis":       c.RedisURL == "rediss://:redis-password@redis.internal:6379/0",
		"webauthn":    c.WebAuthnRPID == "alder.example" && c.WebAuthnRPName == "Alder Motor Auctions" && slices.Equal(c.WebAuthnRPOrigins, []string{"https://alder.example", "https://www.alder.example"}),
		"log level":   c.LogLevel == slog.LevelDebug,
		"workers":     c.RunWorkersInAPI,
		"webhook":     c.SandboxWebhookSecret == "whsec",
		"cookie":      c.SessionCookieName == "__Host-alder_session" && c.CookieSecure,
		"active key":  c.DataEncryptionActiveKey == "2026-01",
		"public urls": c.PublicWebOrigin == "https://alder.example" && c.APIPublicURL == "https://alder.example/api",
	}
	for name, ok := range checks {
		if !ok {
			t.Errorf("%s not read correctly", name)
		}
	}
}

func TestWebAuthnDefaultsFollowTheWebOrigin(t *testing.T) {
	c := parse(with(localVars(), map[string]string{"PUBLIC_WEB_ORIGIN": "https://auctions.alder.example:8443"}), false)
	if c.WebAuthnRPID != "auctions.alder.example" {
		t.Errorf("relying party id = %q, want the origin's host without the port", c.WebAuthnRPID)
	}
	if !slices.Equal(c.WebAuthnRPOrigins, []string{"https://auctions.alder.example:8443"}) {
		t.Errorf("relying party origins = %v", c.WebAuthnRPOrigins)
	}
}

func TestUnparsableValuesAreReportedOnceAndKeepTheSafeDefault(t *testing.T) {
	c := parse(with(localVars(), map[string]string{
		"COOKIE_SECURE":         "nope",
		"PAYMENTS_LIVE_ENABLED": "maybe",
		"SMTP_PORT":             "smtp",
		"TRUSTED_PROXY_CIDRS":   "10.0.0.0/8,not-an-ip",
		"BLIND_INDEX_KEY":       "***not base64***",
		"DATA_ENCRYPTION_KEYS":  "k1:" + b64(keyA) + ",k1:" + b64(keyB) + ",bad id:AAAA,missing-colon,k3:%%%",
		"LOG_LEVEL":             "loud",
	}), false)

	if !c.CookieSecure || c.PaymentsLiveEnabled || c.SMTPPort != 587 || c.LogLevel != slog.LevelInfo {
		t.Error("an unparsable value must leave the default in place")
	}
	want := []string{
		"COOKIE_SECURE must be true or false",
		"TRUSTED_PROXY_CIDRS contains \"not-an-ip\", which is not an IP address or CIDR range",
		"DATA_ENCRYPTION_KEYS lists key id \"k1\" more than once",
		"DATA_ENCRYPTION_KEYS entry 3 is not an id:base64 pair (ids use letters, digits, '.', '_' and '-', at most 32)",
		"DATA_ENCRYPTION_KEYS entry 4 is not an id:base64 pair (ids use letters, digits, '.', '_' and '-', at most 32)",
		"DATA_ENCRYPTION_KEYS key \"k3\" is not valid base64",
		"BLIND_INDEX_KEY is not valid base64",
		"SMTP_PORT must be a whole number",
		"PAYMENTS_LIVE_ENABLED must be true or false",
		"LOG_LEVEL must be debug, info, warn or error",
	}
	got := problemsOf(t, c.Validate())
	for _, problem := range want {
		if n := count(got, problem); n != 1 {
			t.Errorf("problem %q reported %d times, want once\nall problems:\n  %s", problem, n, strings.Join(got, "\n  "))
		}
	}
	if slices.ContainsFunc(got, func(p string) bool { return strings.HasPrefix(p, "BLIND_INDEX_KEY is required") }) {
		t.Error("a key that failed to parse must not also be reported as missing")
	}
}

func TestValidConfigurations(t *testing.T) {
	configs := map[string]Config{
		"local":      parse(localVars(), false),
		"local s3":   parse(localS3Vars(), false),
		"s3 by host": parse(with(localS3Vars(), map[string]string{"S3_PRESIGN_ENDPOINT": "files.alder.test:9000"}), false),
		"production with a presign endpoint": parse(with(productionVars(), map[string]string{
			"S3_ENDPOINT": "http://minio.internal:9000", "S3_PATH_STYLE": "true",
			"S3_PRESIGN_ENDPOINT": "https://files.alder.example",
		}), false),
		"test":       parse(with(localVars(), map[string]string{"APP_ENV": "test"}), false),
		"production": parse(productionVars(), false),
		"staging":    parse(with(productionVars(), map[string]string{"APP_ENV": "staging"}), false),
		"ForTest":    ForTest(),
	}
	for name, c := range configs {
		if err := c.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateRules(t *testing.T) {
	tests := []struct {
		name string
		vars map[string]string
		want string
	}{
		{"unknown environment", with(localVars(), map[string]string{"APP_ENV": "prod"}),
			`APP_ENV must be one of local, test, staging, production (got "prod")`},
		{"address without a port", with(localVars(), map[string]string{"HTTP_ADDR": "localhost"}),
			"HTTP_ADDR must be host:port or :port"},
		{"address with a bad port", with(localVars(), map[string]string{"HTTP_ADDR": ":http"}),
			"HTTP_ADDR must be host:port or :port"},
		{"missing web origin", with(localVars(), map[string]string{"PUBLIC_WEB_ORIGIN": ""}),
			"PUBLIC_WEB_ORIGIN is required"},
		{"web origin with a trailing slash", with(localVars(), map[string]string{"PUBLIC_WEB_ORIGIN": "http://localhost:3000/"}),
			"PUBLIC_WEB_ORIGIN must be an origin only (scheme, host and optional port; no path or trailing slash)"},
		{"web origin without a scheme", with(localVars(), map[string]string{"PUBLIC_WEB_ORIGIN": "localhost:3000"}),
			"PUBLIC_WEB_ORIGIN must be an origin such as https://example.com"},
		{"missing API URL", with(localVars(), map[string]string{"API_PUBLIC_URL": ""}),
			"API_PUBLIC_URL is required"},
		{"relative API URL", with(localVars(), map[string]string{"API_PUBLIC_URL": "/api"}),
			"API_PUBLIC_URL must be an absolute http or https URL"},
		{"missing database URL", with(localVars(), map[string]string{"DATABASE_URL": ""}),
			"DATABASE_URL is required"},
		{"database URL for another engine", with(localVars(), map[string]string{"DATABASE_URL": "mysql://root:hunter2@db/alder"}),
			"DATABASE_URL must be a postgres:// URL"},
		{"redis URL with the wrong scheme", with(localVars(), map[string]string{"REDIS_URL": "http://cache:6379"}),
			"REDIS_URL must be a redis://, rediss:// or unix:// URL"},
		{"media base URL without a scheme", with(localVars(), map[string]string{"MEDIA_PUBLIC_BASE_URL": "media.alder.example"}),
			"MEDIA_PUBLIC_BASE_URL must be an absolute http or https URL"},
		{"cookie name with a space", with(localVars(), map[string]string{"SESSION_COOKIE_NAME": "alder session"}),
			"SESSION_COOKIE_NAME is not a valid cookie name"},
		{"prefixed cookie without Secure", with(localVars(), map[string]string{"SESSION_COOKIE_NAME": "__Host-alder_session"}),
			"COOKIE_SECURE must be true when SESSION_COOKIE_NAME starts with __Host- or __Secure-"},

		{"no data keys", with(localVars(), map[string]string{"DATA_ENCRYPTION_KEYS": ""}),
			"DATA_ENCRYPTION_KEYS is required (id:base64 pairs of 32-byte keys)"},
		{"short data key", with(localVars(), map[string]string{"DATA_ENCRYPTION_KEYS": "k1:" + b64(keyA[:16]) + ",k2:" + b64(keyB)}),
			`DATA_ENCRYPTION_KEYS key "k1" must be exactly 32 bytes (got 16)`},
		{"no active key", with(localVars(), map[string]string{"DATA_ENCRYPTION_ACTIVE_KEY": ""}),
			"DATA_ENCRYPTION_ACTIVE_KEY is required"},
		{"active key not in the keyring", with(localVars(), map[string]string{"DATA_ENCRYPTION_ACTIVE_KEY": "k9"}),
			`DATA_ENCRYPTION_ACTIVE_KEY names key "k9", which is not in DATA_ENCRYPTION_KEYS`},
		{"no blind index key", with(localVars(), map[string]string{"BLIND_INDEX_KEY": ""}),
			"BLIND_INDEX_KEY is required (base64 of 32 random bytes)"},
		{"long blind index key", with(localVars(), map[string]string{"BLIND_INDEX_KEY": b64(append(slices.Clone(keyC), 1))}),
			"BLIND_INDEX_KEY must be exactly 32 bytes (got 33)"},
		{"no URL signing key", with(localVars(), map[string]string{"URL_SIGNING_KEY": ""}),
			"URL_SIGNING_KEY is required (base64 of 32 random bytes)"},
		{"blind index key reuses a data key", with(localVars(), map[string]string{"BLIND_INDEX_KEY": b64(keyA)}),
			`BLIND_INDEX_KEY must not reuse data encryption key "k1"`},
		{"URL signing key reuses a retired data key", with(localVars(), map[string]string{"URL_SIGNING_KEY": b64(keyB)}),
			`URL_SIGNING_KEY must not reuse data encryption key "k2"`},
		{"URL signing key equals the blind index key", with(localVars(), map[string]string{"URL_SIGNING_KEY": b64(keyC)}),
			"URL_SIGNING_KEY must not be the same key as BLIND_INDEX_KEY"},

		{"no storage driver", with(localVars(), map[string]string{"STORAGE_DRIVER": ""}),
			"STORAGE_DRIVER is required"},
		{"unknown storage driver", with(localVars(), map[string]string{"STORAGE_DRIVER": "gcs"}),
			`STORAGE_DRIVER must be one of fs, s3 (got "gcs")`},
		{"s3 without credentials", with(localVars(), map[string]string{"STORAGE_DRIVER": "s3", "S3_ENDPOINT": "localhost:9000", "S3_PRIVATE_BUCKET": "a", "S3_PUBLIC_BUCKET": "b"}),
			"S3_SECRET_ACCESS_KEY is required"},
		{"one bucket for private and public files", with(productionVars(), map[string]string{"S3_PUBLIC_BUCKET": "alder-private"}),
			"S3_PUBLIC_BUCKET must be a different bucket from S3_PRIVATE_BUCKET"},
		{"s3 without a public address for renditions", with(localS3Vars(), map[string]string{"MEDIA_PUBLIC_BASE_URL": ""}),
			"MEDIA_PUBLIC_BASE_URL is required"},
		{"s3 endpoint with a path", with(localS3Vars(), map[string]string{"S3_ENDPOINT": "http://127.0.0.1:9000/alder"}),
			"S3_ENDPOINT must be host[:port] or http(s)://host[:port]"},
		{"s3 path style that is not a boolean", with(localS3Vars(), map[string]string{"S3_PATH_STYLE": "path"}),
			"S3_PATH_STYLE must be true or false"},
		{"presign endpoint with a path", with(localS3Vars(), map[string]string{"S3_PRESIGN_ENDPOINT": "http://localhost:9000/alder-private"}),
			"S3_PRESIGN_ENDPOINT must be host[:port] or http(s)://host[:port]"},
		{"presign endpoint with credentials", with(localS3Vars(), map[string]string{"S3_PRESIGN_ENDPOINT": "http://alder_local:hunter2@localhost:9000"}),
			"S3_PRESIGN_ENDPOINT must be host[:port] or http(s)://host[:port]"},
		{"presign endpoint with another scheme", with(localS3Vars(), map[string]string{"S3_PRESIGN_ENDPOINT": "s3://alder-private"}),
			"S3_PRESIGN_ENDPOINT must be host[:port] or http(s)://host[:port]"},

		{"unknown mail driver", with(localVars(), map[string]string{"MAIL_DRIVER": "sendgrid"}),
			`MAIL_DRIVER must be one of capture, smtp, none (got "sendgrid")`},
		{"smtp without a host", with(localVars(), map[string]string{"MAIL_DRIVER": "smtp"}),
			"SMTP_HOST is required"},
		{"smtp port out of range", with(localVars(), map[string]string{"MAIL_DRIVER": "smtp", "SMTP_HOST": "smtp", "SMTP_PORT": "70000"}),
			"SMTP_PORT must be between 1 and 65535"},
		{"smtp user without a password", with(localVars(), map[string]string{"MAIL_DRIVER": "smtp", "SMTP_HOST": "smtp", "SMTP_USERNAME": "mailer"}),
			"SMTP_USERNAME and SMTP_PASSWORD must be set together"},
		{"no sender address", with(localVars(), map[string]string{"MAIL_FROM": ""}),
			"MAIL_FROM is required"},
		{"sender is not an address", with(localVars(), map[string]string{"MAIL_FROM": "the auction house"}),
			"MAIL_FROM must be an email address, optionally with a display name"},
		{"unknown sms driver", with(localVars(), map[string]string{"SMS_DRIVER": "twilio"}),
			`SMS_DRIVER must be one of capture, none (got "twilio")`},

		{"unknown payments provider", with(localVars(), map[string]string{"PAYMENTS_PROVIDER": "stripe"}),
			`PAYMENTS_PROVIDER must be one of sandbox, none (got "stripe")`},
		{"sandbox without a webhook secret", with(localVars(), map[string]string{"SANDBOX_WEBHOOK_SECRET": ""}),
			"SANDBOX_WEBHOOK_SECRET is required"},
		{"live payments, local", with(localVars(), map[string]string{"PAYMENTS_LIVE_ENABLED": "true"}),
			"PAYMENTS_LIVE_ENABLED must be false: no live payment provider is integrated, and live money movement stays disabled until one has been chosen and reviewed"},
		{"live payments, production", with(productionVars(), map[string]string{"PAYMENTS_LIVE_ENABLED": "true"}),
			"PAYMENTS_LIVE_ENABLED must be false: no live payment provider is integrated, and live money movement stays disabled until one has been chosen and reviewed"},

		{"unknown scanner", with(localVars(), map[string]string{"SCANNER": "virustotal"}),
			`SCANNER must be one of clamav, signature-stub, none (got "virustotal")`},
		{"clamav without an address", with(localVars(), map[string]string{"SCANNER": "clamav"}),
			"CLAMAV_ADDR is required"},

		{"relying party id with a scheme", with(localVars(), map[string]string{"WEBAUTHN_RP_ID": "http://localhost"}),
			"WEBAUTHN_RP_ID must be a bare domain such as example.com, without scheme or port"},
		{"relying party origin with a path", with(localVars(), map[string]string{"WEBAUTHN_RP_ORIGINS": "http://localhost:3000/sign-in"}),
			`WEBAUTHN_RP_ORIGINS contains "http://localhost:3000/sign-in": must be an origin only (scheme, host and optional port; no path or trailing slash)`},
		{"relying party origin on another domain", with(localVars(), map[string]string{"WEBAUTHN_RP_ID": "alder.example", "WEBAUTHN_RP_ORIGINS": "https://alder.example,https://evil-alder.example"}),
			`WEBAUTHN_RP_ORIGINS contains "https://evil-alder.example", which is outside the relying party domain "alder.example"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := problemsOf(t, parse(tt.vars, false).Validate())
			if !slices.Contains(got, tt.want) {
				t.Errorf("missing problem %q\ngot:\n  %s", tt.want, strings.Join(got, "\n  "))
			}
		})
	}
}

func TestDeployedEnvironmentsRefuseLocalConveniences(t *testing.T) {
	tests := []struct {
		name string
		vars map[string]string
		want string // %s is the environment
	}{
		{"demo mode", map[string]string{"DEMO_MODE": "true"}, "DEMO_MODE must be false when APP_ENV is %s"},
		{"payment sandbox", map[string]string{"PAYMENTS_PROVIDER": "sandbox", "SANDBOX_WEBHOOK_SECRET": "x"},
			"PAYMENTS_PROVIDER must not be sandbox when APP_ENV is %s"},
		{"captured mail", map[string]string{"MAIL_DRIVER": "capture"},
			"MAIL_DRIVER must not be capture when APP_ENV is %s: captured mail is never delivered"},
		{"captured sms", map[string]string{"SMS_DRIVER": "capture"},
			"SMS_DRIVER must not be capture when APP_ENV is %s: captured messages are never delivered"},
		{"stub scanner", map[string]string{"SCANNER": "signature-stub"}, "SCANNER must be clamav when APP_ENV is %s"},
		{"no scanner", map[string]string{"SCANNER": "none"}, "SCANNER must be clamav when APP_ENV is %s"},
		{"filesystem storage", map[string]string{"STORAGE_DRIVER": "fs"}, "STORAGE_DRIVER must be s3 when APP_ENV is %s"},
		{"signed links over plain HTTP", map[string]string{"S3_PRESIGN_ENDPOINT": "http://files.alder.example"},
			"S3_PRESIGN_ENDPOINT must be an https address when APP_ENV is %s: signed links to private files are issued for it, or for S3_ENDPOINT when it is empty"},
		{"signed links for a plain HTTP service", map[string]string{"S3_ENDPOINT": "minio.internal:9000", "S3_USE_TLS": "false"},
			"S3_PRESIGN_ENDPOINT must be an https address when APP_ENV is %s: signed links to private files are issued for it, or for S3_ENDPOINT when it is empty"},
		{"insecure cookie", map[string]string{"COOKIE_SECURE": "false", "SESSION_COOKIE_NAME": "alder_session"},
			"COOKIE_SECURE must be true when APP_ENV is %s"},
		{"cookie without the host prefix", map[string]string{"SESSION_COOKIE_NAME": "alder_session"},
			"SESSION_COOKIE_NAME must start with __Host- when APP_ENV is %s"},
		{"cookie with only the secure prefix", map[string]string{"SESSION_COOKIE_NAME": "__Secure-alder_session"},
			"SESSION_COOKIE_NAME must start with __Host- when APP_ENV is %s"},
		{"plain HTTP web origin", map[string]string{"PUBLIC_WEB_ORIGIN": "http://alder.example"},
			"PUBLIC_WEB_ORIGIN must use https when APP_ENV is %s"},
		{"plain HTTP API URL", map[string]string{"API_PUBLIC_URL": "http://alder.example/api"},
			"API_PUBLIC_URL must use https when APP_ENV is %s"},
		{"plain HTTP passkey origin", map[string]string{"WEBAUTHN_RP_ORIGINS": "http://alder.example"},
			"WEBAUTHN_RP_ORIGINS must use https when APP_ENV is %s"},
		{"workers inside the API", map[string]string{"RUN_WORKERS_IN_API": "true"},
			"RUN_WORKERS_IN_API must be false when APP_ENV is %s: run `alder worker` as its own process"},
		{"mail in clear text", map[string]string{"SMTP_STARTTLS": "false"},
			"SMTP_STARTTLS must be true when APP_ENV is %s, unless the relay is on this machine: password links would travel in clear text"},
		{"every IPv4 address a trusted proxy", map[string]string{"TRUSTED_PROXY_CIDRS": "10.0.0.0/8,0.0.0.0/0"},
			"TRUSTED_PROXY_CIDRS must not contain 0.0.0.0/0 when APP_ENV is %s: any caller could choose the address it is counted under"},
		{"every IPv6 address a trusted proxy", map[string]string{"TRUSTED_PROXY_CIDRS": "::/0"},
			"TRUSTED_PROXY_CIDRS must not contain ::/0 when APP_ENV is %s: any caller could choose the address it is counted under"},
		{"photographs over plain HTTP", map[string]string{"MEDIA_PUBLIC_BASE_URL": "http://media.alder.example"},
			"MEDIA_PUBLIC_BASE_URL must use https when APP_ENV is %s"},
	}
	for _, env := range []string{"staging", "production"} {
		for _, tt := range tests {
			t.Run(env+"/"+tt.name, func(t *testing.T) {
				vars := with(with(productionVars(), tt.vars), map[string]string{"APP_ENV": env})
				got := problemsOf(t, parse(vars, false).Validate())
				if want := fmt.Sprintf(tt.want, env); !slices.Contains(got, want) {
					t.Errorf("missing problem %q\ngot:\n  %s", want, strings.Join(got, "\n  "))
				}
			})
		}
	}
}

func TestLocalConveniencesAreAllowedLocally(t *testing.T) {
	// The same settings that a deployed environment refuses are the local defaults.
	for _, env := range []string{"local", "test"} {
		vars := with(localVars(), map[string]string{"APP_ENV": env, "RUN_WORKERS_IN_API": "true"})
		if err := parse(vars, false).Validate(); err != nil {
			t.Errorf("%s: %v", env, err)
		}
	}
}

// A relay on the same machine takes the mail over the loopback interface.
func TestADeployedServiceMayUseALocalRelayInClearText(t *testing.T) {
	for _, host := range []string{"localhost", "127.0.0.1", "::1"} {
		vars := with(productionVars(), map[string]string{"SMTP_HOST": host, "SMTP_STARTTLS": "false"})
		if err := parse(vars, false).Validate(); err != nil {
			t.Errorf("%s: %v", host, err)
		}
	}
}

func TestPublishedTestKeysAreRefusedWhenDeployed(t *testing.T) {
	fixed := ForTest()
	vars := with(productionVars(), map[string]string{
		"DATA_ENCRYPTION_KEYS":       "live:" + b64(keyA) + ",copied:" + b64(fixed.DataEncryptionKeys["test-1"]),
		"DATA_ENCRYPTION_ACTIVE_KEY": "live",
		"BLIND_INDEX_KEY":            b64(fixed.BlindIndexKey),
		"URL_SIGNING_KEY":            b64(fixed.URLSigningKey),
	})
	got := problemsOf(t, parse(vars, false).Validate())
	want := []string{
		`DATA_ENCRYPTION_KEYS key "copied" is a published test key; generate a new one`,
		"BLIND_INDEX_KEY is a published test key; generate a new one",
		"URL_SIGNING_KEY is a published test key; generate a new one",
	}
	if !slices.Equal(got, want) {
		t.Errorf("problems:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestValidateReportsEveryProblemAtOnce(t *testing.T) {
	c := parse(map[string]string{"APP_ENV": "production", "DEMO_MODE": "true", "COOKIE_SECURE": "false"}, false)
	err := c.Validate()
	got := problemsOf(t, err)

	want := []string{
		"PUBLIC_WEB_ORIGIN is required",
		"API_PUBLIC_URL is required",
		"DATABASE_URL is required",
		"DATA_ENCRYPTION_KEYS is required (id:base64 pairs of 32-byte keys)",
		"DATA_ENCRYPTION_ACTIVE_KEY is required",
		"BLIND_INDEX_KEY is required (base64 of 32 random bytes)",
		"URL_SIGNING_KEY is required (base64 of 32 random bytes)",
		"STORAGE_DRIVER is required",
		"MAIL_DRIVER is required",
		"SMS_DRIVER is required",
		"PAYMENTS_PROVIDER is required",
		"SCANNER is required",
		"DEMO_MODE must be false when APP_ENV is production",
		"COOKIE_SECURE must be true when APP_ENV is production",
		"SESSION_COOKIE_NAME must start with __Host- when APP_ENV is production",
	}
	if !slices.Equal(got, want) {
		t.Errorf("problems:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if !strings.HasPrefix(err.Error(), "invalid configuration (15 problems):\n  - PUBLIC_WEB_ORIGIN is required\n  - ") {
		t.Errorf("error text = %q", err.Error())
	}
}

func TestValidationErrorWithOneProblem(t *testing.T) {
	err := parse(with(localVars(), map[string]string{"SCANNER": ""}), false).Validate()
	if want := "invalid configuration (1 problem):\n  - SCANNER is required"; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestProblemsNeverEchoCredentials(t *testing.T) {
	vars := with(localVars(), map[string]string{
		"DATABASE_URL": "mysql://root:hunter2@db/alder",
		"REDIS_URL":    "http://:hunter2@cache:6379",
	})
	err := parse(vars, false).Validate()
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error exposes a password or is missing: %v", err)
	}
}

func TestEnvironmentPredicates(t *testing.T) {
	tests := []struct {
		env          Env
		demoMode     bool
		local, prod  bool
		demoFeatures bool
	}{
		{EnvLocal, true, true, false, true},
		{EnvLocal, false, true, false, false},
		{EnvTest, true, false, false, true},
		{EnvTest, false, false, false, false},
		{EnvStaging, true, false, false, false},
		{EnvStaging, false, false, false, false},
		{EnvProduction, true, false, true, false},
		{EnvProduction, false, false, true, false},
		{Env("unknown"), true, false, false, false},
	}
	for _, tt := range tests {
		c := Config{Env: tt.env, DemoMode: tt.demoMode}
		if c.IsLocal() != tt.local || c.IsProduction() != tt.prod || c.DemoEnabled() != tt.demoFeatures {
			t.Errorf("env=%s demo=%v: IsLocal=%v IsProduction=%v DemoEnabled=%v, want %v %v %v",
				tt.env, tt.demoMode, c.IsLocal(), c.IsProduction(), c.DemoEnabled(), tt.local, tt.prod, tt.demoFeatures)
		}
	}
}

func TestConfigNeverPrintsSecrets(t *testing.T) {
	c := parse(productionVars(), false)
	var logged bytes.Buffer
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("starting", "config", c)

	outputs := map[string]string{
		"%v":   fmt.Sprintf("%v", c),
		"%+v":  fmt.Sprintf("%+v", c),
		"%#v":  fmt.Sprintf("%#v", c),
		"slog": logged.String(),
	}
	secrets := []string{
		"s3cret", "s3-secret-access-key", "smtp-password", "redis-password", "AKIAEXAMPLE",
		b64(keyA), b64(keyC), b64(keyD), string(keyA), fmt.Sprintf("%d", keyA),
	}
	for verb, out := range outputs {
		for _, secret := range secrets {
			if strings.Contains(out, secret) {
				t.Errorf("%s output contains a secret: %s", verb, out)
			}
		}
		if !strings.Contains(out, "production") {
			t.Errorf("%s output should still identify the environment: %s", verb, out)
		}
	}
}

func TestForTestUsesFixedDistinctKeys(t *testing.T) {
	a, b := ForTest(), ForTest()
	if !bytes.Equal(a.BlindIndexKey, b.BlindIndexKey) || !bytes.Equal(a.DataEncryptionKeys["test-2"], b.DataEncryptionKeys["test-2"]) {
		t.Error("ForTest keys must be the same on every call")
	}
	if a.Env != EnvTest || !a.DemoEnabled() || a.CookieSecure {
		t.Errorf("ForTest: env=%s demo=%v secure cookie=%v", a.Env, a.DemoEnabled(), a.CookieSecure)
	}
	if _, ok := a.DataEncryptionKeys[a.DataEncryptionActiveKey]; !ok {
		t.Error("ForTest: the active key is not in the keyring")
	}
	a.DataEncryptionKeys["test-1"][0] ^= 0xFF
	if bytes.Equal(a.DataEncryptionKeys["test-1"], b.DataEncryptionKeys["test-1"]) {
		t.Error("ForTest must return independent copies of its keys")
	}
}

func count(items []string, want string) int {
	n := 0
	for _, item := range items {
		if item == want {
			n++
		}
	}
	return n
}

func TestPasswordHashCost(t *testing.T) {
	defaults := parse(productionVars(), false)
	if defaults.PasswordHashMemoryKiB != 64*1024 || defaults.PasswordHashIterations != 3 || defaults.PasswordHashParallelism != 1 {
		t.Errorf("default cost = %d KiB, %d iterations, %d threads", defaults.PasswordHashMemoryKiB,
			defaults.PasswordHashIterations, defaults.PasswordHashParallelism)
	}
	if defaults.WeakPasswordHash() {
		t.Error("the default cost is reported as weak")
	}

	tests := []struct {
		name               string
		memory, iterations string
		weak               bool
	}{
		{"the OWASP minimum", "19456", "2", false},
		{"more memory, one pass", "47104", "1", false},
		{"the RFC 9106 low-memory set", "65536", "3", false},
		{"just under the minimum memory", "19455", "2", true},
		{"one pass over too little memory", "19456", "1", true},
		{"one pass just under 46 MiB", "47103", "1", true},
		{"the cost the tests run with", "256", "1", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cost := map[string]string{"PASSWORD_HASH_MEMORY_KIB": tt.memory, "PASSWORD_HASH_ITERATIONS": tt.iterations}
			for _, env := range []string{"staging", "production"} {
				vars := with(with(productionVars(), cost), map[string]string{"APP_ENV": env})
				got := problemsOf(t, parse(vars, false).Validate())
				want := fmt.Sprintf("PASSWORD_HASH_MEMORY_KIB and PASSWORD_HASH_ITERATIONS are too weak when APP_ENV is %s: "+
					"use at least 19456 KiB with 2 iterations, or 47104 KiB with one", env)
				if slices.Contains(got, want) != tt.weak {
					t.Errorf("%s: refused = %v, want %v\nproblems: %v", env, !tt.weak, tt.weak, got)
				}
			}
			// A developer's machine may run with any cost Argon2id accepts.
			if err := parse(with(localVars(), cost), false).Validate(); err != nil {
				t.Errorf("local: %v", err)
			}
		})
	}

	// The cost of ForTest is for tests only.
	if !ForTest().WeakPasswordHash() {
		t.Error("the test cost would be accepted in production")
	}
	impossible := with(localVars(), map[string]string{
		"PASSWORD_HASH_MEMORY_KIB": "4", "PASSWORD_HASH_ITERATIONS": "0", "PASSWORD_HASH_PARALLELISM": "0"})
	got := problemsOf(t, parse(impossible, false).Validate())
	for _, want := range []string{
		"PASSWORD_HASH_ITERATIONS must be 1 or more",
		"PASSWORD_HASH_PARALLELISM must be between 1 and 255",
		"PASSWORD_HASH_MEMORY_KIB must be between 8 KiB per thread and 4 GiB",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("missing problem %q in %v", want, got)
		}
	}
}
