package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/pg/pgtest"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// configVariables are the variables the configuration reads. Each test starts from
// none of them, whatever the environment the tests themselves run in.
var configVariables = []string{
	"APP_ENV", "DEMO_MODE", "HTTP_ADDR", "PUBLIC_WEB_ORIGIN", "API_PUBLIC_URL", "DATABASE_URL",
	"SESSION_COOKIE_NAME", "COOKIE_SECURE", "TRUSTED_PROXY_CIDRS",
	"DATA_ENCRYPTION_KEYS", "DATA_ENCRYPTION_ACTIVE_KEY", "BLIND_INDEX_KEY", "URL_SIGNING_KEY",
	"STORAGE_DRIVER", "STORAGE_FS_ROOT", "S3_ENDPOINT", "S3_REGION", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY",
	"S3_PRIVATE_BUCKET", "S3_PUBLIC_BUCKET", "S3_USE_TLS", "MEDIA_PUBLIC_BASE_URL",
	"MAIL_DRIVER", "SMTP_HOST", "SMTP_PORT", "SMTP_USERNAME", "SMTP_PASSWORD", "SMTP_STARTTLS", "MAIL_FROM", "SMS_DRIVER",
	"PAYMENTS_PROVIDER", "PAYMENTS_LIVE_ENABLED", "SANDBOX_WEBHOOK_SECRET", "SCANNER", "CLAMAV_ADDR", "REDIS_URL",
	"WEBAUTHN_RP_ID", "WEBAUTHN_RP_NAME", "WEBAUTHN_RP_ORIGINS", "RUN_WORKERS_IN_API", "LOG_LEVEL",
}

// setEnvironment gives the process exactly the given configuration for the test.
func setEnvironment(t *testing.T, variables map[string]string) {
	t.Helper()
	for _, name := range configVariables {
		t.Setenv(name, variables[name])
	}
}

// fullEnvironment is a complete, valid configuration for a process that uses the
// given database.
func fullEnvironment(t *testing.T, databaseURL, httpAddr string) map[string]string {
	t.Helper()
	key := func() string {
		raw := make([]byte, 32)
		_, _ = rand.Read(raw)
		return base64.StdEncoding.EncodeToString(raw)
	}
	return map[string]string{
		"APP_ENV": "test", "DEMO_MODE": "true",
		"HTTP_ADDR": httpAddr, "PUBLIC_WEB_ORIGIN": "http://localhost:3000", "API_PUBLIC_URL": "http://" + httpAddr,
		"DATABASE_URL": databaseURL, "COOKIE_SECURE": "false",
		"DATA_ENCRYPTION_KEYS": "k1:" + key(), "DATA_ENCRYPTION_ACTIVE_KEY": "k1",
		"BLIND_INDEX_KEY": key(), "URL_SIGNING_KEY": key(),
		"STORAGE_DRIVER": "fs", "STORAGE_FS_ROOT": t.TempDir(),
		"MAIL_DRIVER": "capture", "MAIL_FROM": "Alder <no-reply@test.alder.example>", "SMS_DRIVER": "capture",
		"PAYMENTS_PROVIDER": "sandbox", "SANDBOX_WEBHOOK_SECRET": "for-tests-only", "SCANNER": "signature-stub",
	}
}

// output collects what a command writes while the test reads it.
type output struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.String()
}

// alder runs one command line to completion.
func alder(t *testing.T, args ...string) (status int, stdout, stderr string) {
	t.Helper()
	var out, errOut output
	status = run(context.Background(), args, &out, &errOut)
	return status, out.String(), errOut.String()
}

func TestUsage(t *testing.T) {
	setEnvironment(t, nil)

	status, stdout, stderr := alder(t)
	if status != exitUsage || stdout != "" || !strings.Contains(stderr, "Usage: alder <command>") {
		t.Errorf("no arguments: status %d, stdout %q, stderr %q; want the usage on stderr and status 2", status, stdout, stderr)
	}
	status, stdout, _ = alder(t, "help")
	if status != exitOK {
		t.Errorf("help: status %d, want 0", status)
	}
	for _, name := range []string{"api", "worker", "migrate up", "bootstrap", "seed", "version", "Exit status"} {
		if !strings.Contains(stdout, name) {
			t.Errorf("help does not mention %q:\n%s", name, stdout)
		}
	}
	status, _, stderr = alder(t, "serve")
	if status != exitUsage || !strings.Contains(stderr, `unknown command "serve"`) {
		t.Errorf("unknown command: status %d, stderr %q", status, stderr)
	}
	for _, args := range [][]string{{"api", "now"}, {"worker", "x"}, {"bootstrap", "x"}, {"seed", "x"}, {"version", "x"}, {"migrate"}, {"migrate", "sideways"}} {
		if status, _, stderr := alder(t, args...); status != exitUsage {
			t.Errorf("alder %s: status %d (%s), want a usage error", strings.Join(args, " "), status, stderr)
		}
	}
}

