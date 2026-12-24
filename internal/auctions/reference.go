package auctions

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/auctions/store"
	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/money"
)

// ---------------------------------------------------------------------------
// Deployment metadata
// ---------------------------------------------------------------------------

// The contract's Meta and its parts. They are this package's own types, not the
// market configuration's, so that a key added to config/market.json is published
// only when it is added here and to the contract as well.
type (
	meta struct {
		Brand              metaBrand           `json:"brand"`
		Market             metaMarket          `json:"market"`
		Environment        metaEnvironment     `json:"environment"`
		Features           metaFeatures        `json:"features"`
		Bidding            biddingRules        `json:"bidding"`
		VerificationLabels []labelDefinition   `json:"verification_labels"`
		PhotoSlots         []photoSlotGuidance `json:"photo_slots"`
	}
	metaBrand struct {
		Name          string `json:"name"`
		ShortName     string `json:"short_name"`
		Descriptor    string `json:"descriptor"`
		Tagline       string `json:"tagline"`
		LegalEntity   string `json:"legal_entity"`
		SupportEmail  string `json:"support_email"`
		PrivacyEmail  string `json:"privacy_email"`
		IsWorkingName bool   `json:"is_working_name"`
	}
	metaMarket struct {
		Code                string   `json:"code"`
		Country             string   `json:"country"`
		Locale              string   `json:"locale"`
		Language            string   `json:"language"`
		Currency            string   `json:"currency"`
		CurrencyMinorDigits int      `json:"currency_minor_digits"`
		TimeZone            string   `json:"time_zone"`
		TimeZoneLabel       string   `json:"time_zone_label"`
		UTCOffsetLabel      string   `json:"utc_offset_label"`
		DistanceUnit        string   `json:"distance_unit"`
		PhoneCountryCode    string   `json:"phone_country_code"`
		Cities              []string `json:"cities"`
		RegistrationRegions []string `json:"registration_regions"`
	}
	metaEnvironment struct {
		Kind     string `json:"kind"`
		DemoMode bool   `json:"demo_mode"`
	}
	metaFeatures struct {
		Payments        metaPayments `json:"payments"`
		DepositsEnabled bool         `json:"deposits_enabled"`
		SMSAvailable    bool         `json:"sms_available"`
		EmailAvailable  bool         `json:"email_available"`
		Passkeys        bool         `json:"passkeys"`
	}
	metaPayments struct {
		Provider    string `json:"provider"`
		Available   bool   `json:"available"`
		LiveEnabled bool   `json:"live_enabled"`
	}
	biddingRules struct {
		ExtensionWindowSeconds int             `json:"extension_window_seconds"`
		ExtensionSeconds       int             `json:"extension_seconds"`
		QuoteTTLSeconds        int             `json:"quote_ttl_seconds"`
		BidUnit                money.Amount    `json:"bid_unit"`
		DefaultIncrementLadder []incrementStep `json:"default_increment_ladder"`
	}
	incrementStep struct {
		UpTo      *money.Amount `json:"up_to"`
		Increment money.Amount  `json:"increment"`
	}
	labelDefinition struct {
		Code         string `json:"code"`
		Label        string `json:"label"`
		Covers       string `json:"covers"`
		DoesNotCover string `json:"does_not_cover"`
	}
	photoSlotGuidance struct {
		Code     string `json:"code"`
		Label    string `json:"label"`
		Category string `json:"category"`
		Required bool   `json:"required"`
		Guidance string `json:"guidance"`
	}
)

const (
	environmentDemo       = "demo"
	environmentProduction = "production"
)

