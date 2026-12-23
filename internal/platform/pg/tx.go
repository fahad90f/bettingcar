package pg

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// TxBeginner starts transactions. *pgxpool.Pool and *pgx.Conn satisfy it.
type TxBeginner interface {
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// rollbackTimeout bounds the rollback sent after a failure, which must still reach
// the server when the request's own context has already been cancelled.
const rollbackTimeout = 5 * time.Second

// InTx runs fn in a read committed transaction. The transaction commits when fn
// returns nil and rolls back when fn returns an error or panics. The error from fn is
// returned unchanged, so typed errors keep their meaning for the caller.
//
// Read committed is deliberate: the auction engine serialises on explicit row locks
// (SELECT ... FOR UPDATE) and then reads the latest committed state.
func InTx(ctx context.Context, db TxBeginner, fn func(pgx.Tx) error) error {
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return fmt.Errorf("pg: beginning a transaction: %w", err)
	}
	committed := false
	// Deferred rather than called on the error path so that it also runs while a
	// panic from fn unwinds.
	defer func() {
		if !committed {
			rollback(ctx, tx)
		}
	}()

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("pg: committing: %w", err)
	}
	committed = true
	return nil
}

func rollback(ctx context.Context, tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
	defer cancel()
	// Nothing useful can be done with a rollback error: the original failure is the
	// one to report, and the pool discards a connection it cannot reset.
	_ = tx.Rollback(ctx)
}
