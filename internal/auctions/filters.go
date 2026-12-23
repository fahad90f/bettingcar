package auctions

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/fahad90f/bettingcar/internal/auctions/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/money"
)

// The three catalogue views.
const (
	viewLive     = "live"
	viewUpcoming = "upcoming"
	viewResults  = "results"
)

var views = []string{viewLive, viewUpcoming, viewResults}

// viewPhases says which phases of public_auctions each view holds. The live view
// keeps a lot while its result is being confirmed, and the results view holds
// closed and cancelled lots.
var viewPhases = map[string][]string{
	viewLive:     {string(lotview.PhaseLive), string(lotview.PhaseConfirming)},
	viewUpcoming: {string(lotview.PhaseUpcoming)},
	viewResults:  {string(lotview.PhaseClosed), string(lotview.PhaseCancelled)},
}

// The sorts of the contract's CatalogueSort.
const (
	sortEndingSoon     = "ending_soon"
	sortStartingSoon   = "starting_soon"
	sortRecentlyClosed = "recently_closed"
	sortNewest         = "newest"
	sortPriceAsc       = "price_asc"
	sortPriceDesc      = "price_desc"
	sortMileageAsc     = "mileage_asc"
	sortYearDesc       = "year_desc"
)

var allSorts = []string{sortEndingSoon, sortStartingSoon, sortRecentlyClosed, sortNewest,
	sortPriceAsc, sortPriceDesc, sortMileageAsc, sortYearDesc}

// viewSorts lists the sorts each view supports. The first is its default.
var viewSorts = map[string][]string{
	viewLive:     {sortEndingSoon, sortNewest, sortPriceAsc, sortPriceDesc, sortMileageAsc, sortYearDesc},
	viewUpcoming: {sortStartingSoon, sortNewest, sortPriceAsc, sortPriceDesc, sortMileageAsc, sortYearDesc},
	viewResults:  {sortRecentlyClosed, sortPriceAsc, sortPriceDesc, sortMileageAsc, sortYearDesc},
}

// The values of the contract's enumerations, which equal the CHECK constraints of
// the columns they filter.
var (
	fuelTypes       = []string{"petrol", "diesel", "hybrid", "plug_in_hybrid", "electric", "cng", "lpg", "other"}
	bodyTypes       = []string{"sedan", "hatchback", "suv", "crossover", "pickup", "coupe", "convertible", "wagon", "van", "other"}
	transmissions   = []string{"manual", "automatic"}
	reserveStatuses = []string{string(lotview.ReserveNone), string(lotview.ReserveNotMet), string(lotview.ReserveMet)}
	outcomes        = []string{outcomeSold, outcomeUnsold}
)

const (
	outcomeSold   = "sold"
	outcomeUnsold = "unsold"
)

// Bounds the contract sets on the filters.
const (
	maxQueryLength   = 80
	maxTextValues    = 20
	maxMakeLength    = 40
	maxModelLength   = 60
	maxCityLength    = 60
	maxFuelTypes     = 8
	maxBodyTypes     = 10
	minYear          = 1900
	maxYear          = 2100
	maxMileageFilter = 2_000_000
)

// moneyInput is the contract's MoneyInput: at most fifteen digits before the point
// and two after it. money.Parse then holds the amount to the currency's own digits.
var moneyInput = regexp.MustCompile(`^[0-9]{1,15}(\.[0-9]{1,2})?$`)

// filters is a set of catalogue filters as the server normalised them. It is what a
// search runs with, and its JSON form is what a saved search stores: amounts in
// minor units beside their currency, never a number that has to be re-read as
// money.
type filters struct {
	View          string   `json:"view"`
	Q             *string  `json:"q,omitempty"`
	Makes         []string `json:"make,omitempty"`
	Models        []string `json:"model,omitempty"`
	YearMin       *int32   `json:"year_min,omitempty"`
	YearMax       *int32   `json:"year_max,omitempty"`
	PriceMinMinor *int64   `json:"price_min_minor,omitempty"`
	PriceMaxMinor *int64   `json:"price_max_minor,omitempty"`
	// Currency is that of the two price filters.
	Currency     string   `json:"currency"`
	Cities       []string `json:"city,omitempty"`
	MileageMax   *int32   `json:"mileage_max,omitempty"`
	Transmission *string  `json:"transmission,omitempty"`
	FuelTypes    []string `json:"fuel_type,omitempty"`
	BodyTypes    []string `json:"body_type,omitempty"`
	Reserve      *string  `json:"reserve,omitempty"`
	Outcome      *string  `json:"outcome,omitempty"`
}

