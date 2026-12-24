package config

import (
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const dotenvPath = ".env"

// Load reads the configuration from the process environment and, for local use, from
// a .env file in the working directory. The error is non-nil only when that file
// exists and cannot be read or parsed; problems with individual values are reported
// by Validate, which must be called before the configuration is used.
func Load() (Config, error) {
	vars := processEnv()
	envFromFile := false
	if env := vars["APP_ENV"]; env == "" || env == string(EnvLocal) {
		file, err := readDotenvFile(dotenvPath)
		if err != nil {
			return Config{}, fmt.Errorf("config: %w", err)
		}
		envFromFile = env == "" && file["APP_ENV"] != ""
		for name, value := range file {
			if vars[name] == "" {
				vars[name] = strings.TrimSpace(value)
			}
		}
	}
	return parse(vars, envFromFile), nil
}

// processEnv returns the non-empty variables of the process.
func processEnv() map[string]string {
	vars := make(map[string]string)
	for _, entry := range os.Environ() {
		name, value, _ := strings.Cut(entry, "=")
		if value = strings.TrimSpace(value); value != "" {
			vars[name] = value
		}
	}
	return vars
}

// parse builds a Config from variables. envFromFile says that APP_ENV came from the
// .env file rather than from the process environment.
func parse(vars map[string]string, envFromFile bool) Config {
	l := &loader{vars: vars}
	c := Config{
		Env:      Env(l.text("APP_ENV", string(EnvLocal))),
		DemoMode: l.boolean("DEMO_MODE", false),

		HTTPAddr:        l.text("HTTP_ADDR", ":8080"),
		PublicWebOrigin: l.text("PUBLIC_WEB_ORIGIN", ""),
		APIPublicURL:    l.text("API_PUBLIC_URL", ""),
		DatabaseURL:     l.text("DATABASE_URL", ""),

		SessionCookieName: l.text("SESSION_COOKIE_NAME", "alder_session"),
		CookieSecure:      l.boolean("COOKIE_SECURE", true),
		TrustedProxies:    l.prefixes("TRUSTED_PROXY_CIDRS", "127.0.0.1/32,::1/128"),

		DataEncryptionKeys:      l.keyring("DATA_ENCRYPTION_KEYS"),
		DataEncryptionActiveKey: l.text("DATA_ENCRYPTION_ACTIVE_KEY", ""),
		BlindIndexKey:           l.key("BLIND_INDEX_KEY"),
		URLSigningKey:           l.key("URL_SIGNING_KEY"),

		StorageDriver:      l.text("STORAGE_DRIVER", ""),
		StorageFSRoot:      l.text("STORAGE_FS_ROOT", "./var/storage"),
		S3Endpoint:         l.text("S3_ENDPOINT", ""),
		S3Region:           l.text("S3_REGION", ""),
		S3AccessKeyID:      l.text("S3_ACCESS_KEY_ID", ""),
		S3SecretAccessKey:  l.text("S3_SECRET_ACCESS_KEY", ""),
		S3PrivateBucket:    l.text("S3_PRIVATE_BUCKET", ""),
		S3PublicBucket:     l.text("S3_PUBLIC_BUCKET", ""),
		S3UseTLS:           l.boolean("S3_USE_TLS", true),
		S3PathStyle:        l.boolean("S3_PATH_STYLE", false),
		S3PresignEndpoint:  l.text("S3_PRESIGN_ENDPOINT", ""),
		MediaPublicBaseURL: l.text("MEDIA_PUBLIC_BASE_URL", ""),

		MailDriver:   l.text("MAIL_DRIVER", ""),
		SMTPHost:     l.text("SMTP_HOST", ""),
		SMTPPort:     l.integer("SMTP_PORT", 587),
		SMTPUsername: l.text("SMTP_USERNAME", ""),
		SMTPPassword: l.text("SMTP_PASSWORD", ""),
		SMTPStartTLS: l.boolean("SMTP_STARTTLS", true),
		MailFrom:     l.text("MAIL_FROM", ""),
		SMSDriver:    l.text("SMS_DRIVER", ""),

		PaymentsProvider:     l.text("PAYMENTS_PROVIDER", ""),
		PaymentsLiveEnabled:  l.boolean("PAYMENTS_LIVE_ENABLED", false),
		SandboxWebhookSecret: l.text("SANDBOX_WEBHOOK_SECRET", ""),

		Scanner:    l.text("SCANNER", ""),
		ClamAVAddr: l.text("CLAMAV_ADDR", ""),

		RedisURL: l.text("REDIS_URL", ""),

		PasswordHashMemoryKiB:   l.integer("PASSWORD_HASH_MEMORY_KIB", DefaultPasswordHashMemoryKiB),
		PasswordHashIterations:  l.integer("PASSWORD_HASH_ITERATIONS", DefaultPasswordHashIterations),
		PasswordHashParallelism: l.integer("PASSWORD_HASH_PARALLELISM", DefaultPasswordHashParallelism),

		WebAuthnRPID:      l.text("WEBAUTHN_RP_ID", ""),
		WebAuthnRPName:    l.text("WEBAUTHN_RP_NAME", ""),
		WebAuthnRPOrigins: l.list("WEBAUTHN_RP_ORIGINS"),

		RunWorkersInAPI: l.boolean("RUN_WORKERS_IN_API", false),
		LogLevel:        l.logLevel("LOG_LEVEL", slog.LevelInfo),
	}
	deriveWebAuthnDefaults(&c)
	if envFromFile && c.Env != EnvLocal && c.Env != EnvTest {
		l.problemf("APP_ENV", "is %q in the .env file; a .env file may only select local or test, set it in the process environment instead", c.Env)
	}
	c.loadProblems = l.problems
	return c
}

// deriveWebAuthnDefaults ties the relying party to the web origin unless the
// operator chose otherwise: passkeys only work when the two agree.
func deriveWebAuthnDefaults(c *Config) {
	origin, err := url.Parse(c.PublicWebOrigin)
	if err != nil || origin.Host == "" {
		return
	}
	if c.WebAuthnRPID == "" {
		c.WebAuthnRPID = origin.Hostname()
	}
	if len(c.WebAuthnRPOrigins) == 0 {
		c.WebAuthnRPOrigins = []string{c.PublicWebOrigin}
	}
}

// problem is one finding about one variable.
type problem struct {
	name    string
	message string
}

func (p problem) String() string { return p.name + " " + p.message }

// loader reads typed values and collects what it could not parse.
type loader struct {
	vars     map[string]string
	problems []problem
}

func (l *loader) problemf(name, format string, args ...any) {
	l.problems = append(l.problems, problem{name: name, message: fmt.Sprintf(format, args...)})
}

func (l *loader) text(name, fallback string) string {
	if v := l.vars[name]; v != "" {
		return v
	}
	return fallback
}

func (l *loader) boolean(name string, fallback bool) bool {
	switch strings.ToLower(l.vars[name]) {
	case "":
		return fallback
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	}
	l.problemf(name, "must be true or false")
	return fallback
}

func (l *loader) integer(name string, fallback int) int {
	v := l.vars[name]
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		l.problemf(name, "must be a whole number")
		return fallback
	}
	return n
}

