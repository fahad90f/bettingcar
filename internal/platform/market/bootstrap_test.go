package market

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/pg/pgtest"
)

// bootstrapped returns a migrated database with the embedded configuration applied.
func bootstrapped(t *testing.T) (*Config, *pgxpool.Pool) {
	t.Helper()
	c := mustLoad(t)
	pool := pgtest.Pool(t, pgtest.NewMigrated(t))
	if err := c.Bootstrap(context.Background(), pool); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	return c, pool
}

// snapshot lists every fee schedule and terms row with its status.
func snapshot(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT 'fee ' || code || ' v' || version || ' ' || status || ' ' || id FROM fee_schedules
		UNION ALL
		SELECT 'terms ' || kind || ' ' || version || ' ' || status || ' ' || id FROM terms_versions
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	return out
}

func TestBootstrapIsIdempotent(t *testing.T) {
	ctx := context.Background()
	c, pool := bootstrapped(t)

	first := snapshot(t, pool)
	if want := len(c.FeeSchedules) + len(c.LegalDocuments); len(first) != want {
		t.Fatalf("%d rows after the first bootstrap, want %d:\n%s", len(first), want, strings.Join(first, "\n"))
	}
	for _, line := range first {
		if !strings.Contains(line, " published ") {
			t.Errorf("row is not published: %s", line)
		}
	}

	for range 2 {
		if err := c.Bootstrap(ctx, pool); err != nil {
			t.Fatalf("repeated Bootstrap: %v", err)
		}
	}
	if again := snapshot(t, pool); !reflect.DeepEqual(again, first) {
		t.Errorf("a repeated bootstrap changed the tables:\n%s\nwas:\n%s", strings.Join(again, "\n"), strings.Join(first, "\n"))
	}
}

