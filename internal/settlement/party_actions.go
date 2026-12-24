package settlement

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// Purposes a settlement's uploads can have (media_assets.purpose).
const (
	purposeHandoverEvidence = "handover_evidence"
	purposeTransferEvidence = "transfer_evidence"
	purposeDisputeEvidence  = "dispute_evidence"
)

// stepsNeedingEvidence are the steps that cannot be confirmed on a party's word
// alone.
var stepsNeedingEvidence = map[string]bool{"transfer_completed": true}

// handoverStepCodes are the contract's HandoverStepCode values.
var handoverStepCodes = map[string]bool{
	stepPayment: true, stepPickupArranged: true, "documents_ready": true, stepVehicleCollected: true,
	"transfer_submitted": true, "transfer_completed": true, stepCompletion: true, stepPayoutReleased: true,
}

// lockForParty locks the settlement for its buyer or seller and nobody else.
func lockForParty(ctx context.Context, tx pgx.Tx, id, userID uuid.UUID) (store.Settlement, error) {
	st, err := store.New(tx).LockSettlementForParty(ctx, store.LockSettlementForPartyParams{ID: id, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Settlement{}, errNotFound
	}
	return st, err
}

// respondWithDetail answers with the settlement as it now stands for the caller.
func (m *Module) respondWithDetail(w http.ResponseWriter, r *http.Request, id, userID uuid.UUID) error {
	st, err := m.loadSettlementForParty(r.Context(), m.deps.Pool, id, userID)
	if err != nil {
		return err
	}
	view, err := m.detail(r.Context(), m.deps.Pool, st, userID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

// notifyHandover tells one party that a step has moved.
func (m *Module) notifyHandover(ctx context.Context, tx pgx.Tx, st store.Settlement, toRole, step, status, note, occurrence string) error {
	to, link := st.BuyerUserID, buyerPagePath
	if toRole == roleSeller {
		to, link = st.SellerUserID, sellerPagePath
	}
	data := map[string]any{
		"settlement_id": st.ID, "step": step, "status": status, "lot_title": m.lotTitle(ctx, tx, st.AuctionID),
	}
	if note != "" {
		data["note"] = note
	}
	return notify.Enqueue(ctx, tx, notify.Notice{
		UserID: to, Type: notify.HandoverUpdate, DedupeKey: occurrence, Link: link + st.ID.String(), Data: data,
	})
}

// partyEntry is the audit entry of a change a buyer or seller made to their sale.
func partyEntry(ctx context.Context, userID uuid.UUID, action string, settlementID uuid.UUID, metadata map[string]any) audit.Entry {
	return audit.Entry{
		ActorUserID: &userID, ActorKind: audit.ActorUser,
		Action: action, TargetType: audit.TargetSettlement, TargetID: settlementID.String(), Metadata: metadata,
		RequestID: httpx.RequestIDFrom(ctx), IP: httpx.ClientIPFrom(ctx),
	}
}

type pickupInput struct {
	PickupAt    *time.Time `json:"pickup_at"`
	Location    *string    `json:"location"`
	ContactNote *string    `json:"contact_note"`
}

// setSettlementPickup answers PUT /v1/me/settlements/{id}/pickup.
//
// There is no separate "accept": the caller sends the terms they agree to. Terms
// equal to the arrangement as it stands record the caller's acceptance; anything
// else replaces it as the caller's proposal and clears the other party's
// acceptance. So a party can only ever accept what is on the table at the moment
// their request is applied, under the row lock.
func (m *Module) setSettlementPickup(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in pickupInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	if in.PickupAt == nil {
		return invalidField("pickup_at", "required", "Say when the vehicle is to be collected.")
	}
	if in.Location == nil {
		return invalidField("location", "required", "Say where the vehicle is to be collected.")
	}
	location := strings.TrimSpace(*in.Location)
	if n := utf8.RuneCountInString(location); n < 3 || n > 300 {
		return invalidField("location", "invalid", "The place must be between 3 and 300 characters.")
	}
	if !storable(location) {
		return unstorable("location")
	}
	var note *string
	if in.ContactNote != nil {
		trimmed := strings.TrimSpace(*in.ContactNote)
		if n := utf8.RuneCountInString(trimmed); n < 1 || n > 500 {
			return invalidField("contact_note", "invalid", "The note must be between 1 and 500 characters.")
		}
		if !storable(trimmed) {
			return unstorable("contact_note")
		}
		note = &trimmed
	}
	// To the precision the database keeps, so that a time equals itself when it is
	// sent again.
	pickupAt := in.PickupAt.UTC().Truncate(time.Microsecond)

	ctx := r.Context()
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		st, err := lockForParty(ctx, tx, id, p.UserID)
		if err != nil {
			return err
		}
		role := roleOf(st, p.UserID)
		steps, err := q.LockHandoverSteps(ctx, st.ID)
		if err != nil {
			return err
		}
		if !pickupChangeable(st, steps) {
			return errPickupNotAvailable
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		if !pickupAt.After(now) {
			return invalidField("pickup_at", "invalid", "The pickup time must be in the future.")
		}
		if err := q.EnsureHandoverArrangement(ctx, st.ID); err != nil {
			return err
		}
		current, err := q.LockHandoverArrangement(ctx, st.ID)
		if err != nil {
			return err
		}

		same := current.PickupAt != nil && current.PickupAt.Equal(pickupAt) &&
			current.PickupLocation != nil && strings.TrimSpace(*current.PickupLocation) == location &&
			equalNotes(current.ContactNote, note)
		alreadyAccepted := (role == roleBuyer && current.BuyerAcceptedAt != nil) || (role == roleSeller && current.SellerAcceptedAt != nil)
		if same && alreadyAccepted {
			return nil // the caller has already accepted exactly this
		}
		if same {
			err = q.AcceptPickup(ctx, store.AcceptPickupParams{SettlementID: st.ID, AccepterIsBuyer: role == roleBuyer, At: now})
		} else {
			err = q.ProposePickup(ctx, store.ProposePickupParams{
				SettlementID: st.ID, PickupAt: &pickupAt, PickupLocation: &location, ContactNote: note,
				ProposedBy: &p.UserID, At: &now, ProposerIsBuyer: role == roleBuyer,
			})
		}
		if err != nil {
			return err
		}

		arranged, err := q.GetHandoverArrangement(ctx, st.ID)
		if err != nil {
			return err
		}
		mirror := store.MirrorPickupOnStepParams{
			SettlementID: st.ID, BuyerAcceptedAt: arranged.BuyerAcceptedAt, SellerAcceptedAt: arranged.SellerAcceptedAt,
		}
		agreed := arranged.BuyerAcceptedAt != nil && arranged.SellerAcceptedAt != nil
		if agreed {
			mirror.CompletedAt, mirror.CompletedBy = &now, &p.UserID
		}
		if err := q.MirrorPickupOnStep(ctx, mirror); err != nil {
			return err
		}
		if st.Status == statusPaid {
			if err := q.SetSettlementStatus(ctx, store.SetSettlementStatusParams{ID: st.ID, Status: statusInHandover}); err != nil {
				return err
			}
		}
		if err := q.SyncHandoverStepStatuses(ctx, st.ID); err != nil {
			return err
		}
		// The arrangement keeps only its latest terms; the log keeps that they
		// changed, when and by whom. The place stays between the parties.
		action := "handover.pickup_proposed"
		if same {
			action = "handover.pickup_accepted"
		}
		if err := audit.Record(ctx, tx, partyEntry(ctx, p.UserID, action, st.ID, map[string]any{
			"role": role, "pickup_at": pickupAt, "agreed": agreed, "status_before": st.Status,
		})); err != nil {
			return err
		}

		status, message := "in_progress", "A pickup time and place have been proposed. Open the sale to accept or change them."
		if agreed {
			status, message = stepDone, "The pickup is agreed."
		}
		return m.notifyHandover(ctx, tx, st, otherRole(role), stepPickupArranged, status, message,
			fmt.Sprintf("pickup:%s:%d:%t", st.ID, now.UnixNano(), agreed))
	})
	if err != nil {
		return err
	}
	return m.respondWithDetail(w, r, id, p.UserID)
}

func equalNotes(a, b *string) bool {
	left, right := "", ""
	if a != nil {
		left = strings.TrimSpace(*a)
	}
	if b != nil {
		right = strings.TrimSpace(*b)
	}
	return left == right
}

type stepConfirmationInput struct {
	Note            *string    `json:"note"`
	EvidenceAssetID *uuid.UUID `json:"evidence_asset_id"`
}

// confirmSettlementStep answers POST /v1/me/settlements/{id}/steps/{code}/confirm.
func (m *Module) confirmSettlementStep(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	code := r.PathValue("code")
	if !handoverStepCodes[code] {
		return invalidField("code", "invalid", "There is no such handover step.")
	}
	var in stepConfirmationInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var note *string
	if in.Note != nil {
		trimmed := strings.TrimSpace(*in.Note)
		if n := utf8.RuneCountInString(trimmed); n < 1 || n > 1000 {
			return invalidField("note", "invalid", "The note must be between 1 and 1000 characters.")
		}
		if !storable(trimmed) {
			return unstorable("note")
		}
		note = &trimmed
	}

	ctx := r.Context()
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		st, err := lockForParty(ctx, tx, id, p.UserID)
		if err != nil {
			return err
		}
		role := roleOf(st, p.UserID)
		steps, err := q.LockHandoverSteps(ctx, st.ID)
		if err != nil {
			return err
		}
		step := findStep(steps, code)
		switch {
		case step == nil || !partyConfirms(*step):
			return errStepNotConfirmable
		case !responsibleFor(*step, role):
			return errForbidden
		case confirmedBy(*step, role):
			return nil // confirming again changes nothing
		case onHold(st.Status) || closedForGood(st.Status):
			return errSettlementOnHold
		case !canConfirm(st, steps, *step, role):
			return errStepNotReady
		}

		// Evidence must be the caller's own upload for this very settlement.
		if in.EvidenceAssetID != nil {
			usable, err := q.CountUsableSettlementAssets(ctx, store.CountUsableSettlementAssetsParams{
				Ids: []uuid.UUID{*in.EvidenceAssetID}, OwnerUserID: p.UserID, SettlementID: &st.ID,
				Purposes: []string{purposeHandoverEvidence, purposeTransferEvidence},
			})
			if err != nil {
				return err
			}
			if usable != 1 {
				return invalidField("evidence_asset_id", "invalid",
					"The evidence must be a file you uploaded for this sale as handover or transfer evidence, and it must have finished processing.")
			}
		}
		if stepsNeedingEvidence[step.Code] && in.EvidenceAssetID == nil && step.EvidenceAssetID == nil {
			return errEvidenceRequired
		}

		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		complete := step.Responsible != responsibleBoth || confirmedBy(*step, otherRole(role))
		confirm := store.ConfirmHandoverStepParams{
			SettlementID: st.ID, Code: step.Code, Note: note, EvidenceAssetID: in.EvidenceAssetID,
		}
		if role == roleBuyer {
			confirm.BuyerConfirmedAt = &now
		} else {
			confirm.SellerConfirmedAt = &now
		}
		if complete {
			confirm.CompletedAt, confirm.CompletedBy = &now, &p.UserID
		}
		if err := q.ConfirmHandoverStep(ctx, confirm); err != nil {
			return err
		}

		completesHandover := false
		if step.Code == stepCompletion {
			// The settlement keeps each party's confirmation of the handover as a
			// whole; with the second one it is complete.
			record := store.RecordHandoverConfirmationParams{ID: st.ID}
			if role == roleBuyer {
				record.BuyerConfirmedAt = &now
			} else {
				record.SellerConfirmedAt = &now
			}
			if err := q.RecordHandoverConfirmation(ctx, record); err != nil {
				return err
			}
			completesHandover = complete
		}
		switch {
		case completesHandover:
			if err := q.CompleteSettlement(ctx, store.CompleteSettlementParams{ID: st.ID, CompletedAt: &now}); err != nil {
				return err
			}
			if err := audit.Record(ctx, tx, partyEntry(ctx, p.UserID, audit.ActionSettlementCompleted, st.ID,
				map[string]any{"confirmed_last_by": role})); err != nil {
				return err
			}
		case st.Status == statusPaid:
			if err := q.SetSettlementStatus(ctx, store.SetSettlementStatusParams{ID: st.ID, Status: statusInHandover}); err != nil {
				return err
			}
		}
		if err := q.SyncHandoverStepStatuses(ctx, st.ID); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, partyEntry(ctx, p.UserID, "handover.step_confirmed", st.ID, map[string]any{
			"step": step.Code, "role": role, "complete": complete, "evidence_asset_id": in.EvidenceAssetID, "status_before": st.Status,
		})); err != nil {
			return err
		}

		status := "in_progress"
		if complete {
			status = stepDone
		}
		message := ""
		if note != nil {
			message = *note
		}
		return m.notifyHandover(ctx, tx, st, otherRole(role), step.Code, status, message,
			fmt.Sprintf("step:%s:%s:%s", st.ID, step.Code, role))
	})
	if err != nil {
		return err
	}
	return m.respondWithDetail(w, r, id, p.UserID)
}

