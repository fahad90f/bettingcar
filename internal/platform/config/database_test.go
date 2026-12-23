package config_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/pg/pgtest"
)

func withEnv(env config.Env, demoMode bool) config.Config {
	c := config.ForTest()
	c.Env = env
	c.DemoMode = demoMode
	return c
}

func TestCheckDatabaseRefusesDemoDataWhenDeployed(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t, pgtest.NewMigrated(t))

	environments := []config.Env{config.EnvLocal, config.EnvTest, config.EnvStaging, config.EnvProduction}

	// A freshly migrated database carries no marker: every environment may use it.
	for _, env := range environments {
		if err := withEnv(env, false).CheckDatabase(ctx, pool); err != nil {
			t.Errorf("%s against an unmarked database: %v", env, err)
		}
	}
	if kind, err := config.DatabaseKind(ctx, pool); err != nil || kind != "" {
		t.Fatalf("DatabaseKind before the seed = %q, %v; want no marker", kind, err)
	}

	if err := withEnv(config.EnvLocal, true).MarkDemoDatabase(ctx, pool); err != nil {
		t.Fatalf("MarkDemoDatabase: %v", err)
	}
	// Marking is idempotent: the seed can run again.
	if err := withEnv(config.EnvTest, true).MarkDemoDatabase(ctx, pool); err != nil {
		t.Fatalf("second MarkDemoDatabase: %v", err)
	}
	if kind, err := config.DatabaseKind(ctx, pool); err != nil || kind != config.EnvironmentKindDemo {
		t.Fatalf("DatabaseKind after the seed = %q, %v; want %q", kind, err, config.EnvironmentKindDemo)
	}

	for _, env := range environments {
		err := withEnv(env, false).CheckDatabase(ctx, pool)
		deployed := env == config.EnvStaging || env == config.EnvProduction
		switch {
		case deployed && err == nil:
			t.Errorf("%s started against a database marked as demo", env)
		case deployed && !strings.Contains(err.Error(), "refuses to start"):
			t.Errorf("%s: unhelpful error: %v", env, err)
		case deployed && !errors.Is(err, config.ErrDemoDatabase):
			t.Errorf("%s: the refusal does not wrap ErrDemoDatabase: %v", env, err)
		case !deployed && err != nil:
			t.Errorf("%s against a demo database: %v", env, err)
		}
	}
}

func TestOnlyDemoModeCanMarkADatabase(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t, pgtest.NewMigrated(t))

	refused := []config.Config{
		withEnv(config.EnvLocal, false),
		withEnv(config.EnvProduction, true),
		withEnv(config.EnvStaging, true),
	}
	for _, c := range refused {
		if err := c.MarkDemoDatabase(ctx, pool); err == nil {
			t.Errorf("env=%s demo_mode=%v was allowed to mark the database as demo", c.Env, c.DemoMode)
		}
	}
	if kind, err := config.DatabaseKind(ctx, pool); err != nil || kind != "" {
		t.Errorf("DatabaseKind = %q, %v; want the database left unmarked", kind, err)
	}
}

func TestTheSeedMarkerFormatIsUnderstood(t *testing.T) {
	// The marker is documented in the schema as the JSON string "demo"; a seed that
	// writes the row itself must be recognised too.
	ctx := context.Background()
	pool := pgtest.Pool(t, pgtest.NewMigrated(t))
	if _, err := pool.Exec(ctx, `INSERT INTO system_settings (key, value) VALUES ('environment_kind', '"demo"')`); err != nil {
		t.Fatal(err)
	}
	if err := withEnv(config.EnvProduction, false).CheckDatabase(ctx, pool); err == nil {
		t.Error("production started against a database marked by a hand-written seed row")
	}
}

func TestDatabaseKindBeforeMigrations(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t, pgtest.New(t))

	kind, err := config.DatabaseKind(ctx, pool)
	if err != nil || kind != "" {
		t.Errorf("DatabaseKind on an empty database = %q, %v; want no marker and no error", kind, err)
	}
	if err := withEnv(config.EnvProduction, false).CheckDatabase(ctx, pool); err != nil {
		t.Errorf("CheckDatabase on an empty database: %v", err)
	}
}

func TestForTestPointsAtTheTestServer(t *testing.T) {
	t.Setenv("TEST_DATABASE_URL", "")
	if got := config.ForTest().DatabaseURL; !strings.HasPrefix(got, "postgres://alder:") || !strings.HasSuffix(got, "/postgres?sslmode=disable") {
		t.Errorf("default test database URL = %q", got)
	}
	t.Setenv("TEST_DATABASE_URL", "postgres://ci@db:5432/postgres")
	if got := config.TestDatabaseURL(); got != "postgres://ci@db:5432/postgres" {
		t.Errorf("TestDatabaseURL = %q, want TEST_DATABASE_URL", got)
	}
}