// filtersView is the contract's CatalogueFilters: every filter present, null or
// an empty list when it is not in use.
type filtersView struct {
	View         string        `json:"view"`
	Q            *string       `json:"q"`
	Make         []string      `json:"make"`
	Model        []string      `json:"model"`
	YearMin      *int32        `json:"year_min"`
	YearMax      *int32        `json:"year_max"`
	PriceMin     *money.Amount `json:"price_min"`
	PriceMax     *money.Amount `json:"price_max"`
	City         []string      `json:"city"`
	MileageMax   *int32        `json:"mileage_max"`
	Transmission *string       `json:"transmission"`
	FuelType     []string      `json:"fuel_type"`
	BodyType     []string      `json:"body_type"`
	Reserve      *string       `json:"reserve"`
	Outcome      *string       `json:"outcome"`
}

// view renders the filters for a response.
func (f filters) view() filtersView {
	return filtersView{
		View:         f.View,
		Q:            f.Q,
		Make:         list(f.Makes),
		Model:        list(f.Models),
		YearMin:      f.YearMin,
		YearMax:      f.YearMax,
		PriceMin:     money.FromMinorPtr(f.PriceMinMinor, f.Currency),
		PriceMax:     money.FromMinorPtr(f.PriceMaxMinor, f.Currency),
		City:         list(f.Cities),
		MileageMax:   f.MileageMax,
		Transmission: f.Transmission,
		FuelType:     list(f.FuelTypes),
		BodyType:     list(f.BodyTypes),
		Reserve:      f.Reserve,
		Outcome:      f.Outcome,
	}
}

// list returns values as a slice that encodes as [] when it is empty, and that
// PostgreSQL receives as an empty array, not as NULL.
func list(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// terms splits the free-text query into the lower-case words the search matches.
func (f filters) terms() []string {
	if f.Q == nil {
		return []string{}
	}
	var words []string
	for _, word := range strings.Fields(strings.ToLower(*f.Q)) {
		if !slices.Contains(words, word) {
			words = append(words, word)
		}
	}
	return list(words)
}

// searchParams turns the filters into the arguments of SearchCatalogue. Text
// values are compared in lower case.
func (f filters) searchParams() store.SearchCatalogueParams {
	params := store.SearchCatalogueParams{
		Phases:        viewPhases[f.View],
		Results:       []string{},
		Makes:         lowered(f.Makes),
		Models:        lowered(f.Models),
		Cities:        lowered(f.Cities),
		FuelTypes:     list(f.FuelTypes),
		BodyTypes:     list(f.BodyTypes),
		YearMin:       f.YearMin,
		YearMax:       f.YearMax,
		MileageMax:    f.MileageMax,
		PriceMinMinor: f.PriceMinMinor,
		PriceMaxMinor: f.PriceMaxMinor,
		Currency:      f.Currency,
		Transmission:  f.Transmission,
		Reserve:       f.Reserve,
		Terms:         f.terms(),
	}
	if f.Outcome != nil {
		switch *f.Outcome {
		case outcomeSold:
			params.Results = []string{string(lotview.ResultSold)}
		case outcomeUnsold:
			params.Results = []string{string(lotview.ResultUnsoldNoBids), string(lotview.ResultUnsoldReserveNotMet)}
		}
	}
	return params
}

func lowered(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, strings.ToLower(value))
	}
	return out
}

// filterInput is a set of filters as a client sent it, before validation: the
// query parameters of GET /v1/auctions, or the contract's CatalogueFiltersInput.
// A filter that was not sent is nil.
type filterInput struct {
	View         *string  `json:"view"`
	Q            *string  `json:"q"`
	Make         []string `json:"make"`
	Model        []string `json:"model"`
	YearMin      *int64   `json:"year_min"`
	YearMax      *int64   `json:"year_max"`
	PriceMin     *string  `json:"price_min"`
	PriceMax     *string  `json:"price_max"`
	City         []string `json:"city"`
	MileageMax   *int64   `json:"mileage_max"`
	Transmission *string  `json:"transmission"`
	FuelType     []string `json:"fuel_type"`
	BodyType     []string `json:"body_type"`
	Reserve      *string  `json:"reserve"`
	Outcome      *string  `json:"outcome"`
}

