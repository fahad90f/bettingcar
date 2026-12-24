package auctions_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// stock is a catalogue with lots in every state the public can see, one it cannot,
// and vehicles different enough to tell every filter and sort apart.
type stock struct {
	*world
	seller testkit.User

	// The live view. confirming is past its deadline and not yet closed.
	civic, corolla, fortuner, alto, confirming lot
	// The upcoming view.
	sportage, oriel lot
	// The results view.
	sold, reserveNotMet, noBids, cancelled lot
	// Never public.
	draft lot
}

func newStock(t *testing.T) *stock {
	t.Helper()
	w := newWorld(t)
	s := &stock{world: w, seller: w.VerifiedSeller(t)}
	build := func(spec spec) lot { return w.lot(t, s.seller, spec) }

	s.civic = build(spec{Make: "Honda", Model: "Civic", Trim: "RS", Year: 2022, Mileage: 38_400, City: "Lahore",
		Opening: rupees(8_000_000), Bids: []int64{rupees(8_000_000)}})
	s.corolla = build(spec{Make: "Toyota", Model: "Corolla", Trim: "Altis", Year: 2019, Mileage: 85_000, City: "Karachi",
		Transmission: "manual", Opening: rupees(3_000_000), Reserve: rupees(5_000_000), EndsIn: 2 * time.Hour})
	s.fortuner = build(spec{Make: "Toyota", Model: "Fortuner", Trim: "Sigma", Year: 2021, Mileage: 52_000, City: "Islamabad",
		Body: "suv", Fuel: "diesel", Transmission: "automatic",
		Opening: rupees(12_000_000), Reserve: rupees(12_500_000), EndsIn: 6 * time.Hour,
		Bids: []int64{rupees(12_000_000), rupees(13_000_000)}})
	s.alto = build(spec{Make: "Suzuki", Model: "Alto", Trim: "VXL", Year: 2023, Mileage: 12_000, City: "Lahore",
		Body: "hatchback", Transmission: "automated_manual", Opening: rupees(2_000_000), EndsIn: 12 * time.Hour})
	s.confirming = build(ended(spec{Make: "Honda", Model: "City", Trim: "Aspire", Year: 2020, Mileage: 61_000, City: "Karachi",
		Fuel: "hybrid", Opening: rupees(4_000_000), Bids: []int64{rupees(4_000_000)}}))

	s.sportage = build(spec{Make: "KIA", Model: "Sportage", Trim: "AWD", Year: 2022, Mileage: 30_000, City: "Lahore",
		Body: "suv", Transmission: "automatic", Opening: rupees(7_000_000), StartsIn: 5 * time.Hour, EndsIn: 29 * time.Hour})
	s.oriel = build(spec{Make: "Honda", Model: "Civic", Trim: "Oriel", Year: 2018, Mileage: 98_000, City: "Peshawar",
		Opening: rupees(5_500_000), Reserve: rupees(6_000_000), StartsIn: 2 * time.Hour, EndsIn: 26 * time.Hour})

	s.sold = build(ended(spec{Make: "Honda", Model: "Civic", Trim: "RS", Year: 2021, Mileage: 45_000, City: "Lahore",
		Opening: rupees(8_000_000), Reserve: rupees(9_000_000),
		Bids: []int64{rupees(8_000_000), rupees(9_200_000)}, Close: true}))
	s.reserveNotMet = build(ended(spec{Make: "Toyota", Model: "Corolla", Trim: "GLi", Year: 2017, Mileage: 120_000, City: "Multan",
		Transmission: "manual", Opening: rupees(2_500_000), Reserve: rupees(4_000_000),
		Bids: []int64{rupees(2_500_000), rupees(2_510_000)}, Close: true}))
	s.noBids = build(ended(spec{Make: "Suzuki", Model: "Cultus", Trim: "VXR", Year: 2016, Mileage: 140_000, City: "Faisalabad",
		Body: "hatchback", Transmission: "manual", Opening: rupees(1_500_000), Close: true}))
	s.cancelled = build(spec{Make: "Toyota", Model: "Yaris", Trim: "ATIV", Year: 2021, Mileage: 40_000, City: "Karachi",
		Opening: rupees(4_500_000), StartsIn: 3 * time.Hour, EndsIn: 27 * time.Hour, Cancel: true})

	s.draft = build(spec{Make: "Mazda", Model: "MX-5", Trim: "NC", Year: 2006, Mileage: 132_400, City: "Lahore",
		Body: "convertible", Transmission: "manual", Opening: rupees(3_500_000), Draft: true})
	return s
}

func (s *stock) live() []lot     { return []lot{s.civic, s.corolla, s.fortuner, s.alto, s.confirming} }
func (s *stock) upcoming() []lot { return []lot{s.sportage, s.oriel} }
func (s *stock) results() []lot  { return []lot{s.sold, s.reserveNotMet, s.noBids, s.cancelled} }

// search runs a catalogue search and requires it to succeed.
func (s *stock) search(t *testing.T, pairs ...string) *testkit.Response {
	t.Helper()
	return s.GET(t, "/v1/auctions"+query(pairs...)).RequireStatus(t, http.StatusOK)
}

