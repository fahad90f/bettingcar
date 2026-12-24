package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/fahad90f/bettingcar/db"
)

// All, passed to Down as the number of steps, rolls back every migration.
const All = -1

// Migration describes one embedded migration and whether the database has it.
type Migration struct {
	Version   int64
	Name      string    // file name, e.g. "00005_auctions_bidding.sql"
	Applied   bool      // false when pending
	AppliedAt time.Time // zero when pending
}

// Up applies every pending migration.
func Up(ctx context.Context, databaseURL string) error {
	return with(ctx, databaseURL, func(p *goose.Provider) error {
		_, err := p.Up(ctx)
		return err
	})
}

// Down rolls back the newest steps migrations, stopping early at an empty schema.
// Pass All to roll back everything.
func Down(ctx context.Context, databaseURL string, steps int) error {
	if steps != All && steps < 1 {
		return fmt.Errorf("migrate: steps must be positive or migrate.All, got %d", steps)
	}
	return with(ctx, databaseURL, func(p *goose.Provider) error {
		if steps == All {
			_, err := p.DownTo(ctx, 0)
			return err
		}
		for range steps {
			if _, err := p.Down(ctx); errors.Is(err, goose.ErrNoNextVersion) {
				return nil
			} else if err != nil {
				return err
			}
		}
		return nil
	})
}

// Status lists the embedded migrations in order.
func Status(ctx context.Context, databaseURL string) ([]Migration, error) {
	var out []Migration
	err := with(ctx, databaseURL, func(p *goose.Provider) error {
		statuses, err := p.Status(ctx)
		if err != nil {
			return err
		}
		for _, s := range statuses {
			out = append(out, Migration{
				Version:   s.Source.Version,
				Name:      path.Base(s.Source.Path),
				Applied:   s.State == goose.StateApplied,
				AppliedAt: s.AppliedAt,
			})
		}
		return nil
	})
	return out, err
}

// with runs fn against a goose provider for the embedded migrations.
func with(ctx context.Context, databaseURL string, fn func(*goose.Provider) error) (err error) {
	conn, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("migrate: opening the database: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close()) }()

	migrations, err := fs.Sub(db.Migrations, "migrations")
	if err != nil {
		return fmt.Errorf("migrate: reading embedded migrations: %w", err)
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, migrations, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if err := fn(provider); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}
