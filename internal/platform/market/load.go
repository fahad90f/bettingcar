package market

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/mail"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the market's time zone must load in containers without zoneinfo
	"unicode/utf8"

	marketfiles "github.com/fahad90f/bettingcar/config"
	"github.com/fahad90f/bettingcar/internal/platform/money"
)

const configFile = "market.json"

var (
	legalKinds = []string{KindBuyerTerms, KindSellerTerms, KindAuctionRules, KindPrivacyNotice}
	// handoverParties are the values of handover_steps.responsible in the schema.
	handoverParties = []string{"buyer", "seller", "both", "staff", "system"}
)

// Load parses and validates the configuration embedded in the binary.
func Load() (*Config, error) {
	return LoadFS(marketfiles.Files)
}

// LoadFS parses and validates a configuration from fsys, which must contain
// market.json and the legal documents it names. Tests and tooling use it to check
// a configuration other than the embedded one.
func LoadFS(fsys fs.FS) (*Config, error) {
	raw, err := fs.ReadFile(fsys, configFile)
	if err != nil {
		return nil, fmt.Errorf("market: reading %s: %w", configFile, err)
	}
	var c Config
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("market: parsing %s: %w", configFile, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("market: %s has content after the configuration object", configFile)
	}

	var problems []error
	for i := range c.LegalDocuments {
		doc := &c.LegalDocuments[i]
		if doc.Body, err = readLegalDocument(fsys, doc.File); err != nil {
			problems = append(problems, fmt.Errorf("legal document %q: %w", doc.Kind, err))
		}
	}
	if c.location, err = time.LoadLocation(c.Market.TimeZone); err != nil || c.Market.TimeZone == "" {
		problems = append(problems, fmt.Errorf("market.time_zone %q is not a known time zone", c.Market.TimeZone))
	}
	problems = append(problems, c.validate()...)
	if len(problems) > 0 {
		return nil, fmt.Errorf("market: invalid %s: %w", configFile, errors.Join(problems...))
	}
	return &c, nil
}

// readLegalDocument returns the text of a legal document with Unix line endings, so
// that its digest does not depend on how the repository was checked out.
func readLegalDocument(fsys fs.FS, name string) (string, error) {
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		return "", fmt.Errorf("reading %q: %w", name, err)
	}
	if !utf8.Valid(raw) {
		return "", fmt.Errorf("%q is not valid UTF-8", name)
	}
	body := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if strings.TrimSpace(body) == "" {
		return "", fmt.Errorf("%q is empty", name)
	}
	return body, nil
}

// validate returns every problem with the parsed configuration.
func (c *Config) validate() []error {
	v := &validation{}
	c.validateBrandAndMarket(v)
	c.validateBidding(v)
	c.validateFeeSchedules(v)
	c.validateLegalDocuments(v)
	c.validateCatalogue(v)
	return v.problems
}

type validation struct {
	problems []error
}

func (v *validation) addf(format string, args ...any) {
	v.problems = append(v.problems, fmt.Errorf(format, args...))
}

// required reports each named value that is empty.
func (v *validation) required(values map[string]string) {
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if strings.TrimSpace(values[name]) == "" {
			v.addf("%s is required", name)
		}
	}
}

// unique reports codes that are empty or repeated within a list.
func (v *validation) unique(list string, codes []string) {
	seen := make(map[string]bool)
	for _, code := range codes {
		switch {
		case code == "":
			v.addf("%s has an entry without a code", list)
		case seen[code]:
			v.addf("%s lists %q more than once", list, code)
		}
		seen[code] = true
	}
}

func (c *Config) validateBrandAndMarket(v *validation) {
	v.required(map[string]string{
		"brand.name":                c.Brand.Name,
		"brand.short_name":          c.Brand.ShortName,
		"brand.legal_entity":        c.Brand.LegalEntity,
		"market.code":               c.Market.Code,
		"market.country":            c.Market.Country,
		"market.locale":             c.Market.Locale,
		"market.language":           c.Market.Language,
		"market.time_zone_label":    c.Market.TimeZoneLabel,
		"market.distance_unit":      c.Market.DistanceUnit,
		"market.phone_country_code": c.Market.PhoneCountryCode,
	})
	if _, err := mail.ParseAddress(c.Brand.SupportEmail); err != nil {
		v.addf("brand.support_email %q is not an email address", c.Brand.SupportEmail)
	}
	if _, err := mail.ParseAddress(c.Brand.PrivacyEmail); err != nil {
		v.addf("brand.privacy_email %q is not an email address", c.Brand.PrivacyEmail)
	}
	digits, known := money.Digits(c.Market.Currency)
	switch {
	case !known:
		v.addf("market.currency %q is not a registered currency (see package money)", c.Market.Currency)
	case digits != c.Market.CurrencyMinorDigits:
		v.addf("market.currency_minor_digits is %d, but %s has %d", c.Market.CurrencyMinorDigits, c.Market.Currency, digits)
	}
	if len(c.Market.Cities) == 0 {
		v.addf("market.cities must list at least one city")
	}
	if len(c.Market.RegistrationRegions) == 0 {
		v.addf("market.registration_regions must list at least one region")
	}
}