// getMeta serves GET /v1/meta: what a client needs to present the marketplace
// without hard-coding it, and which integrations are really available.
func (m *Module) getMeta(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	cfg, mk := m.deps.Config, m.deps.Market
	currency := m.currency()

	// "demo" is a statement about the data: the seed marked this database.
	kind, err := config.DatabaseKind(ctx, m.deps.Pool)
	if err != nil {
		return fmt.Errorf("auctions: reading the environment marker: %w", err)
	}
	environment := environmentProduction
	if kind == config.EnvironmentKindDemo {
		environment = environmentDemo
	}
	deposits := false
	switch schedule, err := market.CurrentFeeSchedule(ctx, m.deps.Pool, currency); {
	case err == nil:
		deposits = schedule.DepositEnabled
	case !errors.Is(err, market.ErrFeeScheduleNotFound):
		return fmt.Errorf("auctions: reading the current fee schedule: %w", err)
	}

	response := meta{
		Brand: metaBrand{
			Name: mk.Brand.Name, ShortName: mk.Brand.ShortName, Descriptor: mk.Brand.Descriptor,
			Tagline: mk.Brand.Tagline, LegalEntity: mk.Brand.LegalEntity,
			SupportEmail: mk.Brand.SupportEmail, PrivacyEmail: mk.Brand.PrivacyEmail,
			IsWorkingName: mk.Brand.IsWorkingName,
		},
		Market: metaMarket{
			Code: mk.Market.Code, Country: mk.Market.Country, Locale: mk.Market.Locale,
			Language: mk.Market.Language, Currency: currency,
			CurrencyMinorDigits: mk.Market.CurrencyMinorDigits,
			TimeZone:            mk.Market.TimeZone, TimeZoneLabel: mk.Market.TimeZoneLabel,
			UTCOffsetLabel: mk.Market.UTCOffsetLabel, DistanceUnit: mk.Market.DistanceUnit,
			PhoneCountryCode:    mk.Market.PhoneCountryCode,
			Cities:              list(slices.Clone(mk.Market.Cities)),
			RegistrationRegions: list(slices.Clone(mk.Market.RegistrationRegions)),
		},
		Environment: metaEnvironment{Kind: environment, DemoMode: cfg.DemoEnabled()},
		Features: metaFeatures{
			Payments: metaPayments{
				Provider: cfg.PaymentsProvider,
				// The sandbox takes a payment through its hosted page; "none" takes
				// nothing.
				Available:   cfg.PaymentsProvider == config.PaymentsSandbox,
				LiveEnabled: cfg.PaymentsLiveEnabled,
			},
			DepositsEnabled: deposits,
			SMSAvailable:    delivers(m.deps.SMS),
			EmailAvailable:  delivers(m.deps.Email),
			Passkeys:        cfg.WebAuthnRPID != "",
		},
		Bidding: biddingRules{
			ExtensionWindowSeconds: mk.Bidding.ExtensionWindowSeconds,
			ExtensionSeconds:       mk.Bidding.ExtensionSeconds,
			QuoteTTLSeconds:        mk.Bidding.QuoteTTLSeconds,
			BidUnit:                money.FromMinor(mk.Bidding.BidUnitMinor, currency),
			DefaultIncrementLadder: make([]incrementStep, 0, len(mk.Bidding.DefaultIncrementLadder)),
		},
		VerificationLabels: make([]labelDefinition, 0, len(mk.VerificationLabels)),
		PhotoSlots:         make([]photoSlotGuidance, 0, len(mk.PhotoSlots)),
	}
	for _, step := range mk.Bidding.DefaultIncrementLadder {
		response.Bidding.DefaultIncrementLadder = append(response.Bidding.DefaultIncrementLadder, incrementStep{
			UpTo:      money.FromMinorPtr(step.UpToMinor, currency),
			Increment: money.FromMinor(step.IncrementMinor, currency),
		})
	}
	for _, label := range mk.VerificationLabels {
		response.VerificationLabels = append(response.VerificationLabels, labelDefinition{
			Code: label.Code, Label: label.Label, Covers: label.Covers, DoesNotCover: label.DoesNotCover,
		})
	}
	for _, slot := range mk.PhotoSlots {
		response.PhotoSlots = append(response.PhotoSlots, photoSlotGuidance{
			Code: slot.Code, Label: slot.Label, Category: slot.Category, Required: slot.Required, Guidance: slot.Guidance,
		})
	}
	cacheable(w)
	return httpx.JSON(w, http.StatusOK, response)
}

