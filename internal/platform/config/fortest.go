package config

import (
	"crypto/sha256"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
)

// defaultTestDatabaseURL points at the local server's maintenance database. Tests
// create their own scratch databases from it.
const defaultTestDatabaseURL = "postgres://alder:alder_local_only@127.0.0.1:5432/postgres?sslmode=disable"

// TestDatabaseURL returns TEST_DATABASE_URL, or the local default when it is unset.
// The role must be allowed to create databases.
func TestDatabaseURL() string {
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		return url
	}
	return defaultTestDatabaseURL
}

// ForTest returns a valid configuration for tests: the test environment with the
// local drivers, plain-HTTP cookies, a deliberately cheap password hash and fixed
// keys, so that values encrypted in one run can be read in the next. The keys are
// public and the hash cost is weak; Validate refuses both in staging and production.
//
// Callers adjust the returned value as needed. DatabaseURL is TestDatabaseURL, the
// server's maintenance database: replace it with the URL of the scratch database
// created for the test. StorageFSRoot is a shared temporary directory: replace it
// with t.TempDir() when a test stores files.
func ForTest() Config {
	keys := testKeys()
	return Config{
		Env:      EnvTest,
		DemoMode: true,

		HTTPAddr:        "127.0.0.1:0",
		PublicWebOrigin: "http://localhost:3000",
		APIPublicURL:    "http://localhost:8080",
		DatabaseURL:     TestDatabaseURL(),

		SessionCookieName: "alder_session",
		CookieSecure:      false,
		TrustedProxies: []netip.Prefix{
			netip.MustParsePrefix("127.0.0.1/32"),
			netip.MustParsePrefix("::1/128"),
		},

		DataEncryptionKeys:      map[string][]byte{"test-1": keys[0], "test-2": keys[1]},
		DataEncryptionActiveKey: "test-2",
		BlindIndexKey:           keys[2],
		URLSigningKey:           keys[3],

		StorageDriver: StorageFS,
		StorageFSRoot: filepath.Join(os.TempDir(), "alder-test-storage"),
		S3UseTLS:      true,

		MailDriver:   MailCapture,
		SMTPPort:     587,
		SMTPStartTLS: true,
		MailFrom:     "Auction desk <no-reply@demo.alder.example>",
		SMSDriver:    SMSCapture,

		PaymentsProvider:     PaymentsSandbox,
		SandboxWebhookSecret: "test-sandbox-webhook-secret",

		Scanner: ScannerSignatureStub,

		// Far below what Validate accepts outside local and test: a test that signs in
		// a hundred times must not spend its time hashing.
		PasswordHashMemoryKiB:   256,
		PasswordHashIterations:  1,
		PasswordHashParallelism: 1,

		WebAuthnRPID:      "localhost",
		WebAuthnRPName:    "Test relying party",
		WebAuthnRPOrigins: []string{"http://localhost:3000"},

		LogLevel: slog.LevelInfo,
	}
}

// testKeys derives the fixed keys used by ForTest: two data encryption keys, the
// blind index key and the URL signing key.
func testKeys() [][]byte {
	labels := []string{"data encryption 1", "data encryption 2", "blind index", "url signing"}
	keys := make([][]byte, len(labels))
	for i, label := range labels {
		sum := sha256.Sum256([]byte("alder fixed test key: " + label))
		keys[i] = sum[:]
	}
	return keys
}
