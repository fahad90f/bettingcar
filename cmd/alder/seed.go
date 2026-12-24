package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"text/tabwriter"
	"time"

	"github.com/fahad90f/bettingcar/internal/app"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/migrate"
	"github.com/fahad90f/bettingcar/internal/seed"
)

// runSeed loads the demo data. Demo data must never reach a deployed database, so
// the command refuses to run unless the process is a local one in demo mode; the
// seed itself checks again, and refuses a database that already has accounts.
//
// With -reset it first recreates the local database named in DATABASE_URL, migrates
// it and publishes the fee schedules and terms: `make demo-reset`.
func runSeed(ctx context.Context, c *cli, args []string) error {
	flags := flag.NewFlagSet("seed", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	reset := flags.Bool("reset", false, "recreate the local database first")
	dir := flags.String("dir", seed.DefaultDir, "where inventory.json and media/ are")
	if err := flags.Parse(args); err != nil {
		return usagef("seed: %v", err)
	}
	if err := noArguments("seed", flags.Args()); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if err := seed.CheckEnvironment(cfg); err != nil {
		return &configError{err: err}
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := seed.CheckInventory(*dir); err != nil {
		return err
	}
	if *reset {
		if err := resetDatabase(ctx, c, cfg); err != nil {
			return err
		}
	}

	// The seed says what it does itself; from the application it runs, only what
	// went wrong is worth a line.
	cfg.LogLevel = max(cfg.LogLevel, slog.LevelWarn)
	application, err := app.New(ctx, cfg, platform.WithLogger(newLogger(cfg, c.stderr)), platform.WithApplicationName("alder-seed"))
	if err != nil {
		return err
	}
	defer func() { _ = application.Close() }()

	result, err := seed.Run(ctx, application, seed.Options{
		Dir:      *dir,
		Progress: func(message string) { printf(c.stdout, "seeding: %s\n", message) },
	})
	if err != nil {
		return err
	}
	return printSeed(c.stdout, cfg, result)
}

// resetDatabase recreates the local database and brings it to the point where the
// seed can start.
func resetDatabase(ctx context.Context, c *cli, cfg config.Config) error {
	if err := seed.RecreateDatabase(ctx, cfg); err != nil {
		if errors.Is(err, seed.ErrNotLocalDatabase) {
			return &configError{err: err}
		}
		return err
	}
	printf(c.stdout, "the local database was recreated\n")
	if err := migrate.Up(ctx, cfg.DatabaseURL); err != nil {
		return err
	}
	printf(c.stdout, "migrations are up to date\n")
	return bootstrap(ctx, c, cfg)
}

// printSeed lists what was created and how to sign in.
func printSeed(w io.Writer, cfg config.Config, result seed.Result) error {
	printf(w, "\nThe demo is ready: %d lots, %d submissions, %d bids, %d images in %s.\n",
		result.Lots, result.Submissions, result.Bids, result.Images, result.Elapsed.Round(100*time.Millisecond))
	printf(w, "Lot %03d closes first, in %s. All images are illustrations.\n\n",
		result.NextLot, time.Until(result.NextCloses).Round(time.Second))

	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	printf(table, "ACCOUNT\tNAME\tSIGN-IN\tSET UP AS\n")
	for _, account := range result.Accounts {
		signIn := "demo sign-in"
		if account.HasPassword {
			signIn = "password"
		}
		printf(table, "%s\t%s\t%s\t%s\n", account.Email, account.DisplayName, signIn, account.About)
	}
	if err := table.Flush(); err != nil {
		return err
	}
	printf(w, "\nPassword of every member: %s\n", seed.Password)
	printf(w, "Staff have no password. Enter any account, staff included, at %s/dev/accounts.\n", cfg.PublicWebOrigin)
	return nil
}