// delivers reports whether a mail or SMS driver hands messages to a provider. A
// driver that only captures them locally, or that refuses every message, does
// not: the feature is then reported as unavailable instead of pretending.
func delivers(driver interface{ Name() string }) bool {
	if driver == nil || driver.Name() == config.MailNone {
		return false
	}
	if local, ok := driver.(mail.LocalOnly); ok && local.LocalOnly() {
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// Legal terms
// ---------------------------------------------------------------------------

// termsKinds is the contract's TermsKind, in its order.
var termsKinds = []string{market.KindBuyerTerms, market.KindSellerTerms, market.KindAuctionRules, market.KindPrivacyNotice}

// termsVersion is the contract's TermsVersion: a version label exactly as published.
var termsVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

// The contract's TermsDocumentSummary and TermsDocument.
type (
	termsSummary struct {
		Kind             string    `json:"kind"`
		Version          string    `json:"version"`
		Title            string    `json:"title"`
		NeedsLegalReview bool      `json:"needs_legal_review"`
		Status           string    `json:"status"`
		PublishedAt      time.Time `json:"published_at"`
	}
	termsDocument struct {
		termsSummary
		BodyMarkdown  string `json:"body_markdown"`
		ContentSHA256 string `json:"content_sha256"`
	}
)

// termsKindOf reads the {kind} path parameter.
func termsKindOf(r *http.Request) (string, error) {
	kind := r.PathValue("kind")
	if !slices.Contains(termsKinds, kind) {
		return "", apperr.Validation(apperr.Field("kind", "invalid_value", "Must be one of: "+strings.Join(termsKinds, ", ")+"."))
	}
	return kind, nil
}

// listTerms serves GET /v1/terms: the published version of each kind of document.
func (m *Module) listTerms(w http.ResponseWriter, r *http.Request) error {
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	rows, err := m.queries().ListCurrentTerms(r.Context())
	if err != nil {
		return fmt.Errorf("auctions: listing the current terms: %w", err)
	}
	// At most one document per kind: the page is cut from the whole list.
	total := int64(len(rows))
	first := min(int64(page.Offset()), total)
	last := min(first+int64(page.Limit()), total)
	items := make([]termsSummary, 0, last-first)
	for _, row := range rows[first:last] {
		items = append(items, summaryOf(row.Kind, row.Version, row.Title, row.NeedsLegalReview, row.Status, row.PublishedAt))
	}
	cacheable(w)
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// getCurrentTerms serves GET /v1/terms/{kind}: the published version with its text.
func (m *Module) getCurrentTerms(w http.ResponseWriter, r *http.Request) error {
	kind, err := termsKindOf(r)
	if err != nil {
		return err
	}
	terms, err := market.CurrentTerms(r.Context(), m.deps.Pool, kind)
	switch {
	case errors.Is(err, market.ErrTermsNotFound):
		return apperr.NotFound("document")
	case err != nil:
		return fmt.Errorf("auctions: reading the current %s: %w", kind, err)
	}
	cacheable(w)
	return httpx.JSON(w, http.StatusOK, termsDocument{
		termsSummary:  summaryOf(terms.Kind, terms.Version, terms.Title, terms.NeedsLegalReview, terms.Status, &terms.PublishedAt),
		BodyMarkdown:  terms.BodyMarkdown,
		ContentSHA256: hex.EncodeToString(terms.ContentSHA256),
	})
}

// listTermsVersions serves GET /v1/terms/{kind}/versions: every published version
// of a document, newest first. Drafts are never listed.
func (m *Module) listTermsVersions(w http.ResponseWriter, r *http.Request) error {
	kind, err := termsKindOf(r)
	if err != nil {
		return err
	}
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := m.queries()
	rows, err := q.ListTermsVersions(ctx, store.ListTermsVersionsParams{Kind: kind, PageLimit: page.Limit(), PageOffset: page.Offset()})
	if err != nil {
		return fmt.Errorf("auctions: listing the versions of %s: %w", kind, err)
	}
	total, err := q.CountTermsVersions(ctx, kind)
	if err != nil {
		return fmt.Errorf("auctions: counting the versions of %s: %w", kind, err)
	}
	items := make([]termsSummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, summaryOf(row.Kind, row.Version, row.Title, row.NeedsLegalReview, row.Status, row.PublishedAt))
	}
	cacheable(w)
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// getTermsVersion serves GET /v1/terms/{kind}/versions/{version}. An auction keeps
// the buyer terms it was published with, so a superseded version stays readable.
func (m *Module) getTermsVersion(w http.ResponseWriter, r *http.Request) error {
	kind, err := termsKindOf(r)
	if err != nil {
		return err
	}
	version := r.PathValue("version")
	if !termsVersion.MatchString(version) {
		return apperr.Validation(apperr.Field("version", "invalid_value", "Is not a version label."))
	}
	row, err := m.queries().GetTermsVersion(r.Context(), store.GetTermsVersionParams{Kind: kind, Version: version})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return apperr.NotFound("document version")
	case err != nil:
		return fmt.Errorf("auctions: reading %s %s: %w", kind, version, err)
	}
	cacheable(w)
	return httpx.JSON(w, http.StatusOK, termsDocument{
		termsSummary:  summaryOf(row.Kind, row.Version, row.Title, row.NeedsLegalReview, row.Status, row.PublishedAt),
		BodyMarkdown:  row.BodyMarkdown,
		ContentSHA256: hex.EncodeToString(row.ContentSha256),
	})
}

// summaryOf builds the summary of a version that is not a draft. Such a version
// always has its publication time: the schema ties the two together.
func summaryOf(kind, version, title string, needsReview bool, status string, publishedAt *time.Time) termsSummary {
	summary := termsSummary{Kind: kind, Version: version, Title: title, NeedsLegalReview: needsReview, Status: status}
	if publishedAt != nil {
		summary.PublishedAt = publishedAt.UTC()
	}
	return summary
}

// ---------------------------------------------------------------------------
// Fee schedule and estimates
// ---------------------------------------------------------------------------

// The contract's FeeSchedule: the buyer-facing summary, which lotview builds for
// the lot page as well, and the seller's side.
type (
	feeSchedule struct {
		Summary     lotview.FeeScheduleSummary `json:"summary"`
		Seller      sellerFeeTerms             `json:"seller"`
		PublishedAt time.Time                  `json:"published_at"`
	}
	sellerFeeTerms struct {
		CommissionRateBps     int                  `json:"commission_rate_bps"`
		CommissionDescription string               `json:"commission_description"`
		FixedFees             []fixedFee           `json:"fixed_fees"`
		Taxes                 []lotview.FeeTaxRule `json:"taxes"`
	}
	fixedFee struct {
		Code   string       `json:"code"`
		Label  string       `json:"label"`
		Amount money.Amount `json:"amount"`
	}
	feeScheduleRef struct {
		Code     string `json:"code"`
		Version  int    `json:"version"`
		Label    string `json:"label"`
		IsSample bool   `json:"is_sample"`
	}
	costLine struct {
		Code      string       `json:"code"`
		Label     string       `json:"label"`
		Direction string       `json:"direction"`
		Amount    money.Amount `json:"amount"`
		Detail    *string      `json:"detail"`
	}
	buyerCostBreakdown struct {
		Amount        money.Amount   `json:"amount"`
		BuyerFee      money.Amount   `json:"buyer_fee"`
		Taxes         money.Amount   `json:"taxes"`
		Total         money.Amount   `json:"total"`
		Lines         []costLine     `json:"lines"`
		ExcludedCosts []string       `json:"excluded_costs"`
		FeeSchedule   feeScheduleRef `json:"fee_schedule"`
	}
	sellerProceedsBreakdown struct {
		SalePrice     money.Amount   `json:"sale_price"`
		Commission    money.Amount   `json:"commission"`
		FixedFees     money.Amount   `json:"fixed_fees"`
		Taxes         money.Amount   `json:"taxes"`
		NetProceeds   money.Amount   `json:"net_proceeds"`
		Lines         []costLine     `json:"lines"`
		ExcludedCosts []string       `json:"excluded_costs"`
		FeeSchedule   feeScheduleRef `json:"fee_schedule"`
	}
)

// currentSchedule returns the fee schedule new auctions are published under, or
// the contract's 404 when the market has none.
func (m *Module) currentSchedule(ctx context.Context) (fees.Schedule, error) {
	schedule, err := market.CurrentFeeSchedule(ctx, m.deps.Pool, m.currency())
	switch {
	case errors.Is(err, market.ErrFeeScheduleNotFound):
		return fees.Schedule{}, apperr.NotFound("fee schedule")
	case err != nil:
		return fees.Schedule{}, fmt.Errorf("auctions: reading the current fee schedule: %w", err)
	}
	return schedule, nil
}

// getCurrentFeeSchedule serves GET /v1/fees/schedule. It states the published
// rules of both sides and computes no amount.
func (m *Module) getCurrentFeeSchedule(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	schedule, err := m.currentSchedule(ctx)
	if err != nil {
		return err
	}
	summary, err := lotview.FeeSummary(schedule)
	if err != nil {
		return fmt.Errorf("auctions: describing fee schedule %s v%d: %w", schedule.Code, schedule.Version, err)
	}
	publishedAt, err := m.queries().GetFeeSchedulePublishedAt(ctx, schedule.ID)
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && publishedAt == nil):
		// Retired between the two reads.
		return apperr.NotFound("fee schedule")
	case err != nil:
		return fmt.Errorf("auctions: reading the publication of fee schedule %s v%d: %w", schedule.Code, schedule.Version, err)
	}

	seller := sellerFeeTerms{
		CommissionRateBps: schedule.SellerCommissionBps,
		CommissionDescription: describeRate("seller commission", schedule.SellerCommissionBps,
			schedule.SellerCommissionMinMinor, schedule.SellerCommissionMaxMinor, schedule.Currency),
		FixedFees: make([]fixedFee, 0, len(schedule.SellerFixedFees)),
		Taxes:     make([]lotview.FeeTaxRule, 0, len(schedule.SellerTaxes)),
	}
	for _, fee := range schedule.SellerFixedFees {
		seller.FixedFees = append(seller.FixedFees, fixedFee{
			Code: fee.Code, Label: fee.Label, Amount: money.FromMinor(fee.AmountMinor, schedule.Currency),
		})
	}
	for _, tax := range schedule.SellerTaxes {
		seller.Taxes = append(seller.Taxes, lotview.FeeTaxRule{
			Code: tax.Code, Label: tax.Label, Base: tax.Base, RateBps: tax.RateBps,
			Description: percent(tax.RateBps) + " of " + taxBase(tax.Base),
		})
	}
	return httpx.JSON(w, http.StatusOK, feeSchedule{Summary: summary, Seller: seller, PublishedAt: publishedAt.UTC()})
}

