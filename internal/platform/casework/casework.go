package casework

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Service opens, works and resolves cases. It holds the registered resolvers
// and no database handle: every call is given one. It is safe for concurrent
// use.
type Service struct {
	mu        sync.RWMutex
	resolvers map[Type]Resolver
}

// New returns a service with no resolvers registered.
func New() *Service {
	return &Service{resolvers: make(map[Type]Resolver)}
}

// RegisterResolver sets the resolver for a case type. It panics on a wiring
// mistake: an unknown type, a nil resolver or a second registration.
func (s *Service) RegisterResolver(t Type, r Resolver) {
	if !validType(t) {
		panic(fmt.Sprintf("casework: unknown case type %q", t))
	}
	if r == nil {
		panic(fmt.Sprintf("casework: nil resolver for %q", t))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, taken := s.resolvers[t]; taken {
		panic(fmt.Sprintf("casework: a resolver for %q is already registered", t))
	}
	s.resolvers[t] = r
}

func (s *Service) resolver(t Type) (Resolver, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.resolvers[t]
	return r, ok
}

// Open creates a case and the "opened" entry of its timeline in one statement.
// It reports created=false, returning the existing case untouched, when
// in.DedupeKey belongs to a case that already exists, open or closed. A key
// therefore names one occurrence: include whatever distinguishes a recurrence.
func (s *Service) Open(ctx context.Context, db DB, in OpenInput) (c Case, created bool, err error) {
	if err := in.normalise(); err != nil {
		return Case{}, false, err
	}
	details, err := encodeObject(in.Details)
	if err != nil {
		return Case{}, false, fmt.Errorf("%w: details: %v", ErrInvalid, err)
	}

	rows, err := db.Query(ctx, `
		WITH opened AS (
		  INSERT INTO cases (type, priority, title, summary, details, subject_user_id, auction_id, listing_id,
		                     settlement_id, opened_by_user_id, opened_by_kind, dedupe_key)
		  VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8, $9, $10, $11, $12)
		  ON CONFLICT (dedupe_key) DO NOTHING
		  RETURNING *
		), logged AS (`+insertEvent+`
		  SELECT id, opened_by_user_id, opened_by_kind, 'opened'::text, summary, false, '{}'::jsonb, clock_timestamp()
		  FROM opened
		)
		SELECT `+caseColumns+` FROM opened`,
		string(in.Type), string(in.Priority), in.Title, nullIfEmpty(in.Summary), details,
		in.SubjectUserID, in.AuctionID, in.ListingID, in.SettlementID,
		in.OpenedByUserID, string(in.OpenedByKind), nullIfEmpty(in.DedupeKey))
	if err != nil {
		return Case{}, false, fmt.Errorf("casework: opening a %s case: %w", in.Type, err)
	}
	c, err = pgx.CollectExactlyOneRow(rows, scanCase)
	switch {
	case err == nil:
		return c, true, nil
	case !errors.Is(err, pgx.ErrNoRows) || in.DedupeKey == "":
		return Case{}, false, fmt.Errorf("casework: opening a %s case: %w", in.Type, err)
	}

	// The key is taken. A second statement sees the case even if a concurrent
	// transaction committed it after this one's insert began.
	rows, err = db.Query(ctx, `SELECT `+caseColumns+` FROM cases WHERE dedupe_key = $1`, in.DedupeKey)
	if err != nil {
		return Case{}, false, fmt.Errorf("casework: loading the existing %s case: %w", in.Type, err)
	}
	if c, err = pgx.CollectExactlyOneRow(rows, scanCase); err != nil {
		return Case{}, false, fmt.Errorf("casework: loading the existing %s case: %w", in.Type, err)
	}
	return c, false, nil
}

// AddEvent appends a note, a message or a piece of evidence to a case's
// timeline. Closed cases accept events too: a follow-up is still part of the
// record. It returns ErrNotFound when the case does not exist.
func (s *Service) AddEvent(ctx context.Context, db DB, caseID uuid.UUID, in EventInput) (Event, error) {
	switch in.Kind {
	case EventNote, EventMessage, EventEvidence:
	default:
		return Event{}, fmt.Errorf("%w: AddEvent takes notes, messages and evidence; %q entries are written by the case's own operations",
			ErrInvalid, in.Kind)
	}
	if strings.TrimSpace(in.Body) == "" {
		return Event{}, fmt.Errorf("%w: the event has no body", ErrInvalid)
	}
	kind, err := actorKind(in.ActorKind, in.ActorUserID)
	if err != nil {
		return Event{}, err
	}
	metadata, err := encodeObject(in.Metadata)
	if err != nil {
		return Event{}, fmt.Errorf("%w: metadata: %v", ErrInvalid, err)
	}

	// Selecting from cases makes a missing case an empty result instead of a
	// foreign-key error, which would abort the caller's transaction.
	rows, err := db.Query(ctx, insertEvent+`
		SELECT c.id, $2::uuid, $3::text, $4::text, $5::text, $6::boolean, $7::jsonb, clock_timestamp()
		FROM cases c WHERE c.id = $1
		RETURNING `+eventColumns,
		caseID, in.ActorUserID, string(kind), string(in.Kind), in.Body, in.VisibleToParties, metadata)
	if err != nil {
		return Event{}, fmt.Errorf("casework: adding a %s to case %s: %w", in.Kind, caseID, err)
	}
	event, err := pgx.CollectExactlyOneRow(rows, scanEvent)
	if errors.Is(err, pgx.ErrNoRows) {
		return Event{}, ErrNotFound
	}
	if err != nil {
		return Event{}, fmt.Errorf("casework: adding a %s to case %s: %w", in.Kind, caseID, err)
	}
	return event, nil
}

// Assign gives an active case to a member of staff, or to nobody, and records
// the change. Assigning it to whoever already has it changes nothing. It returns
// ErrNotStaff when the assignee holds no staff role and ErrClosed for a closed
// case.
func (s *Service) Assign(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, in AssignInput) (Case, error) {
	kind, err := actorKind(in.ActorKind, in.ActorUserID)
	if err != nil {
		return Case{}, err
	}
	c, err := lockActive(ctx, tx, caseID)
	if err != nil {
		return Case{}, err
	}
	if sameUser(c.AssignedTo, in.Assignee) {
		return c, nil
	}
	if in.Assignee != nil {
		var staff bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM staff_roles WHERE user_id = $1)`, *in.Assignee).Scan(&staff); err != nil {
			return Case{}, fmt.Errorf("casework: assigning case %s: %w", caseID, err)
		}
		if !staff {
			return Case{}, ErrNotStaff
		}
	}

	updated, err := updateCase(ctx, tx, `UPDATE cases SET assigned_to = $2 WHERE id = $1`, caseID, in.Assignee)
	if err != nil {
		return Case{}, fmt.Errorf("casework: assigning case %s: %w", caseID, err)
	}
	change := map[string]any{"from": c.AssignedTo, "to": in.Assignee}
	if err := logEvent(ctx, tx, caseID, in.ActorUserID, kind, EventAssignment, in.Note, change); err != nil {
		return Case{}, fmt.Errorf("casework: assigning case %s: %w", caseID, err)
	}
	return updated, nil
}

// SetStatus moves an active case to another active status and records the
// change. Setting the status it already has changes nothing. Closing a case is
// Resolve's job: asking for a final status here is ErrInvalid.
func (s *Service) SetStatus(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, in StatusInput) (Case, error) {
	if !in.Status.active() {
		return Case{}, fmt.Errorf("%w: SetStatus cannot set %q; use Resolve to close a case", ErrInvalid, in.Status)
	}
	kind, err := actorKind(in.ActorKind, in.ActorUserID)
	if err != nil {
		return Case{}, err
	}
	c, err := lockActive(ctx, tx, caseID)
	if err != nil {
		return Case{}, err
	}
	if c.Status == in.Status {
		return c, nil
	}

	updated, err := updateCase(ctx, tx, `UPDATE cases SET status = $2 WHERE id = $1`, caseID, string(in.Status))
	if err != nil {
		return Case{}, fmt.Errorf("casework: changing the status of case %s: %w", caseID, err)
	}
	change := map[string]any{"from": c.Status, "to": in.Status}
	if err := logEvent(ctx, tx, caseID, in.ActorUserID, kind, EventStatusChange, in.Note, change); err != nil {
		return Case{}, fmt.Errorf("casework: changing the status of case %s: %w", caseID, err)
	}
	return updated, nil
}

// Resolve closes a case as resolved, or as dismissed when in.Dismiss is set. It
// requires a reason (ErrReasonRequired), runs the resolver registered for the
// case type, marks the case and records the decision in its timeline.
//
// If the resolver fails, its error is returned, wrapped, and everything it did
// is rolled back to a savepoint: the case is as it was and the caller's
// transaction remains usable. A case type that needs a resolver and has none
// registered is refused with ErrNoResolver.
func (s *Service) Resolve(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, in ResolveInput) (Case, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	in.Code = strings.TrimSpace(in.Code)
	if in.Reason == "" {
		return Case{}, ErrReasonRequired
	}
	if in.By == uuid.Nil {
		return Case{}, fmt.Errorf("%w: a resolution must name who decided it", ErrInvalid)
	}
	c, err := lockActive(ctx, tx, caseID)
	if err != nil {
		return Case{}, err
	}
	resolve, registered := s.resolver(c.Type)
	if !registered && needsResolver[c.Type] {
		return Case{}, fmt.Errorf("%w: %s", ErrNoResolver, c.Type)
	}
	var byStaff bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM staff_roles WHERE user_id = $1)`, in.By).Scan(&byStaff); err != nil {
		return Case{}, fmt.Errorf("casework: resolving case %s: %w", caseID, err)
	}

	// The consequences, the case and its timeline stand or fall together,
	// without taking the caller's transaction down with them.
	sp, err := tx.Begin(ctx)
	if err != nil {
		return Case{}, fmt.Errorf("casework: resolving case %s: %w", caseID, err)
	}
	defer func() { _ = sp.Rollback(ctx) }()

	if registered {
		if err := resolve(ctx, sp, c, in); err != nil {
			return Case{}, fmt.Errorf("casework: the %s resolver refused case %d: %w", c.Type, c.Number, err)
		}
	}
	outcome := StatusResolved
	if in.Dismiss {
		outcome = StatusDismissed
	}
	resolved, err := updateCase(ctx, sp, `
		UPDATE cases
		SET status = $2, resolution_code = $3, resolution_reason = $4, resolved_by = $5, resolved_at = now()
		WHERE id = $1`, caseID, string(outcome), nullIfEmpty(in.Code), in.Reason, in.By)
	if err != nil {
		return Case{}, fmt.Errorf("casework: resolving case %s: %w", caseID, err)
	}
	decider := ActorUser
	if byStaff {
		decider = ActorStaff
	}
	decision := map[string]any{"outcome": outcome, "code": in.Code}
	if err := logEvent(ctx, sp, caseID, &in.By, decider, EventDecision, in.Reason, decision); err != nil {
		return Case{}, fmt.Errorf("casework: resolving case %s: %w", caseID, err)
	}
	if err := sp.Commit(ctx); err != nil {
		return Case{}, fmt.Errorf("casework: resolving case %s: %w", caseID, err)
	}
	return resolved, nil
}

