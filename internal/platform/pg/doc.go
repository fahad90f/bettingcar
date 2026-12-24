// Package pg holds the PostgreSQL plumbing shared by every domain: the connection
// pool, the query interface generated code is written against, transactions and the
// classification of database errors.
//
//   - [Connect] opens a pgx pool with the settings the application relies on: UTC
//     sessions, timestamps scanned in UTC, bounded connection lifetimes and a limit on
//     transactions left idle, because a stalled transaction that holds an auction row
//     lock would stop bidding on that lot.
//   - [DBTX] is the interface sqlc generates for pgx/v5. A pool and a transaction both
//     satisfy it, so a query helper works inside or outside a transaction.
//   - [InTx] runs a function in a read committed transaction and rolls back on error
//     or panic.
//   - [IsUniqueViolation] and its siblings recognise constraint failures by SQLSTATE
//     and, where it matters, by constraint name. Rules enforced by triggers surface as
//     check violations (a broken invariant) or restrict violations (an attempt to
//     change an immutable or append-only record).
//   - [ClockNow] reads the database clock, the only clock that decides anything.
//
// Subpackage pgtest creates scratch databases for tests.
package pg