func TestCatalogueViews(t *testing.T) {
	t.Parallel()
	s := newStock(t)

	tests := []struct {
		name  string
		query []string
		want  []lot
	}{
		{"the default view is the live one", nil, s.live()},
		{"live keeps a lot whose result is being confirmed", []string{"view", "live"}, s.live()},
		{"upcoming", []string{"view", "upcoming"}, s.upcoming()},
		{"results hold closed and cancelled lots", []string{"view", "results"}, s.results()},
		{"sold results", []string{"view", "results", "outcome", "sold"}, []lot{s.sold}},
		{"an outcome filter leaves the cancelled lot out", []string{"view", "results", "outcome", "unsold"}, []lot{s.reserveNotMet, s.noBids}},
		{"the outcome is ignored outside the results view", []string{"view", "live", "outcome", "sold"}, s.live()},
	}
	for _, tc := range tests {
		response := s.search(t, tc.query...)
		if got, want := sorted(lotNumbers(t, response)), sorted(numbers(tc.want...)); !slices.Equal(got, want) {
			t.Errorf("%s: lots %v, want %v", tc.name, got, want)
		}
		if got := total(t, response); got != len(tc.want) {
			t.Errorf("%s: total %d, want %d", tc.name, got, len(tc.want))
		}
		requireNoStore(t, tc.name, response)
	}

	// The draft is in no view, whatever is asked for.
	for _, view := range []string{"live", "upcoming", "results"} {
		for _, extra := range [][]string{nil, {"q", "mazda"}, {"make", "Mazda"}, {"body_type", "convertible"}} {
			response := s.search(t, append([]string{"view", view}, extra...)...)
			for _, card := range items(t, response) {
				if number(t, card["lot_number"]) == s.draft.Auction.LotNumber || card["make"] == "Mazda" {
					t.Errorf("the draft appears in the %s view with %v", view, extra)
				}
			}
		}
	}

	// Every card says what its price is: a sale price for the sold lot, a final
	// offer for the lot that did not reach its reserve, and no price at all for
	// the lots that ended without a bid.
	kinds := map[int]string{}
	for _, card := range items(t, s.search(t, "view", "results")) {
		price := card["display_price"].(map[string]any)
		kinds[number(t, card["lot_number"])] = fmt.Sprint(price["kind"])
		if (price["kind"] == "no_bids") != (price["amount"] == nil) {
			t.Errorf("lot %v: kind %v with amount %v", card["lot_number"], price["kind"], price["amount"])
		}
	}
	for l, want := range map[*lot]string{&s.sold: "sold_for", &s.reserveNotMet: "final_offer", &s.noBids: "no_bids", &s.cancelled: "no_bids"} {
		if got := kinds[l.Auction.LotNumber]; got != want {
			t.Errorf("lot %d shows its price as %q, want %q", l.Auction.LotNumber, got, want)
		}
	}
}

