package platform_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// testConfig is the test configuration pointed at a database of the test's own.
func testConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := config.ForTest()
	cfg.DatabaseURL = testkit.NewDB(t).URL
	cfg.StorageFSRoot = t.TempDir()
	return cfg
}

var quiet = platform.WithLogger(slog.New(slog.DiscardHandler))

func TestNewBuildsEveryDependency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := testConfig(t)
	deps, err := platform.New(ctx, cfg, quiet, platform.WithApplicationName("alder-platform-test"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = deps.Close() })

	for name, present := range map[string]bool{
		"Logger": deps.Logger != nil, "Pool": deps.Pool != nil, "Market": deps.Market != nil,
		"Keyring": deps.Keyring != nil, "Blob": deps.Blob != nil, "LocalFiles": deps.LocalFiles != nil,
		"Mail": deps.Mail != nil, "Email": deps.Email != nil, "SMS": deps.SMS != nil,
		"Jobs": deps.Jobs != nil, "Events": deps.Events != nil, "Limiter": deps.Limiter != nil,
		"Streams": deps.Streams != nil, "Auth": deps.Auth != nil && deps.Auth.Sessions != nil,
		"Approvals": deps.Approvals != nil, "Cases": deps.Cases != nil,
	} {
		if !present {
			t.Errorf("Deps.%s is missing", name)
		}
	}
	if deps.Config.DatabaseURL != cfg.DatabaseURL {
		t.Error("Deps.Config is not the configuration New was given")
	}
	if deps.Email.Name() != mail.DriverCapture || deps.SMS.Name() != mail.DriverCapture {
		t.Errorf("mail drivers = %s and %s, want the configured capture drivers", deps.Email.Name(), deps.SMS.Name())
	}
	if deps.Market.Market.Currency != "PKR" || deps.Auth.Cookies.Name != cfg.SessionCookieName {
		t.Errorf("market currency %s, cookie %q", deps.Market.Market.Currency, deps.Auth.Cookies.Name)
	}

	// The pool works, carries the process's name, and the parts hang together:
	// a value sealed by the keyring opens again, a stored file is addressable.
	var application string
	if err := deps.Pool.QueryRow(ctx, `SELECT current_setting('application_name')`).Scan(&application); err != nil || application != "alder-platform-test" {
		t.Errorf("application_name = %q, %v", application, err)
	}
	sealed := deps.Keyring.Encrypt([]byte("PK36SCBL0000001123456702"), []byte("aad"))
	if plain, err := deps.Keyring.Decrypt(sealed, []byte("aad")); err != nil || string(plain) != "PK36SCBL0000001123456702" {
		t.Errorf("keyring round trip = %q, %v", plain, err)
	}
	if err := deps.Blob.Put(ctx, storage.Public, "a/b.txt", strings.NewReader("x"), 1, "text/plain"); err != nil {
		t.Errorf("Blob.Put: %v", err)
	}
	if got := deps.Blob.PublicURL("a/b.txt"); got != platform.WebProxyPrefix+platform.FilesPath+"/public/a/b.txt" {
		t.Errorf("public URL = %q, want a path under the web proxy", got)
	}
	// The limiter is the in-process one when no Redis is configured.
	decision, err := deps.Limiter.Allow(ctx, ratelimit.Policy{Name: "test", Limit: 1, Window: time.Minute}, "key")
	if err != nil || !decision.Allowed {
		t.Errorf("first request = %+v, %v", decision, err)
	}
	if decision, _ = deps.Limiter.Allow(ctx, ratelimit.Policy{Name: "test", Limit: 1, Window: time.Minute}, "key"); decision.Allowed {
		t.Error("the limiter does not limit")
	}
}

func TestCloseReleasesEverything(t *testing.T) {
	t.Parallel()
	deps, err := platform.New(context.Background(), testConfig(t), quiet)
	if err != nil {
		t.Fatal(err)
	}
	// A module holds a copy; closing through any copy closes the one pool.
	held := deps
	stream, _ := deps.Events.Subscribe("auction:1")

	if err := deps.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if err := held.Pool.Ping(context.Background()); err == nil {
		t.Error("the pool still answers after Close")
	}
	select {
	case _, open := <-stream:
		if open {
			t.Error("an event arrived instead of the stream ending")
		}
	case <-time.After(time.Second):
		t.Error("Close did not end the event streams")
	}
	if err := held.Close(); err != nil {
		t.Errorf("a second Close = %v, want nil", err)
	}
}

func TestNewRefusesBeforeBuilding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	invalid := testConfig(t)
	invalid.BlindIndexKey = nil
	if _, err := platform.New(ctx, invalid, quiet); err == nil {
		t.Error("New accepted a configuration without a blind index key")
	} else if _, ok := errors.AsType[*config.ValidationError](err); !ok {
		t.Errorf("New = %v, want a *config.ValidationError", err)
	}

	unreachable := testConfig(t)
	unreachable.DatabaseURL = "postgres://alder:wrong@127.0.0.1:1/nowhere?sslmode=disable&connect_timeout=2"
	if _, err := platform.New(ctx, unreachable, quiet); err == nil || !strings.Contains(err.Error(), "connecting to the database") {
		t.Errorf("New with an unreachable database = %v", err)
	}
}