func TestVersion(t *testing.T) {
	status, stdout, _ := alder(t, "version")
	if status != exitOK || !strings.HasPrefix(stdout, "alder ") || !strings.Contains(stdout, "go1.") {
		t.Errorf("version: status %d, output %q", status, stdout)
	}
}

func TestMisconfigurationIsObvious(t *testing.T) {
	// A process that was given almost nothing says everything that is missing, at
	// once, and exits with the configuration status before touching anything.
	setEnvironment(t, map[string]string{"APP_ENV": "production", "DEMO_MODE": "true"})
	for _, command := range []string{"api", "worker"} {
		status, _, stderr := alder(t, command)
		if status != exitConfig {
			t.Errorf("%s: status %d, want %d", command, status, exitConfig)
		}
		for _, want := range []string{
			"alder " + command + ": invalid configuration",
			"DATABASE_URL is required",
			"DATA_ENCRYPTION_KEYS is required",
			"DEMO_MODE must be false when APP_ENV is production",
			".env.example",
		} {
			if !strings.Contains(stderr, want) {
				t.Errorf("%s: stderr does not mention %q:\n%s", command, want, stderr)
			}
		}
	}

	// A command that needs only the database is not held up by the rest.
	status, _, stderr := alder(t, "migrate", "status")
	if status != exitConfig || !strings.Contains(stderr, "DATABASE_URL is required") || strings.Contains(stderr, "DATA_ENCRYPTION_KEYS") {
		t.Errorf("migrate status without a database: status %d, stderr:\n%s", status, stderr)
	}
	setEnvironment(t, map[string]string{"APP_ENV": "development", "DATABASE_URL": "postgres://localhost/alder"})
	if status, _, stderr := alder(t, "bootstrap"); status != exitConfig || !strings.Contains(stderr, "APP_ENV must be one of") {
		t.Errorf("bootstrap in an unknown environment: status %d, stderr:\n%s", status, stderr)
	}
}

func TestMigrateAndBootstrap(t *testing.T) {
	databaseURL := pgtest.New(t) // an empty database
	setEnvironment(t, map[string]string{"APP_ENV": "test", "DATABASE_URL": databaseURL})

	status, stdout, _ := alder(t, "migrate", "status")
	if status != exitOK || strings.Count(stdout, "pending") < 8 || strings.Contains(stdout, "UTC") {
		t.Errorf("status of an empty database: %d\n%s", status, stdout)
	}
	// Publishing fees and terms needs the schema, and says so.
	if status, _, stderr := alder(t, "bootstrap"); status != exitFailure || !strings.Contains(stderr, "run `alder migrate up` first") {
		t.Errorf("bootstrap before migrating: status %d, stderr %q", status, stderr)
	}

	status, stdout, stderr := alder(t, "migrate", "up")
	if status != exitOK || !strings.Contains(stdout, "migrations are up to date") || strings.Contains(stdout, "pending") {
		t.Fatalf("migrate up: status %d\n%s%s", status, stdout, stderr)
	}
	if status, stdout, _ := alder(t, "migrate", "up"); status != exitOK || strings.Contains(stdout, "pending") {
		t.Errorf("migrate up twice: status %d\n%s", status, stdout)
	}

	for range 2 { // idempotent
		status, stdout, stderr = alder(t, "bootstrap")
		if status != exitOK || !strings.Contains(stdout, "fee schedule PK-SAMPLE v1 (PKR) is published") ||
			!strings.Contains(stdout, "buyer_terms 0.1-draft is published") {
			t.Fatalf("bootstrap: status %d\n%s%s", status, stdout, stderr)
		}
	}

	status, stdout, _ = alder(t, "migrate", "down")
	if status != exitOK || strings.Count(stdout, "pending") != 1 {
		t.Errorf("migrate down: status %d, want exactly the newest migration pending\n%s", status, stdout)
	}
	if status, _, stderr := alder(t, "migrate", "down", "0"); status != exitUsage || !strings.Contains(stderr, "not a positive number") {
		t.Errorf("migrate down 0: status %d, stderr %q", status, stderr)
	}
	if status, _, _ := alder(t, "migrate", "down", "1", "2"); status != exitUsage {
		t.Errorf("migrate down 1 2: status %d, want a usage error", status)
	}

	// Rolling back destroys data: a deployed environment has to insist.
	t.Setenv("APP_ENV", "production")
	if status, _, stderr := alder(t, "migrate", "down", "all"); status != exitUsage || !strings.Contains(stderr, "pass -force") {
		t.Errorf("migrate down in production: status %d, stderr %q", status, stderr)
	}
	if status, stdout, _ := alder(t, "migrate", "status"); status != exitOK || strings.Count(stdout, "pending") != 1 {
		t.Errorf("the refused rollback changed the database:\n%s", stdout)
	}
	status, stdout, stderr = alder(t, "migrate", "down", "-force", "all")
	if status != exitOK || strings.Count(stdout, "pending") < 8 {
		t.Errorf("migrate down -force all: status %d\n%s%s", status, stdout, stderr)
	}
}