// filterInputFromQuery reads the shareable query parameters of the catalogue. A
// multi-value filter is sent comma separated (make=Honda,Toyota); a parameter that
// is present but blank counts as not sent.
func filterInputFromQuery(r *http.Request) (filterInput, []apperr.FieldError) {
	var problems []apperr.FieldError
	query := r.URL.Query()
	text := func(name string) *string {
		if !query.Has(name) || strings.TrimSpace(query.Get(name)) == "" {
			return nil
		}
		value := query.Get(name)
		return &value
	}
	number := func(name string) *int64 {
		value, present, err := httpx.QueryInt[int64](r, name)
		if err != nil {
			problems = append(problems, fieldErrors(err)...)
			return nil
		}
		if !present {
			return nil
		}
		return &value
	}
	in := filterInput{
		View:         text("view"),
		Q:            text("q"),
		Make:         httpx.QueryCSV(r, "make"),
		Model:        httpx.QueryCSV(r, "model"),
		YearMin:      number("year_min"),
		YearMax:      number("year_max"),
		PriceMin:     text("price_min"),
		PriceMax:     text("price_max"),
		City:         httpx.QueryCSV(r, "city"),
		MileageMax:   number("mileage_max"),
		Transmission: text("transmission"),
		FuelType:     httpx.QueryCSV(r, "fuel_type"),
		BodyType:     httpx.QueryCSV(r, "body_type"),
		Reserve:      text("reserve"),
		Outcome:      text("outcome"),
	}
	return in, problems
}

// fieldErrors returns the field errors of a validation error from package httpx.
func fieldErrors(err error) []apperr.FieldError {
	if problem, ok := apperr.As(err); ok && len(problem.Fields) > 0 {
		return problem.Fields
	}
	return []apperr.FieldError{apperr.Field("", "invalid", "Is not valid.")}
}

// normaliseFilters validates what a client sent and returns the filters as the
// server applies, echoes and stores them: values trimmed, duplicates dropped, a
// blank query and an outcome outside the results view left out. prefix names the
// object the filters sit in ("filters." in a saved search), so that a field error
// points at what the client sent.
func normaliseFilters(in filterInput, currency, prefix string) (filters, []apperr.FieldError) {
	v := validator{prefix: prefix}
	f := filters{View: viewLive, Currency: currency}

	if in.View != nil {
		f.View = v.enum("view", strings.TrimSpace(*in.View), views)
	}
	if in.Q != nil {
		q := strings.Join(strings.Fields(*in.Q), " ")
		switch {
		case utf8.RuneCountInString(*in.Q) > maxQueryLength:
			v.fail("q", "too_long", fmt.Sprintf("Must be at most %d characters.", maxQueryLength))
		case !printable(q):
			v.fail("q", "invalid_characters", "Must be plain text.")
		case q != "":
			f.Q = &q
		}
	}
	f.Makes = v.texts("make", in.Make, maxTextValues, maxMakeLength)
	f.Models = v.texts("model", in.Model, maxTextValues, maxModelLength)
	f.Cities = v.texts("city", in.City, maxTextValues, maxCityLength)
	f.FuelTypes = v.enums("fuel_type", in.FuelType, maxFuelTypes, fuelTypes)
	f.BodyTypes = v.enums("body_type", in.BodyType, maxBodyTypes, bodyTypes)

	f.YearMin = v.integer("year_min", in.YearMin, minYear, maxYear)
	f.YearMax = v.integer("year_max", in.YearMax, minYear, maxYear)
	if f.YearMin != nil && f.YearMax != nil && *f.YearMax < *f.YearMin {
		v.fail("year_max", "out_of_range", "Must not be below year_min.")
	}
	f.MileageMax = v.integer("mileage_max", in.MileageMax, 0, maxMileageFilter)

	f.PriceMinMinor = v.amount("price_min", in.PriceMin, currency)
	f.PriceMaxMinor = v.amount("price_max", in.PriceMax, currency)
	if f.PriceMinMinor != nil && f.PriceMaxMinor != nil && *f.PriceMaxMinor < *f.PriceMinMinor {
		v.fail("price_max", "out_of_range", "Must not be below price_min.")
	}

	f.Transmission = v.optionalEnum("transmission", in.Transmission, transmissions)
	f.Reserve = v.optionalEnum("reserve", in.Reserve, reserveStatuses)
	// The outcome is validated in every view and applied in the results view only.
	if outcome := v.optionalEnum("outcome", in.Outcome, outcomes); f.View == viewResults {
		f.Outcome = outcome
	}
	return f, v.problems
}

// validator collects field errors while filters are normalised.
type validator struct {
	prefix   string
	problems []apperr.FieldError
}

func (v *validator) fail(field, code, message string) {
	v.problems = append(v.problems, apperr.Field(v.prefix+field, code, message))
}

func (v *validator) enum(field, value string, allowed []string) string {
	if !slices.Contains(allowed, value) {
		v.fail(field, "invalid_value", "Must be one of: "+strings.Join(allowed, ", ")+".")
		return allowed[0]
	}
	return value
}

