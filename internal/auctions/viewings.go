package auctions

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/auctions/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// Statuses of a viewing request.
const (
	viewingRequested = "requested"
	viewingConfirmed = "confirmed"
	viewingDeclined  = "declined"
	viewingCancelled = "cancelled"
)

// Bounds of the texts of a viewing request.
const (
	minWindowLength = 3
	maxWindowLength = 200
	maxViewingNote  = 1000
)

// A viewing request is arranged between the two people concerned: each reads what
// the other wrote, and this domain adds nothing about either of them. The buyer
// sees the lot and the seller's reply; the seller sees the request under the
// requester's alias. No name, email address or phone number of an account is in
// any of these shapes, nor in the notifications that announce them.
type (
	// viewingRequest is the contract's ViewingRequest: the caller's own request.
	viewingRequest struct {
		ID              uuid.UUID      `json:"id"`
		Lot             lotview.LotRef `json:"lot"`
		PreferredWindow string         `json:"preferred_window"`
		Message         *string        `json:"message"`
		Status          string         `json:"status"`
		ResponseNote    *string        `json:"response_note"`
		RespondedAt     *time.Time     `json:"responded_at"`
		CreatedAt       time.Time      `json:"created_at"`
	}
	// sellerViewingRequest is the contract's SellerViewingRequest.
	sellerViewingRequest struct {
		ID              uuid.UUID      `json:"id"`
		Lot             lotview.LotRef `json:"lot"`
		RequestedBy     string         `json:"requested_by"`
		PreferredWindow string         `json:"preferred_window"`
		Message         *string        `json:"message"`
		Status          string         `json:"status"`
		ResponseNote    *string        `json:"response_note"`
		RespondedAt     *time.Time     `json:"responded_at"`
		CreatedAt       time.Time      `json:"created_at"`
	}
)

func viewingRequestOf(row store.ListMyViewingRequestsRow, lot lotview.LotRef) viewingRequest {
	return viewingRequest{
		ID: row.ID, Lot: lot, PreferredWindow: row.PreferredWindow, Message: row.Message, Status: row.Status,
		ResponseNote: row.ResponseNote, RespondedAt: utc(row.RespondedAt), CreatedAt: row.CreatedAt.UTC(),
	}
}

func sellerViewingRequestOf(row store.GetSellerViewingRequestRow, lot lotview.LotRef) sellerViewingRequest {
	return sellerViewingRequest{
		ID: row.ID, Lot: lot, RequestedBy: publicAlias(row.RequesterAliasNo, row.RequesterIsBidder),
		PreferredWindow: row.PreferredWindow, Message: row.Message, Status: row.Status,
		ResponseNote: row.ResponseNote, RespondedAt: utc(row.RespondedAt), CreatedAt: row.CreatedAt.UTC(),
	}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	at := t.UTC()
	return &at
}

// viewingRequestInput is the contract's ViewingRequestInput.
type viewingRequestInput struct {
	PreferredWindow *string `json:"preferred_window"`
	Message         *string `json:"message"`
}

// createViewingRequest serves POST /v1/auctions/{auction_id}/viewing-requests. It
// is a request, not a booking: it stays "requested" until the seller answers.
func (m *Module) createViewingRequest(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	var in viewingRequestInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	if in.PreferredWindow == nil {
		return apperr.Validation(apperr.Field("preferred_window", "required", "Is required."))
	}
	window, err := privateText("preferred_window", *in.PreferredWindow, minWindowLength, maxWindowLength)
	if err != nil {
		return err
	}
	var message *string
	if in.Message != nil {
		text, err := privateText("message", *in.Message, 0, maxViewingNote)
		if err != nil {
			return err
		}
		if text != "" {
			message = &text
		}
	}

	ctx := r.Context()
	var (
		created store.InsertViewingRequestRow
		ref     lotview.LotRef
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		lot, err := participantLot(ctx, q, auctionID, p.UserID)
		if err != nil {
			return err
		}
		if !lot.ViewingAvailable || !open(lot.Phase) {
			return errViewingNotAvailable
		}
		created, err = q.InsertViewingRequest(ctx, store.InsertViewingRequestParams{
			AuctionID: auctionID, UserID: p.UserID, PreferredWindow: window, Message: message,
		})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			// The index of open requests refused a second one.
			return errViewingRequestExists
		case err != nil:
			return fmt.Errorf("auctions: storing a viewing request for auction %s: %w", auctionID, err)
		}
		if ref, err = m.lots.Ref(ctx, tx, auctionID); err != nil {
			return err
		}
		seller, err := q.GetLotSeller(ctx, auctionID)
		if err != nil {
			return fmt.Errorf("auctions: reading the seller of auction %s: %w", auctionID, err)
		}
		// The seller is told that a request waits, not who sent it or what it says.
		return notify.Enqueue(ctx, tx, notify.Notice{
			UserID:    seller.SellerUserID,
			Type:      notify.ViewingRequestReceived,
			DedupeKey: created.ID.String(),
			Link:      "/selling/listings/" + seller.ListingID.String(),
			Data: map[string]any{
				"auction_id":         auctionID.String(),
				"viewing_request_id": created.ID.String(),
				"lot_title":          ref.Title,
			},
		})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, viewingRequestOf(store.ListMyViewingRequestsRow(created), ref))
}