func TestSeedOnlyRunsForALocalDemo(t *testing.T) {
	refused := []map[string]string{
		{"APP_ENV": "local"},
		{"APP_ENV": "test", "DEMO_MODE": "true"},
		{"APP_ENV": "staging", "DEMO_MODE": "true"},
		{"APP_ENV": "production", "DEMO_MODE": "true"},
	}
	for _, environment := range refused {
		setEnvironment(t, environment)
		for _, args := range [][]string{{"seed"}, {"seed", "-reset"}} {
			status, _, stderr := alder(t, args...)
			if status != exitConfig || !strings.Contains(stderr, "only runs with APP_ENV=local and DEMO_MODE=true") {
				t.Errorf("%v with %v: status %d, stderr %q; want a refusal", args, environment, status, stderr)
			}
		}
	}
	// Where it may run, an incomplete configuration is refused before anything is
	// connected to.
	setEnvironment(t, map[string]string{"APP_ENV": "local", "DEMO_MODE": "true"})
	if status, _, stderr := alder(t, "seed"); status != exitConfig || !strings.Contains(stderr, "DATABASE_URL is required") {
		t.Errorf("seed without a configuration: status %d, stderr %q", status, stderr)
	}
}

func TestSeedAndTheDatabase(t *testing.T) {
	const inventory = "../../seed/demo"
	db := testkit.NewDB(t)
	environment := fullEnvironment(t, db.URL, "127.0.0.1:0")
	environment["APP_ENV"] = "local"
	setEnvironment(t, environment)
	accounts := func() (n int) {
		t.Helper()
		conn, err := pgx.Connect(t.Context(), db.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close(t.Context()) }()
		if err := conn.QueryRow(t.Context(), `SELECT count(*) FROM users`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// A database somebody uses is left alone, and the way out is named.
	db.User(t)
	status, _, stderr := alder(t, "seed", "-dir", inventory)
	if status != exitFailure || !strings.Contains(stderr, "already has accounts") || !strings.Contains(stderr, "make demo-reset") {
		t.Errorf("seed on a used database: status %d, stderr %q", status, stderr)
	}
	// Without an inventory there is nothing to seed, so nothing is dropped either.
	if status, _, stderr := alder(t, "seed", "-reset"); status != exitFailure || !strings.Contains(stderr, "inventory") {
		t.Errorf("seed -reset outside the repository: status %d, stderr %q", status, stderr)
	}
	if n := accounts(); n != 1 {
		t.Fatalf("the refused commands left %d accounts of 1", n)
	}
	// Another machine's database is never recreated.
	elsewhere := maps.Clone(environment)
	elsewhere["DATABASE_URL"] = "postgres://alder:secret@db.example.com:5432/alder"
	setEnvironment(t, elsewhere)
	if status, _, stderr := alder(t, "seed", "-reset", "-dir", inventory); status != exitConfig ||
		!strings.Contains(stderr, `names the host "db.example.com"`) || strings.Contains(stderr, "secret") {
		t.Errorf("seed -reset on another host: status %d, stderr %q", status, stderr)
	}

	// The first half of `make demo-reset`: an empty database, migrated and
	// bootstrapped. The second half is the subject of internal/seed.
	setEnvironment(t, environment)
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	var stdout output
	if err := resetDatabase(t.Context(), &cli{stdout: &stdout, stderr: io.Discard}, cfg); err != nil {
		t.Fatal(err)
	}
	if n := accounts(); n != 0 || !strings.Contains(stdout.String(), "buyer_terms") {
		t.Errorf("after the reset there are %d accounts; the command said:\n%s", n, stdout.String())
	}
}

func TestAPIServesUntilToldToStop(t *testing.T) {
	db := testkit.NewDB(t)
	addr := freeAddress(t)
	environment := fullEnvironment(t, db.URL, addr)
	environment["RUN_WORKERS_IN_API"] = "true"
	setEnvironment(t, environment)

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var stdout, stderr output
	finished := make(chan int, 1)
	go func() { finished <- run(ctx, []string{"api"}, &stdout, &stderr) }()

	waitFor(t, "the API to become ready", &stderr, finished, func() bool {
		status, _ := get("http://" + addr + "/readyz")
		return status == http.StatusOK
	})
	if status, body := get("http://" + addr + "/healthz"); status != http.StatusOK || body != `{"status":"ok"}`+"\n" {
		t.Errorf("/healthz = %d %s", status, body)
	}
	if _, body := get("http://" + addr + "/readyz"); !strings.Contains(body, `"status":"ready"`) {
		t.Errorf("/readyz = %s", body)
	}
	// RUN_WORKERS_IN_API: the same process leads the periodic tasks.
	waitFor(t, "the in-process worker to start", &stderr, finished, func() bool {
		return strings.Contains(stderr.String(), "leading periodic task")
	})

	stop() // what a SIGTERM does
	select {
	case status := <-finished:
		if status != exitOK {
			t.Errorf("exit status after a graceful stop = %d, want 0\n%s", status, stderr.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("the API did not stop\n%s", stderr.String())
	}
	if status, _ := get("http://" + addr + "/healthz"); status != 0 {
		t.Errorf("the port still answers (%d) after the API stopped", status)
	}

	// The log is JSON lines and never carries a secret.
	var started map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(stderr.String()), "\n") {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("a log line is not JSON: %q", line)
		}
		if entry["msg"] == "api started" {
			started = entry
		}
	}
	if started == nil || started["addr"] != addr {
		t.Errorf("no \"api started\" entry for %s in the log:\n%s", addr, stderr.String())
	}
	for _, secret := range []string{environment["BLIND_INDEX_KEY"], environment["URL_SIGNING_KEY"], "alder_local_only", "for-tests-only"} {
		if strings.Contains(stderr.String(), secret) {
			t.Errorf("the log contains a secret (%q)", secret)
		}
	}
	if !strings.Contains(stderr.String(), `"msg":"api stopped"`) {
		t.Error("the log does not record the stop")
	}
}

func TestAPIFailsWhenItsPortIsTaken(t *testing.T) {
	db := testkit.NewDB(t)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taken.Close() }()
	setEnvironment(t, fullEnvironment(t, db.URL, taken.Addr().String()))

	status, _, stderr := alder(t, "api")
	if status != exitFailure || !strings.Contains(stderr, "listening on HTTP_ADDR") {
		t.Errorf("status %d, stderr %q; want a failure that names HTTP_ADDR", status, stderr)
	}
}

func TestWorkerRunsUntilToldToStop(t *testing.T) {
	db := testkit.NewDB(t)
	setEnvironment(t, fullEnvironment(t, db.URL, "127.0.0.1:0"))

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var stdout, stderr output
	finished := make(chan int, 1)
	go func() { finished <- run(ctx, []string{"worker"}, &stdout, &stderr) }()

	waitFor(t, "the worker to lead the periodic tasks", &stderr, finished, func() bool {
		return strings.Contains(stderr.String(), "leading periodic task")
	})
	stop()
	select {
	case status := <-finished:
		if status != exitOK || !strings.Contains(stderr.String(), `"msg":"worker stopped"`) {
			t.Errorf("exit status %d\n%s", status, stderr.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("the worker did not stop\n%s", stderr.String())
	}
}

// freeAddress returns a loopback address nothing is listening on.
func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().String()
}

// get returns the status and body of a GET, or status 0 when nothing answers.
func get(url string) (int, string) {
	client := http.Client{Timeout: 2 * time.Second}
	response, err := client.Get(url)
	if err != nil {
		return 0, ""
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(body)
}

// waitFor polls until condition holds. It fails the test, with the command's log,
// when the command exits first or ten seconds pass.
func waitFor(t *testing.T, what string, log fmt.Stringer, finished <-chan int, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !condition() {
		select {
		case status := <-finished:
			t.Fatalf("the command exited with status %d while waiting for %s\n%s", status, what, log)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s\n%s", what, log)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
