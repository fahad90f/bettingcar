package testkit

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

// Test binaries of different packages start at the same moment and all want the
// template. The advisory lock makes them take turns: without it two builders would
// each drop and recreate the half-built database of the other.
func TestConcurrentCallersBuildOneTemplate(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()
	// A name of its own, so that this test really builds.
	name := templatePrefix + randomHex(8)
	t.Cleanup(func() { _ = dropDatabase(context.Background(), name) })

	const callers = 6
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() { errs[i] = prepareNamed(ctx, name) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("caller %d: %v", i, err)
		}
	}
	if databaseExists(t, name+buildingSuffix) {
		t.Error("the half-built database was left behind")
	}

	// The result is a complete template: a clone of it is migrated and bootstrapped.
	clone := fmt.Sprintf(testNameFormat, time.Now().Unix(), randomHex(4))
	if err := adminExec(ctx, "CREATE DATABASE "+quote(clone)+" TEMPLATE "+quote(name)); err != nil {
		t.Fatalf("cloning the template: %v", err)
	}
	t.Cleanup(func() { _ = dropDatabase(context.Background(), clone) })
	cloneURL, err := urlFor(clone)
	if err != nil {
		t.Fatal(err)
	}
	conn := connectTo(t, cloneURL)
	var terms int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM terms_versions WHERE status = 'published'`).Scan(&terms); err != nil || terms == 0 {
		t.Errorf("published terms in a clone = %d, %v; want the bootstrapped documents", terms, err)
	}
}

func TestSweepRemovesOnlyWhatIsStale(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()
	admin, err := adminConnect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer closeConn(admin)
	// The sweep runs under the template lock; so does this test, which keeps a
	// sweep in another test binary from tidying up half of its set-up.
	if _, err := admin.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, templateLock); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	old := now.Add(-2 * staleTestAfter)
	create := func(name string) string {
		t.Helper()
		if _, err := admin.Exec(ctx, "CREATE DATABASE "+quote(name)); err != nil {
			t.Fatalf("creating %s: %v", name, err)
		}
		t.Cleanup(func() { _ = dropDatabase(context.Background(), name) })
		return name
	}
	template := func(usedAt time.Time, suffix string) string {
		name := create(templatePrefix + randomHex(8) + suffix)
		if !usedAt.IsZero() {
			if err := markUsed(ctx, admin, name, usedAt); err != nil {
				t.Fatal(err)
			}
		}
		return name
	}

	current := template(now.Add(-2*staleTemplateAfter), "") // however old, it is the one in use
	stale := []string{
		create(fmt.Sprintf(testNameFormat, old.Unix(), randomHex(4))), // a killed run's test database
		template(now.Add(-2*staleTemplateAfter), ""),                  // another schema, long unused
		template(time.Time{}, buildingSuffix),                         // a build that died
	}
	kept := []string{
		current,
		create(fmt.Sprintf(testNameFormat, now.Unix(), randomHex(4))), // a test that is running now
		template(now.Add(-time.Minute), ""),                           // another checkout's, in use
		create(namePrefix + "notes_" + randomHex(4)),                  // not a name the kit gives
	}

	sweep(ctx, admin, current, now)

	for _, name := range stale {
		if databaseExists(t, name) {
			t.Errorf("%s is stale and was not removed", name)
		}
	}
	for _, name := range kept {
		if !databaseExists(t, name) {
			t.Errorf("%s was removed, but it is not stale", name)
		}
	}
}
