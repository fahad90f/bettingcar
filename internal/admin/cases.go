package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/admin/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
)

// Page sizes of the console's lists, from the contract's Page and PageSize.
const (
	defaultPageSize = 24
	maxPageSize     = 60
	// maxQueryLength is the longest q of a list or a search.
	maxQueryLength = 80
)

var errCaseNotFound = apperr.NotFound("case")

// caseSummary is AdminCaseSummary: a case as it appears in a queue.
type caseSummary struct {
	ID             uuid.UUID      `json:"id"`
	CaseNumber     int32          `json:"case_number"`
	Type           string         `json:"type"`
	Status         string         `json:"status"`
	Priority       string         `json:"priority"`
	Title          string         `json:"title"`
	Summary        *string        `json:"summary"`
	SubjectUser    *userRef       `json:"subject_user"`
	Auction        *auctionRef    `json:"auction"`
	ListingID      *uuid.UUID     `json:"listing_id"`
	Settlement     *settlementRef `json:"settlement"`
	AssignedTo     *staffRef      `json:"assigned_to"`
	OpenedByKind   string         `json:"opened_by_kind"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	ResolvedAt     *time.Time     `json:"resolved_at"`
	ResolutionCode *string        `json:"resolution_code"`
}

// caseResponse is AdminCase: a case with its history and the records it is about.
type caseResponse struct {
	ID             uuid.UUID           `json:"id"`
	CaseNumber     int32               `json:"case_number"`
	Type           string              `json:"type"`
	Status         string              `json:"status"`
	Priority       string              `json:"priority"`
	Title          string              `json:"title"`
	Summary        *string             `json:"summary"`
	Details        json.RawMessage     `json:"details"`
	SubjectUser    *userRef            `json:"subject_user"`
	Auction        *auctionRef         `json:"auction"`
	ListingID      *uuid.UUID          `json:"listing_id"`
	Settlement     *settlementRef      `json:"settlement"`
	AssignedTo     *staffRef           `json:"assigned_to"`
	OpenedBy       *userRef            `json:"opened_by"`
	OpenedByKind   string              `json:"opened_by_kind"`
	Report         *caseReport         `json:"report"`
	SupportRequest *caseSupportRequest `json:"support_request"`
	Flags          []biddingFlag       `json:"flags"`
	Resolution     *caseResolution     `json:"resolution"`
	Events         []caseEvent         `json:"events"`
	CreatedAt      time.Time           `json:"created_at"`
	UpdatedAt      time.Time           `json:"updated_at"`
}

// caseReport is AdminCaseReport.
type caseReport struct {
	ReasonCode    string    `json:"reason_code"`
	Details       string    `json:"details"`
	Reporter      *userRef  `json:"reporter"`
	ReporterEmail *string   `json:"reporter_email"`
	CreatedAt     time.Time `json:"created_at"`
}

// caseSupportRequest is AdminCaseSupportRequest.
type caseSupportRequest struct {
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Topic     string    `json:"topic"`
	Message   string    `json:"message"`
	User      *userRef  `json:"user"`
	CreatedAt time.Time `json:"created_at"`
}

// caseResolution is AdminCaseResolution.
type caseResolution struct {
	Dismissed  bool      `json:"dismissed"`
	Code       *string   `json:"code"`
	Reason     string    `json:"reason"`
	ResolvedBy staffRef  `json:"resolved_by"`
	ResolvedAt time.Time `json:"resolved_at"`
}

// caseEvent is AdminCaseEvent: one entry in the history of a case.
type caseEvent struct {
	ID               uuid.UUID       `json:"id"`
	Kind             string          `json:"kind"`
	Actor            *userRef        `json:"actor"`
	ActorKind        string          `json:"actor_kind"`
	Body             *string         `json:"body"`
	VisibleToParties bool            `json:"visible_to_parties"`
	Metadata         json.RawMessage `json:"metadata"`
	CreatedAt        time.Time       `json:"created_at"`
}

// biddingFlag is AdminBiddingFlag, as it appears inside the case that reviews it.
type biddingFlag struct {
	ID        uuid.UUID       `json:"id"`
	Auction   *auctionRef     `json:"auction"`
	RuleCode  string          `json:"rule_code"`
	Subjects  []flagSubject   `json:"subjects"`
	Evidence  json.RawMessage `json:"evidence"`
	Status    string          `json:"status"`
	Case      *caseRef        `json:"case"`
	CreatedAt time.Time       `json:"created_at"`
}

// flagSubject is AdminFlagSubject.
type flagSubject struct {
	Alias *string `json:"alias"`
	User  userRef `json:"user"`
}

func (m *Module) listCases(w http.ResponseWriter, r *http.Request) error {
	p, err := staff(r)
	if err != nil {
		return err
	}
	params, err := caseListParams(r, p)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}
	params.PageLimit, params.PageOffset = page.Limit(), page.Offset()

	ctx := r.Context()
	rows, err := m.queries.ListCases(ctx, params)
	if err != nil {
		return fmt.Errorf("admin: listing cases: %w", err)
	}
	var total int64
	switch {
	case len(rows) > 0:
		total = rows[0].Total
	case page.Number > 1:
		// A page past the end has no row to carry the total.
		params.PageLimit, params.PageOffset = 1, 0
		first, err := m.queries.ListCases(ctx, params)
		if err != nil {
			return fmt.Errorf("admin: counting cases: %w", err)
		}
		if len(first) > 0 {
			total = first[0].Total
		}
	}

	var want wanted
	for _, row := range rows {
		want.user(row.SubjectUserID, row.AssignedTo)
		want.auction(row.AuctionID)
		want.settlement(row.SettlementID)
	}
	found, err := loadRefs(ctx, m.queries, want)
	if err != nil {
		return err
	}
	items := make([]caseSummary, len(rows))
	for i, row := range rows {
		items[i] = caseSummary{
			ID:             row.ID,
			CaseNumber:     row.CaseNumber,
			Type:           row.Type,
			Status:         row.Status,
			Priority:       row.Priority,
			Title:          row.Title,
			Summary:        row.Summary,
			SubjectUser:    found.user(row.SubjectUserID),
			Auction:        found.auction(row.AuctionID),
			ListingID:      row.ListingID,
			Settlement:     found.settlement(row.SettlementID),
			AssignedTo:     found.staff(row.AssignedTo),
			OpenedByKind:   row.OpenedByKind,
			CreatedAt:      row.CreatedAt,
			UpdatedAt:      row.UpdatedAt,
			ResolvedAt:     row.ResolvedAt,
			ResolutionCode: row.ResolutionCode,
		}
		// A dismissed case has no outcome, whatever code its closing recorded.
		if row.Status == string(casework.StatusDismissed) {
			items[i].ResolutionCode = nil
		}
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// caseListParams reads the filters of the case list. The list never reaches beyond
// the case types the session may work: without a type it holds all of those, and a
// type outside them is refused rather than answered with an empty page.
func caseListParams(r *http.Request, p authn.Principal) (store.ListCasesParams, error) {
	var (
		params   store.ListCasesParams
		problems []apperr.FieldError
	)
	params.Types = workableCaseTypes(p)
	if raw := httpx.QueryString(r, "type"); raw != "" {
		caseType := casework.Type(raw)
		if _, known := casePermissions[caseType]; !known {
			problems = append(problems, apperr.Field("type", "invalid_value", "Is not a case type."))
		} else if !canWorkCase(p, caseType) {
			return params, errForbidden
		} else {
			params.Types = []string{raw}
		}
	}
	if raw := httpx.QueryString(r, "status"); raw != "" {
		if !validCaseStatus(raw) {
			problems = append(problems, apperr.Field("status", "invalid_value", "Is not a case status."))
		} else {
			params.Status = &raw
		}
	}
	if raw := httpx.QueryString(r, "assigned_to"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || len(raw) != 36 {
			problems = append(problems, apperr.Field("assigned_to", "invalid_uuid", "Must be a UUID."))
		} else {
			params.AssignedTo = &id
		}
	}
	if raw := httpx.QueryString(r, "active"); raw != "" {
		active, err := strconv.ParseBool(raw)
		switch {
		case err != nil || (raw != "true" && raw != "false"):
			problems = append(problems, apperr.Field("active", "invalid_value", "Must be true or false."))
		case active && params.Status != nil:
			problems = append(problems, apperr.Field("active", "conflict", "Cannot be combined with status."))
		default:
			params.Active = active
		}
	}
	if raw := httpx.QueryString(r, "unassigned"); raw != "" {
		unassigned, err := strconv.ParseBool(raw)
		switch {
		case err != nil || (raw != "true" && raw != "false"):
			problems = append(problems, apperr.Field("unassigned", "invalid_value", "Must be true or false."))
		case unassigned && params.AssignedTo != nil:
			problems = append(problems, apperr.Field("unassigned", "conflict", "Cannot be combined with assigned_to."))
		default:
			params.Unassigned = unassigned
		}
	}
	// The bound counts what was sent, as the contract does; blank is no filter.
	if raw := r.URL.Query().Get("q"); utf8.RuneCountInString(raw) > maxQueryLength {
		problems = append(problems, apperr.Field("q", "too_long", "Search for 80 characters or fewer."))
	} else if !storable(raw) {
		problems = append(problems, apperr.Field("q", "invalid_value", "Search for letters, digits and punctuation."))
	} else if q := httpx.QueryString(r, "q"); q != "" {
		pattern := likePattern(q)
		params.Pattern = &pattern
		params.Number = recordNumber(q)
	}
	return params, validation(problems)
}

func (m *Module) getCase(w http.ResponseWriter, r *http.Request) error {
	p, err := staff(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := m.deps.Cases.Get(ctx, m.deps.Pool, id)
	if errors.Is(err, casework.ErrNotFound) {
		return errCaseNotFound
	}
	if err != nil {
		return err
	}
	if !canWorkCase(p, c.Type) {
		return errForbidden
	}
	response, err := buildCase(ctx, m.queries, c)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, response)
}

// readCase loads a case with its history inside the transaction that changed it and
// renders it, so that the response shows exactly what is about to be committed.
func (m *Module) readCase(ctx context.Context, tx pgx.Tx, id uuid.UUID) (caseResponse, error) {
	c, err := m.deps.Cases.Get(ctx, tx, id)
	if err != nil {
		return caseResponse{}, err
	}
	return buildCase(ctx, m.queries.WithTx(tx), c)
}

// buildCase renders a case with everything the contract shows about it.
func buildCase(ctx context.Context, q *store.Queries, c casework.Case) (caseResponse, error) {
	var want wanted
	want.user(c.SubjectUserID, c.AssignedTo, c.OpenedByUserID, c.ResolvedBy)
	want.auction(c.AuctionID)
	want.settlement(c.SettlementID)
	for _, event := range c.Events {
		want.user(event.ActorUserID)
	}

	report, err := q.GetCaseReport(ctx, &c.ID)
	hasReport := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return caseResponse{}, fmt.Errorf("admin: reading the report of case %d: %w", c.Number, err)
	}
	request, err := q.GetCaseSupportRequest(ctx, &c.ID)
	hasRequest := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return caseResponse{}, fmt.Errorf("admin: reading the support request of case %d: %w", c.Number, err)
	}
	flags, err := q.ListCaseFlags(ctx, &c.ID)
	if err != nil {
		return caseResponse{}, fmt.Errorf("admin: reading the flags of case %d: %w", c.Number, err)
	}
	subjects, err := q.ListCaseFlagSubjects(ctx, &c.ID)
	if err != nil {
		return caseResponse{}, fmt.Errorf("admin: reading the flag subjects of case %d: %w", c.Number, err)
	}
	if hasReport {
		want.user(report.ReporterUserID)
	}
	if hasRequest {
		want.user(request.UserID)
	}
	for _, flag := range flags {
		want.auction(&flag.AuctionID)
	}
	found, err := loadRefs(ctx, q, want)
	if err != nil {
		return caseResponse{}, err
	}

	response := caseResponse{
		ID:           c.ID,
		CaseNumber:   int32(c.Number),
		Type:         string(c.Type),
		Status:       string(c.Status),
		Priority:     string(c.Priority),
		Title:        c.Title,
		Summary:      textOrNull(c.Summary),
		Details:      jsonObject(c.Details),
		SubjectUser:  found.user(c.SubjectUserID),
		Auction:      found.auction(c.AuctionID),
		ListingID:    c.ListingID,
		Settlement:   found.settlement(c.SettlementID),
		AssignedTo:   found.staff(c.AssignedTo),
		OpenedBy:     found.user(c.OpenedByUserID),
		OpenedByKind: string(c.OpenedByKind),
		Flags:        make([]biddingFlag, len(flags)),
		Events:       make([]caseEvent, len(c.Events)),
		CreatedAt:    c.CreatedAt,
		UpdatedAt:    c.UpdatedAt,
	}
	if hasReport {
		response.Report = &caseReport{
			ReasonCode:    report.ReasonCode,
			Details:       report.Details,
			Reporter:      found.user(report.ReporterUserID),
			ReporterEmail: report.ReporterEmail,
			CreatedAt:     report.CreatedAt,
		}
	}
	if hasRequest {
		response.SupportRequest = &caseSupportRequest{
			Name:      request.Name,
			Email:     request.Email,
			Topic:     request.Topic,
			Message:   request.Message,
			User:      found.user(request.UserID),
			CreatedAt: request.CreatedAt,
		}
	}
	if c.Closed() && c.ResolvedAt != nil {
		resolution := caseResolution{
			Dismissed:  c.Status == casework.StatusDismissed,
			Reason:     c.ResolutionReason,
			ResolvedAt: *c.ResolvedAt,
		}
		// A dismissed case has no outcome, whatever code its closing recorded.
		if !resolution.Dismissed {
			resolution.Code = textOrNull(c.ResolutionCode)
		}
		if by := found.staff(c.ResolvedBy); by != nil {
			resolution.ResolvedBy = *by
		}
		response.Resolution = &resolution
	}

	this := caseRef{ID: c.ID, CaseNumber: int32(c.Number), Type: string(c.Type), Status: string(c.Status)}
	for i, flag := range flags {
		response.Flags[i] = biddingFlag{
			ID:        flag.ID,
			Auction:   found.auction(&flag.AuctionID),
			RuleCode:  flag.RuleCode,
			Subjects:  []flagSubject{},
			Evidence:  jsonObject(flag.Evidence),
			Status:    flag.Status,
			Case:      &this,
			CreatedAt: flag.CreatedAt,
		}
		for _, subject := range subjects {
			if subject.FlagID != flag.ID {
				continue
			}
			var alias *string
			if subject.AliasNo != nil {
				name := lotview.Alias(int(*subject.AliasNo))
				alias = &name
			}
			response.Flags[i].Subjects = append(response.Flags[i].Subjects, flagSubject{
				Alias: alias,
				User:  userRef{ID: subject.UserID, DisplayName: subject.DisplayName, Email: subject.Email},
			})
		}
	}
	for i, event := range c.Events {
		response.Events[i] = renderEvent(event, found)
	}
	return response, nil
}

func renderEvent(event casework.Event, found refs) caseEvent {
	return caseEvent{
		ID:               event.ID,
		Kind:             string(event.Kind),
		Actor:            found.user(event.ActorUserID),
		ActorKind:        string(event.ActorKind),
		Body:             textOrNull(event.Body),
		VisibleToParties: event.VisibleToParties,
		Metadata:         jsonObject(event.Metadata),
		CreatedAt:        event.CreatedAt,
	}
}

func validCaseStatus(status string) bool {
	switch casework.Status(status) {
	case casework.StatusOpen, casework.StatusInReview, casework.StatusAwaitingApproval,
		casework.StatusResolved, casework.StatusDismissed:
		return true
	}
	return false
}

// likePattern turns what a person typed into a pattern that finds it anywhere in a
// column, with the wildcard characters of LIKE taken literally.
func likePattern(q string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	return "%" + escaped + "%"
}

// numberPattern is how a person writes the number of a lot or a case: "24", "024",
// "#24", "Lot 24" or "case 1042".
var numberPattern = regexp.MustCompile(`^(?i:(?:lot|case)\s*)?#?\s*0*([0-9]{1,9})$`)

// recordNumber reads q as the number of a lot or a case. It is nil for anything
// else, and for zero, which numbers nothing.
func recordNumber(q string) *int32 {
	match := numberPattern.FindStringSubmatch(strings.TrimSpace(q))
	if match == nil {
		return nil
	}
	n, err := strconv.ParseInt(match[1], 10, 32)
	if err != nil || n < 1 {
		return nil
	}
	number := int32(n)
	return &number
}

func textOrNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// jsonObject passes a stored JSON object through, and gives {} for a column that
// holds nothing or something that is not an object.
func jsonObject(raw []byte) json.RawMessage {
	trimmed := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(trimmed, "{") || !json.Valid(raw) {
		return json.RawMessage("{}")
	}
	return json.RawMessage(raw)
}