func TestCatalogueFilters(t *testing.T) {
	t.Parallel()
	s := newStock(t)

	tests := []struct {
		name  string
		query []string
		want  []lot
	}{
		// One filter at a time, in the live view.
		{"make", []string{"make", "Honda"}, []lot{s.civic, s.confirming}},
		{"make without regard to case", []string{"make", "hOnDa"}, []lot{s.civic, s.confirming}},
		{"several makes, comma separated", []string{"make", "Honda,Toyota"}, []lot{s.civic, s.corolla, s.fortuner, s.confirming}},
		{"several makes, repeated", []string{"make", "Honda", "make", "Suzuki"}, []lot{s.civic, s.alto, s.confirming}},
		{"an unknown make", []string{"make", "Lada"}, nil},
		{"model", []string{"model", "Civic"}, []lot{s.civic}},
		{"several models", []string{"model", "civic,ALTO"}, []lot{s.civic, s.alto}},
		{"a model under any selected make", []string{"make", "Honda,Toyota", "model", "Corolla,City"}, []lot{s.corolla, s.confirming}},
		{"a model under another make", []string{"make", "Toyota", "model", "Civic"}, nil},
		{"year_min is inclusive", []string{"year_min", "2021"}, []lot{s.civic, s.fortuner, s.alto}},
		{"year_max is inclusive", []string{"year_max", "2020"}, []lot{s.corolla, s.confirming}},
		{"a year range", []string{"year_min", "2020", "year_max", "2021"}, []lot{s.fortuner, s.confirming}},
		{"a single year", []string{"year_min", "2023", "year_max", "2023"}, []lot{s.alto}},
		{"price_min is inclusive and applies to the price shown", []string{"price_min", "4000000"}, []lot{s.civic, s.fortuner, s.confirming}},
		{"price_max is inclusive", []string{"price_max", "3000000.00"}, []lot{s.corolla, s.alto}},
		{"a price range", []string{"price_min", "3000000", "price_max", "8000000"}, []lot{s.civic, s.corolla, s.confirming}},
		{"a price one paisa above the highest bid", []string{"price_min", "13000000.01"}, nil},
		{"city", []string{"city", "Lahore"}, []lot{s.civic, s.alto}},
		{"several cities", []string{"city", "karachi,Islamabad"}, []lot{s.corolla, s.fortuner, s.confirming}},
		{"mileage_max is inclusive", []string{"mileage_max", "52000"}, []lot{s.civic, s.fortuner, s.alto}},
		{"mileage_max just below a lot", []string{"mileage_max", "11999"}, nil},
		{"manual transmission", []string{"transmission", "manual"}, []lot{s.corolla}},
		{"automatic covers every two-pedal transmission", []string{"transmission", "automatic"}, []lot{s.civic, s.fortuner, s.alto, s.confirming}},
		{"fuel type", []string{"fuel_type", "diesel"}, []lot{s.fortuner}},
		{"several fuel types", []string{"fuel_type", "diesel,hybrid"}, []lot{s.fortuner, s.confirming}},
		{"body type", []string{"body_type", "suv"}, []lot{s.fortuner}},
		{"several body types", []string{"body_type", "hatchback,suv"}, []lot{s.fortuner, s.alto}},
		{"no reserve", []string{"reserve", "no_reserve"}, []lot{s.civic, s.alto, s.confirming}},
		{"reserve not met", []string{"reserve", "reserve_not_met"}, []lot{s.corolla}},
		{"reserve met", []string{"reserve", "reserve_met"}, []lot{s.fortuner}},

		// Free text.
		{"q matches the model", []string{"q", "civic"}, []lot{s.civic}},
		{"q matches the make", []string{"q", "honda"}, []lot{s.civic, s.confirming}},
		{"q matches the trim", []string{"q", "aspire"}, []lot{s.confirming}},
		{"q matches part of a word", []string{"q", "fortu"}, []lot{s.fortuner}},
		{"q ignores case", []string{"q", "FORTUNER Sigma"}, []lot{s.fortuner}},
		{"every word of q must match", []string{"q", "honda rs"}, []lot{s.civic}},
		{"words of q in any order", []string{"q", "altis toyota"}, []lot{s.corolla}},
		{"q forgives a typing mistake", []string{"q", "corola"}, []lot{s.corolla}},
		{"q forgives a missing letter in the make", []string{"q", "toyta"}, []lot{s.corolla, s.fortuner}},
		{"q does not take one word for another", []string{"q", "city"}, []lot{s.confirming}},
		{"q that matches nothing", []string{"q", "zeppelin"}, nil},
		{"a blank q is ignored", []string{"q", "   "}, s.live()},

		// Filters combine with AND.
		{"make and city", []string{"make", "Honda", "city", "Karachi"}, []lot{s.confirming}},
		{"make, fuel and price", []string{"make", "Toyota", "fuel_type", "petrol", "price_max", "5000000"}, []lot{s.corolla}},
		{"every filter at once", []string{
			"make", "Toyota,Honda", "model", "Fortuner", "city", "Islamabad,Lahore", "year_min", "2020", "year_max", "2022",
			"price_min", "10000000", "price_max", "13000000", "mileage_max", "60000", "transmission", "automatic",
			"fuel_type", "diesel,petrol", "body_type", "suv", "reserve", "reserve_met", "q", "sigma"}, []lot{s.fortuner}},
		{"every filter at once, one of them wrong", []string{
			"make", "Toyota,Honda", "model", "Fortuner", "city", "Islamabad,Lahore", "year_min", "2020", "year_max", "2022",
			"price_min", "10000000", "price_max", "13000000", "mileage_max", "60000", "transmission", "manual",
			"fuel_type", "diesel,petrol", "body_type", "suv", "reserve", "reserve_met", "q", "sigma"}, nil},

		// The other views.
		{"upcoming by model", []string{"view", "upcoming", "model", "Civic"}, []lot{s.oriel}},
		{"upcoming by price: the opening bid", []string{"view", "upcoming", "price_min", "6000000"}, []lot{s.sportage}},
		{"upcoming by reserve", []string{"view", "upcoming", "reserve", "reserve_not_met"}, []lot{s.oriel}},
		{"results by make", []string{"view", "results", "make", "Toyota"}, []lot{s.reserveNotMet, s.cancelled}},
		{"results by make and outcome", []string{"view", "results", "make", "Toyota", "outcome", "unsold"}, []lot{s.reserveNotMet}},
		{"a lot with no price to show never matches a price", []string{"view", "results", "price_min", "0"}, []lot{s.sold, s.reserveNotMet}},
		{"results by the final offer", []string{"view", "results", "price_max", "2510000"}, []lot{s.reserveNotMet}},
		{"results by the sale price", []string{"view", "results", "price_min", "9200000", "price_max", "9200000"}, []lot{s.sold}},
		{"results by reserve met", []string{"view", "results", "reserve", "reserve_met"}, []lot{s.sold}},
		{"results by reserve not met", []string{"view", "results", "reserve", "reserve_not_met"}, []lot{s.reserveNotMet}},
		{"results without reserve", []string{"view", "results", "reserve", "no_reserve"}, []lot{s.noBids, s.cancelled}},
	}
	for _, tc := range tests {
		response := s.search(t, tc.query...)
		if got, want := sorted(lotNumbers(t, response)), sorted(numbers(tc.want...)); !slices.Equal(got, want) {
			t.Errorf("%s (%v): lots %v, want %v", tc.name, tc.query, got, want)
		}
		if got := total(t, response); got != len(tc.want) {
			t.Errorf("%s: total %d, want %d", tc.name, got, len(tc.want))
		}
	}
}

