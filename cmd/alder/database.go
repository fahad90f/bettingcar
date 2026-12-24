package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/migrate"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// databaseConfig loads the configuration for a command that needs only the
// database.
func databaseConfig() (config.Config, error) {
	cfg, err := loadConfig()
	if err != nil {
		return config.Config{}, err
	}
	return cfg, requireVariables(cfg, "APP_ENV", "DATABASE_URL")
}

// runMigrate applies, lists or rolls back the embedded schema migrations.
func runMigrate(ctx context.Context, c *cli, args []string) error {
	if len(args) == 0 {
		return usagef("a subcommand is needed: up, status or down")
	}
	action, rest := args[0], args[1:]
	switch action {
	case "up", "status", "down":
	default:
		return usagef("unknown subcommand %q (want up, status or down)", action)
	}
	cfg, err := databaseConfig()
	if err != nil {
		return err
	}
	switch action {
	case "up":
		if err := noArguments("up", rest); err != nil {
			return err
		}
		if err := migrate.Up(ctx, cfg.DatabaseURL); err != nil {
			return err
		}
		printf(c.stdout, "migrations are up to date\n")
		return printMigrations(ctx, c.stdout, cfg.DatabaseURL)
	case "status":
		if err := noArguments("status", rest); err != nil {
			return err
		}
		return printMigrations(ctx, c.stdout, cfg.DatabaseURL)
	}
	return migrateDown(ctx, c, cfg, rest)
}

// migrateDown rolls back the newest migrations. Rolling back drops tables and the
// data in them, so a deployed environment needs -force.
func migrateDown(ctx context.Context, c *cli, cfg config.Config, args []string) error {
	flags := flag.NewFlagSet("migrate down", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	force := flags.Bool("force", false, "roll back even when APP_ENV is staging or production")
	if err := flags.Parse(args); err != nil {
		return usagef("down: %v", err)
	}
	steps := 1
	switch {
	case flags.NArg() > 1:
		return usagef("down takes at most one argument: a number of migrations, or all")
	case flags.Arg(0) == "all":
		steps = migrate.All
	case flags.NArg() == 1:
		n, err := strconv.Atoi(flags.Arg(0))
		if err != nil || n < 1 {
			return usagef("down: %q is not a positive number of migrations, or all", flags.Arg(0))
		}
		steps = n
	}
	if !*force && (cfg.Env == config.EnvStaging || cfg.Env == config.EnvProduction) {
		return usagef("down: rolling back deletes data and APP_ENV is %s; pass -force if that is really intended", cfg.Env)
	}
	if err := migrate.Down(ctx, cfg.DatabaseURL, steps); err != nil {
		return err
	}
	printf(c.stdout, "rolled back\n")
	return printMigrations(ctx, c.stdout, cfg.DatabaseURL)
}

func printMigrations(ctx context.Context, w io.Writer, databaseURL string) error {
	migrations, err := migrate.Status(ctx, databaseURL)
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	printf(table, "VERSION\tAPPLIED\tMIGRATION\n")
	for _, m := range migrations {
		applied := "pending"
		if m.Applied {
			applied = m.AppliedAt.UTC().Format("2006-01-02 15:04:05 UTC")
		}
		printf(table, "%d\t%s\t%s\n", m.Version, applied, m.Name)
	}
	return table.Flush()
}

// runBootstrap publishes the fee schedules and legal documents of
// config/market.json into their immutable tables. It is idempotent.
func runBootstrap(ctx context.Context, c *cli, args []string) error {
	if err := noArguments("bootstrap", args); err != nil {
		return err
	}
	cfg, err := databaseConfig()
	if err != nil {
		return err
	}
	return bootstrap(ctx, c, cfg)
}

func bootstrap(ctx context.Context, c *cli, cfg config.Config) error {
	marketConfig, err := market.Load()
	if err != nil {
		return err
	}
	pool, err := pg.Connect(ctx, cfg.DatabaseURL, pg.WithApplicationName("alder-bootstrap"))
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := cfg.CheckDatabase(ctx, pool); err != nil {
		return err
	}
	if err := marketConfig.Bootstrap(ctx, pool); err != nil {
		if isUndefinedTable(err) {
			return fmt.Errorf("the schema is missing; run `alder migrate up` first: %w", err)
		}
		return err
	}
	for _, schedule := range marketConfig.FeeSchedules {
		printf(c.stdout, "fee schedule %s v%d (%s) is published\n", schedule.Code, schedule.Version, schedule.Currency)
	}
	for _, document := range marketConfig.LegalDocuments {
		printf(c.stdout, "%s %s is published\n", document.Kind, document.Version)
	}
	return nil
}

func isUndefinedTable(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pgErr.Code == "42P01"
}