// describeRate puts a percentage charge with its limits into words, in the wording
// lotview uses for the buyer fee: "2% of the winning bid, minimum PKR 20,000,
// maximum PKR 250,000". It describes the rule; no amount is computed from it.
func describeRate(what string, bps int, minMinor int64, maxMinor *int64, currency string) string {
	if bps == 0 {
		if minMinor > 0 {
			return "A fixed " + what + " of " + money.Display(minMinor, currency)
		}
		return "No " + what
	}
	description := percent(bps) + " of the winning bid"
	if minMinor > 0 {
		description += ", minimum " + money.Display(minMinor, currency)
	}
	if maxMinor != nil {
		description += ", maximum " + money.Display(*maxMinor, currency)
	}
	return description
}

// taxBase names what a tax is charged on.
func taxBase(base string) string {
	switch base {
	case fees.BaseHammer:
		return "the winning bid"
	case fees.BaseBuyerFee:
		return "the buyer fee"
	default:
		return "the seller commission"
	}
}

// percent renders basis points as a percentage without trailing zeros: 100 is
// "1%", 250 is "2.5%", 125 is "1.25%".
func percent(bps int) string {
	whole, hundredths := bps/100, bps%100
	switch {
	case hundredths == 0:
		return strconv.Itoa(whole) + "%"
	case hundredths%10 == 0:
		return fmt.Sprintf("%d.%d%%", whole, hundredths/10)
	default:
		return fmt.Sprintf("%d.%02d%%", whole, hundredths)
	}
}

