package config

import (
	"fmt"
	"log/slog"
	"net/netip"
)

// Env is the deployment environment selected by APP_ENV.
type Env string

const (
	EnvLocal      Env = "local"
	EnvTest       Env = "test"
	EnvStaging    Env = "staging"
	EnvProduction Env = "production"
)

// Driver and provider names accepted by the corresponding variables.
const (
	StorageFS = "fs"
	StorageS3 = "s3"

	MailCapture = "capture"
	MailSMTP    = "smtp"
	MailNone    = "none"

	SMSCapture = "capture"
	SMSNone    = "none"

	PaymentsSandbox = "sandbox"
	PaymentsNone    = "none"

	ScannerClamAV        = "clamav"
	ScannerSignatureStub = "signature-stub"
	ScannerNone          = "none"
)

// KeyLen is the length in bytes of every key in the configuration.
const KeyLen = 32

// Defaults for the cost of Argon2id. They are above the minimum the OWASP Password
// Storage Cheat Sheet gives for Argon2id (19 MiB of memory, two iterations, one
// thread) and match the second recommended set of RFC 9106 in memory and passes.
const (
	DefaultPasswordHashMemoryKiB   = 64 * 1024
	DefaultPasswordHashIterations  = 3
	DefaultPasswordHashParallelism = 1
)

// The weakest Argon2id cost a deployed environment accepts: the OWASP minimum of
// 19 MiB with two iterations, or 46 MiB with one.
const (
	minPasswordHashMemoryKiB          = 19 * 1024
	minPasswordHashMemoryOnePassKiB   = 46 * 1024
	minPasswordHashIterationsLowerMem = 2
)

// WeakPasswordHash reports whether the configured Argon2id cost is below what a
// deployed environment may use. Tests run with a cost far below it (see ForTest).
func (c Config) WeakPasswordHash() bool {
	switch {
	case c.PasswordHashParallelism < 1 || c.PasswordHashIterations < 1:
		return true
	case c.PasswordHashMemoryKiB < minPasswordHashMemoryKiB:
		return true
	case c.PasswordHashMemoryKiB < minPasswordHashMemoryOnePassKiB:
		return c.PasswordHashIterations < minPasswordHashIterationsLowerMem
	}
	return false
}

