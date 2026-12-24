// Package pgtest creates throwaway PostgreSQL databases for tests of the platform
// packages. Each database is created from the server named by TEST_DATABASE_URL
// (see config.TestDatabaseURL) and dropped when the test, or the test binary,
// finishes.
//
//	func TestSomething(t *testing.T) {
//	    pool := pgtest.Pool(t, pgtest.NewMigrated(t))
//	    ...
//	}
//
// Packages that want one database for all their tests call CreateMigrated from
// TestMain and drop it afterwards. The application-level harness with fixtures and
// contract validation is package testkit; this package only knows about databases.
package pgtest