func TestBootstrappedFeeScheduleReadsBackAsConfigured(t *testing.T) {
	ctx := context.Background()
	c, pool := bootstrapped(t)
	want := c.FeeSchedules[0].Schedule()

	current, err := CurrentFeeSchedule(ctx, pool, c.Market.Currency)
	if err != nil {
		t.Fatal(err)
	}
	if current.ID == uuid.Nil {
		t.Error("the stored schedule has no id")
	}
	if differences := scheduleDifferences(current, want); len(differences) > 0 || current.Code != want.Code || current.Version != want.Version {
		t.Errorf("stored schedule differs from the configuration in %v", differences)
	}

	byID, err := FeeScheduleByID(ctx, pool, current.ID)
	if err != nil || !reflect.DeepEqual(byID, current) {
		t.Errorf("FeeScheduleByID = %+v, %v; want the same schedule", byID, err)
	}

	// The acceptance example, computed from what the database holds.
	buyer, err := fees.Buyer(current, 847_500_000)
	if err != nil {
		t.Fatal(err)
	}
	if money.Display(buyer.FeeMinor, current.Currency) != "PKR 84,750" || money.Display(buyer.TotalMinor, current.Currency) != "PKR 8,559,750" {
		t.Errorf("fee %s, total %s", money.Display(buyer.FeeMinor, current.Currency), money.Display(buyer.TotalMinor, current.Currency))
	}

	// The same reads work inside a transaction.
	err = pg.InTx(ctx, pool, func(tx pgx.Tx) error {
		inTx, err := CurrentFeeSchedule(ctx, tx, c.Market.Currency)
		if err == nil && inTx.ID != current.ID {
			t.Errorf("inside a transaction: schedule %s, want %s", inTx.ID, current.ID)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBootstrappedTermsReadBackAsConfigured(t *testing.T) {
	ctx := context.Background()
	c, pool := bootstrapped(t)

	for _, doc := range c.LegalDocuments {
		current, err := CurrentTerms(ctx, pool, doc.Kind)
		if err != nil {
			t.Fatalf("%s: %v", doc.Kind, err)
		}
		if current.Version != doc.Version || current.Title != doc.Title || current.BodyMarkdown != doc.Body ||
			!bytes.Equal(current.ContentSHA256, doc.SHA256()) || current.NeedsLegalReview != doc.NeedsLegalReview ||
			current.Status != StatusPublished || current.PublishedAt.IsZero() {
			t.Errorf("%s: stored terms = %+v", doc.Kind, current)
		}
		byID, err := TermsByID(ctx, pool, current.ID)
		if err != nil || !reflect.DeepEqual(byID, current) {
			t.Errorf("%s: TermsByID = %+v, %v", doc.Kind, byID, err)
		}
	}
}

func TestNotFound(t *testing.T) {
	ctx := context.Background()
	_, pool := bootstrapped(t)

	if _, err := CurrentFeeSchedule(ctx, pool, "USD"); !errors.Is(err, ErrFeeScheduleNotFound) {
		t.Errorf("CurrentFeeSchedule(USD): %v, want ErrFeeScheduleNotFound", err)
	}
	if _, err := FeeScheduleByID(ctx, pool, uuid.New()); !errors.Is(err, ErrFeeScheduleNotFound) {
		t.Errorf("FeeScheduleByID(unknown): %v, want ErrFeeScheduleNotFound", err)
	}
	if _, err := CurrentTerms(ctx, pool, "cookie_policy"); !errors.Is(err, ErrTermsNotFound) {
		t.Errorf("CurrentTerms(unknown kind): %v, want ErrTermsNotFound", err)
	}
	if _, err := TermsByID(ctx, pool, uuid.New()); !errors.Is(err, ErrTermsNotFound) {
		t.Errorf("TermsByID(unknown): %v, want ErrTermsNotFound", err)
	}
}

func TestChangingAPublishedFeeScheduleIsRefused(t *testing.T) {
	ctx := context.Background()
	c, pool := bootstrapped(t)
	before := snapshot(t, pool)

	changed := mustLoad(t)
	changed.FeeSchedules[0].BuyerFee.RateBps = 150
	changed.FeeSchedules[0].SellerFixedFees = nil
	// A valid new schedule listed first must not survive the failure either.
	extra := changed.FeeSchedules[0]
	extra.Code = "PK-DEALER"
	changed.FeeSchedules = []FeeScheduleDef{extra, changed.FeeSchedules[0]}

	err := changed.Bootstrap(ctx, pool)
	if err == nil {
		t.Fatal("Bootstrap accepted a change to a published fee schedule")
	}
	for _, want := range []string{"PK-SAMPLE v1", "buyer_fee_bps", "seller_fixed_fees", "immutable", "bump the version"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v\nwant it to mention %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "rounding_unit_minor") {
		t.Errorf("the error lists a column that did not change: %v", err)
	}
	if after := snapshot(t, pool); !reflect.DeepEqual(after, before) {
		t.Errorf("a refused bootstrap left changes behind:\n%s", strings.Join(after, "\n"))
	}
	current, err := CurrentFeeSchedule(ctx, pool, c.Market.Currency)
	if err != nil || current.BuyerFeeBps != 100 {
		t.Errorf("the published schedule now has a buyer fee of %d bps (%v)", current.BuyerFeeBps, err)
	}
}

func TestANewFeeScheduleVersionBecomesCurrent(t *testing.T) {
	ctx := context.Background()
	c, pool := bootstrapped(t)
	v1, err := CurrentFeeSchedule(ctx, pool, c.Market.Currency)
	if err != nil {
		t.Fatal(err)
	}

	next := mustLoad(t)
	v2def := next.FeeSchedules[0]
	v2def.Version = 2
	v2def.Label = "Second schedule"
	v2def.BuyerFee.RateBps = 150
	next.FeeSchedules = append(next.FeeSchedules, v2def)
	if err := next.Bootstrap(ctx, pool); err != nil {
		t.Fatalf("Bootstrap with a new version: %v", err)
	}

	current, err := CurrentFeeSchedule(ctx, pool, c.Market.Currency)
	if err != nil || current.Version != 2 || current.BuyerFeeBps != 150 {
		t.Errorf("current schedule = v%d at %d bps (%v), want the new version", current.Version, current.BuyerFeeBps, err)
	}
	// Auctions published under v1 keep it.
	old, err := FeeScheduleByID(ctx, pool, v1.ID)
	if err != nil || old.Version != 1 || old.BuyerFeeBps != 100 {
		t.Errorf("v1 by id = %+v, %v", old, err)
	}

	// A retired schedule is never current, but remains readable.
	if _, err := pool.Exec(ctx, `UPDATE fee_schedules SET status = 'retired' WHERE id = $1`, current.ID); err != nil {
		t.Fatal(err)
	}
	if current, err = CurrentFeeSchedule(ctx, pool, c.Market.Currency); err != nil || current.Version != 1 {
		t.Errorf("after retiring v2 the current schedule is v%d (%v), want v1", current.Version, err)
	}
	if err := next.Bootstrap(ctx, pool); err != nil {
		t.Errorf("Bootstrap with a retired schedule still configured: %v", err)
	}
}

func TestANewTermsVersionSupersedesTheOld(t *testing.T) {
	ctx := context.Background()
	_, pool := bootstrapped(t)
	old, err := CurrentTerms(ctx, pool, KindBuyerTerms)
	if err != nil {
		t.Fatal(err)
	}
	sellerBefore, _ := CurrentTerms(ctx, pool, KindSellerTerms)

	next := mustLoad(t)
	for i := range next.LegalDocuments {
		if next.LegalDocuments[i].Kind == KindBuyerTerms {
			next.LegalDocuments[i].Version = "1.0"
			next.LegalDocuments[i].Body = "# Buyer Terms\n\nReviewed text.\n"
			next.LegalDocuments[i].NeedsLegalReview = false
		}
	}
	if err := next.Bootstrap(ctx, pool); err != nil {
		t.Fatalf("Bootstrap with new buyer terms: %v", err)
	}

	current, err := CurrentTerms(ctx, pool, KindBuyerTerms)
	if err != nil {
		t.Fatal(err)
	}
	if current.Version != "1.0" || current.BodyMarkdown != "# Buyer Terms\n\nReviewed text.\n" || current.NeedsLegalReview || current.ID == old.ID {
		t.Errorf("current buyer terms = %+v", current)
	}
	previous, err := TermsByID(ctx, pool, old.ID)
	if err != nil || previous.Status != StatusSuperseded || previous.BodyMarkdown != old.BodyMarkdown {
		t.Errorf("the previous version = %+v, %v; want it kept, superseded and unchanged", previous, err)
	}
	if sellerAfter, _ := CurrentTerms(ctx, pool, KindSellerTerms); sellerAfter.ID != sellerBefore.ID {
		t.Error("publishing buyer terms replaced the seller terms")
	}
	if err := next.Bootstrap(ctx, pool); err != nil {
		t.Errorf("repeating the bootstrap after the new version: %v", err)
	}

	// Going back to the superseded version is not possible: it needs a new version.
	err = mustLoad(t).Bootstrap(ctx, pool)
	if err == nil || !strings.Contains(err.Error(), "superseded") || !strings.Contains(err.Error(), "new version") {
		t.Errorf("re-publishing a superseded version: %v", err)
	}
	if again, _ := CurrentTerms(ctx, pool, KindBuyerTerms); again.ID != current.ID {
		t.Error("the refused bootstrap changed the published terms")
	}
}

func TestChangingRecordedTermsIsRefused(t *testing.T) {
	ctx := context.Background()
	_, pool := bootstrapped(t)
	before := snapshot(t, pool)

	changes := map[string]func(*LegalDocument){
		"text":               func(d *LegalDocument) { d.Body += "\nOne more clause.\n" },
		"title":              func(d *LegalDocument) { d.Title = "Terms for buyers" },
		"legal review state": func(d *LegalDocument) { d.NeedsLegalReview = !d.NeedsLegalReview },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			edited := mustLoad(t)
			change(&edited.LegalDocuments[0])
			err := edited.Bootstrap(ctx, pool)
			if err == nil || !strings.Contains(err.Error(), "immutable") || !strings.Contains(err.Error(), "bump the version") {
				t.Errorf("error = %v, want a refusal that says to bump the version", err)
			}
			if after := snapshot(t, pool); !reflect.DeepEqual(after, before) {
				t.Error("a refused bootstrap left changes behind")
			}
		})
	}
}

func TestDraftsWithTheConfiguredContentArePublished(t *testing.T) {
	ctx := context.Background()
	c := mustLoad(t)
	pool := pgtest.Pool(t, pgtest.NewMigrated(t))
	doc := c.LegalDocuments[0]
	s := c.FeeSchedules[0].Schedule()

	// Rows prepared by hand, before any bootstrap, as unpublished drafts.
	_, err := pool.Exec(ctx, `
		INSERT INTO terms_versions (kind, version, title, body_markdown, content_sha256, needs_legal_review)
		VALUES ($1, $2, $3, $4, $5, $6)`, doc.Kind, doc.Version, doc.Title, doc.Body, doc.SHA256(), doc.NeedsLegalReview)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO fee_schedules (code, version, label, currency, buyer_fee_bps, seller_commission_bps,
			seller_commission_min_minor, seller_commission_max_minor, seller_fixed_fees,
			rounding_unit_minor, payment_window_hours, excluded_costs, is_sample)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		s.Code, s.Version, s.Label, s.Currency, s.BuyerFeeBps, s.SellerCommissionBps,
		s.SellerCommissionMinMinor, s.SellerCommissionMaxMinor, jsonList(s.SellerFixedFees),
		s.RoundingUnitMinor, s.PaymentWindowHours, jsonList(s.ExcludedCosts), s.IsSample)
	if err != nil {
		t.Fatal(err)
	}

	if err := c.Bootstrap(ctx, pool); err != nil {
		t.Fatalf("Bootstrap over matching drafts: %v", err)
	}
	for _, line := range snapshot(t, pool) {
		if !strings.Contains(line, " published ") {
			t.Errorf("still not published: %s", line)
		}
	}
	if terms, err := CurrentTerms(ctx, pool, doc.Kind); err != nil || terms.PublishedAt.IsZero() {
		t.Errorf("terms = %+v, %v", terms, err)
	}
}

func TestConcurrentBootstrapsAgree(t *testing.T) {
	ctx := context.Background()
	c := mustLoad(t)
	pool := pgtest.Pool(t, pgtest.NewMigrated(t))

	// An API process and a worker starting at the same moment.
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() { errs <- c.Bootstrap(ctx, pool) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent Bootstrap: %v", err)
		}
	}
	if rows, want := snapshot(t, pool), len(c.FeeSchedules)+len(c.LegalDocuments); len(rows) != want {
		t.Errorf("%d rows after concurrent bootstraps, want %d:\n%s", len(rows), want, strings.Join(rows, "\n"))
	}
}

func TestPublishedRowsCannotBeRewrittenAroundBootstrap(t *testing.T) {
	// The schema is the backstop: even a direct UPDATE cannot change published terms.
	ctx := context.Background()
	c, pool := bootstrapped(t)

	_, err := pool.Exec(ctx, `UPDATE fee_schedules SET buyer_fee_bps = 500 WHERE code = $1`, c.FeeSchedules[0].Code)
	if !pg.IsRestrictViolation(err) {
		t.Errorf("rewriting a published fee schedule: %v, want a restrict violation", err)
	}
	_, err = pool.Exec(ctx, `UPDATE terms_versions SET body_markdown = 'x' WHERE kind = $1`, KindBuyerTerms)
	if !pg.IsRestrictViolation(err) {
		t.Errorf("rewriting published terms: %v, want a restrict violation", err)
	}
}