// The price filter and the price sorts work on the price in the query; the card
// shows the price lotview chose. The two must be the same price for every lot.
func TestPriceFilterMeansThePriceOnTheCard(t *testing.T) {
	t.Parallel()
	s := newStock(t)

	for _, view := range []string{"live", "upcoming", "results"} {
		for _, card := range items(t, s.search(t, "view", view)) {
			lotNumber := number(t, card["lot_number"])
			price := card["display_price"].(map[string]any)
			if price["amount"] == nil {
				// Nothing to show: no price filter may find it.
				for _, filter := range [][]string{{"price_min", "0"}, {"price_max", "999999999999"}} {
					found := lotNumbers(t, s.search(t, append([]string{"view", view}, filter...)...))
					if slices.Contains(found, lotNumber) {
						t.Errorf("%s view: lot %d shows no price but matches %v", view, lotNumber, filter)
					}
				}
				continue
			}
			amount := fmt.Sprint(price["amount"].(map[string]any)["amount"])
			found := lotNumbers(t, s.search(t, "view", view, "price_min", amount, "price_max", amount))
			if !slices.Contains(found, lotNumber) {
				t.Errorf("%s view: lot %d shows %s (%v) but a filter on exactly that price does not find it",
					view, lotNumber, amount, price["kind"])
			}
		}
	}
}

func TestCatalogueSorts(t *testing.T) {
	t.Parallel()
	s := newStock(t)

	tests := []struct {
		view, sort string
		// applied is the sort the response reports.
		applied string
		want    []lot
	}{
		{"live", "", "ending_soon", []lot{s.confirming, s.corolla, s.fortuner, s.alto, s.civic}},
		{"live", "ending_soon", "ending_soon", []lot{s.confirming, s.corolla, s.fortuner, s.alto, s.civic}},
		{"live", "newest", "newest", []lot{s.confirming, s.alto, s.fortuner, s.corolla, s.civic}},
		{"live", "price_asc", "price_asc", []lot{s.alto, s.corolla, s.confirming, s.civic, s.fortuner}},
		{"live", "price_desc", "price_desc", []lot{s.fortuner, s.civic, s.confirming, s.corolla, s.alto}},
		{"live", "mileage_asc", "mileage_asc", []lot{s.alto, s.civic, s.fortuner, s.confirming, s.corolla}},
		{"live", "year_desc", "year_desc", []lot{s.alto, s.civic, s.fortuner, s.confirming, s.corolla}},
		// A sort the view does not support falls back to the view's default.
		{"live", "starting_soon", "ending_soon", []lot{s.confirming, s.corolla, s.fortuner, s.alto, s.civic}},
		{"live", "recently_closed", "ending_soon", []lot{s.confirming, s.corolla, s.fortuner, s.alto, s.civic}},

		{"upcoming", "", "starting_soon", []lot{s.oriel, s.sportage}},
		{"upcoming", "starting_soon", "starting_soon", []lot{s.oriel, s.sportage}},
		{"upcoming", "newest", "newest", []lot{s.oriel, s.sportage}},
		{"upcoming", "price_asc", "price_asc", []lot{s.oriel, s.sportage}},
		{"upcoming", "price_desc", "price_desc", []lot{s.sportage, s.oriel}},
		{"upcoming", "mileage_asc", "mileage_asc", []lot{s.sportage, s.oriel}},
		{"upcoming", "year_desc", "year_desc", []lot{s.sportage, s.oriel}},
		{"upcoming", "ending_soon", "starting_soon", []lot{s.oriel, s.sportage}},

		{"results", "", "recently_closed", []lot{s.cancelled, s.noBids, s.reserveNotMet, s.sold}},
		{"results", "recently_closed", "recently_closed", []lot{s.cancelled, s.noBids, s.reserveNotMet, s.sold}},
		// Lots without a price come last in both directions, in lot-number order.
		{"results", "price_asc", "price_asc", []lot{s.reserveNotMet, s.sold, s.noBids, s.cancelled}},
		{"results", "price_desc", "price_desc", []lot{s.sold, s.reserveNotMet, s.noBids, s.cancelled}},
		{"results", "mileage_asc", "mileage_asc", []lot{s.cancelled, s.sold, s.reserveNotMet, s.noBids}},
		// Two lots of 2021: the tie is broken by the lot number.
		{"results", "year_desc", "year_desc", []lot{s.sold, s.cancelled, s.reserveNotMet, s.noBids}},
		{"results", "newest", "recently_closed", []lot{s.cancelled, s.noBids, s.reserveNotMet, s.sold}},
	}
	for _, tc := range tests {
		pairs := []string{"view", tc.view}
		if tc.sort != "" {
			pairs = append(pairs, "sort", tc.sort)
		}
		response := s.search(t, pairs...)
		if got, want := lotNumbers(t, response), numbers(tc.want...); !slices.Equal(got, want) {
			t.Errorf("%s view sorted by %q: lots %v, want %v", tc.view, tc.sort, got, want)
		}
		if got := object(t, response)["sort"]; got != tc.applied {
			t.Errorf("%s view sorted by %q: the response says %v, want %s", tc.view, tc.sort, got, tc.applied)
		}
	}

	// Each view lists its sorts, default first.
	for view, want := range map[string]string{
		"live":     "ending_soon newest price_asc price_desc mileage_asc year_desc",
		"upcoming": "starting_soon newest price_asc price_desc mileage_asc year_desc",
		"results":  "recently_closed price_asc price_desc mileage_asc year_desc",
	} {
		var sorts []string
		for _, sort := range object(t, s.search(t, "view", view))["available_sorts"].([]any) {
			sorts = append(sorts, fmt.Sprint(sort))
		}
		if got := strings.Join(sorts, " "); got != want {
			t.Errorf("%s view: available sorts %q, want %q", view, got, want)
		}
	}
}

