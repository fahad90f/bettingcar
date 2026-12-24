package market

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/fahad90f/bettingcar/internal/fees"
)

// Kinds of legal document, as stored in terms_versions.kind.
const (
	KindBuyerTerms    = "buyer_terms"
	KindSellerTerms   = "seller_terms"
	KindAuctionRules  = "auction_rules"
	KindPrivacyNotice = "privacy_notice"
)

// Config is the parsed market configuration. Treat it as read-only.
type Config struct {
	Comment            string              `json:"$comment"`
	Brand              Brand               `json:"brand"`
	Market             Market              `json:"market"`
	Bidding            Bidding             `json:"bidding"`
	FeeSchedules       []FeeScheduleDef    `json:"fee_schedules"`
	LegalDocuments     []LegalDocument     `json:"legal_documents"`
	VerificationLabels []VerificationLabel `json:"verification_labels"`
	PhotoSlots         []PhotoSlot         `json:"photo_slots"`
	Settlement         Settlement          `json:"settlement"`

	location *time.Location
}

// Brand is how the product names itself.
type Brand struct {
	Name          string `json:"name"`
	ShortName     string `json:"short_name"`
	Descriptor    string `json:"descriptor"`
	Tagline       string `json:"tagline"`
	LegalEntity   string `json:"legal_entity"`
	SupportEmail  string `json:"support_email"`
	PrivacyEmail  string `json:"privacy_email"`
	IsWorkingName bool   `json:"is_working_name"`
}

// Market describes where the product operates.
type Market struct {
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

// Bidding holds the defaults an auction is published with.
type Bidding struct {
	ExtensionWindowSeconds int             `json:"extension_window_seconds"`
	ExtensionSeconds       int             `json:"extension_seconds"`
	BidUnitMinor           int64           `json:"bid_unit_minor"`
	QuoteTTLSeconds        int             `json:"quote_ttl_seconds"`
	HighBid                HighBid         `json:"high_bid"`
	DefaultIncrementLadder []IncrementStep `json:"default_increment_ladder"`
}

// HighBid is the extra check on large amounts: a bid of FromMinor or more is priced
// only for a session whose user proved who they are within VerifiedWithinSeconds. A
// borrowed session can then not commit its owner to the most expensive lots.
type HighBid struct {
	FromMinor             int64 `json:"from_minor"`
	VerifiedWithinSeconds int   `json:"verified_within_seconds"`
}

// VerifiedWithin is how recent the verification has to be.
func (h HighBid) VerifiedWithin() time.Duration {
	return time.Duration(h.VerifiedWithinSeconds) * time.Second
}

// Applies reports whether a bid of this amount needs a recent verification.
func (h HighBid) Applies(amountMinor int64) bool { return amountMinor >= h.FromMinor }

// IncrementStep is one rung of the default increment ladder: prices up to and
// including UpToMinor use IncrementMinor. The last rung has no upper bound.
type IncrementStep struct {
	UpToMinor      *int64 `json:"up_to_minor"`
	IncrementMinor int64  `json:"increment_minor"`
}

// ExtensionWindow is how close to the deadline a bid must arrive to extend it.
func (b Bidding) ExtensionWindow() time.Duration {
	return time.Duration(b.ExtensionWindowSeconds) * time.Second
}

// Extension is how far such a bid moves the deadline.
func (b Bidding) Extension() time.Duration {
	return time.Duration(b.ExtensionSeconds) * time.Second
}

// QuoteTTL is how long a bid quote stays valid.
func (b Bidding) QuoteTTL() time.Duration {
	return time.Duration(b.QuoteTTLSeconds) * time.Second
}

// FeeScheduleDef is a fee schedule as written in the configuration.
type FeeScheduleDef struct {
	Code             string          `json:"code"`
	Version          int             `json:"version"`
	Label            string          `json:"label"`
	Currency         string          `json:"currency"`
	IsSample         bool            `json:"is_sample"`
	BuyerFee         RateRule        `json:"buyer_fee"`
	BuyerTaxes       []fees.Tax      `json:"buyer_taxes"`
	SellerCommission RateRule        `json:"seller_commission"`
	SellerFixedFees  []fees.FixedFee `json:"seller_fixed_fees"`
	SellerTaxes      []fees.Tax      `json:"seller_taxes"`
	Rounding         Rounding        `json:"rounding"`

	PaymentWindowHours int      `json:"payment_window_hours"`
	Deposit            Deposit  `json:"deposit"`
	ExcludedCosts      []string `json:"excluded_costs"`
}

// RateRule is a percentage charge with optional limits.
type RateRule struct {
	RateBps  int    `json:"rate_bps"`
	MinMinor int64  `json:"min_minor"`
	MaxMinor *int64 `json:"max_minor"`
}

// Rounding says how computed charges are rounded. The only mode is "half_up".
type Rounding struct {
	Mode      string `json:"mode"`
	UnitMinor int64  `json:"unit_minor"`
}

// Deposit configures the optional refundable bidding deposit.
type Deposit struct {
	Enabled       bool    `json:"enabled"`
	AmountMinor   *int64  `json:"amount_minor"`
	RulesMarkdown *string `json:"rules_markdown"`
}

// Schedule converts the definition to the form the fee calculator and the
// fee_schedules table use. The ID is zero until the schedule is read back from the
// database.
func (d FeeScheduleDef) Schedule() fees.Schedule {
	s := fees.Schedule{
		Code:                     d.Code,
		Version:                  d.Version,
		Label:                    d.Label,
		Currency:                 d.Currency,
		BuyerFeeBps:              d.BuyerFee.RateBps,
		BuyerFeeMinMinor:         d.BuyerFee.MinMinor,
		BuyerFeeMaxMinor:         d.BuyerFee.MaxMinor,
		BuyerTaxes:               d.BuyerTaxes,
		SellerCommissionBps:      d.SellerCommission.RateBps,
		SellerCommissionMinMinor: d.SellerCommission.MinMinor,
		SellerCommissionMaxMinor: d.SellerCommission.MaxMinor,
		SellerFixedFees:          d.SellerFixedFees,
		SellerTaxes:              d.SellerTaxes,
		RoundingUnitMinor:        d.Rounding.UnitMinor,
		PaymentWindowHours:       d.PaymentWindowHours,
		DepositEnabled:           d.Deposit.Enabled,
		ExcludedCosts:            d.ExcludedCosts,
		IsSample:                 d.IsSample,
	}
	if d.Deposit.AmountMinor != nil {
		s.DepositMinor = *d.Deposit.AmountMinor
	}
	if d.Deposit.RulesMarkdown != nil {
		s.DepositRulesMarkdown = *d.Deposit.RulesMarkdown
	}
	return s
}

// LegalDocument is one versioned legal text. Body is the content of File.
type LegalDocument struct {
	Kind             string `json:"kind"`
	Version          string `json:"version"`
	Title            string `json:"title"`
	File             string `json:"file"`
	NeedsLegalReview bool   `json:"needs_legal_review"`

	Body string `json:"-"`
}

// SHA256 returns the digest of the body, which identifies exactly what a person
// accepted.
func (d LegalDocument) SHA256() []byte {
	sum := sha256.Sum256([]byte(d.Body))
	return sum[:]
}

// SHA256Hex is SHA256 in the form shown next to a document.
func (d LegalDocument) SHA256Hex() string {
	return hex.EncodeToString(d.SHA256())
}

// VerificationLabel defines exactly what a verification badge does and does not
// claim.
type VerificationLabel struct {
	Code         string `json:"code"`
	Label        string `json:"label"`
	Covers       string `json:"covers"`
	DoesNotCover string `json:"does_not_cover"`
}

// PhotoSlot is one step of the guided photo capture.
type PhotoSlot struct {
	Code     string `json:"code"`
	Label    string `json:"label"`
	Category string `json:"category"`
	Required bool   `json:"required"`
	Guidance string `json:"guidance"`
}

// Settlement configures what happens after a sale.
type Settlement struct {
	HandoverSteps      []HandoverStep `json:"handover_steps"`
	PickupWindowDays   int            `json:"pickup_window_days"`
	TransferWindowDays int            `json:"transfer_window_days"`
}

// HandoverStep is one item of the handover checklist.
type HandoverStep struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Responsible string `json:"responsible"`
}

