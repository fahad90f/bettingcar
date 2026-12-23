package vehicles

import (
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/vehicles/store"
)

// ownListing reads one of the caller's listings. Ownership is in the query: a
// listing of another account, a team member's seller included, is not found.
func ownListing(r *http.Request, q pg.DBTX, who caller) (store.Listing, error) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return store.Listing{}, err
	}
	listing, err := store.New(q).GetSellerListing(r.Context(), store.GetSellerListingParams{ID: id, SellerUserID: who.UserID})
	if errors.Is(err, errNoRows) {
		return store.Listing{}, notFound("listing")
	}
	if err != nil {
		return store.Listing{}, fmt.Errorf("vehicles: reading listing %s: %w", id, err)
	}
	return listing, nil
}

func (m *Module) getSellerListing(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	listing, err := ownListing(r, m.deps.Pool, who)
	if err != nil {
		return err
	}
	doc, err := m.sellerListingOf(r.Context(), m.deps.Pool, listing)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, doc)
}

func (m *Module) listSellerListings(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}
	statuses := httpx.QueryCSV(r, "status")
	if len(statuses) > len(listingStatuses) {
		return apperr.Validation(apperr.Field("status", "too_many", "Names more statuses than there are."))
	}
	for _, status := range statuses {
		if !slices.Contains(listingStatuses, status) {
			return apperr.Validation(apperr.Field("status", "invalid_value", "Is not a listing status: "+status+"."))
		}
	}
	if statuses == nil {
		statuses = []string{}
	}

	ctx, queries := r.Context(), store.New(m.deps.Pool)
	total, err := queries.CountSellerListings(ctx, store.CountSellerListingsParams{SellerUserID: who.UserID, Statuses: statuses})
	if err != nil {
		return fmt.Errorf("vehicles: counting listings: %w", err)
	}
	listings, err := queries.ListSellerListings(ctx, store.ListSellerListingsParams{
		SellerUserID: who.UserID, Statuses: statuses, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("vehicles: listing listings: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(listings))
	for _, listing := range listings {
		ids = append(ids, listing.ID)
	}
	all, err := m.loadRelated(ctx, m.deps.Pool, ids)
	if err != nil {
		return err
	}
	auctions, err := m.auctionSummaries(ctx, m.deps.Pool, all)
	if err != nil {
		return err
	}
	summaries := make([]sellerListingSummary, 0, len(listings))
	for _, listing := range listings {
		rel := all[listing.ID]
		summary := sellerListingSummary{
			ID: listing.ID, Status: listing.Status, Revision: listing.Revision,
			Title:              titleOf(listing),
			Cover:              m.coverOf(ctx, rel),
			Complete:           m.assess(listing, rel).completeness.Complete,
			OpenChangeRequests: openChangeRequests(listing.Status, rel),
			Auction:            auctions[listing.ID],
			CreatedAt:          listing.CreatedAt, UpdatedAt: listing.UpdatedAt,
		}
		if rel.settlement != nil {
			summary.SettlementID = &rel.settlement.SettlementID
		}
		summaries = append(summaries, summary)
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(summaries, page.Info(total)))
}

// slotMedia is the contract's ListingSlotMedia.
type slotMedia struct {
	Slot   photoSlot    `json:"slot"`
	Assets []ownerAsset `json:"assets"`
}

// photoSlot is the contract's PhotoSlot.
type photoSlot struct {
	Code     string `json:"code"`
	Label    string `json:"label"`
	Category string `json:"category"`
	Required bool   `json:"required"`
	Guidance string `json:"guidance"`
}

// listingMedia is the contract's SellerListingMedia.
type listingMedia struct {
	Slots       []slotMedia  `json:"slots"`
	OtherPhotos []ownerAsset `json:"other_photos"`
	Documents   []ownerAsset `json:"documents"`
}

func (m *Module) getListingMedia(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	listing, err := ownListing(r, m.deps.Pool, who)
	if err != nil {
		return err
	}
	all, err := m.loadRelated(r.Context(), m.deps.Pool, []uuid.UUID{listing.ID})
	if err != nil {
		return err
	}
	frozen := listing.FrozenAt != nil
	out := listingMedia{Slots: []slotMedia{}, OtherPhotos: []ownerAsset{}, Documents: []ownerAsset{}}
	bySlot := map[string]int{}
	for _, slot := range m.deps.Market.PhotoSlots {
		bySlot[slot.Code] = len(out.Slots)
		out.Slots = append(out.Slots, slotMedia{
			Slot:   photoSlot{Code: slot.Code, Label: slot.Label, Category: slot.Category, Required: slot.Required, Guidance: slot.Guidance},
			Assets: []ownerAsset{},
		})
	}
	// Assets arrive in gallery order: guided slots in capture order, then by
	// category and position.
	for _, row := range all[listing.ID].assets {
		asset := row.MediaAsset
		if asset.Status == assetRemoved {
			continue
		}
		view := m.ownerAssetOf(r.Context(), asset, frozen)
		position, guided := 0, false
		if asset.Slot != nil && asset.Purpose == purposeListingPhoto {
			position, guided = bySlot[*asset.Slot]
		}
		switch {
		case asset.Visibility != visibilityPublic:
			out.Documents = append(out.Documents, view)
		case guided:
			out.Slots[position].Assets = append(out.Slots[position].Assets, view)
		default:
			out.OtherPhotos = append(out.OtherPhotos, view)
		}
	}
	return httpx.JSON(w, http.StatusOK, out)
}