func (c *Config) validateBidding(v *validation) {
	b := c.Bidding
	if b.ExtensionWindowSeconds <= 0 || b.ExtensionSeconds <= 0 || b.QuoteTTLSeconds <= 0 {
		v.addf("bidding.extension_window_seconds, extension_seconds and quote_ttl_seconds must be positive")
	}
	if b.HighBid.FromMinor <= 0 || b.HighBid.VerifiedWithinSeconds <= 0 {
		v.addf("bidding.high_bid.from_minor and verified_within_seconds must be positive")
	}
	if b.BidUnitMinor <= 0 {
		v.addf("bidding.bid_unit_minor must be positive")
	}
	ladder := b.DefaultIncrementLadder
	if len(ladder) == 0 {
		v.addf("bidding.default_increment_ladder must have at least one step")
		return
	}
	var previous int64
	for i, step := range ladder {
		last := i == len(ladder)-1
		if step.IncrementMinor <= 0 || !money.IsMultipleOf(step.IncrementMinor, b.BidUnitMinor) {
			v.addf("bidding.default_increment_ladder step %d: the increment must be a positive multiple of bid_unit_minor", i+1)
		}
		switch {
		case last && step.UpToMinor != nil:
			v.addf("bidding.default_increment_ladder: the last step must have no upper bound (up_to_minor: null)")
		case !last && step.UpToMinor == nil:
			v.addf("bidding.default_increment_ladder step %d: only the last step may have no upper bound", i+1)
		case !last && *step.UpToMinor <= previous:
			v.addf("bidding.default_increment_ladder step %d: up_to_minor must increase from step to step", i+1)
		}
		if step.UpToMinor != nil {
			previous = *step.UpToMinor
		}
	}
}

func (c *Config) validateFeeSchedules(v *validation) {
	if len(c.FeeSchedules) == 0 {
		v.addf("fee_schedules must define at least one schedule")
	}
	seen := make(map[string]bool)
	forMarket := false
	for _, def := range c.FeeSchedules {
		name := fmt.Sprintf("%s v%d", def.Code, def.Version)
		if def.Code == "" || def.Version < 1 || def.Label == "" {
			v.addf("fee schedule %s needs a code, a label and a version of 1 or more", name)
		}
		if seen[name] {
			v.addf("fee schedule %s is defined more than once", name)
		}
		seen[name] = true
		if def.Rounding.Mode != "half_up" {
			v.addf("fee schedule %s: rounding.mode must be \"half_up\", got %q", name, def.Rounding.Mode)
		}
		if err := def.Schedule().Validate(); err != nil {
			v.addf("%w", err)
		}
		// Deposits are reserved: nothing in this version can take, hold or return
		// one, so a schedule that required a deposit would be a schedule nobody
		// can bid under.
		if def.Deposit.Enabled {
			v.addf("fee schedule %s: deposit.enabled must be false, because deposits are not supported yet", name)
		}
		forMarket = forMarket || def.Currency == c.Market.Currency
	}
	if len(c.FeeSchedules) > 0 && !forMarket {
		v.addf("fee_schedules has no schedule in the market currency %s", c.Market.Currency)
	}
}

func (c *Config) validateLegalDocuments(v *validation) {
	var kinds []string
	for _, doc := range c.LegalDocuments {
		kinds = append(kinds, doc.Kind)
		if !slices.Contains(legalKinds, doc.Kind) {
			v.addf("legal document kind %q is not one of %s", doc.Kind, strings.Join(legalKinds, ", "))
		}
		if doc.Version == "" || doc.Title == "" {
			v.addf("legal document %q needs a version and a title", doc.Kind)
		}
	}
	v.unique("legal_documents", kinds)
	for _, kind := range legalKinds {
		if !slices.Contains(kinds, kind) {
			v.addf("legal_documents has no %s document", kind)
		}
	}
}

// validateCatalogue checks the lists the product presents: verification labels,
// photo slots and handover steps.
func (c *Config) validateCatalogue(v *validation) {
	var codes []string
	for _, label := range c.VerificationLabels {
		codes = append(codes, label.Code)
		if label.Label == "" || label.Covers == "" || label.DoesNotCover == "" {
			v.addf("verification label %q must say what it is, what it covers and what it does not cover", label.Code)
		}
	}
	v.unique("verification_labels", codes)

	codes = nil
	for _, slot := range c.PhotoSlots {
		codes = append(codes, slot.Code)
		if slot.Label == "" || slot.Category == "" {
			v.addf("photo slot %q needs a label and a category", slot.Code)
		}
	}
	v.unique("photo_slots", codes)
	if len(c.PhotoSlots) == 0 {
		v.addf("photo_slots must define at least one slot")
	}

	codes = nil
	for _, step := range c.Settlement.HandoverSteps {
		codes = append(codes, step.Code)
		if step.Label == "" || !slices.Contains(handoverParties, step.Responsible) {
			v.addf("handover step %q needs a label and a responsible party (%s)", step.Code, strings.Join(handoverParties, ", "))
		}
	}
	v.unique("settlement.handover_steps", codes)
	if len(c.Settlement.HandoverSteps) == 0 {
		v.addf("settlement.handover_steps must define at least one step")
	}
	if c.Settlement.PickupWindowDays <= 0 || c.Settlement.TransferWindowDays <= 0 {
		v.addf("settlement.pickup_window_days and transfer_window_days must be positive")
	}
}