// Equal sort keys must not let a lot appear on two pages or on none.
func TestCatalogueOrderIsStableAcrossPages(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	// Seven identical vehicles at the same price: only the tie-breaker orders them.
	var want []int
	for range 7 {
		want = append(want, w.lot(t, seller, spec{Opening: rupees(8_000_000)}).Auction.LotNumber)
	}
	for _, sort := range []string{"price_asc", "price_desc", "mileage_asc", "year_desc"} {
		var got []int
		for page := 1; page <= 4; page++ {
			response := w.GET(t, "/v1/auctions"+query("sort", sort, "page_size", "2", "page", fmt.Sprint(page))).RequireStatus(t, http.StatusOK)
			got = append(got, lotNumbers(t, response)...)
		}
		if !slices.Equal(got, want) {
			t.Errorf("sorted by %s and read two at a time: %v, want %v", sort, got, want)
		}
	}
}

func TestCataloguePagination(t *testing.T) {
	t.Parallel()
	s := newStock(t)
	order := numbers(s.confirming, s.corolla, s.fortuner, s.alto, s.civic) // ending soon

	type page struct{ Page, PageSize, Total, TotalPages int }
	read := func(response *testkit.Response) page {
		raw := object(t, response)["page"].(map[string]any)
		return page{number(t, raw["page"]), number(t, raw["page_size"]), number(t, raw["total"]), number(t, raw["total_pages"])}
	}

	tests := []struct {
		query []string
		want  []int
		page  page
	}{
		{nil, order, page{1, 24, 5, 1}},
		{[]string{"page_size", "2"}, order[0:2], page{1, 2, 5, 3}},
		{[]string{"page_size", "2", "page", "2"}, order[2:4], page{2, 2, 5, 3}},
		{[]string{"page_size", "2", "page", "3"}, order[4:5], page{3, 2, 5, 3}},
		// A page past the end is empty and still knows the total.
		{[]string{"page_size", "2", "page", "4"}, nil, page{4, 2, 5, 3}},
		{[]string{"page_size", "2", "page", "400000"}, nil, page{400000, 2, 5, 3}},
		{[]string{"page_size", "5"}, order, page{1, 5, 5, 1}},
		{[]string{"page_size", "5", "page", "2"}, nil, page{2, 5, 5, 1}},
		{[]string{"page_size", "1", "page", "5"}, order[4:5], page{5, 1, 5, 5}},
		{[]string{"page_size", "60"}, order, page{1, 60, 5, 1}},
		// The total is that of the filtered set.
		{[]string{"make", "Honda", "page_size", "1", "page", "2"}, numbers(s.civic), page{2, 1, 2, 2}},
		{[]string{"make", "Lada", "page_size", "1"}, nil, page{1, 1, 0, 0}},
	}
	for _, tc := range tests {
		response := s.search(t, tc.query...)
		if got := lotNumbers(t, response); !slices.Equal(got, tc.want) {
			t.Errorf("%v: lots %v, want %v", tc.query, got, tc.want)
		}
		if got := read(response); got != tc.page {
			t.Errorf("%v: page %+v, want %+v", tc.query, got, tc.page)
		}
	}

	for _, tc := range []struct{ name, value, field string }{
		{"page", "0", "page"},
		{"page", "-1", "page"},
		{"page", "two", "page"},
		{"page_size", "0", "page_size"},
		{"page_size", "61", "page_size"},
		{"page_size", "1.5", "page_size"},
	} {
		requireInvalid(t, s.GET(t, "/v1/auctions"+query(tc.name, tc.value)), tc.field)
	}
}

