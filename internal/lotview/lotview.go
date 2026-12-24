package lotview

import (
	"errors"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
)

var (
	// ErrNotFound means there is no such public lot, auction or listing. A draft
	// auction is not public, so it is not found either. Every error that wraps it
	// is also a 404 for package httpx: a handler may return it as it is.
	ErrNotFound = errors.New("lotview: not found")

	// ErrIncomplete means a listing lacks a fact the public page cannot be built
	// without. See IncompleteError.
	ErrIncomplete = errors.New("lotview: the listing lacks facts the public page requires")
)

// IncompleteError says which required public facts a listing lacks. Missing names
// them as they appear in LotDetail: "vehicle.make", "history.lien_status",
// "seller.seller_type". It carries no values.
//
// A draft can be incomplete, and the seller's preview answers that with the
// contract's listing_incomplete. A published lot cannot be, short of a fault in
// the data, so for one this is an internal error.
type IncompleteError struct {
	ListingID uuid.UUID
	Missing   []string
}

func (e *IncompleteError) Error() string {
	return ErrIncomplete.Error() + ": " + strings.Join(e.Missing, ", ")
}

// Unwrap makes errors.Is(err, ErrIncomplete) true.
func (e *IncompleteError) Unwrap() error { return ErrIncomplete }

// notFound is ErrNotFound as the 404 the API answers with. what names the thing
// for the reader of the response: "lot", "auction", "listing".
func notFound(what string) error {
	return apperr.NotFound(what).Wrap(ErrNotFound)
}

// Reader builds the public shapes. It holds no connection: every method takes the
// pool or the caller's transaction, and a Reader is safe for concurrent use.
type Reader struct {
	blob   storage.Blob
	market *market.Config
	log    *slog.Logger

	// slotOrder is the guided photo slots in capture order, which is the order
	// they are shown in; slotLabels names them for an image without alt text.
	slotOrder  []string
	slotLabels map[string]string
}

// New builds a Reader from the platform dependencies: object storage for the
// addresses of published renditions, the market configuration for photo slots and
// the definitions of verification labels, and the logger.
func New(deps platform.Deps) *Reader {
	r := &Reader{
		blob:       deps.Blob,
		market:     deps.Market,
		log:        deps.Logger,
		slotLabels: map[string]string{},
	}
	if r.log == nil {
		r.log = slog.Default()
	}
	if r.market == nil {
		// A Reader without a market configuration still reads states and bids;
		// it knows no slots and no label definitions.
		r.market = &market.Config{}
	}
	for _, slot := range r.market.PhotoSlots {
		r.slotOrder = append(r.slotOrder, slot.Code)
		r.slotLabels[slot.Code] = slot.Label
	}
	if r.slotOrder == nil {
		r.slotOrder = []string{}
	}
	return r
}

// text returns the trimmed value of an optional text column, or nil when it holds
// nothing. A blank string is an unknown fact, and unknown facts are null.
func text(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// number widens an optional integer column.
func number(value *int32) *int {
	if value == nil {
		return nil
	}
	n := int(*value)
	return &n
}
