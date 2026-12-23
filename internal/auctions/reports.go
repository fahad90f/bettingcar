package auctions

import (
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/auctions/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// reportReasons is the contract's ReportReason, which equals the CHECK constraint
// of listing_reports.reason_code.
var reportReasons = []string{"inaccurate_description", "misleading_photos", "suspected_fraud", "ownership_concern", "other"}

// A report that questions whether the lot is genuine is looked at first.
var urgentReportReasons = []string{"suspected_fraud", "ownership_concern"}

const (
	minReportDetails = 10
	maxReportDetails = 2000
	minEmailLength   = 3
	maxEmailLength   = 254
)

// reportInput is the contract's AuctionReportInput.
type reportInput struct {
	ReasonCode    *string `json:"reason_code"`
	Details       *string `json:"details"`
	ReporterEmail *string `json:"reporter_email"`
}

// submissionReceipt is the contract's SubmissionReceipt.
type submissionReceipt struct {
	ID         uuid.UUID `json:"id"`
	CaseNumber *int      `json:"case_number"`
	CreatedAt  time.Time `json:"created_at"`
}

// reportAuction serves POST /v1/auctions/{auction_id}/reports. The report opens a
// case for staff and is linked to it. Nobody else learns of it: the seller is not
// told that the lot was reported, let alone by whom.
func (m *Module) reportAuction(w http.ResponseWriter, r *http.Request) error {
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	var in reportInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	principal, signedIn := authn.PrincipalFrom(r.Context())
	reason, details, email, err := in.validate(signedIn)
	if err != nil {
		return err
	}
	var reporter *uuid.UUID
	if signedIn {
		// The account's own address is used: whatever was typed is not stored.
		reporter, email = &principal.UserID, nil
	}

	ctx := r.Context()
	var (
		report store.InsertListingReportRow
		number int
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		lot, err := q.GetPublicAuction(ctx, auctionID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return apperr.NotFound("auction")
		case err != nil:
			return fmt.Errorf("auctions: reading auction %s: %w", auctionID, err)
		}
		priority := casework.PriorityNormal
		if slices.Contains(urgentReportReasons, reason) {
			priority = casework.PriorityHigh
		}
		opened, _, err := m.deps.Cases.Open(ctx, tx, casework.OpenInput{
			Type:           casework.TypeReport,
			Title:          fmt.Sprintf("Report on Lot %03d: %s", lot.LotNumber, strings.ReplaceAll(reason, "_", " ")),
			Summary:        details,
			Details:        map[string]any{"reason_code": reason},
			Priority:       priority,
			AuctionID:      &auctionID,
			ListingID:      &lot.ListingID,
			OpenedByUserID: reporter,
			OpenedByKind:   casework.ActorUser,
		})
		if err != nil {
			return fmt.Errorf("auctions: opening the case for a report on auction %s: %w", auctionID, err)
		}
		number = opened.Number
		report, err = q.InsertListingReport(ctx, store.InsertListingReportParams{
			AuctionID: auctionID, ReporterUserID: reporter, ReporterEmail: email,
			ReasonCode: reason, Details: details, CaseID: &opened.ID,
		})
		if err != nil {
			return fmt.Errorf("auctions: storing a report on auction %s: %w", auctionID, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, submissionReceipt{ID: report.ID, CaseNumber: &number, CreatedAt: report.CreatedAt.UTC()})
}

func (in reportInput) validate(signedIn bool) (reason, details string, email *string, err error) {
	var problems []apperr.FieldError
	switch {
	case in.ReasonCode == nil:
		problems = append(problems, apperr.Field("reason_code", "required", "Is required."))
	case !slices.Contains(reportReasons, *in.ReasonCode):
		problems = append(problems, apperr.Field("reason_code", "invalid_value", "Must be one of: "+strings.Join(reportReasons, ", ")+"."))
	default:
		reason = *in.ReasonCode
	}
	switch {
	case in.Details == nil:
		problems = append(problems, apperr.Field("details", "required", "Is required."))
	default:
		details = strings.TrimSpace(*in.Details)
		switch {
		case utf8.RuneCountInString(details) < minReportDetails:
			problems = append(problems, apperr.Field("details", "too_short", "Describe the problem in at least 10 characters."))
		case utf8.RuneCountInString(*in.Details) > maxReportDetails:
			problems = append(problems, apperr.Field("details", "too_long", "Must be at most 2000 characters."))
		case !printable(details):
			problems = append(problems, apperr.Field("details", "invalid_characters", "Must be plain text."))
		}
	}
	switch {
	case in.ReporterEmail != nil:
		address := strings.TrimSpace(*in.ReporterEmail)
		if !validEmail(address) {
			problems = append(problems, apperr.Field("reporter_email", "invalid_email", "Must be an email address."))
		}
		email = &address
	case !signedIn:
		problems = append(problems, apperr.Field("reporter_email", "required", "Leave an email address so that we can reply."))
	}
	if len(problems) > 0 {
		return "", "", nil, apperr.Validation(problems...)
	}
	return reason, details, email, nil
}

// validEmail reports whether address is one plain email address, as the contract's
// email format means it: a name, an @ and a host with a dot in it.
func validEmail(address string) bool {
	if n := utf8.RuneCountInString(address); n < minEmailLength || n > maxEmailLength {
		return false
	}
	parsed, err := mail.ParseAddress(address)
	if err != nil || parsed.Address != address {
		return false
	}
	_, host, _ := strings.Cut(address, "@")
	return strings.Contains(host, ".") && !strings.HasPrefix(host, ".") && !strings.HasSuffix(host, ".")
}
