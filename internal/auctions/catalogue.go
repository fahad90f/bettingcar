package auctions

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/auctions/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// catalogueResults is the contract's CatalogueResults.
type catalogueResults struct {
	Items          []lotview.LotCard `json:"items"`
	Page           httpx.PageInfo    `json:"page"`
	AppliedFilters filtersView       `json:"applied_filters"`
	Sort           string            `json:"sort"`
	AvailableSorts []string          `json:"available_sorts"`
	ServerTime     time.Time         `json:"server_time"`
}

// listAuctions serves GET /v1/auctions: one page of one catalogue view.
func (m *Module) listAuctions(w http.ResponseWriter, r *http.Request) error {
	in, problems := filterInputFromQuery(r)
	f, invalid := normaliseFilters(in, m.currency(), "")
	problems = append(problems, invalid...)
	sort, invalid := parseSort(r, f.View)
	problems = append(problems, invalid...)
	page, err := pageOf(r)
	if err != nil {
		problems = append(problems, fieldErrors(err)...)
	}
	if len(problems) > 0 {
		return apperr.Validation(problems...)
	}

	ctx := r.Context()
	params := f.searchParams()
	params.Sort = sort
	params.PageLimit, params.PageOffset = page.Limit(), page.Offset()
	ids, total, err := search(ctx, m.deps.Pool, params)
	if err != nil {
		return err
	}
	cards, err := m.lots.Cards(ctx, m.deps.Pool, ids, lotview.CardOptions{WatcherID: watcher(r)})
	if err != nil {
		return err
	}
	now, err := pg.ClockNow(ctx, m.deps.Pool)
	if err != nil {
		return fmt.Errorf("auctions: reading the clock: %w", err)
	}
	return httpx.JSON(w, http.StatusOK, catalogueResults{
		Items:          cards,
		Page:           page.Info(total),
		AppliedFilters: f.view(),
		Sort:           sort,
		AvailableSorts: viewSorts[f.View],
		ServerTime:     now.UTC(),
	})
}

// search runs SearchCatalogue and returns the ids of the page it asks for, in
// order, and the number of matches in all.
func search(ctx context.Context, q pg.DBTX, params store.SearchCatalogueParams) ([]uuid.UUID, int64, error) {
	rows, err := store.New(q).SearchCatalogue(ctx, params)
	if err != nil {
		return nil, 0, fmt.Errorf("auctions: searching the catalogue: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	var total int64
	for _, row := range rows {
		total = row.Total
		// A page past the end is one row that carries the total and no lot.
		if row.HasLot {
			ids = append(ids, row.AuctionID)
		}
	}
	return ids, total, nil
}

// The contract's CatalogueFacets.
type (
	catalogueFacets struct {
		View            string       `json:"view"`
		Total           int64        `json:"total"`
		Makes           []makeFacet  `json:"makes"`
		Cities          []facetCount `json:"cities"`
		BodyTypes       []facetCount `json:"body_types"`
		FuelTypes       []facetCount `json:"fuel_types"`
		Transmissions   []facetCount `json:"transmissions"`
		ReserveStatuses []facetCount `json:"reserve_statuses"`
		Year            *intRange    `json:"year"`
		Price           *moneyRange  `json:"price"`
		Mileage         *intRange    `json:"mileage"`
	}
	makeFacet struct {
		Value  string       `json:"value"`
		Count  int64        `json:"count"`
		Models []facetCount `json:"models"`
	}
	facetCount struct {
		Value string `json:"value"`
		Count int64  `json:"count"`
	}
	intRange struct {
		Min int32 `json:"min"`
		Max int32 `json:"max"`
	}
	moneyRange struct {
		Min money.Amount `json:"min"`
		Max money.Amount `json:"max"`
	}
)

// getAuctionFacets serves GET /v1/auctions/facets: the values each filter can take
// in one view, counted over the whole view.
func (m *Module) getAuctionFacets(w http.ResponseWriter, r *http.Request) error {
	view := viewLive
	if raw := httpx.QueryString(r, "view"); raw != "" {
		v := validator{}
		if view = v.enum("view", raw, views); len(v.problems) > 0 {
			return apperr.Validation(v.problems...)
		}
	}
	facets, err := m.facets(r.Context(), view)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, facets)
}

func (m *Module) facets(ctx context.Context, view string) (catalogueFacets, error) {
	phases := viewPhases[view]
	q := m.queries()
	fail := func(err error) (catalogueFacets, error) {
		return catalogueFacets{}, fmt.Errorf("auctions: reading the facets of the %s view: %w", view, err)
	}

	summary, err := q.FacetSummary(ctx, store.FacetSummaryParams{Currency: m.currency(), Phases: phases})
	if err != nil {
		return fail(err)
	}
	facets := catalogueFacets{View: view, Total: summary.Total, Makes: []makeFacet{}}
	if summary.WithYear > 0 {
		facets.Year = &intRange{Min: summary.YearMin, Max: summary.YearMax}
	}
	if summary.WithMileage > 0 {
		facets.Mileage = &intRange{Min: summary.MileageMin, Max: summary.MileageMax}
	}
	if summary.WithPrice > 0 {
		facets.Price = &moneyRange{
			Min: money.FromMinor(summary.PriceMinMinor, m.currency()),
			Max: money.FromMinor(summary.PriceMaxMinor, m.currency()),
		}
	}

	models, err := q.FacetMakeModels(ctx, phases)
	if err != nil {
		return fail(err)
	}
	for _, row := range models {
		// The rows arrive by make and then by model, without regard to case.
		last := len(facets.Makes) - 1
		if last < 0 || !strings.EqualFold(facets.Makes[last].Value, row.Make) {
			facets.Makes = append(facets.Makes, makeFacet{Value: row.Make})
			last++
		}
		facets.Makes[last].Count += row.Lots
		facets.Makes[last].Models = append(facets.Makes[last].Models, facetCount{Value: row.Model, Count: row.Lots})
	}

	cities, err := q.FacetCities(ctx, phases)
	if err != nil {
		return fail(err)
	}
	facets.Cities = make([]facetCount, 0, len(cities))
	for _, row := range cities {
		facets.Cities = append(facets.Cities, facetCount{Value: row.City, Count: row.Lots})
	}

	bodies, err := q.FacetBodyTypes(ctx, phases)
	if err != nil {
		return fail(err)
	}
	facets.BodyTypes = make([]facetCount, 0, len(bodies))
	for _, row := range bodies {
		facets.BodyTypes = append(facets.BodyTypes, facetCount{Value: row.Value, Count: row.Lots})
	}

	fuels, err := q.FacetFuelTypes(ctx, phases)
	if err != nil {
		return fail(err)
	}
	facets.FuelTypes = make([]facetCount, 0, len(fuels))
	for _, row := range fuels {
		facets.FuelTypes = append(facets.FuelTypes, facetCount{Value: row.Value, Count: row.Lots})
	}

	gearboxes, err := q.FacetTransmissions(ctx, phases)
	if err != nil {
		return fail(err)
	}
	facets.Transmissions = make([]facetCount, 0, len(gearboxes))
	for _, row := range gearboxes {
		facets.Transmissions = append(facets.Transmissions, facetCount{Value: row.Value, Count: row.Lots})
	}

	reserves, err := q.FacetReserveStatuses(ctx, phases)
	if err != nil {
		return fail(err)
	}
	facets.ReserveStatuses = make([]facetCount, 0, len(reserves))
	for _, row := range reserves {
		facets.ReserveStatuses = append(facets.ReserveStatuses, facetCount{Value: row.Value, Count: row.Lots})
	}
	return facets, nil
}
