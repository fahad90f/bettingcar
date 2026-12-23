package admin

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/admin/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
)

// The reference shapes of the contract: the least that names a record in a staff
// view. They are staff shapes and never appear in a public response.

// userRef is AdminUserRef.
type userRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
}

// staffRef is AdminStaffRef: a member of staff is named without an address.
type staffRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
}

// auctionRef is AdminAuctionRef. Unlike a public lot reference it can name a draft.
type auctionRef struct {
	AuctionID uuid.UUID `json:"auction_id"`
	LotNumber int32     `json:"lot_number"`
	Slug      string    `json:"slug"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
}

// settlementRef is AdminSettlementRef.
type settlementRef struct {
	ID           uuid.UUID `json:"id"`
	Status       string    `json:"status"`
	PayoutStatus string    `json:"payout_status"`
}

// caseRef is AdminCaseRef.
type caseRef struct {
	ID         uuid.UUID `json:"id"`
	CaseNumber int32     `json:"case_number"`
	Type       string    `json:"type"`
	Status     string    `json:"status"`
}

// unnamedVehicle stands in for the name of a vehicle whose listing has no year,
// make, model or trim yet.
const unnamedVehicle = "Vehicle not named yet"

// wanted collects the identifiers a response refers to, so that each kind of
// record is read once however many rows mention it.
type wanted struct {
	users       []uuid.UUID
	auctions    []uuid.UUID
	settlements []uuid.UUID
}

func (w *wanted) user(ids ...*uuid.UUID) {
	for _, id := range ids {
		if id != nil {
			w.users = append(w.users, *id)
		}
	}
}

func (w *wanted) auction(id *uuid.UUID) {
	if id != nil {
		w.auctions = append(w.auctions, *id)
	}
}

func (w *wanted) settlement(id *uuid.UUID) {
	if id != nil {
		w.settlements = append(w.settlements, *id)
	}
}

// refs holds the records a response refers to, by identifier.
type refs struct {
	users       map[uuid.UUID]userRef
	auctions    map[uuid.UUID]auctionRef
	settlements map[uuid.UUID]settlementRef
}

// loadRefs reads the records named in w.
func loadRefs(ctx context.Context, q *store.Queries, w wanted) (refs, error) {
	found := refs{
		users:       make(map[uuid.UUID]userRef),
		auctions:    make(map[uuid.UUID]auctionRef),
		settlements: make(map[uuid.UUID]settlementRef),
	}
	if ids := distinct(w.users); len(ids) > 0 {
		rows, err := q.ListUserRefs(ctx, ids)
		if err != nil {
			return refs{}, fmt.Errorf("admin: reading account references: %w", err)
		}
		for _, row := range rows {
			found.users[row.ID] = userRef{ID: row.ID, DisplayName: row.DisplayName, Email: row.Email}
		}
	}
	if ids := distinct(w.auctions); len(ids) > 0 {
		rows, err := q.ListAuctionRefs(ctx, ids)
		if err != nil {
			return refs{}, fmt.Errorf("admin: reading lot references: %w", err)
		}
		for _, row := range rows {
			found.auctions[row.ID] = auctionRef{
				AuctionID: row.ID,
				LotNumber: row.LotNumber,
				Slug:      lotSlug(row.LotNumber, row.Slug),
				Title:     vehicleTitle(row.ModelYear, row.Make, row.Model, row.Trim),
				Status:    row.Status,
			}
		}
	}
	if ids := distinct(w.settlements); len(ids) > 0 {
		rows, err := q.ListSettlementRefs(ctx, ids)
		if err != nil {
			return refs{}, fmt.Errorf("admin: reading settlement references: %w", err)
		}
		for _, row := range rows {
			found.settlements[row.ID] = settlementRef{ID: row.ID, Status: row.Status, PayoutStatus: row.PayoutStatus}
		}
	}
	return found, nil
}

func (f refs) user(id *uuid.UUID) *userRef {
	if id == nil {
		return nil
	}
	if ref, ok := f.users[*id]; ok {
		return &ref
	}
	return nil
}

func (f refs) staff(id *uuid.UUID) *staffRef {
	if user := f.user(id); user != nil {
		return &staffRef{ID: user.ID, DisplayName: user.DisplayName}
	}
	return nil
}

func (f refs) auction(id *uuid.UUID) *auctionRef {
	if id == nil {
		return nil
	}
	if ref, ok := f.auctions[*id]; ok {
		return &ref
	}
	return nil
}

func (f refs) settlement(id *uuid.UUID) *settlementRef {
	if id == nil {
		return nil
	}
	if ref, ok := f.settlements[*id]; ok {
		return &ref
	}
	return nil
}

// vehicleTitle is the vehicle name of a listing, with whatever the seller has not
// entered left out.
func vehicleTitle(year *int32, makeName, model, trim *string) string {
	y := 0
	if year != nil {
		y = int(*year)
	}
	if title := lotview.Title(y, deref(makeName), deref(model), deref(trim)); title != "" {
		return title
	}
	return unnamedVehicle
}

// lotSlug is the slug of a lot in the form the contract promises, whatever is
// stored: the public projection owns that rule, so its canonical path is asked.
func lotSlug(lotNumber int32, stored string) string {
	path := lotview.CanonicalPath(int(lotNumber), stored)
	return path[strings.LastIndexByte(path, '/')+1:]
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func distinct(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]bool, len(ids))
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool {
		if seen[id] {
			return true
		}
		seen[id] = true
		return false
	})
}