// list splits a comma-separated value and drops empty items.
func (l *loader) list(name string) []string {
	var items []string
	for item := range strings.SplitSeq(l.vars[name], ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

func (l *loader) prefixes(name, fallback string) []netip.Prefix {
	var prefixes []netip.Prefix
	for item := range strings.SplitSeq(l.text(name, fallback), ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		prefix, err := parsePrefix(item)
		if err != nil {
			l.problemf(name, "contains %q, which is not an IP address or CIDR range", item)
			continue
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes
}

// parsePrefix accepts a CIDR range or a single address.
func parsePrefix(s string) (netip.Prefix, error) {
	if prefix, err := netip.ParsePrefix(s); err == nil {
		return prefix.Masked(), nil
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

func (l *loader) key(name string) []byte {
	v := l.vars[name]
	if v == "" {
		return nil
	}
	key, err := decodeKey(v)
	if err != nil {
		l.problemf(name, "is not valid base64")
		return nil
	}
	return key
}

// keyring parses "id:base64,id:base64".
func (l *loader) keyring(name string) map[string][]byte {
	keys := make(map[string][]byte)
	for i, item := range l.list(name) {
		id, encoded, found := strings.Cut(item, ":")
		if !found || !isKeyID(id) {
			// The entry itself is not quoted: it may be key material.
			l.problemf(name, "entry %d is not an id:base64 pair (ids use letters, digits, '.', '_' and '-', at most 32)", i+1)
			continue
		}
		if _, duplicate := keys[id]; duplicate {
			l.problemf(name, "lists key id %q more than once", id)
			continue
		}
		key, err := decodeKey(encoded)
		if err != nil {
			l.problemf(name, "key %q is not valid base64", id)
			continue
		}
		keys[id] = key
	}
	return keys
}

// decodeKey accepts standard or URL-safe base64, padded or not, so that keys made
// with common tools (openssl rand -base64 32) work as generated.
func decodeKey(s string) ([]byte, error) {
	s = strings.TrimRight(s, "=")
	if strings.ContainsAny(s, "-_") {
		return base64.RawURLEncoding.DecodeString(s)
	}
	return base64.RawStdEncoding.DecodeString(s)
}

func isKeyID(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		ok := c == '.' || c == '_' || c == '-' ||
			(c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !ok {
			return false
		}
	}
	return true
}

func (l *loader) logLevel(name string, fallback slog.Level) slog.Level {
	v := l.vars[name]
	if v == "" {
		return fallback
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(v)); err != nil {
		l.problemf(name, "must be debug, info, warn or error")
		return fallback
	}
	return level
}
