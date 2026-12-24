package market

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

var (
	// ErrFeeScheduleNotFound means no fee schedule matches.
	ErrFeeScheduleNotFound = errors.New("market: fee schedule not found")
	// ErrTermsNotFound means no terms version matches.
	ErrTermsNotFound = errors.New("market: terms not found")
)

// Statuses of fee_schedules and terms_versions rows.
const (
	StatusDraft      = "draft"
	StatusPublished  = "published"
	StatusRetired    = "retired"    // fee schedules only
	StatusSuperseded = "superseded" // terms only
)

// Terms is one version of a legal document: a row of terms_versions.
type Terms struct {
	ID               uuid.UUID
	Kind             string
	Version          string
	Title            string
	BodyMarkdown     string
	ContentSHA256    []byte
	NeedsLegalReview bool
	Status           string
	PublishedAt      time.Time // zero for a draft
}

const feeScheduleColumns = `
	id, code, version, label, currency::text,
	buyer_fee_bps, buyer_fee_min_minor, buyer_fee_max_minor, buyer_taxes,
	seller_commission_bps, seller_commission_min_minor, seller_commission_max_minor,
	seller_fixed_fees, seller_taxes,
	rounding_unit_minor, payment_window_hours,
	deposit_enabled, deposit_minor, deposit_rules_markdown,
	excluded_costs, is_sample, status`

// CurrentFeeSchedule returns the fee schedule new auctions in a currency are
// published under: the most recently published schedule that has not been retired.
func CurrentFeeSchedule(ctx context.Context, db pg.DBTX, currency string) (fees.Schedule, error) {
	row := db.QueryRow(ctx, `
		SELECT`+feeScheduleColumns+`
		FROM fee_schedules
		WHERE status = 'published' AND currency = $1
		ORDER BY published_at DESC, version DESC, code
		LIMIT 1`, currency)
	schedule, _, err := scanFeeSchedule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return fees.Schedule{}, fmt.Errorf("%w for currency %s", ErrFeeScheduleNotFound, currency)
	}
	return schedule, err
}

// FeeScheduleByID returns a fee schedule whatever its status. An auction keeps the
// schedule it was published under, even after that schedule is retired.
func FeeScheduleByID(ctx context.Context, db pg.DBTX, id uuid.UUID) (fees.Schedule, error) {
	row := db.QueryRow(ctx, `SELECT`+feeScheduleColumns+` FROM fee_schedules WHERE id = $1`, id)
	schedule, _, err := scanFeeSchedule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return fees.Schedule{}, fmt.Errorf("%w: %s", ErrFeeScheduleNotFound, id)
	}
	return schedule, err
}

// scanFeeSchedule reads one row selected with feeScheduleColumns.
func scanFeeSchedule(row pgx.Row) (s fees.Schedule, status string, err error) {
	var (
		buyerTaxes, sellerFixedFees, sellerTaxes, excludedCosts []byte
		depositMinor                                            *int64
		depositRules                                            *string
	)
	err = row.Scan(
		&s.ID, &s.Code, &s.Version, &s.Label, &s.Currency,
		&s.BuyerFeeBps, &s.BuyerFeeMinMinor, &s.BuyerFeeMaxMinor, &buyerTaxes,
		&s.SellerCommissionBps, &s.SellerCommissionMinMinor, &s.SellerCommissionMaxMinor,
		&sellerFixedFees, &sellerTaxes,
		&s.RoundingUnitMinor, &s.PaymentWindowHours,
		&s.DepositEnabled, &depositMinor, &depositRules,
		&excludedCosts, &s.IsSample, &status,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fees.Schedule{}, "", err
		}
		return fees.Schedule{}, "", fmt.Errorf("market: reading fee schedule: %w", err)
	}
	if depositMinor != nil {
		s.DepositMinor = *depositMinor
	}
	if depositRules != nil {
		s.DepositRulesMarkdown = *depositRules
	}
	if err := parseRules(&s, buyerTaxes, sellerFixedFees, sellerTaxes, excludedCosts); err != nil {
		return fees.Schedule{}, "", fmt.Errorf("market: fee schedule %s v%d: %w", s.Code, s.Version, err)
	}
	return s, status, nil
}

// parseRules decodes the jsonb columns of a fee schedule into s.
func parseRules(s *fees.Schedule, buyerTaxes, sellerFixedFees, sellerTaxes, excludedCosts []byte) (err error) {
	if s.BuyerTaxes, err = fees.ParseTaxes(buyerTaxes); err != nil {
		return err
	}
	if s.SellerFixedFees, err = fees.ParseFixedFees(sellerFixedFees); err != nil {
		return err
	}
	if s.SellerTaxes, err = fees.ParseTaxes(sellerTaxes); err != nil {
		return err
	}
	s.ExcludedCosts, err = fees.ParseExcludedCosts(excludedCosts)
	return err
}

const termsColumns = `
	id, kind, version, title, body_markdown, content_sha256, needs_legal_review, status, published_at`

// CurrentTerms returns the published version of a kind of legal document.
func CurrentTerms(ctx context.Context, db pg.DBTX, kind string) (Terms, error) {
	row := db.QueryRow(ctx, `SELECT`+termsColumns+` FROM terms_versions WHERE kind = $1 AND status = 'published'`, kind)
	terms, err := scanTerms(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Terms{}, fmt.Errorf("%w: no published %s", ErrTermsNotFound, kind)
	}
	return terms, err
}

// TermsByID returns a terms version whatever its status: acceptances and auctions
// refer to the version that applied at the time.
func TermsByID(ctx context.Context, db pg.DBTX, id uuid.UUID) (Terms, error) {
	row := db.QueryRow(ctx, `SELECT`+termsColumns+` FROM terms_versions WHERE id = $1`, id)
	terms, err := scanTerms(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Terms{}, fmt.Errorf("%w: %s", ErrTermsNotFound, id)
	}
	return terms, err
}

func scanTerms(row pgx.Row) (Terms, error) {
	var (
		t         Terms
		published *time.Time
	)
	err := row.Scan(&t.ID, &t.Kind, &t.Version, &t.Title, &t.BodyMarkdown, &t.ContentSHA256, &t.NeedsLegalReview, &t.Status, &published)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Terms{}, err
		}
		return Terms{}, fmt.Errorf("market: reading terms: %w", err)
	}
	if published != nil {
		t.PublishedAt = *published
	}
	return t, nil
}
