package market

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// bootstrapLock serialises Bootstrap across processes that start together.
const bootstrapLock = "alder.market.bootstrap"

// Bootstrap makes the database's fee schedules and terms match the configuration,
// in one transaction:
//
//   - a configured fee schedule that is missing is inserted as published;
//   - a configured legal document that is missing is inserted and published, and
//     the version of that kind published until now becomes superseded;
//   - a version that already exists must be identical to the configuration.
//     Published versions are immutable, so a difference is an error that asks for
//     the version to be bumped, and nothing is changed.
//
// It is idempotent, and safe to run from several processes at once.
func (c *Config) Bootstrap(ctx context.Context, db pg.TxBeginner) error {
	return pg.InTx(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, bootstrapLock); err != nil {
			return fmt.Errorf("market: locking for bootstrap: %w", err)
		}
		for _, def := range c.FeeSchedules {
			if err := syncFeeSchedule(ctx, tx, def.Schedule()); err != nil {
				return err
			}
		}
		for _, doc := range c.LegalDocuments {
			if err := syncTerms(ctx, tx, doc); err != nil {
				return err
			}
		}
		return nil
	})
}

func syncFeeSchedule(ctx context.Context, tx pgx.Tx, want fees.Schedule) error {
	name := fmt.Sprintf("fee schedule %s v%d", want.Code, want.Version)
	row := tx.QueryRow(ctx, `SELECT`+feeScheduleColumns+` FROM fee_schedules WHERE code = $1 AND version = $2`, want.Code, want.Version)
	existing, status, err := scanFeeSchedule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return insertFeeSchedule(ctx, tx, want)
	}
	if err != nil {
		return err
	}
	if differences := scheduleDifferences(existing, want); len(differences) > 0 {
		return fmt.Errorf("market: %s already exists in the database and differs from the configuration (%s); "+
			"published fee schedules are immutable: bump the version to publish new terms",
			name, strings.Join(differences, ", "))
	}
	if status == StatusDraft {
		if _, err := tx.Exec(ctx, `UPDATE fee_schedules SET status = 'published', published_at = now() WHERE id = $1`, existing.ID); err != nil {
			return fmt.Errorf("market: publishing %s: %w", name, err)
		}
	}
	return nil
}

