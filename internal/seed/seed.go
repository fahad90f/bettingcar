// Package seed fills an empty local database with the demo: the accounts, lots and
// submissions of seed/demo/inventory.json, each with the history it would have had
// if it had come about through the product.
//
// It runs only with APP_ENV=local and DEMO_MODE=true, and only on a database that
// is migrated, bootstrapped and has no accounts yet. The first thing it writes is
// the marker that makes a staging or production process refuse the database
// (config.MarkDemoDatabase). Every account, listing and auction it makes is flagged
// is_demo, every address ends in @demo.alder.example, and telephone and identity
// numbers have the form of real ones and belong to nobody.
//
// How the past is written:
//
//   - Nothing goes around the schema. Every trigger checks every row; the only thing
//     relaxed is the age of a bid (alder.seed_mode, for the length of a transaction).
//   - Rows are written with the domains' own queries (their store packages) wherever
//     those take the time as an argument, and by a plain statement where they stamp
//     the present.
//   - Every bid is decided by bidding.Decide, and every settlement is opened by
//     settlement.OpenForSoldAuction, as in the product.
//   - Images and documents go through the media pipeline (media.ImportTrusted).
//   - What has to have happened a moment ago (a report, a dispute, a request for a
//     second approval) is done by the application itself, through its own handler.
//
// All times are relative to the moment the images are in and the lots are written.
//
// Files:
//
//	seed.go         the run: refusals, order of work, result
//	reset.go        recreating a local database
//	inventory.go    the inventory and the media manifest
//	content.go      the words about each vehicle
//	accounts.go     members, sellers, staff, payout destinations
//	listings.go     listings with their evidence, images and reviews
//	bidplan.go      making up a bid history
//	auctions.go     publishing, bidding and closing
//	settlements.go  payment, handover and payout
//	activity.go     questions, viewings, watchlists, saved searches
//	operations.go   the work waiting for staff
//	history.go      audit log and notifications of the past; one pass of the worker
//	client.go       acting as an account through the application's handler
//	document.go     the demo documents
package seed

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fahad90f/bettingcar/internal/app"
	"github.com/fahad90f/bettingcar/internal/bidding"
	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/identity"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/media"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/settlement"
)

const (
	// DefaultDir is where the demo inventory lives, from the repository's root.
	DefaultDir = "seed/demo"

	// Password is the password of every demo member. It is no secret: the accounts
	// exist only in a local demonstration. Staff have none and use the demo sign-in.
	Password = "alder-demo-2026"
)

var (
	// ErrNotLocal refuses every environment but a local one in demo mode.
	ErrNotLocal = errors.New("the demo seed only runs with APP_ENV=local and DEMO_MODE=true")
	// ErrNotEmpty refuses a database that already has accounts.
	ErrNotEmpty = errors.New("the database already has accounts, so the demo data was not loaded. " +
		"To start over, run `make demo-reset`: it recreates the local database named in DATABASE_URL and seeds it")
	// ErrNotBootstrapped refuses a database without fee schedules and terms.
	ErrNotBootstrapped = errors.New("the database has no fee schedule or terms yet; run `alder migrate up` and `alder bootstrap` first")
)

// CheckEnvironment returns ErrNotLocal, naming what was found, unless demo data may
// be created under cfg.
func CheckEnvironment(cfg config.Config) error {
	if cfg.IsLocal() && cfg.DemoMode {
		return nil
	}
	return fmt.Errorf("%w (found APP_ENV=%s, DEMO_MODE=%t)", ErrNotLocal, cfg.Env, cfg.DemoMode)
}

// CheckInventory reports whether the demo inventory can be read from dir, so that a
// command can find out before it recreates a database.
func CheckInventory(dir string) error {
	_, _, err := loadInventory(dir)
	return err
}

// Options adjusts Run.
type Options struct {
	// Dir holds inventory.json and media/ (DefaultDir when empty).
	Dir string
	// Progress, when set, is told what the seed is doing.
	Progress func(message string)
}

// Result says what a run created.
type Result struct {
	Accounts    []Account
	Lots        int
	Submissions int
	Images      int
	Bids        int
	Elapsed     time.Duration
	// NextLot is the lot that closes first, at NextCloses.
	NextLot    int
	NextCloses time.Time
}

// Account is a seeded account as the command prints it.
type Account struct {
	Email       string
	DisplayName string
	// About is what the account is set up to show.
	About string
	// HasPassword is true for members, who sign in with Password.
	HasPassword bool
}

// seeder is one run.
type seeder struct {
	deps     platform.Deps
	handler  http.Handler
	dir      string
	progress func(string)

	identity   *identity.Module
	media      []*media.Module // one per import worker, see workers
	bidding    *bidding.Module
	settlement *settlement.Module
	lots       *lotview.Reader

	inventory inventory
	manifest  manifest

	// now is the moment everything is relative to, by the database clock.
	now         time.Time
	currency    string
	schedule    fees.Schedule
	buyerTerms  market.Terms
	sellerTerms market.Terms

	accounts map[string]*account
	order    []string // account keys in inventory order
	listings map[string]*listing
	auctions map[int]*auction

	entries []pastEntry
	notices []pastNotice
	images  int
	bids    int
}