func (v *validator) optionalEnum(field string, value *string, allowed []string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if !slices.Contains(allowed, trimmed) {
		v.fail(field, "invalid_value", "Must be one of: "+strings.Join(allowed, ", ")+".")
		return nil
	}
	return &trimmed
}

// texts validates a multi-value text filter. Values are matched without regard to
// case, so spellings that differ only in case are one value; the first is kept. A
// value cannot contain a comma, which separates values in the shareable form.
func (v *validator) texts(field string, values []string, maxValues, maxLength int) []string {
	if len(values) > maxValues {
		v.fail(field, "too_many", fmt.Sprintf("At most %d values.", maxValues))
		return nil
	}
	var out, seen []string
	for i, raw := range values {
		value := strings.Join(strings.Fields(raw), " ")
		item := field + "." + strconv.Itoa(i)
		switch {
		case value == "":
			v.fail(item, "required", "Must not be blank.")
		case utf8.RuneCountInString(raw) > maxLength:
			v.fail(item, "too_long", fmt.Sprintf("Must be at most %d characters.", maxLength))
		case strings.Contains(value, ","):
			v.fail(item, "invalid_value", "Must not contain a comma.")
		case !printable(value):
			v.fail(item, "invalid_characters", "Must be plain text.")
		case !slices.Contains(seen, strings.ToLower(value)):
			seen = append(seen, strings.ToLower(value))
			out = append(out, value)
		}
	}
	return out
}

func (v *validator) enums(field string, values []string, maxValues int, allowed []string) []string {
	if len(values) > maxValues {
		v.fail(field, "too_many", fmt.Sprintf("At most %d values.", maxValues))
		return nil
	}
	var out []string
	for i, raw := range values {
		value := strings.TrimSpace(raw)
		switch {
		case !slices.Contains(allowed, value):
			v.fail(field+"."+strconv.Itoa(i), "invalid_value", "Must be one of: "+strings.Join(allowed, ", ")+".")
		case !slices.Contains(out, value):
			out = append(out, value)
		}
	}
	return out
}

func (v *validator) integer(field string, value *int64, lowest, highest int64) *int32 {
	if value == nil {
		return nil
	}
	if *value < lowest || *value > highest {
		v.fail(field, "out_of_range", fmt.Sprintf("Must be between %d and %d.", lowest, highest))
		return nil
	}
	n := int32(*value)
	return &n
}

// amount reads a price filter: the contract's MoneyInput in the market currency.
func (v *validator) amount(field string, value *string, currency string) *int64 {
	if value == nil {
		return nil
	}
	minor, err := parseMoneyInput(*value, currency)
	if err != nil {
		v.fail(field, "invalid_amount", "Must be an amount such as 8475000 or 8475000.00.")
		return nil
	}
	return &minor
}

// parseMoneyInput reads the contract's MoneyInput, a decimal string in major
// units, into minor units of currency.
func parseMoneyInput(value, currency string) (int64, error) {
	value = strings.TrimSpace(value)
	if !moneyInput.MatchString(value) {
		return 0, money.ErrInvalidAmount
	}
	return money.Parse(value, currency)
}

// parseSort reads the sort parameter. A value outside the contract's enumeration
// is an error; one the view does not support falls back to the view's default, as
// the contract says, so that a link keeps working when the reader changes views.
func parseSort(r *http.Request, view string) (string, []apperr.FieldError) {
	supported := viewSorts[view]
	raw := httpx.QueryString(r, "sort")
	switch {
	case raw == "":
		return supported[0], nil
	case !slices.Contains(allSorts, raw):
		return supported[0], []apperr.FieldError{
			apperr.Field("sort", "invalid_value", "Must be one of: "+strings.Join(allSorts, ", ")+"."),
		}
	case !slices.Contains(supported, raw):
		return supported[0], nil
	}
	return raw, nil
}

// encodeFilters renders filters as the params column of a saved search.
func encodeFilters(f filters) ([]byte, error) {
	return json.Marshal(f)
}

// decodeFilters reads the params column of a saved search. Only this package
// writes the column, always through normaliseFilters, so a row that does not
// decode into a known view is a fault in the data.
func decodeFilters(params []byte) (filters, error) {
	var f filters
	if err := json.Unmarshal(params, &f); err != nil {
		return filters{}, fmt.Errorf("auctions: reading stored filters: %w", err)
	}
	if _, known := viewPhases[f.View]; !known {
		return filters{}, fmt.Errorf("auctions: stored filters name the unknown view %q", f.View)
	}
	if !money.Known(f.Currency) {
		return filters{}, fmt.Errorf("auctions: stored filters are priced in the unknown currency %q", f.Currency)
	}
	return f, nil
}
