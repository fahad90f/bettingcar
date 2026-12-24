package testkit

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// fixtureTimeout bounds one fixture. A fixture that waits longer is stuck behind a
// lock the test itself holds.
const fixtureTimeout = 30 * time.Second

// inTx runs one fixture's statements in a transaction and fails the test, naming
// the fixture, when the database refuses any of them. The fixtures write rows
// directly, but through every constraint and trigger of the schema: a fixture
// that the schema refuses is a bug in the fixture, never something to work around.
func (db *DB) inTx(t testing.TB, fixture string, fn func(ctx context.Context, tx pgx.Tx) error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), fixtureTimeout)
	defer cancel()
	if err := pg.InTx(ctx, db.Pool, func(tx pgx.Tx) error { return fn(ctx, tx) }); err != nil {
		t.Fatalf("testkit: %s: %v", fixture, err)
	}
}

// FieldAAD is the additional data the fixtures bind an encrypted column to:
// "<table>.<column>:<primary key>", the form package secrets gives as its example.
// Code under test must use the same form to read what a fixture encrypted:
//
//	plain, err := db.Keyring.Decrypt(ciphertext, testkit.FieldAAD("listings", "vin", listing.ID))
func FieldAAD(table, column string, id uuid.UUID) []byte {
	return []byte(table + "." + column + ":" + id.String())
}

// seal encrypts a fixture value for a column of the row with the given key.
func (db *DB) seal(value, table, column string, id uuid.UUID) []byte {
	return db.Keyring.Encrypt([]byte(value), FieldAAD(table, column, id))
}