func insertFeeSchedule(ctx context.Context, tx pgx.Tx, s fees.Schedule) error {
	// Zero and empty are stored as NULL, which is how they read back.
	var depositMinor *int64
	if s.DepositMinor != 0 {
		depositMinor = &s.DepositMinor
	}
	var depositRules *string
	if s.DepositRulesMarkdown != "" {
		depositRules = &s.DepositRulesMarkdown
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO fee_schedules (
			code, version, label, currency,
			buyer_fee_bps, buyer_fee_min_minor, buyer_fee_max_minor, buyer_taxes,
			seller_commission_bps, seller_commission_min_minor, seller_commission_max_minor,
			seller_fixed_fees, seller_taxes,
			rounding_mode, rounding_unit_minor, payment_window_hours,
			deposit_enabled, deposit_minor, deposit_rules_markdown,
			excluded_costs, is_sample, status, published_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13,
		        'half_up', $14, $15, $16, $17, $18, $19, $20, 'published', now())`,
		s.Code, s.Version, s.Label, s.Currency,
		s.BuyerFeeBps, s.BuyerFeeMinMinor, s.BuyerFeeMaxMinor, jsonList(s.BuyerTaxes),
		s.SellerCommissionBps, s.SellerCommissionMinMinor, s.SellerCommissionMaxMinor,
		jsonList(s.SellerFixedFees), jsonList(s.SellerTaxes),
		s.RoundingUnitMinor, s.PaymentWindowHours,
		s.DepositEnabled, depositMinor, depositRules,
		jsonList(s.ExcludedCosts), s.IsSample)
	if err != nil {
		return fmt.Errorf("market: inserting fee schedule %s v%d: %w", s.Code, s.Version, err)
	}
	return nil
}

// jsonList encodes a list for a jsonb column. An empty list is stored as [], never
// as null.
func jsonList[T any](items []T) []byte {
	if items == nil {
		items = []T{}
	}
	// The element types are plain data; encoding them cannot fail.
	encoded, _ := json.Marshal(items)
	return encoded
}

// scheduleDifferences names the fee_schedules columns in which two schedules differ.
func scheduleDifferences(a, b fees.Schedule) []string {
	equalMax := func(x, y *int64) bool {
		return (x == nil) == (y == nil) && (x == nil || *x == *y)
	}
	checks := []struct {
		column string
		same   bool
	}{
		{"label", a.Label == b.Label},
		{"currency", a.Currency == b.Currency},
		{"buyer_fee_bps", a.BuyerFeeBps == b.BuyerFeeBps},
		{"buyer_fee_min_minor", a.BuyerFeeMinMinor == b.BuyerFeeMinMinor},
		{"buyer_fee_max_minor", equalMax(a.BuyerFeeMaxMinor, b.BuyerFeeMaxMinor)},
		{"buyer_taxes", slices.Equal(a.BuyerTaxes, b.BuyerTaxes)},
		{"seller_commission_bps", a.SellerCommissionBps == b.SellerCommissionBps},
		{"seller_commission_min_minor", a.SellerCommissionMinMinor == b.SellerCommissionMinMinor},
		{"seller_commission_max_minor", equalMax(a.SellerCommissionMaxMinor, b.SellerCommissionMaxMinor)},
		{"seller_fixed_fees", slices.Equal(a.SellerFixedFees, b.SellerFixedFees)},
		{"seller_taxes", slices.Equal(a.SellerTaxes, b.SellerTaxes)},
		{"rounding_unit_minor", a.RoundingUnitMinor == b.RoundingUnitMinor},
		{"payment_window_hours", a.PaymentWindowHours == b.PaymentWindowHours},
		{"deposit_enabled", a.DepositEnabled == b.DepositEnabled},
		{"deposit_minor", a.DepositMinor == b.DepositMinor},
		{"deposit_rules_markdown", a.DepositRulesMarkdown == b.DepositRulesMarkdown},
		{"excluded_costs", slices.Equal(a.ExcludedCosts, b.ExcludedCosts)},
		{"is_sample", a.IsSample == b.IsSample},
	}
	var differing []string
	for _, check := range checks {
		if !check.same {
			differing = append(differing, check.column)
		}
	}
	return differing
}

func syncTerms(ctx context.Context, tx pgx.Tx, doc LegalDocument) error {
	name := fmt.Sprintf("%s %s", doc.Kind, doc.Version)
	var existing Terms
	err := tx.QueryRow(ctx, `
		SELECT id, title, content_sha256, needs_legal_review, status
		FROM terms_versions WHERE kind = $1 AND version = $2`, doc.Kind, doc.Version).
		Scan(&existing.ID, &existing.Title, &existing.ContentSHA256, &existing.NeedsLegalReview, &existing.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return publishNewTerms(ctx, tx, doc)
	}
	if err != nil {
		return fmt.Errorf("market: reading terms %s: %w", name, err)
	}

	same := bytes.Equal(existing.ContentSHA256, doc.SHA256()) &&
		existing.Title == doc.Title && existing.NeedsLegalReview == doc.NeedsLegalReview
	if !same {
		return fmt.Errorf("market: terms %s already exist in the database with different content; "+
			"a version that has been recorded is immutable, because people have accepted exactly that text: "+
			"bump the version to publish the new text", name)
	}
	switch existing.Status {
	case StatusPublished:
		return nil
	case StatusSuperseded:
		return fmt.Errorf("market: terms %s were superseded by a later version and cannot be published again; "+
			"publish the text under a new version", name)
	}
	// A draft with the configured content: publish it in place.
	if err := supersedeCurrentTerms(ctx, tx, doc.Kind); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE terms_versions SET status = 'published', published_at = now() WHERE id = $1`, existing.ID); err != nil {
		return fmt.Errorf("market: publishing terms %s: %w", name, err)
	}
	return nil
}

// publishNewTerms inserts a version as the published one of its kind. The version
// published until now is superseded first: the schema allows one per kind.
func publishNewTerms(ctx context.Context, tx pgx.Tx, doc LegalDocument) error {
	if err := supersedeCurrentTerms(ctx, tx, doc.Kind); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO terms_versions (kind, version, title, body_markdown, content_sha256, needs_legal_review, status, published_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'published', now())`,
		doc.Kind, doc.Version, doc.Title, doc.Body, doc.SHA256(), doc.NeedsLegalReview)
	if err != nil {
		return fmt.Errorf("market: inserting terms %s %s: %w", doc.Kind, doc.Version, err)
	}
	return nil
}

func supersedeCurrentTerms(ctx context.Context, tx pgx.Tx, kind string) error {
	if _, err := tx.Exec(ctx, `UPDATE terms_versions SET status = 'superseded' WHERE kind = $1 AND status = 'published'`, kind); err != nil {
		return fmt.Errorf("market: superseding the published %s: %w", kind, err)
	}
	return nil
}