// Run loads the demo into the application's database.
func Run(ctx context.Context, application *app.App, opts Options) (Result, error) {
	started := time.Now()
	deps := application.Deps()
	if err := CheckEnvironment(deps.Config); err != nil {
		return Result{}, err
	}
	s := &seeder{
		deps: deps, handler: application.Handler(), dir: opts.Dir, progress: opts.Progress,
		identity: identity.New(deps), bidding: bidding.New(deps), settlement: settlement.New(deps), lots: lotview.New(deps),
		accounts: map[string]*account{}, listings: map[string]*listing{}, auctions: map[int]*auction{},
	}
	if s.dir == "" {
		s.dir = DefaultDir
	}
	if s.progress == nil {
		s.progress = func(string) {}
	}
	for range importWorkers() {
		s.media = append(s.media, media.New(deps))
	}
	// Everything that can be refused is refused before the first write.
	var err error
	if s.inventory, s.manifest, err = loadInventory(s.dir); err != nil {
		return Result{}, err
	}
	if err := s.checkDatabase(ctx); err != nil {
		return Result{}, err
	}
	if err := deps.Config.MarkDemoDatabase(ctx, deps.Pool); err != nil {
		return Result{}, err
	}

	for _, step := range []struct {
		message string
		run     func(context.Context) error
	}{
		{"accounts", s.seedAccounts},
		{"listings and images", s.seedListings},
		{"auctions, bids and settlements", s.seedAuctions},
		{"questions, viewings and watchlists", s.seedActivity},
		{"the lot about to close", s.seedClosingLots},
		{"audit log", s.writeAudit},
		{"work for staff", s.seedOperations},
		{"notifications", s.deliver},
	} {
		s.progress(step.message)
		if err := step.run(ctx); err != nil {
			return Result{}, fmt.Errorf("%w (the database is partly filled; `make demo-reset` starts over)", err)
		}
	}
	return s.result(time.Since(started)), nil
}

// checkDatabase refuses a database that is not empty or not ready.
func (s *seeder) checkDatabase(ctx context.Context) error {
	var populated bool
	if err := s.deps.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&populated); err != nil {
		if missing, ok := errors.AsType[*pgconn.PgError](err); ok && missing.Code == "42P01" { // undefined_table
			return ErrNotBootstrapped
		}
		return fmt.Errorf("seed: looking for accounts: %w", err)
	}
	if populated {
		return ErrNotEmpty
	}
	s.currency = s.deps.Market.Market.Currency
	var err error
	if s.schedule, err = market.CurrentFeeSchedule(ctx, s.deps.Pool, s.currency); err != nil {
		return errors.Join(ErrNotBootstrapped, err)
	}
	if s.buyerTerms, err = market.CurrentTerms(ctx, s.deps.Pool, market.KindBuyerTerms); err != nil {
		return errors.Join(ErrNotBootstrapped, err)
	}
	if s.sellerTerms, err = market.CurrentTerms(ctx, s.deps.Pool, market.KindSellerTerms); err != nil {
		return errors.Join(ErrNotBootstrapped, err)
	}
	return s.setClock(ctx)
}

// setClock makes the present, by the database clock, the moment everything after it
// is relative to.
func (s *seeder) setClock(ctx context.Context) error {
	now, err := pg.ClockNow(ctx, s.deps.Pool)
	if err != nil {
		return fmt.Errorf("seed: reading the database clock: %w", err)
	}
	s.now = now.UTC().Truncate(time.Millisecond)
	return nil
}

// ago is the time d before the present of the seed.
func (s *seeder) ago(d time.Duration) time.Time { return s.now.Add(-d) }

func (s *seeder) result(elapsed time.Duration) Result {
	result := Result{
		Lots: len(s.auctions), Submissions: len(s.inventory.Submissions), Images: s.images, Bids: s.bids,
		Elapsed: elapsed,
	}
	for number, a := range s.auctions {
		if a.state.Status == "live" && (result.NextLot == 0 || a.state.EndsAt.Before(result.NextCloses)) {
			result.NextLot, result.NextCloses = number, a.state.EndsAt
		}
	}
	for _, key := range s.order {
		who := s.accounts[key]
		result.Accounts = append(result.Accounts, Account{
			Email: who.email, DisplayName: who.name, About: who.about, HasPassword: len(who.roles) == 0,
		})
	}
	return result
}

// minor converts an amount of the inventory, in whole currency units, to minor
// units.
func (s *seeder) minor(whole int64) int64 {
	for range s.deps.Market.Market.CurrencyMinorDigits {
		whole *= 10
	}
	return whole
}

// seal encrypts a confidential value for one column of one row, in the form every
// domain uses: the additional data is "<table>.<column>:<primary key>".
func (s *seeder) seal(value, table, column string, id uuid.UUID) []byte {
	return s.deps.Keyring.Encrypt([]byte(value), []byte(table+"."+column+":"+id.String()))
}

func (s *seeder) index(purpose, value string) []byte {
	return s.deps.Keyring.BlindIndex(purpose, value)
}

// importWorkers is how many files are taken through the media pipeline at once. One
// media module renders at most two images at a time, to bound the memory of a
// server; the plates of the demo are small, so each worker of the seed gets a
// module of its own.
func importWorkers() int { return min(max(runtime.GOMAXPROCS(0), 2), 4) }

// inParallel runs the tasks on the import workers and returns the first failure.
func (s *seeder) inParallel(ctx context.Context, tasks []func(context.Context, *media.Module) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	queue := make(chan func(context.Context, *media.Module) error)
	var workers sync.WaitGroup
	for _, module := range s.media {
		workers.Go(func() {
			for task := range queue {
				if ctx.Err() != nil {
					continue
				}
				if err := task(ctx, module); err != nil {
					cancel(err)
				}
			}
		})
	}
	for _, task := range tasks {
		queue <- task
	}
	close(queue)
	workers.Wait()
	return context.Cause(ctx)
}

func ptr[T any](value T) *T { return &value }

// orNil is nil for a zero value.
func orNil[T comparable](value T) *T {
	var zero T
	if value == zero {
		return nil
	}
	return &value
}