type disputeInput struct {
	ReasonCode       *string     `json:"reason_code"`
	Details          *string     `json:"details"`
	EvidenceAssetIDs []uuid.UUID `json:"evidence_asset_ids"`
}

// openSettlementDispute answers POST /v1/me/settlements/{id}/disputes. A dispute
// puts the settlement on hold and opens a case for staff. It moves no money and
// decides nothing.
func (m *Module) openSettlementDispute(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in disputeInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	if in.ReasonCode == nil || !validDisputeReason(*in.ReasonCode) {
		return invalidField("reason_code", "invalid", "Choose what the dispute is about.")
	}
	if in.Details == nil {
		return invalidField("details", "required", "Say what happened.")
	}
	details := strings.TrimSpace(*in.Details)
	if n := utf8.RuneCountInString(details); n < 10 || n > 4000 {
		return invalidField("details", "invalid", "Say what happened in 10 to 4000 characters.")
	}
	if !storable(details) {
		return unstorable("details")
	}
	if len(in.EvidenceAssetIDs) > 10 {
		return invalidField("evidence_asset_ids", "invalid", "At most 10 files can be attached.")
	}
	seen := make(map[uuid.UUID]bool, len(in.EvidenceAssetIDs))
	for i, assetID := range in.EvidenceAssetIDs {
		if seen[assetID] {
			return invalidField(fmt.Sprintf("evidence_asset_ids.%d", i), "duplicate", "The same file is named twice.")
		}
		seen[assetID] = true
	}

	ctx := r.Context()
	var view settlementDispute
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		st, err := lockForParty(ctx, tx, id, p.UserID)
		if err != nil {
			return err
		}
		role := roleOf(st, p.UserID)
		if st.Status == statusCompleted || closedForGood(st.Status) {
			return errDisputeNotAvailable
		}
		active, err := q.CountActiveCasesOfType(ctx, store.CountActiveCasesOfTypeParams{
			SettlementID: &st.ID, Type: string(casework.TypeDispute), ExceptID: uuid.Nil,
		})
		if err != nil {
			return err
		}
		if active > 0 {
			return errDisputeAlreadyOpen
		}
		for i, assetID := range in.EvidenceAssetIDs {
			usable, err := q.CountUsableSettlementAssets(ctx, store.CountUsableSettlementAssetsParams{
				Ids: []uuid.UUID{assetID}, OwnerUserID: p.UserID, SettlementID: &st.ID,
				Purposes: []string{purposeDisputeEvidence},
			})
			if err != nil {
				return err
			}
			if usable != 1 {
				return invalidField(fmt.Sprintf("evidence_asset_ids.%d", i), "invalid",
					"The evidence must be a file you uploaded for this sale as dispute evidence, and it must have finished processing.")
			}
		}

		title := "Dispute about a sale: " + disputeReasonLabels[*in.ReasonCode]
		lot, lotErr := m.lots.Ref(ctx, tx, st.AuctionID)
		if lotErr == nil {
			title = fmt.Sprintf("Dispute on Lot %03d: %s", lot.LotNumber, disputeReasonLabels[*in.ReasonCode])
		}
		opened, _, err := m.deps.Cases.Open(ctx, tx, casework.OpenInput{
			Type:  casework.TypeDispute,
			Title: title,
			// The summary heads the staff queue. What the party wrote is kept in
			// the details, which only staff and its author read.
			Summary:        fmt.Sprintf("Raised by the %s: %s.", role, disputeReasonLabels[*in.ReasonCode]),
			Details:        map[string]any{"reason_code": *in.ReasonCode, "details": details, "opened_by": role},
			Priority:       casework.PriorityHigh,
			AuctionID:      &st.AuctionID,
			ListingID:      &st.ListingID,
			SettlementID:   &st.ID,
			OpenedByUserID: &p.UserID,
			OpenedByKind:   casework.ActorUser,
		})
		if err != nil {
			return err
		}
		for _, assetID := range in.EvidenceAssetIDs {
			if _, err := m.deps.Cases.AddEvent(ctx, tx, opened.ID, casework.EventInput{
				ActorUserID: &p.UserID, ActorKind: casework.ActorUser, Kind: casework.EventEvidence,
				Body:     fmt.Sprintf("Evidence attached by the %s when the dispute was raised.", role),
				Metadata: map[string]any{"asset_id": assetID},
			}); err != nil {
				return err
			}
		}
		if err := q.PutSettlementOnHold(ctx, store.PutSettlementOnHoldParams{ID: st.ID, Hold: statusDisputed}); err != nil {
			return err
		}
		if err := q.SyncHandoverStepStatuses(ctx, st.ID); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			ActorUserID: &p.UserID, ActorKind: audit.ActorUser,
			Action: audit.ActionCaseOpened, TargetType: audit.TargetCase, TargetID: opened.ID.String(),
			Metadata: map[string]any{
				"case_type": string(casework.TypeDispute), "case_number": opened.Number, "settlement_id": st.ID,
				"reason_code": *in.ReasonCode, "opened_by": role, "status_before_hold": st.Status,
			},
			RequestID: httpx.RequestIDFrom(ctx), IP: httpx.ClientIPFrom(ctx),
		}); err != nil {
			return err
		}
		title = ""
		if lotErr == nil {
			title = lot.Title
		}
		for _, to := range []struct {
			user uuid.UUID
			link string
		}{{st.BuyerUserID, buyerPagePath}, {st.SellerUserID, sellerPagePath}} {
			if err := notify.Enqueue(ctx, tx, notify.Notice{
				UserID: to.user, Type: notify.DisputeOpened, DedupeKey: opened.ID.String(),
				Link: to.link + st.ID.String(),
				Data: map[string]any{
					"settlement_id": st.ID, "case_id": opened.ID, "case_number": opened.Number,
					"lot_title": title, "opened_by": role,
				},
			}); err != nil {
				return err
			}
		}
		view = settlementDispute{
			CaseNumber: int32(opened.Number), Status: string(opened.Status), ReasonCode: *in.ReasonCode,
			OpenedBy: role, OpenedAt: opened.CreatedAt, Details: &details,
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, view)
}