// Location returns the market's time zone.
func (c *Config) Location() *time.Location { return c.location }

// DefaultIncrement returns the minimum bid increment the ladder gives for a lot
// whose current price (or opening price, before the first bid) is priceMinor.
func (c *Config) DefaultIncrement(priceMinor int64) int64 {
	increment := int64(0)
	for _, step := range c.Bidding.DefaultIncrementLadder {
		increment = step.IncrementMinor
		if step.UpToMinor == nil || priceMinor <= *step.UpToMinor {
			break
		}
	}
	// A loaded configuration always ends with an unbounded rung, so the loop
	// breaks there; a hand-built Config without a ladder yields zero.
	return increment
}

// LegalDocument returns the configured document of a kind.
func (c *Config) LegalDocument(kind string) (LegalDocument, bool) {
	for _, d := range c.LegalDocuments {
		if d.Kind == kind {
			return d, true
		}
	}
	return LegalDocument{}, false
}

// VerificationLabel returns the definition of a verification code.
func (c *Config) VerificationLabel(code string) (VerificationLabel, bool) {
	for _, l := range c.VerificationLabels {
		if l.Code == code {
			return l, true
		}
	}
	return VerificationLabel{}, false
}

// PhotoSlot returns a guided capture slot by code.
func (c *Config) PhotoSlot(code string) (PhotoSlot, bool) {
	for _, s := range c.PhotoSlots {
		if s.Code == code {
			return s, true
		}
	}
	return PhotoSlot{}, false
}

// RequiredPhotoSlots returns the slots a listing must fill before it can be
// submitted, in capture order.
func (c *Config) RequiredPhotoSlots() []PhotoSlot {
	var required []PhotoSlot
	for _, s := range c.PhotoSlots {
		if s.Required {
			required = append(required, s)
		}
	}
	return required
}

// HandoverStep returns a handover checklist step by code.
func (c *Config) HandoverStep(code string) (HandoverStep, bool) {
	for _, s := range c.Settlement.HandoverSteps {
		if s.Code == code {
			return s, true
		}
	}
	return HandoverStep{}, false
}
