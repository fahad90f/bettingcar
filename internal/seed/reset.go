package seed

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

// ErrNotLocalDatabase refuses to recreate a database on any other machine.
var ErrNotLocalDatabase = errors.New("only a database on this machine (localhost or 127.0.0.1) can be recreated")

// maintenanceDatabase is where a connection goes that creates and drops others. It
// and the templates are never recreated.
const maintenanceDatabase = "postgres"

// RecreateDatabase drops the database named in DATABASE_URL, with everything in it,
// and creates it empty. It refuses to unless the process is a local one in demo mode
// and every host the URL can lead to is this machine.
//
// Files uploaded under the old database stay where they are: with the file-system
// driver, below STORAGE_FS_ROOT. Nothing refers to them any more.
func RecreateDatabase(ctx context.Context, cfg config.Config) error {
	if err := CheckEnvironment(cfg); err != nil {
		return err
	}
	target, err := localDatabase(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	name := target.Database
	target.Database = maintenanceDatabase
	conn, err := pgx.ConnectConfig(ctx, target)
	if err != nil {
		return fmt.Errorf("seed: connecting to the local server: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()

	quoted := pgx.Identifier{name}.Sanitize()
	if err := dropDatabase(ctx, conn, quoted); err != nil {
		return fmt.Errorf("seed: dropping the database %s: %w", name, err)
	}
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+quoted); err != nil {
		return fmt.Errorf("seed: creating the database %s: %w", name, err)
	}
	return nil
}

// localDatabase parses a connection URL and refuses one that leads anywhere but to
// a named database on this machine.
func localDatabase(url string) (*pgx.ConnConfig, error) {
	target, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, errors.New("seed: DATABASE_URL cannot be read") // pgx's own message may repeat the password
	}
	hosts := []string{target.Host}
	for _, fallback := range target.Fallbacks {
		hosts = append(hosts, fallback.Host)
	}
	for _, host := range hosts {
		if host != "localhost" && host != "127.0.0.1" {
			return nil, fmt.Errorf("%w; DATABASE_URL names the host %q", ErrNotLocalDatabase, host)
		}
	}
	if slices.Contains([]string{"", maintenanceDatabase, "template0", "template1"}, target.Database) {
		return nil, fmt.Errorf("seed: DATABASE_URL names the database %q, which is not one to recreate", target.Database)
	}
	return target, nil
}

// dropDatabase drops a database that others may still be connected to. FORCE ends
// their sessions, but an ordinary role may not use it while an autovacuum worker is
// busy there; a plain DROP stops that worker. Between the two, and a few attempts,
// the database goes.
func dropDatabase(ctx context.Context, conn *pgx.Conn, quoted string) error {
	var err error
	for attempt := range 5 {
		if attempt > 0 {
			time.Sleep(200 * time.Millisecond)
		}
		if _, err = conn.Exec(ctx, "DROP DATABASE IF EXISTS "+quoted+" WITH (FORCE)"); err == nil {
			return nil
		}
		if _, err = conn.Exec(ctx, "DROP DATABASE IF EXISTS "+quoted); err == nil {
			return nil
		}
	}
	return err
}