func TestOptionsReplaceDefaults(t *testing.T) {
	t.Parallel()
	limiter := refuseAll{}
	deps, err := platform.New(context.Background(), testConfig(t), quiet, platform.WithLimiter(limiter))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = deps.Close() })
	if deps.Limiter != ratelimit.Limiter(limiter) {
		t.Errorf("Limiter = %T, want the one given with WithLimiter", deps.Limiter)
	}
}

type refuseAll struct{}

func (refuseAll) Allow(context.Context, ratelimit.Policy, string) (ratelimit.Decision, error) {
	return ratelimit.Decision{RetryAfter: time.Second}, nil
}

func TestS3StorageIsBuiltFromTheConfiguration(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.StorageDriver = config.StorageS3
	cfg.S3Endpoint, cfg.S3UseTLS = "127.0.0.1:9000", false
	cfg.S3AccessKeyID, cfg.S3SecretAccessKey = "alder_local", "alder_local_only"
	cfg.S3PrivateBucket, cfg.S3PublicBucket = "alder-private", "alder-public"
	cfg.MediaPublicBaseURL = "http://127.0.0.1:9000/alder-public"

	// Nothing is contacted to build the driver, so no storage server is needed.
	deps, err := platform.New(context.Background(), cfg, quiet)
	if err != nil {
		t.Fatalf("New with S3 storage: %v", err)
	}
	t.Cleanup(func() { _ = deps.Close() })
	if _, ok := deps.Blob.(*storage.S3); !ok {
		t.Errorf("Blob = %T, want the S3 driver", deps.Blob)
	}
	if deps.LocalFiles != nil {
		t.Error("the S3 driver has no local file server, yet LocalFiles is set")
	}
	if got := deps.Blob.PublicURL("lots/1.webp"); got != "http://127.0.0.1:9000/alder-public/lots/1.webp" {
		t.Errorf("public URL = %q", got)
	}

	// The driver needs the public address of its bucket; the error names the setting.
	cfg.MediaPublicBaseURL = ""
	if _, err := platform.New(context.Background(), cfg, quiet); err == nil || !strings.Contains(err.Error(), "MEDIA_PUBLIC_BASE_URL") {
		t.Errorf("New with S3 storage and no media address = %v, want an error naming MEDIA_PUBLIC_BASE_URL", err)
	}
}

// The API may reach the bucket under a name browsers cannot resolve (a compose
// service, a cluster address). Signed links are then issued for the address
// browsers use, with the bucket in the path when the service needs that.
func TestS3SignedLinksUseThePresignEndpointAndPathStyle(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	cfg.StorageDriver = config.StorageS3
	cfg.S3Endpoint, cfg.S3UseTLS = "minio:9000", false
	cfg.S3AccessKeyID, cfg.S3SecretAccessKey = "alder_local", "alder_local_only"
	cfg.S3PrivateBucket, cfg.S3PublicBucket = "alder-private", "alder-public"
	cfg.MediaPublicBaseURL = "http://localhost:9000/alder-public"

	sign := func(t *testing.T, cfg config.Config) string {
		t.Helper()
		deps, err := platform.New(context.Background(), cfg, quiet)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		t.Cleanup(func() { _ = deps.Close() })
		link, err := deps.Blob.SignedURL(context.Background(), "originals/a/b", time.Minute, storage.SignOptions{})
		if err != nil {
			t.Fatalf("SignedURL: %v", err)
		}
		return link
	}

	cfg.S3PathStyle = true
	if link := sign(t, cfg); !strings.HasPrefix(link, "http://minio:9000/alder-private/originals/a/b?") {
		t.Errorf("without a presign endpoint the link is for the service endpoint, path style: %s", link)
	}
	cfg.S3PresignEndpoint = "https://files.alder.test"
	if link := sign(t, cfg); !strings.HasPrefix(link, "https://files.alder.test/alder-private/originals/a/b?") {
		t.Errorf("S3_PRESIGN_ENDPOINT and S3_PATH_STYLE did not reach the driver: %s", link)
	}
	// Left to itself the client addresses a bucket of Amazon's own service as a
	// host name; S3_PATH_STYLE keeps the bucket in the path even there.
	cfg.S3Endpoint, cfg.S3UseTLS, cfg.S3PresignEndpoint = "s3.eu-central-1.amazonaws.com", true, ""
	if link := sign(t, cfg); !strings.HasPrefix(link, "https://s3.") || !strings.Contains(link, ".amazonaws.com/alder-private/originals/a/b?") {
		t.Errorf("S3_PATH_STYLE did not reach the driver: %s", link)
	}
	cfg.S3PathStyle = false
	if link := sign(t, cfg); !strings.HasPrefix(link, "https://alder-private.s3.") || !strings.Contains(link, ".amazonaws.com/originals/a/b?") {
		t.Errorf("without S3_PATH_STYLE the bucket of an Amazon endpoint should be a host name: %s", link)
	}
}