// Config is the validated process configuration. Field names follow the environment
// variable they are read from (S3AccessKeyID is S3_ACCESS_KEY_ID).
type Config struct {
	Env      Env  // APP_ENV
	DemoMode bool // DEMO_MODE; see DemoEnabled

	HTTPAddr        string // HTTP_ADDR
	PublicWebOrigin string // PUBLIC_WEB_ORIGIN, scheme://host[:port]
	APIPublicURL    string // API_PUBLIC_URL
	DatabaseURL     string // DATABASE_URL

	SessionCookieName string         // SESSION_COOKIE_NAME
	CookieSecure      bool           // COOKIE_SECURE
	TrustedProxies    []netip.Prefix // TRUSTED_PROXY_CIDRS

	// DataEncryptionKeys maps key id to key (DATA_ENCRYPTION_KEYS). New values are
	// encrypted with DataEncryptionActiveKey; the others only decrypt.
	DataEncryptionKeys      map[string][]byte
	DataEncryptionActiveKey string // DATA_ENCRYPTION_ACTIVE_KEY
	BlindIndexKey           []byte // BLIND_INDEX_KEY
	URLSigningKey           []byte // URL_SIGNING_KEY

	StorageDriver      string // STORAGE_DRIVER
	StorageFSRoot      string // STORAGE_FS_ROOT
	S3Endpoint         string // S3_ENDPOINT
	S3Region           string // S3_REGION
	S3AccessKeyID      string // S3_ACCESS_KEY_ID
	S3SecretAccessKey  string // S3_SECRET_ACCESS_KEY
	S3PrivateBucket    string // S3_PRIVATE_BUCKET
	S3PublicBucket     string // S3_PUBLIC_BUCKET
	S3UseTLS           bool   // S3_USE_TLS
	S3PathStyle        bool   // S3_PATH_STYLE; buckets as a path segment (MinIO, most self-hosted services)
	S3PresignEndpoint  string // S3_PRESIGN_ENDPOINT; optional, where browsers reach the service
	MediaPublicBaseURL string // MEDIA_PUBLIC_BASE_URL

	MailDriver   string // MAIL_DRIVER
	SMTPHost     string // SMTP_HOST
	SMTPPort     int    // SMTP_PORT
	SMTPUsername string // SMTP_USERNAME
	SMTPPassword string // SMTP_PASSWORD
	SMTPStartTLS bool   // SMTP_STARTTLS
	MailFrom     string // MAIL_FROM
	SMSDriver    string // SMS_DRIVER

	PaymentsProvider     string // PAYMENTS_PROVIDER
	PaymentsLiveEnabled  bool   // PAYMENTS_LIVE_ENABLED; always rejected for now
	SandboxWebhookSecret string // SANDBOX_WEBHOOK_SECRET

	Scanner    string // SCANNER
	ClamAVAddr string // CLAMAV_ADDR

	RedisURL string // REDIS_URL; optional

	// The cost of Argon2id for account passwords. Validate refuses, in staging and
	// production, anything below the floor of WeakPasswordHash.
	PasswordHashMemoryKiB   int // PASSWORD_HASH_MEMORY_KIB
	PasswordHashIterations  int // PASSWORD_HASH_ITERATIONS
	PasswordHashParallelism int // PASSWORD_HASH_PARALLELISM

	WebAuthnRPID      string   // WEBAUTHN_RP_ID; defaults to the host of PublicWebOrigin
	WebAuthnRPName    string   // WEBAUTHN_RP_NAME; optional
	WebAuthnRPOrigins []string // WEBAUTHN_RP_ORIGINS; defaults to PublicWebOrigin

	RunWorkersInAPI bool       // RUN_WORKERS_IN_API
	LogLevel        slog.Level // LOG_LEVEL

	// loadProblems are values Load could not parse. Validate reports them.
	loadProblems []problem
}

// IsLocal reports whether the process runs on a developer machine.
func (c Config) IsLocal() bool { return c.Env == EnvLocal }

// IsProduction reports whether the process serves real customers.
func (c Config) IsProduction() bool { return c.Env == EnvProduction }

// DemoEnabled reports whether demo-only facilities (seed, demo sign-in, local
// mailbox, payment sandbox pages) may be registered. It needs both a local or test
// environment and DEMO_MODE; a deployed environment can never enable them.
func (c Config) DemoEnabled() bool {
	return (c.Env == EnvLocal || c.Env == EnvTest) && c.DemoMode
}

// deployed reports whether the production safety rules apply.
func (c Config) deployed() bool {
	return c.Env == EnvStaging || c.Env == EnvProduction
}

// String summarises the configuration without any secret, so that printing a Config
// by accident cannot leak keys, passwords or connection strings.
func (c Config) String() string {
	return fmt.Sprintf(
		"config{env=%s demo=%t addr=%s web=%s storage=%s mail=%s sms=%s payments=%s scanner=%s redis=%t workers_in_api=%t}",
		c.Env, c.DemoEnabled(), c.HTTPAddr, c.PublicWebOrigin, c.StorageDriver, c.MailDriver, c.SMSDriver,
		c.PaymentsProvider, c.Scanner, c.RedisURL != "", c.RunWorkersInAPI)
}

// GoString keeps %#v as safe as %v.
func (c Config) GoString() string { return c.String() }

// LogValue makes slog print the same secret-free summary as String.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("env", string(c.Env)),
		slog.Bool("demo", c.DemoEnabled()),
		slog.String("http_addr", c.HTTPAddr),
		slog.String("public_web_origin", c.PublicWebOrigin),
		slog.String("storage", c.StorageDriver),
		slog.String("mail", c.MailDriver),
		slog.String("sms", c.SMSDriver),
		slog.String("payments", c.PaymentsProvider),
		slog.String("scanner", c.Scanner),
		slog.Bool("redis", c.RedisURL != ""),
		slog.Bool("workers_in_api", c.RunWorkersInAPI),
	)
}
