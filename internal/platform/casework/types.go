package casework

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Type is the kind of a case.
type Type string

const (
	TypeReport              Type = "report"
	TypeSuspiciousBidding   Type = "suspicious_bidding"
	TypeDispute             Type = "dispute"
	TypeSettlementException Type = "settlement_exception"
	TypeDefaultReview       Type = "default_review"
	TypeSupportRequest      Type = "support_request"
)

// Types lists every case type in the order overviews show them.
func Types() []Type {
	return []Type{
		TypeDispute, TypeDefaultReview, TypeSettlementException,
		TypeSuspiciousBidding, TypeReport, TypeSupportRequest,
	}
}

// needsResolver marks the types whose resolution has consequences in another
// domain. Resolving one without its resolver would close the case and leave
// those consequences undone, so Resolve refuses.
var needsResolver = map[Type]bool{
	TypeDispute:             true,
	TypeDefaultReview:       true,
	TypeSettlementException: true,
	TypeSuspiciousBidding:   true,
}

// Status is the state of a case. Resolved and dismissed are final.
type Status string

const (
	StatusOpen             Status = "open"
	StatusInReview         Status = "in_review"
	StatusAwaitingApproval Status = "awaiting_approval"
	StatusResolved         Status = "resolved"
	StatusDismissed        Status = "dismissed"
)

// ActiveStatuses returns the statuses of cases that still need work.
func ActiveStatuses() []Status {
	return []Status{StatusOpen, StatusInReview, StatusAwaitingApproval}
}

func (s Status) active() bool {
	return s == StatusOpen || s == StatusInReview || s == StatusAwaitingApproval
}

// Priority orders the work queue.
type Priority string

const (
	PriorityLow    Priority = "low"
	PriorityNormal Priority = "normal"
	PriorityHigh   Priority = "high"
	PriorityUrgent Priority = "urgent"
)

// ActorKind says what kind of party opened a case or added an event.
type ActorKind string

const (
	ActorUser   ActorKind = "user"
	ActorStaff  ActorKind = "staff"
	ActorSystem ActorKind = "system"
)

// EventKind classifies an entry in a case's timeline.
type EventKind string

const (
	// Written by this package as the case moves through its life.
	EventOpened       EventKind = "opened"
	EventAssignment   EventKind = "assignment"
	EventStatusChange EventKind = "status_change"
	EventDecision     EventKind = "decision"

	// Added by callers through AddEvent.
	EventNote     EventKind = "note"     // staff working notes
	EventMessage  EventKind = "message"  // correspondence with the parties
	EventEvidence EventKind = "evidence" // a reference to supporting material
)

// Sort orders List.
type Sort int

const (
	// SortQueue is the work queue: most urgent first, then longest waiting.
	SortQueue Sort = iota
	// SortNewest is newest first.
	SortNewest
)

// List paging.
const (
	DefaultPageSize = 25
	MaxPageSize     = 100
)

const maxTitleLength = 200

var (
	// ErrNotFound: there is no case with that id.
	ErrNotFound = errors.New("casework: case not found")
	// ErrClosed: the case is already resolved or dismissed.
	ErrClosed = errors.New("casework: the case is closed")
	// ErrReasonRequired: a resolution came without a reason.
	ErrReasonRequired = errors.New("casework: a reason is required")
	// ErrNoResolver: the case type needs a resolver and none is registered.
	ErrNoResolver = errors.New("casework: no resolver is registered for the case type")
	// ErrNotStaff: a case can only be assigned to a member of staff.
	ErrNotStaff = errors.New("casework: the assignee is not a member of staff")
	// ErrInvalid: the input is malformed; the wrapped message says how.
	ErrInvalid = errors.New("casework: invalid input")
)

// DB is the part of pgx that a pool and a transaction share.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Case is one row of cases. Events is filled only by Get.
type Case struct {
	ID       uuid.UUID
	Number   int
	Type     Type
	Status   Status
	Priority Priority
	Title    string
	Summary  string
	// Details is the type-specific evidence recorded when the case was opened,
	// as a JSON object.
	Details json.RawMessage

	SubjectUserID  *uuid.UUID
	AuctionID      *uuid.UUID
	ListingID      *uuid.UUID
	SettlementID   *uuid.UUID
	OpenedByUserID *uuid.UUID
	OpenedByKind   ActorKind
	AssignedTo     *uuid.UUID

	ResolutionCode   string
	ResolutionReason string
	ResolvedBy       *uuid.UUID
	ResolvedAt       *time.Time

	DedupeKey string
	CreatedAt time.Time
	UpdatedAt time.Time

	Events []Event
}

// Closed reports whether the case is resolved or dismissed.
func (c Case) Closed() bool { return !c.Status.active() }

// PartyEvents returns the events the parties to the case may see, in order.
// Everything else on a case is for staff only.
func (c Case) PartyEvents() []Event {
	var visible []Event
	for _, e := range c.Events {
		if e.VisibleToParties {
			visible = append(visible, e)
		}
	}
	return visible
}

