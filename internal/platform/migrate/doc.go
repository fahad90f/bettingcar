// Package migrate applies the reviewed SQL migrations that are embedded in the
// binary (package db) to a database, using goose as a library.
//
//	migrate.Up(ctx, url)                 // apply everything pending
//	migrate.Down(ctx, url, 1)            // roll back the newest migration
//	migrate.Down(ctx, url, migrate.All)  // roll back to an empty schema
//	migrate.Status(ctx, url)             // what is applied, what is pending
//
// Every call opens its own short-lived connection through the pgx database/sql
// driver and holds a PostgreSQL advisory lock for its duration, so two processes
// that start together cannot interleave migrations. Run it with a role that owns the
// schema; the API and workers should connect with the restricted runtime role
// described in migration 00008.
package migrate