// buyerEstimateInput is the contract's BuyerEstimateInput. Pointers tell a missing
// property from an empty one.
type buyerEstimateInput struct {
	Amount    *string `json:"amount"`
	AuctionID *string `json:"auction_id"`
}

// estimateBuyerCosts serves POST /v1/fees/buyer-estimate: what a bid of the given
// amount would cost, from the calculator that prices quotes and statements. With
// an auction it uses the schedule and the bid unit frozen on that auction.
func (m *Module) estimateBuyerCosts(w http.ResponseWriter, r *http.Request) error {
	var in buyerEstimateInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	ctx := r.Context()
	bidUnit := m.deps.Market.Bidding.BidUnitMinor
	var schedule fees.Schedule

	if in.AuctionID != nil {
		auctionID, err := uuid.Parse(*in.AuctionID)
		if err != nil || len(*in.AuctionID) != 36 {
			return apperr.Validation(apperr.Field("auction_id", "invalid_uuid", "Must be a UUID."))
		}
		auction, err := m.queries().GetPublicAuction(ctx, auctionID)
		switch {
		case errors.Is(err, pgx.ErrNoRows) || (err == nil && auction.FeeScheduleID == nil):
			return apperr.NotFound("auction")
		case err != nil:
			return fmt.Errorf("auctions: reading auction %s: %w", auctionID, err)
		}
		if schedule, err = market.FeeScheduleByID(ctx, m.deps.Pool, *auction.FeeScheduleID); err != nil {
			return fmt.Errorf("auctions: reading the fee schedule of auction %s: %w", auctionID, err)
		}
		bidUnit = int64(auction.BidUnitMinor)
	} else {
		var err error
		if schedule, err = m.currentSchedule(ctx); err != nil {
			return err
		}
	}

	amount, err := bidAmount("amount", in.Amount, schedule.Currency, bidUnit)
	if err != nil {
		return err
	}
	breakdown, err := fees.Buyer(schedule, amount)
	if err != nil {
		return fmt.Errorf("auctions: estimating buyer costs: %w", err)
	}
	return httpx.JSON(w, http.StatusOK, buyerCostBreakdown{
		Amount:        money.FromMinor(breakdown.HammerMinor, schedule.Currency),
		BuyerFee:      money.FromMinor(breakdown.FeeMinor, schedule.Currency),
		Taxes:         money.FromMinor(breakdown.TaxMinor, schedule.Currency),
		Total:         money.FromMinor(breakdown.TotalMinor, schedule.Currency),
		Lines:         costLines(breakdown.Lines, schedule.Currency),
		ExcludedCosts: list(breakdown.ExcludedCosts),
		FeeSchedule:   refOf(schedule),
	})
}

