package testkit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	marketfiles "github.com/fahad90f/bettingcar/config"
	"github.com/fahad90f/bettingcar/db"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/migrate"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

const (
	templatePrefix = namePrefix + "tpl_"
	// buildingSuffix marks a template that is still being migrated. It gets its
	// real name, atomically, only once it is complete.
	buildingSuffix = "_building"

	// templateRecipe is part of the template's name. Change it when the way the
	// template is built changes, so that old templates are not reused.
	templateRecipe = "v1"

	// templateLock serialises template creation across the test binaries that
	// `go test ./...` runs side by side.
	templateLock = "alder.testkit.template"

	// A test database this old was left by a run that was killed before its
	// clean-up. A template of another schema this long unused is no longer wanted.
	staleTestAfter     = time.Hour
	staleTemplateAfter = 6 * time.Hour
)

var (
	testName     = regexp.MustCompile(`^` + namePrefix + `([0-9]{9,11})_[0-9a-f]{8}$`)
	templateName = regexp.MustCompile(`^` + templatePrefix + `[0-9a-f]{16}(` + buildingSuffix + `)?$`)
	lastUsed     = regexp.MustCompile(`last used ([0-9]+)$`)

	template struct {
		once sync.Once
		name string
		err  error
	}
)

// ensureTemplate returns the name of the template database for the schema and
// market configuration compiled into this test binary, building it first when the
// server does not have it. It does the work once per test binary.
func ensureTemplate(ctx context.Context) (string, error) {
	template.once.Do(func() { template.name, template.err = prepareTemplate(ctx) })
	return template.name, template.err
}

func prepareTemplate(ctx context.Context) (string, error) {
	name, err := currentTemplateName()
	if err != nil {
		return "", err
	}
	return name, prepareNamed(ctx, name)
}

// prepareNamed makes sure the template called name exists and is marked as in
// use, then tidies the server. Concurrent callers, in this process or another,
// take turns: one builds and the others find the template ready.
func prepareNamed(ctx context.Context, name string) error {
	admin, err := adminConnect(ctx)
	if err != nil {
		return err
	}
	defer closeConn(admin)

	// A session lock: it is released when this connection closes, even if the test
	// binary is killed while it builds.
	if _, err := admin.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, templateLock); err != nil {
		return fmt.Errorf("locking template creation: %w", err)
	}
	var exists bool
	if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if err := buildTemplate(ctx, admin, name); err != nil {
			return fmt.Errorf("building %s: %w", name, err)
		}
	}
	if err := markUsed(ctx, admin, name, time.Now()); err != nil {
		return err
	}
	sweep(ctx, admin, name, time.Now())
	return nil
}

// markUsed records when a template was last wanted, so that the templates of
// other schemas can be told apart from the ones nobody tests any more.
func markUsed(ctx context.Context, admin *pgx.Conn, name string, at time.Time) error {
	comment := fmt.Sprintf("Alder test kit template (see internal/platform/testkit); last used %d", at.Unix())
	_, err := admin.Exec(ctx, "COMMENT ON DATABASE "+quote(name)+" IS "+quoteLiteral(comment))
	return err
}

// currentTemplateName derives the template's name from everything that determines
// its contents: the migrations, and the market configuration and legal documents
// that bootstrapping copies into it. A change to any of them names a new template.
func currentTemplateName() (string, error) {
	digest := sha256.New()
	digest.Write([]byte(templateRecipe))
	for _, source := range []fs.FS{db.Migrations, marketfiles.Files} {
		err := fs.WalkDir(source, ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			content, err := fs.ReadFile(source, path)
			if err != nil {
				return err
			}
			// The length prefixes keep file boundaries part of what is hashed.
			digest.Write(fmt.Appendf(nil, "\n%d:%s\n%d:", len(path), path, len(content)))
			digest.Write(content)
			return nil
		})
		if err != nil {
			return "", fmt.Errorf("hashing the embedded schema and configuration: %w", err)
		}
	}
	return templatePrefix + hex.EncodeToString(digest.Sum(nil))[:16], nil
}

// buildTemplate creates the template under a temporary name, migrates and
// bootstraps it, and only then gives it its real name. A build that dies half-way
// therefore never leaves something that looks like a finished template.
func buildTemplate(ctx context.Context, admin *pgx.Conn, name string) error {
	building := name + buildingSuffix
	if err := dropDatabase(ctx, building); err != nil {
		return err
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+quote(building)); err != nil {
		return err
	}
	if err := fillTemplate(ctx, building); err != nil {
		return errors.Join(err, dropDatabase(context.WithoutCancel(ctx), building))
	}
	// PostgreSQL only renames, and only clones, a database nobody is connected to;
	// fillTemplate has closed its connections.
	_, err := admin.Exec(ctx, "ALTER DATABASE "+quote(building)+" RENAME TO "+quote(name))
	return err
}

func fillTemplate(ctx context.Context, name string) error {
	databaseURL, err := urlFor(name)
	if err != nil {
		return err
	}
	if err := migrate.Up(ctx, databaseURL); err != nil {
		return err
	}
	marketConfig, err := market.Load()
	if err != nil {
		return err
	}
	pool, err := pg.Connect(ctx, databaseURL, pg.WithApplicationName("alder-testkit-template"))
	if err != nil {
		return err
	}
	defer pool.Close()
	return marketConfig.Bootstrap(ctx, pool)
}

// sweep removes what earlier runs left behind: test databases whose run was killed
// and templates of schemas nobody has tested for a while. It runs under the
// template lock and is best effort: failing to tidy up never fails a test.
func sweep(ctx context.Context, admin *pgx.Conn, current string, now time.Time) {
	rows, err := admin.Query(ctx, `
		SELECT d.datname, coalesce(shobj_description(d.oid, 'pg_database'), '')
		FROM pg_database d WHERE d.datname LIKE $1`, namePrefix+"%")
	if err != nil {
		return
	}
	type database struct{ name, comment string }
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (database, error) {
		var d database
		return d, row.Scan(&d.name, &d.comment)
	})
	if err != nil {
		return
	}
	var stale []string
	for _, d := range found {
		switch {
		case d.name == current:
		case templateName.MatchString(d.name):
			// A template without a usable timestamp is a failed build.
			if used, ok := unixIn(lastUsed.FindStringSubmatch(d.comment)); !ok || now.Sub(used) > staleTemplateAfter {
				stale = append(stale, d.name)
			}
		default:
			if created, ok := unixIn(testName.FindStringSubmatch(d.name)); ok && now.Sub(created) > staleTestAfter {
				stale = append(stale, d.name)
			}
		}
	}
	slices.Sort(stale)
	for _, name := range stale {
		_ = dropDatabase(ctx, name)
	}
}

// unixIn reads the Unix time captured by a regular expression match.
func unixIn(match []string) (time.Time, bool) {
	if len(match) < 2 {
		return time.Time{}, false
	}
	seconds, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(seconds, 0), true
}

// quoteLiteral quotes a string for a statement that takes no parameters.
func quoteLiteral(s string) string {
	quoted := make([]byte, 0, len(s)+2)
	quoted = append(quoted, '\'')
	for i := range len(s) {
		if s[i] == '\'' {
			quoted = append(quoted, '\'')
		}
		quoted = append(quoted, s[i])
	}
	return string(append(quoted, '\''))
}