// DecodeDetails unmarshals Details into v.
func (c Case) DecodeDetails(v any) error {
	if err := json.Unmarshal(c.Details, v); err != nil {
		return fmt.Errorf("casework: decoding the details of case %d: %w", c.Number, err)
	}
	return nil
}

// Event is one entry in a case's timeline.
type Event struct {
	ID          uuid.UUID
	CaseID      uuid.UUID
	ActorUserID *uuid.UUID
	ActorKind   ActorKind
	Kind        EventKind
	Body        string
	// VisibleToParties marks events the buyer and seller concerned may read.
	VisibleToParties bool
	Metadata         json.RawMessage
	CreatedAt        time.Time
}

// OpenInput describes a new case.
type OpenInput struct {
	Type  Type
	Title string
	// Summary is a short account for the queue; it becomes the body of the
	// "opened" event.
	Summary string
	// Details holds type-specific evidence, stored as JSON.
	Details map[string]any
	// Priority defaults to PriorityNormal.
	Priority Priority

	// What the case is about. All optional.
	SubjectUserID *uuid.UUID
	AuctionID     *uuid.UUID
	ListingID     *uuid.UUID
	SettlementID  *uuid.UUID

	// Who opened it. OpenedByKind defaults to ActorSystem when OpenedByUserID is
	// nil and to ActorUser otherwise.
	OpenedByUserID *uuid.UUID
	OpenedByKind   ActorKind

	// DedupeKey makes opening idempotent: a second Open with the same key returns
	// the existing case instead of creating another.
	DedupeKey string
}

// EventInput describes a timeline entry added through AddEvent.
type EventInput struct {
	// ActorUserID is who wrote it; nil for the system. ActorKind defaults like
	// OpenInput.OpenedByKind.
	ActorUserID *uuid.UUID
	ActorKind   ActorKind
	// Kind is EventNote, EventMessage or EventEvidence.
	Kind EventKind
	Body string
	// VisibleToParties shows the event to the parties; leave it false for
	// anything written for staff.
	VisibleToParties bool
	Metadata         map[string]any
}

// AssignInput changes who works on a case.
type AssignInput struct {
	// Assignee is the member of staff taking the case; nil unassigns it.
	Assignee *uuid.UUID
	// ActorUserID and ActorKind say who made the change.
	ActorUserID *uuid.UUID
	ActorKind   ActorKind
	// Note is recorded on the assignment event.
	Note string
}

// StatusInput moves a case between its active statuses.
type StatusInput struct {
	// Status is StatusOpen, StatusInReview or StatusAwaitingApproval. A case is
	// closed with Resolve, not here.
	Status      Status
	ActorUserID *uuid.UUID
	ActorKind   ActorKind
	// Note is recorded on the status-change event.
	Note string
}

// ResolveInput closes a case.
type ResolveInput struct {
	// By is the account deciding the case.
	By uuid.UUID
	// Code is a short machine-readable outcome, such as "refund_buyer". Optional.
	Code string
	// Reason explains the decision. Required.
	Reason string
	// Dismiss closes the case as dismissed (no action warranted) instead of
	// resolved. The resolver runs either way and is told which.
	Dismiss bool
	// PaymentDueAt is the buyer's new payment deadline. Only the default_review
	// outcome "extend_deadline" takes it; the resolver of that type refuses the
	// outcome without it. Resolve passes it on and does nothing else with it.
	PaymentDueAt *time.Time
}

// Resolver applies the consequences of resolving a case in the domain that owns
// its type. It runs inside the resolving transaction, while the case is still
// in its active state, and receives that case and the decision. Returning an
// error leaves the case unresolved.
type Resolver func(ctx context.Context, tx pgx.Tx, c Case, in ResolveInput) error

// Filter narrows List. Zero-valued fields do not filter.
type Filter struct {
	Type Type
	// Statuses matches any of the given statuses; see ActiveStatuses.
	Statuses []Status
	// AssignedTo matches cases assigned to one member of staff; Unassigned
	// matches cases assigned to nobody.
	AssignedTo *uuid.UUID
	Unassigned bool

	SubjectUserID *uuid.UUID
	AuctionID     *uuid.UUID
	ListingID     *uuid.UUID
	SettlementID  *uuid.UUID

	Sort Sort
	// Page is 1-based and defaults to the first; PageSize defaults to
	// DefaultPageSize and is capped at MaxPageSize.
	Page     int
	PageSize int
}

// Counts summarises the active cases of one type for the overview.
type Counts struct {
	Open             int
	InReview         int
	AwaitingApproval int
	// Unassigned and Urgent count active cases nobody has taken, and active
	// cases at urgent priority.
	Unassigned int
	Urgent     int
}

// Active is the number of cases that still need work.
func (c Counts) Active() int { return c.Open + c.InReview + c.AwaitingApproval }