func TestCatalogueRefusesInvalidParameters(t *testing.T) {
	t.Parallel()
	s := newStock(t)
	long := func(n int) string { return strings.Repeat("x", n) }
	many := func(n int) string {
		values := make([]string, n)
		for i := range values {
			values[i] = fmt.Sprintf("v%d", i)
		}
		return strings.Join(values, ",")
	}

	tests := []struct {
		param, value string
		// field is the entry of errors[] that must be present.
		field string
	}{
		{"view", "sold", "view"},
		{"view", "LIVE", "view"},
		{"q", long(81), "q"},
		{"make", many(21), "make"},
		{"make", long(41), "make.0"},
		{"make", "Honda," + long(41), "make.1"},
		{"model", many(21), "model"},
		{"model", long(61), "model.0"},
		{"city", many(21), "city"},
		{"city", long(61), "city.0"},
		{"year_min", "1899", "year_min"},
		{"year_min", "2101", "year_min"},
		{"year_min", "twenty", "year_min"},
		{"year_min", "2020.5", "year_min"},
		{"year_max", "1899", "year_max"},
		{"year_max", "99999999999999999999", "year_max"},
		{"price_min", "-1", "price_min"},
		{"price_min", "1e6", "price_min"},
		{"price_min", "8,475,000", "price_min"},
		{"price_min", "8475000.123", "price_min"},
		{"price_min", "1234567890123456", "price_min"},
		{"price_max", "PKR 5000000", "price_max"},
		{"price_max", ".50", "price_max"},
		{"mileage_max", "-1", "mileage_max"},
		{"mileage_max", "2000001", "mileage_max"},
		{"mileage_max", "far", "mileage_max"},
		{"transmission", "cvt", "transmission"},
		{"transmission", "manual,automatic", "transmission"},
		{"fuel_type", "petrol,coal", "fuel_type.1"},
		{"fuel_type", "petrol,diesel,hybrid,plug_in_hybrid,electric,cng,lpg,other,petrol", "fuel_type"},
		{"body_type", "limousine", "body_type.0"},
		{"body_type", "sedan,hatchback,suv,crossover,pickup,coupe,convertible,wagon,van,other,sedan", "body_type"},
		{"reserve", "9000000", "reserve"},
		{"reserve", "met", "reserve"},
		{"outcome", "cancelled", "outcome"},
		{"sort", "cheapest", "sort"},
		{"sort", "price", "sort"},
	}
	for _, tc := range tests {
		requireInvalid(t, s.GET(t, "/v1/auctions"+query(tc.param, tc.value)), tc.field)
	}

	// The boundaries themselves are accepted.
	for _, pairs := range [][]string{
		{"q", long(80)},
		{"make", many(20)},
		{"make", long(40)},
		{"model", long(60)},
		{"city", long(60)},
		{"year_min", "1900", "year_max", "2100"},
		{"mileage_max", "0"},
		{"mileage_max", "2000000"},
		{"price_min", "0", "price_max", "999999999999999.99"},
		{"fuel_type", "petrol,diesel,hybrid,plug_in_hybrid,electric,cng,lpg,other"},
		{"body_type", "sedan,hatchback,suv,crossover,pickup,coupe,convertible,wagon,van,other"},
	} {
		s.search(t, pairs...)
	}

	// A range the wrong way round names its upper end.
	requireInvalid(t, s.GET(t, "/v1/auctions"+query("year_min", "2022", "year_max", "2021")), "year_max")
	requireInvalid(t, s.GET(t, "/v1/auctions"+query("price_min", "5000000", "price_max", "4999999.99")), "price_max")

	// An invalid outcome is refused in every view, although only the results view
	// applies it.
	requireInvalid(t, s.GET(t, "/v1/auctions"+query("view", "live", "outcome", "maybe")), "outcome")

	// Every problem is reported at once.
	all := s.GET(t, "/v1/auctions"+query("view", "everything", "year_min", "12", "price_max", "lots", "sort", "random", "page", "0"))
	for _, field := range []string{"view", "year_min", "price_max", "sort", "page"} {
		requireInvalid(t, all, field)
	}
}

// The response echoes the filters as the server understood them, so that a page
// can show its active filters and a link can be shared as it was applied.
func TestCatalogueEchoesNormalisedFilters(t *testing.T) {
	t.Parallel()
	s := newStock(t)

	applied := func(pairs ...string) map[string]any {
		return object(t, s.search(t, pairs...))["applied_filters"].(map[string]any)
	}
	texts := func(value any) string {
		var out []string
		for _, item := range value.([]any) {
			out = append(out, fmt.Sprint(item))
		}
		return strings.Join(out, "|")
	}

	none := applied()
	if none["view"] != "live" || none["q"] != nil || texts(none["make"]) != "" || texts(none["model"]) != "" ||
		texts(none["city"]) != "" || texts(none["fuel_type"]) != "" || texts(none["body_type"]) != "" ||
		none["year_min"] != nil || none["year_max"] != nil || none["price_min"] != nil || none["price_max"] != nil ||
		none["mileage_max"] != nil || none["transmission"] != nil || none["reserve"] != nil || none["outcome"] != nil {
		t.Errorf("without parameters the applied filters are %v, want the live view and nothing else", none)
	}

	// The shareable form: comma separated lists, in the query string.
	shared := applied("view", "upcoming", "q", "  civic   oriel ", "make", " Honda ,honda,Toyota", "model", "Civic",
		"year_min", "2015", "year_max", "2020", "price_min", "5000000", "price_max", "9000000.5",
		"city", "Peshawar,Lahore", "mileage_max", "100000", "transmission", "automatic",
		"fuel_type", "petrol,petrol,hybrid", "body_type", "sedan", "reserve", "reserve_not_met", "outcome", "sold")
	want := map[string]string{
		"view": "upcoming", "q": "civic oriel", "make": "Honda|Toyota", "model": "Civic", "city": "Peshawar|Lahore",
		"fuel_type": "petrol|hybrid", "body_type": "sedan", "transmission": "automatic", "reserve": "reserve_not_met",
	}
	for field, value := range want {
		got := fmt.Sprint(shared[field])
		if list, ok := shared[field].([]any); ok {
			got = texts(list)
		}
		if got != value {
			t.Errorf("applied %s = %q, want %q", field, got, value)
		}
	}
	if number(t, shared["year_min"]) != 2015 || number(t, shared["year_max"]) != 2020 || number(t, shared["mileage_max"]) != 100000 {
		t.Errorf("applied numbers = %v, %v, %v", shared["year_min"], shared["year_max"], shared["mileage_max"])
	}
	for field, amount := range map[string]string{"price_min": "5000000.00", "price_max": "9000000.50"} {
		money, _ := shared[field].(map[string]any)
		if money["amount"] != amount || money["currency"] != "PKR" {
			t.Errorf("applied %s = %v, want %s PKR", field, shared[field], amount)
		}
	}
	// The outcome belongs to the results view alone.
	if shared["outcome"] != nil {
		t.Errorf("the upcoming view echoes outcome %v, want null", shared["outcome"])
	}
	if got := applied("view", "results", "outcome", "unsold")["outcome"]; got != "unsold" {
		t.Errorf("the results view echoes outcome %v, want unsold", got)
	}
	// The applied filters are the ones the search ran with.
	if got := lotNumbers(t, s.search(t, "view", "upcoming", "make", " Honda ,honda,Toyota", "q", "  civic   oriel ")); !slices.Equal(got, numbers(s.oriel)) {
		t.Errorf("the normalised search found %v, want the Oriel", got)
	}
}