// listMyViewingRequests serves GET /v1/me/viewing-requests: the caller's own
// requests, newest first.
func (m *Module) listMyViewingRequests(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := m.queries()
	rows, err := q.ListMyViewingRequests(ctx, store.ListMyViewingRequestsParams{
		UserID: p.UserID, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("auctions: listing viewing requests: %w", err)
	}
	total, err := q.CountMyViewingRequests(ctx, p.UserID)
	if err != nil {
		return fmt.Errorf("auctions: counting viewing requests: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.AuctionID)
	}
	lots, err := m.lotRefs(r, ids)
	if err != nil {
		return err
	}
	items := make([]viewingRequest, 0, len(rows))
	for _, row := range rows {
		lot, known := lots[row.AuctionID]
		if !known {
			return fmt.Errorf("auctions: viewing request %s is for auction %s, which is not public", row.ID, row.AuctionID)
		}
		items = append(items, viewingRequestOf(row, lot))
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// listListingViewingRequests serves GET /v1/seller/listings/{id}/viewing-requests:
// the requests to view the seller's vehicle, newest first.
func (m *Module) listListingViewingRequests(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	listingID, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := m.queries()
	listing, err := sellerListing(ctx, q, listingID, p.UserID)
	if err != nil {
		return err
	}
	if listing.AuctionID == nil {
		return httpx.JSON(w, http.StatusOK, httpx.NewList([]sellerViewingRequest{}, page.Info(0)))
	}
	lot, err := m.lots.Ref(ctx, m.deps.Pool, *listing.AuctionID)
	if err != nil {
		return err
	}
	rows, err := q.ListLotViewingRequests(ctx, store.ListLotViewingRequestsParams{
		AuctionID: *listing.AuctionID, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("auctions: listing the viewing requests of listing %s: %w", listingID, err)
	}
	total, err := q.CountLotViewingRequests(ctx, *listing.AuctionID)
	if err != nil {
		return fmt.Errorf("auctions: counting the viewing requests of listing %s: %w", listingID, err)
	}
	items := make([]sellerViewingRequest, 0, len(rows))
	for _, row := range rows {
		items = append(items, sellerViewingRequestOf(store.GetSellerViewingRequestRow(row), lot))
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// viewingResponseInput is the contract's ViewingResponseInput.
type viewingResponseInput struct {
	Status       *string `json:"status"`
	ResponseNote *string `json:"response_note"`
}

// respondToViewingRequest serves POST /v1/seller/viewing-requests/{id}/respond. A
// requested viewing can be confirmed or declined, and a confirmed one cancelled;
// every other change is refused.
func (m *Module) respondToViewingRequest(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	requestID, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in viewingResponseInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	if in.Status == nil {
		return apperr.Validation(apperr.Field("status", "required", "Is required."))
	}
	status := *in.Status
	if status != viewingConfirmed && status != viewingDeclined && status != viewingCancelled {
		return apperr.Validation(apperr.Field("status", "invalid_value", "Must be confirmed, declined or cancelled."))
	}
	var note *string
	if in.ResponseNote != nil {
		text, err := privateText("response_note", *in.ResponseNote, 1, maxViewingNote)
		if err != nil {
			return err
		}
		note = &text
	}

	ctx := r.Context()
	var (
		answered store.GetSellerViewingRequestRow
		lot      lotview.LotRef
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		// Only a request for a lot the caller sells exists for them. The row is
		// locked, so two replies are decided one after the other.
		request, err := q.LockViewingRequestForSeller(ctx, store.LockViewingRequestForSellerParams{RequestID: requestID, CallerID: p.UserID})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return apperr.NotFound("viewing request")
		case err != nil:
			return fmt.Errorf("auctions: reading viewing request %s: %w", requestID, err)
		}
		allowed := (request.Status == viewingRequested && (status == viewingConfirmed || status == viewingDeclined)) ||
			(request.Status == viewingConfirmed && status == viewingCancelled)
		if !allowed {
			return errViewingRequestClosed
		}
		if err := q.AnswerViewingRequest(ctx, store.AnswerViewingRequestParams{Status: status, ResponseNote: note, RequestID: requestID}); err != nil {
			return fmt.Errorf("auctions: answering viewing request %s: %w", requestID, err)
		}
		if answered, err = q.GetSellerViewingRequest(ctx, requestID); err != nil {
			return fmt.Errorf("auctions: reading viewing request %s after the answer: %w", requestID, err)
		}
		if lot, err = m.lots.Ref(ctx, tx, request.AuctionID); err != nil {
			return err
		}
		// The buyer reads the reply in their own list of requests; the notice
		// only says that there is one.
		return notify.Enqueue(ctx, tx, notify.Notice{
			UserID:    request.UserID,
			Type:      notify.ViewingRequestUpdated,
			DedupeKey: requestID.String() + ":" + status,
			Link:      lotview.CanonicalPath(lot.LotNumber, lot.Slug),
			Data: map[string]any{
				"auction_id":         request.AuctionID.String(),
				"viewing_request_id": requestID.String(),
				"status":             status,
				"lot_title":          lot.Title,
			},
		})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, sellerViewingRequestOf(answered, lot))
}
