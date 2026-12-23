package dualcontrol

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

// Action is an operation that needs two people.
type Action string

// The actions the schema knows, each with the kind of record it targets.
const (
	ActionCancelLiveAuction       Action = "cancel_live_auction"
	ActionChangePayoutDestination Action = "change_payout_destination"

	TargetAuction           = "auction"
	TargetPayoutDestination = "payout_destination"
)

var targetOf = map[Action]string{
	ActionCancelLiveAuction:       TargetAuction,
	ActionChangePayoutDestination: TargetPayoutDestination,
}

// Status is the state of an approval. Only a pending approval can change.
type Status string

const (
	StatusPending   Status = "pending"
	StatusApproved  Status = "approved"
	StatusRejected  Status = "rejected"
	StatusWithdrawn Status = "withdrawn"
	StatusExpired   Status = "expired"
)

const (
	// DefaultTTL is how long a request stays open when RequestInput.TTL is zero.
	DefaultTTL = 24 * time.Hour
	// MaxTTL is the longest a request may stay open: a decision taken on week-old
	// context is not a second pair of eyes.
	MaxTTL = 7 * 24 * time.Hour
	// MinReasonLength is the shortest acceptable reason for a request, as the
	// table requires.
	MinReasonLength = 10

	// DefaultListLimit and MaxListLimit bound List.
	DefaultListLimit = 50
	MaxListLimit     = 200
)

var (
	// ErrSamePerson: the requester tried to approve or reject their own request.
	ErrSamePerson = errors.New("dualcontrol: a request must be decided by someone other than the requester")
	// ErrNotPending: the approval was already approved, rejected or withdrawn.
	ErrNotPending = errors.New("dualcontrol: the approval is no longer pending")
	// ErrExpired: the approval passed its expiry time before it was decided.
	ErrExpired = errors.New("dualcontrol: the approval has expired")
	// ErrAlreadyPending: this action already has a pending request for the target.
	ErrAlreadyPending = errors.New("dualcontrol: a request for this action and target is already pending")
	// ErrNoExecutor: nothing is registered to carry the action out.
	ErrNoExecutor = errors.New("dualcontrol: no executor is registered for the action")
	// ErrNotStaff: the requester or the decider holds no staff role.
	ErrNotStaff = errors.New("dualcontrol: only staff can request or decide an approval")
	// ErrNotRequester: someone other than the requester tried to withdraw.
	ErrNotRequester = errors.New("dualcontrol: only the requester can withdraw a request")
	// ErrNotFound: there is no approval with that id.
	ErrNotFound = errors.New("dualcontrol: approval not found")
	// ErrReasonRequired: a decision or withdrawal came without a reason.
	ErrReasonRequired = errors.New("dualcontrol: a reason is required")
	// ErrInvalidRequest: the request itself is malformed.
	ErrInvalidRequest = errors.New("dualcontrol: invalid request")
)

// DB is the part of pgx that a pool and a transaction share.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Approval is one row of dual_approvals.
type Approval struct {
	ID         uuid.UUID
	Action     Action
	TargetType string
	TargetID   uuid.UUID
	// Payload is what the requester asked for, as a JSON object.
	Payload     json.RawMessage
	Reason      string
	RequestedBy uuid.UUID
	RequestedAt time.Time
	Status      Status
	// DecidedBy is the approver or rejecter. It is nil for a withdrawn or expired
	// request.
	DecidedBy *uuid.UUID
	// DecidedAt is when the request was approved, rejected or withdrawn.
	DecidedAt      *time.Time
	DecisionReason string
	// ExecutedAt is when the executor finished, for an approved request.
	ExecutedAt *time.Time
	ExpiresAt  time.Time
}

// DecodePayload unmarshals the payload into v.
func (a Approval) DecodePayload(v any) error {
	if err := json.Unmarshal(a.Payload, v); err != nil {
		return fmt.Errorf("dualcontrol: decoding the %s payload: %w", a.Action, err)
	}
	return nil
}

// Executor carries out an approved action. It runs inside the approving
// transaction, after the approval has been marked approved, and receives the
// approval as it then stands. Returning an error undoes the approval.
type Executor func(ctx context.Context, tx pgx.Tx, a Approval) error

// RequestInput describes a new request.
type RequestInput struct {
	Action Action
	// TargetType must be the target kind of Action; it may be left empty.
	TargetType string
	TargetID   uuid.UUID
	// Payload is the detail the executor needs, marshalled as JSON. Do not put
	// confidential values in it: reference them by id.
	Payload any
	// Reason says why the action is needed, in at least MinReasonLength characters.
	Reason      string
	RequestedBy uuid.UUID
	// TTL is how long the request stays open; DefaultTTL when zero, at most MaxTTL.
	TTL time.Duration
}

// Filter narrows List. Zero-valued fields do not filter.
type Filter struct {
	Status      Status
	Action      Action
	TargetID    *uuid.UUID
	RequestedBy *uuid.UUID
	// OldestFirst orders by request time ascending, as a work queue wants.
	// The default is newest first.
	OldestFirst bool
	// Limit defaults to DefaultListLimit and is capped at MaxListLimit.
	Limit  int
	Offset int
}