// Get returns a case with its timeline, oldest entry first, or ErrNotFound.
func (s *Service) Get(ctx context.Context, db DB, caseID uuid.UUID) (Case, error) {
	rows, err := db.Query(ctx, `SELECT `+caseColumns+` FROM cases WHERE id = $1`, caseID)
	if err != nil {
		return Case{}, fmt.Errorf("casework: loading case %s: %w", caseID, err)
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanCase)
	if errors.Is(err, pgx.ErrNoRows) {
		return Case{}, ErrNotFound
	}
	if err != nil {
		return Case{}, fmt.Errorf("casework: loading case %s: %w", caseID, err)
	}

	rows, err = db.Query(ctx,
		`SELECT `+eventColumns+` FROM case_events WHERE case_id = $1 ORDER BY created_at, id`, caseID)
	if err != nil {
		return Case{}, fmt.Errorf("casework: loading the timeline of case %s: %w", caseID, err)
	}
	if c.Events, err = pgx.CollectRows(rows, scanEvent); err != nil {
		return Case{}, fmt.Errorf("casework: loading the timeline of case %s: %w", caseID, err)
	}
	return c, nil
}

func (in *OpenInput) normalise() error {
	in.Title = strings.TrimSpace(in.Title)
	in.Summary = strings.TrimSpace(in.Summary)
	if in.Priority == "" {
		in.Priority = PriorityNormal
	}
	switch {
	case !validType(in.Type):
		return fmt.Errorf("%w: unknown case type %q", ErrInvalid, in.Type)
	case in.Title == "":
		return fmt.Errorf("%w: a case needs a title", ErrInvalid)
	case utf8.RuneCountInString(in.Title) > maxTitleLength:
		return fmt.Errorf("%w: the title is longer than %d characters", ErrInvalid, maxTitleLength)
	case !validPriority(in.Priority):
		return fmt.Errorf("%w: unknown priority %q", ErrInvalid, in.Priority)
	}
	kind, err := actorKind(in.OpenedByKind, in.OpenedByUserID)
	in.OpenedByKind = kind
	return err
}

// actorKind fills in the default kind and rejects impossible combinations.
func actorKind(kind ActorKind, userID *uuid.UUID) (ActorKind, error) {
	switch kind {
	case "":
		if userID == nil {
			return ActorSystem, nil
		}
		return ActorUser, nil
	case ActorStaff:
		if userID == nil {
			return "", fmt.Errorf("%w: a staff actor must be named", ErrInvalid)
		}
	case ActorUser, ActorSystem:
	default:
		return "", fmt.Errorf("%w: unknown actor kind %q", ErrInvalid, kind)
	}
	return kind, nil
}

func validType(t Type) bool {
	switch t {
	case TypeReport, TypeSuspiciousBidding, TypeDispute, TypeSettlementException, TypeDefaultReview, TypeSupportRequest:
		return true
	}
	return false
}

func validPriority(p Priority) bool {
	switch p {
	case PriorityLow, PriorityNormal, PriorityHigh, PriorityUrgent:
		return true
	}
	return false
}

func sameUser(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