func TestCatalogueReportsWatchingForTheSessionOnly(t *testing.T) {
	t.Parallel()
	s := newStock(t)
	watcher, other := s.SignIn(t, s.VerifiedUser(t)), s.SignIn(t, s.VerifiedUser(t))
	watcher.PUT(t, "/v1/me/watchlist/"+s.fortuner.Auction.ID.String(), nil).RequireStatus(t, http.StatusOK)

	watching := func(client *testkit.Client, path string) map[int]any {
		out := map[int]any{}
		for _, card := range items(t, client.GET(t, path).RequireStatus(t, http.StatusOK)) {
			out[number(t, card["lot_number"])] = card["watching"]
		}
		return out
	}
	for lotNumber, flag := range watching(s.Client, "/v1/auctions") {
		if flag != nil {
			t.Errorf("a visitor is told watching = %v for lot %d, want null", flag, lotNumber)
		}
	}
	for lotNumber, flag := range watching(watcher, "/v1/auctions") {
		if want := lotNumber == s.fortuner.Auction.LotNumber; flag != want {
			t.Errorf("the watcher is told watching = %v for lot %d, want %v", flag, lotNumber, want)
		}
	}
	for lotNumber, flag := range watching(other, "/v1/auctions") {
		if flag != false {
			t.Errorf("another account is told watching = %v for lot %d, want false", flag, lotNumber)
		}
	}
}

func TestFacets(t *testing.T) {
	t.Parallel()
	s := newStock(t)

	// counts renders a facet list as "value=count value=count".
	counts := func(value any) string {
		var out []string
		for _, entry := range objects(t, value) {
			out = append(out, fmt.Sprintf("%v=%d", entry["value"], number(t, entry["count"])))
		}
		return strings.Join(out, " ")
	}
	makes := func(value any) string {
		var out []string
		for _, entry := range objects(t, value) {
			out = append(out, fmt.Sprintf("%v=%d(%s)", entry["value"], number(t, entry["count"]), counts(entry["models"])))
		}
		return strings.Join(out, " ")
	}
	span := func(value any) string {
		r, ok := value.(map[string]any)
		if !ok {
			return "null"
		}
		if money, ok := r["min"].(map[string]any); ok {
			return fmt.Sprintf("%v..%v %v", money["amount"], r["max"].(map[string]any)["amount"], money["currency"])
		}
		return fmt.Sprintf("%d..%d", number(t, r["min"]), number(t, r["max"]))
	}

	tests := []struct {
		view string
		want map[string]string
	}{
		{"", map[string]string{ // the default view is the live one
			"view": "live", "total": "5",
			"makes":            "Honda=2(City=1 Civic=1) Suzuki=1(Alto=1) Toyota=2(Corolla=1 Fortuner=1)",
			"cities":           "Islamabad=1 Karachi=2 Lahore=2",
			"body_types":       "sedan=3 hatchback=1 suv=1",
			"fuel_types":       "petrol=3 diesel=1 hybrid=1",
			"transmissions":    "automatic=4 manual=1",
			"reserve_statuses": "no_reserve=3 reserve_met=1 reserve_not_met=1",
			"year":             "2019..2023", "mileage": "12000..85000", "price": "2000000.00..13000000.00 PKR",
		}},
		{"upcoming", map[string]string{
			"view": "upcoming", "total": "2",
			"makes":            "Honda=1(Civic=1) KIA=1(Sportage=1)",
			"cities":           "Lahore=1 Peshawar=1",
			"body_types":       "sedan=1 suv=1",
			"fuel_types":       "petrol=2",
			"transmissions":    "automatic=2",
			"reserve_statuses": "no_reserve=1 reserve_not_met=1",
			"year":             "2018..2022", "mileage": "30000..98000", "price": "5500000.00..7000000.00 PKR",
		}},
		{"results", map[string]string{
			"view": "results", "total": "4",
			"makes":            "Honda=1(Civic=1) Suzuki=1(Cultus=1) Toyota=2(Corolla=1 Yaris=1)",
			"cities":           "Faisalabad=1 Karachi=1 Lahore=1 Multan=1",
			"body_types":       "sedan=3 hatchback=1",
			"fuel_types":       "petrol=4",
			"transmissions":    "automatic=2 manual=2",
			"reserve_statuses": "no_reserve=2 reserve_met=1 reserve_not_met=1",
			// The lots without a price do not widen the range.
			"year": "2016..2021", "mileage": "40000..140000", "price": "2510000.00..9200000.00 PKR",
		}},
	}
	for _, tc := range tests {
		path := "/v1/auctions/facets"
		if tc.view != "" {
			path += query("view", tc.view)
		}
		response := s.GET(t, path).RequireStatus(t, http.StatusOK)
		requireNoStore(t, path, response)
		facets := object(t, response)
		got := map[string]string{
			"view": fmt.Sprint(facets["view"]), "total": fmt.Sprint(facets["total"]),
			"makes": makes(facets["makes"]), "cities": counts(facets["cities"]),
			"body_types": counts(facets["body_types"]), "fuel_types": counts(facets["fuel_types"]),
			"transmissions": counts(facets["transmissions"]), "reserve_statuses": counts(facets["reserve_statuses"]),
			"year": span(facets["year"]), "mileage": span(facets["mileage"]), "price": span(facets["price"]),
		}
		for field, want := range tc.want {
			if got[field] != want {
				t.Errorf("facets of %q: %s = %q, want %q", tc.view, field, got[field], want)
			}
		}
	}

	// Facets describe the whole view: a filter in the query changes nothing.
	plain := s.GET(t, "/v1/auctions/facets").Body
	filtered := s.GET(t, "/v1/auctions/facets"+query("make", "Honda", "price_max", "1")).Body
	if string(plain) != string(filtered) {
		t.Errorf("facets changed with a filter in the query:\n%s\n%s", plain, filtered)
	}
	// Every value a facet offers finds exactly the number of lots it promises.
	for _, entry := range objects(t, object(t, s.GET(t, "/v1/auctions/facets"))["reserve_statuses"]) {
		found := total(t, s.search(t, "reserve", fmt.Sprint(entry["value"])))
		if found != number(t, entry["count"]) {
			t.Errorf("the reserve facet promises %v lots for %v, the filter finds %d", entry["count"], entry["value"], found)
		}
	}
	for _, entry := range objects(t, object(t, s.GET(t, "/v1/auctions/facets"))["transmissions"]) {
		found := total(t, s.search(t, "transmission", fmt.Sprint(entry["value"])))
		if found != number(t, entry["count"]) {
			t.Errorf("the transmission facet promises %v lots for %v, the filter finds %d", entry["count"], entry["value"], found)
		}
	}

	requireInvalid(t, s.GET(t, "/v1/auctions/facets"+query("view", "drafts")), "view")
}