type messageInput struct {
	CaseNumber *int32  `json:"case_number"`
	Body       *string `json:"body"`
}

// sendSettlementMessage answers POST /v1/me/settlements/{id}/messages. The
// message goes to staff, in a case of this sale the caller can already see, and
// is never shown to the other party.
func (m *Module) sendSettlementMessage(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in messageInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	if in.CaseNumber == nil || *in.CaseNumber < 1 {
		return invalidField("case_number", "invalid", "Name the case to write in.")
	}
	if in.Body == nil {
		return invalidField("body", "required", "Write the message.")
	}
	body := strings.TrimSpace(*in.Body)
	if n := utf8.RuneCountInString(body); n < 1 || n > 4000 {
		return invalidField("body", "invalid", "The message must be between 1 and 4000 characters.")
	}
	if !storable(body) {
		return unstorable("body")
	}

	ctx := r.Context()
	st, err := m.loadSettlementForParty(ctx, m.deps.Pool, id, p.UserID)
	if err != nil {
		return err
	}
	q := store.New(m.deps.Pool)
	// A case of another sale, a case the caller was never brought into and a case
	// that does not exist all get the same answer.
	unknownCase := invalidField("case_number", "invalid", "This is not a case of this sale that you can write in.")
	c, err := q.GetCaseForSettlementByNumber(ctx, store.GetCaseForSettlementByNumberParams{SettlementID: &st.ID, CaseNumber: *in.CaseNumber})
	if errors.Is(err, pgx.ErrNoRows) {
		return unknownCase
	}
	if err != nil {
		return err
	}
	visible, err := q.CasePartyCanSee(ctx, store.CasePartyCanSeeParams{CaseID: c.ID, UserID: &p.UserID})
	if err != nil {
		return err
	}
	if !visible {
		return unknownCase
	}
	if !activeCase(c.Status) {
		return errCaseClosed
	}
	event, err := m.deps.Cases.AddEvent(ctx, m.deps.Pool, c.ID, casework.EventInput{
		ActorUserID: &p.UserID, ActorKind: casework.ActorUser, Kind: casework.EventMessage, Body: body,
		// For staff and for its author: staff decide what to pass on.
		VisibleToParties: false,
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, settlementMessage{
		CaseNumber: c.CaseNumber, CaseType: c.Type, SentBy: roleOf(st, p.UserID), Body: event.Body, SentAt: event.CreatedAt,
	})
}
