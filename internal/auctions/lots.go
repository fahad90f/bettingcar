package auctions

import (
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/auctions/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
)

// getLot serves GET /v1/lots/{lot_number}: the whole lot page, built by lotview.
// A draft answers 404 like a number no lot has; a cancelled lot stays readable.
func (m *Module) getLot(w http.ResponseWriter, r *http.Request) error {
	number, err := httpx.PathInt[int32](r, "lot_number")
	if err != nil {
		return err
	}
	if number < 1 {
		return apperr.Validation(apperr.Field("lot_number", "out_of_range", "Must be 1 or more."))
	}
	detail, err := m.lots.DetailByLotNumber(r.Context(), m.deps.Pool, int(number))
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, detail)
}

// sitemapLot is the contract's SitemapLot.
type sitemapLot struct {
	LotNumber    int32     `json:"lot_number"`
	Path         string    `json:"path"`
	Phase        string    `json:"phase"`
	LastModified time.Time `json:"last_modified"`
}

const (
	defaultSitemapPageSize = 1000
	maxSitemapPageSize     = 5000
)

// listSitemapLots serves GET /v1/sitemap/lots: the address of every published lot
// that is not cancelled. It carries no price, so it may be cached.
func (m *Module) listSitemapLots(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r, defaultSitemapPageSize, maxSitemapPageSize)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := m.queries()
	rows, err := q.ListSitemapLots(ctx, store.ListSitemapLotsParams{PageLimit: page.Limit(), PageOffset: page.Offset()})
	if err != nil {
		return fmt.Errorf("auctions: listing the sitemap: %w", err)
	}
	total, err := q.CountSitemapLots(ctx)
	if err != nil {
		return fmt.Errorf("auctions: counting the sitemap: %w", err)
	}
	items := make([]sitemapLot, 0, len(rows))
	for _, row := range rows {
		items = append(items, sitemapLot{
			LotNumber:    row.LotNumber,
			Path:         lotview.CanonicalPath(int(row.LotNumber), row.Slug),
			Phase:        row.Phase,
			LastModified: row.LastModified.UTC(),
		})
	}
	cacheable(w)
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// photoCredit is the contract's PhotoCredit.
type photoCredit struct {
	Lot            lotview.LotRef      `json:"lot"`
	Credit         lotview.MediaCredit `json:"credit"`
	ImageCount     int64               `json:"image_count"`
	IsIllustrative bool                `json:"is_illustrative"`
}

// listPhotoCredits serves GET /v1/photo-credits: who made the published images of
// each lot, and under which licence.
func (m *Module) listPhotoCredits(w http.ResponseWriter, r *http.Request) error {
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := m.queries()
	rows, err := q.ListPhotoCredits(ctx, store.ListPhotoCreditsParams{PageLimit: page.Limit(), PageOffset: page.Offset()})
	if err != nil {
		return fmt.Errorf("auctions: listing the photo credits: %w", err)
	}
	total, err := q.CountPhotoCredits(ctx)
	if err != nil {
		return fmt.Errorf("auctions: counting the photo credits: %w", err)
	}

	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.AuctionID)
	}
	refs, err := m.lotRefs(r, ids)
	if err != nil {
		return err
	}
	items := make([]photoCredit, 0, len(rows))
	for _, row := range rows {
		ref, known := refs[row.AuctionID]
		// The attribution is lotview's to build, as it is on the image itself.
		credit := lotview.CreditFrom(&row.CreditAuthor, &row.CreditLicense, &row.CreditSourceURL)
		if !known || credit == nil {
			continue
		}
		items = append(items, photoCredit{
			Lot: ref, Credit: *credit, ImageCount: row.ImageCount, IsIllustrative: row.IsIllustrative,
		})
	}
	cacheable(w)
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// lotRefs reads what names the given lots, by auction id. Lots that are not
// public are absent from the result.
func (m *Module) lotRefs(r *http.Request, ids []uuid.UUID) (map[uuid.UUID]lotview.LotRef, error) {
	unique := make([]uuid.UUID, 0, len(ids))
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	refs, err := m.lots.Refs(r.Context(), m.deps.Pool, unique)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]lotview.LotRef, len(refs))
	for _, ref := range refs {
		byID[ref.AuctionID] = ref
	}
	return byID, nil
}