func TestFacetsOfAnEmptyCatalogue(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	// A draft and nothing else: the public catalogue is empty.
	w.lot(t, w.VerifiedSeller(t), spec{Draft: true})

	for _, view := range []string{"live", "upcoming", "results"} {
		facets := object(t, w.GET(t, "/v1/auctions/facets"+query("view", view)).RequireStatus(t, http.StatusOK))
		if number(t, facets["total"]) != 0 || facets["year"] != nil || facets["price"] != nil || facets["mileage"] != nil {
			t.Errorf("%s view of an empty catalogue: %v", view, facets)
		}
		for _, list := range []string{"makes", "cities", "body_types", "fuel_types", "transmissions", "reserve_statuses"} {
			if values, ok := facets[list].([]any); !ok || len(values) != 0 {
				t.Errorf("%s view of an empty catalogue: %s = %v, want []", view, list, facets[list])
			}
		}
		results := w.GET(t, "/v1/auctions"+query("view", view)).RequireStatus(t, http.StatusOK)
		if len(items(t, results)) != 0 || total(t, results) != 0 {
			t.Errorf("%s view of an empty catalogue lists %s", view, results.Body)
		}
	}
}

// Makes that differ only in case are one value, for the facet as for the filter.
func TestFacetsFoldCase(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	w.lot(t, seller, spec{Make: "Honda", Model: "Civic", Trim: "RS", Year: 2022, City: "Lahore"})
	w.lot(t, seller, spec{Make: "Honda", Model: "Civic", Trim: "Oriel", Year: 2021, City: "Lahore"})
	w.lot(t, seller, spec{Make: "HONDA", Model: "civic", Trim: "VTi", Year: 2019, City: "lahore"})

	facets := object(t, w.GET(t, "/v1/auctions/facets").RequireStatus(t, http.StatusOK))
	makes := objects(t, facets["makes"])
	if len(makes) != 1 || makes[0]["value"] != "Honda" || number(t, makes[0]["count"]) != 3 {
		t.Fatalf("makes = %v, want Honda with three lots", facets["makes"])
	}
	models := objects(t, makes[0]["models"])
	if len(models) != 1 || models[0]["value"] != "Civic" || number(t, models[0]["count"]) != 3 {
		t.Errorf("models = %v, want Civic with three lots", makes[0]["models"])
	}
	cities := objects(t, facets["cities"])
	if len(cities) != 1 || cities[0]["value"] != "Lahore" || number(t, cities[0]["count"]) != 3 {
		t.Errorf("cities = %v, want Lahore with three lots", facets["cities"])
	}
	if got := total(t, w.GET(t, "/v1/auctions"+query("make", "honda", "model", "CIVIC", "city", "LAHORE"))); got != 3 {
		t.Errorf("the filter finds %d of the three lots", got)
	}
}