// sellerEstimateInput is the contract's SellerEstimateInput.
type sellerEstimateInput struct {
	SalePrice *string `json:"sale_price"`
}

// estimateSellerProceeds serves POST /v1/fees/seller-estimate: what a seller would
// receive for a sale at the given price under the current schedule.
func (m *Module) estimateSellerProceeds(w http.ResponseWriter, r *http.Request) error {
	var in sellerEstimateInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	schedule, err := m.currentSchedule(r.Context())
	if err != nil {
		return err
	}
	price, err := bidAmount("sale_price", in.SalePrice, schedule.Currency, m.deps.Market.Bidding.BidUnitMinor)
	if err != nil {
		return err
	}
	breakdown, err := fees.Seller(schedule, price)
	if err != nil {
		return fmt.Errorf("auctions: estimating seller proceeds: %w", err)
	}
	return httpx.JSON(w, http.StatusOK, sellerProceedsBreakdown{
		SalePrice:     money.FromMinor(breakdown.HammerMinor, schedule.Currency),
		Commission:    money.FromMinor(breakdown.CommissionMinor, schedule.Currency),
		FixedFees:     money.FromMinor(breakdown.FixedFeesMinor, schedule.Currency),
		Taxes:         money.FromMinor(breakdown.TaxMinor, schedule.Currency),
		NetProceeds:   money.FromMinor(breakdown.NetMinor, schedule.Currency),
		Lines:         costLines(breakdown.Lines, schedule.Currency),
		ExcludedCosts: list(slices.Clone(schedule.ExcludedCosts)),
		FeeSchedule:   refOf(schedule),
	})
}

// bidAmount validates an amount to estimate the way a bid is validated: a decimal
// string in the schedule's currency, greater than zero and a whole multiple of the
// bid unit. A sale price is a winning bid, so the same rule holds for it.
func bidAmount(field string, value *string, currency string, bidUnitMinor int64) (int64, error) {
	if value == nil {
		return 0, apperr.Validation(apperr.Field(field, "required", "Is required."))
	}
	minor, err := parseMoneyInput(*value, currency)
	switch {
	case err != nil:
		return 0, apperr.Validation(apperr.Field(field, "invalid_amount", "Must be an amount such as 8475000 or 8475000.00."))
	case minor <= 0:
		return 0, apperr.Validation(apperr.Field(field, "out_of_range", "Must be greater than zero."))
	case !money.IsMultipleOf(minor, bidUnitMinor):
		return 0, apperr.Validation(apperr.Field(field, "not_a_bid_unit",
			"Must be a whole multiple of "+money.Display(bidUnitMinor, currency)+", as every bid is."))
	}
	return minor, nil
}

func refOf(s fees.Schedule) feeScheduleRef {
	return feeScheduleRef{Code: s.Code, Version: s.Version, Label: s.Label, IsSample: s.IsSample}
}

// costLines renders the calculator's lines as the contract's CostLine. A line
// with nothing to explain has a null detail.
func costLines(lines []fees.Line, currency string) []costLine {
	out := make([]costLine, 0, len(lines))
	for _, line := range lines {
		var detail *string
		if line.Detail != "" {
			d := line.Detail
			detail = &d
		}
		out = append(out, costLine{
			Code: line.Code, Label: line.Label, Direction: line.Direction,
			Amount: money.FromMinor(line.AmountMinor, currency), Detail: detail,
		})
	}
	return out
}
