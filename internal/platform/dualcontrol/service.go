package dualcontrol

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Service runs the approval workflow. It holds the registered executors and no
// database handle: every call is given the caller's transaction. It is safe for
// concurrent use.
type Service struct {
	mu        sync.RWMutex
	executors map[Action]Executor
}

// New returns a service with no executors registered.
func New() *Service {
	return &Service{executors: make(map[Action]Executor)}
}

// Register sets the executor for an action. It panics on a wiring mistake: an
// action the schema does not know, a nil executor or a second registration.
func (s *Service) Register(action Action, exec Executor) {
	if _, known := targetOf[action]; !known {
		panic(fmt.Sprintf("dualcontrol: unknown action %q", action))
	}
	if exec == nil {
		panic(fmt.Sprintf("dualcontrol: nil executor for %q", action))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, taken := s.executors[action]; taken {
		panic(fmt.Sprintf("dualcontrol: an executor for %q is already registered", action))
	}
	s.executors[action] = exec
}

func (s *Service) executor(action Action) (Executor, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	exec, ok := s.executors[action]
	return exec, ok
}

// Request files a pending approval. It returns ErrAlreadyPending when the action
// already has a pending request for the target, ErrNoExecutor when nothing could
// carry the action out, ErrNotStaff when the requester is not staff and
// ErrInvalidRequest when the input is malformed.
func (s *Service) Request(ctx context.Context, tx pgx.Tx, in RequestInput) (Approval, error) {
	reason := strings.TrimSpace(in.Reason)
	ttl, err := in.validate(reason)
	if err != nil {
		return Approval{}, err
	}
	if _, ok := s.executor(in.Action); !ok {
		return Approval{}, fmt.Errorf("%w: %s", ErrNoExecutor, in.Action)
	}
	payload, err := encodePayload(in.Payload)
	if err != nil {
		return Approval{}, fmt.Errorf("%w: payload: %v", ErrInvalidRequest, err)
	}
	if err := requireStaff(ctx, tx, in.RequestedBy); err != nil {
		return Approval{}, err
	}

	// A request that ran out of time but has not been swept yet must not block
	// a fresh one for the same target.
	if _, err := tx.Exec(ctx, `
		UPDATE dual_approvals SET status = 'expired'
		WHERE action = $1 AND target_id = $2 AND status = 'pending' AND expires_at <= clock_timestamp()`,
		string(in.Action), in.TargetID); err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: requesting %s: %w", in.Action, err)
	}

	rows, err := tx.Query(ctx, `
		INSERT INTO dual_approvals (action, target_type, target_id, payload, reason, requested_by, expires_at)
		VALUES ($1, $2, $3, $4::jsonb, $5, $6, now() + make_interval(secs => $7::float8))
		ON CONFLICT (action, target_id) WHERE status = 'pending' DO NOTHING
		RETURNING `+columns,
		string(in.Action), targetOf[in.Action], in.TargetID, payload, reason, in.RequestedBy, ttl.Seconds())
	if err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: requesting %s: %w", in.Action, err)
	}
	approval, err := pgx.CollectExactlyOneRow(rows, scanApproval)
	if errors.Is(err, pgx.ErrNoRows) {
		return Approval{}, ErrAlreadyPending
	}
	if err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: requesting %s: %w", in.Action, err)
	}
	return approval, nil
}

// Approve records approverID's approval and carries the action out, all inside
// tx. It refuses with ErrSamePerson when the approver is the requester,
// ErrNotPending or ErrExpired when the request can no longer be decided,
// ErrNotStaff, ErrReasonRequired, and ErrNoExecutor when nothing is registered
// for the action. If the executor fails its error is returned, wrapped, and the
// request is pending again as if Approve had not been called.
func (s *Service) Approve(ctx context.Context, tx pgx.Tx, id, approverID uuid.UUID, reason string) (Approval, error) {
	reason = strings.TrimSpace(reason)
	pending, err := lockDecidable(ctx, tx, id, approverID, reason)
	if err != nil {
		return Approval{}, err
	}
	exec, ok := s.executor(pending.Action)
	if !ok {
		return Approval{}, fmt.Errorf("%w: %s", ErrNoExecutor, pending.Action)
	}

	// The approval and the action stand or fall together, without taking the
	// caller's transaction down with them.
	sp, err := tx.Begin(ctx)
	if err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: approving %s: %w", id, err)
	}
	defer func() { _ = sp.Rollback(ctx) }()

	approved, err := updateOne(ctx, sp, `
		UPDATE dual_approvals
		SET status = 'approved', decided_by = $2, decided_at = now(), decision_reason = $3
		WHERE id = $1 RETURNING `+columns, id, approverID, reason)
	if err != nil {
		// The database has the last word on expiry, and its clock may have
		// reached the deadline between the check above and this statement.
		_ = sp.Rollback(ctx)
		if _, recheck := lockPending(ctx, tx, id); errors.Is(recheck, ErrExpired) {
			return Approval{}, ErrExpired
		}
		return Approval{}, fmt.Errorf("dualcontrol: approving %s: %w", id, err)
	}
	if err := exec(ctx, sp, approved); err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: executing %s for approval %s: %w", approved.Action, id, err)
	}
	executed, err := updateOne(ctx, sp,
		`UPDATE dual_approvals SET executed_at = now() WHERE id = $1 RETURNING `+columns, id)
	if err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: recording the execution of %s: %w", id, err)
	}
	if err := sp.Commit(ctx); err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: approving %s: %w", id, err)
	}
	return executed, nil
}

// Reject records that rejecterID refused the request. Nothing is executed. The
// requester cannot reject their own request (ErrSamePerson); they withdraw it.
func (s *Service) Reject(ctx context.Context, tx pgx.Tx, id, rejecterID uuid.UUID, reason string) (Approval, error) {
	reason = strings.TrimSpace(reason)
	if _, err := lockDecidable(ctx, tx, id, rejecterID, reason); err != nil {
		return Approval{}, err
	}
	rejected, err := updateOne(ctx, tx, `
		UPDATE dual_approvals
		SET status = 'rejected', decided_by = $2, decided_at = now(), decision_reason = $3
		WHERE id = $1 RETURNING `+columns, id, rejecterID, reason)
	if err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: rejecting %s: %w", id, err)
	}
	return rejected, nil
}

// Withdraw lets the requester, and only the requester, take a pending request
// back (ErrNotRequester for anyone else).
func (s *Service) Withdraw(ctx context.Context, tx pgx.Tx, id, requesterID uuid.UUID, reason string) (Approval, error) {
	reason = strings.TrimSpace(reason)
	pending, err := lockPending(ctx, tx, id)
	if err != nil {
		return Approval{}, err
	}
	if pending.RequestedBy != requesterID {
		return Approval{}, ErrNotRequester
	}
	if reason == "" {
		return Approval{}, ErrReasonRequired
	}
	withdrawn, err := updateOne(ctx, tx, `
		UPDATE dual_approvals SET status = 'withdrawn', decided_at = now(), decision_reason = $2
		WHERE id = $1 RETURNING `+columns, id, reason)
	if err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: withdrawing %s: %w", id, err)
	}
	return withdrawn, nil
}

func (in RequestInput) validate(reason string) (time.Duration, error) {
	target, known := targetOf[in.Action]
	switch {
	case !known:
		return 0, fmt.Errorf("%w: unknown action %q", ErrInvalidRequest, in.Action)
	case in.TargetType != "" && in.TargetType != target:
		return 0, fmt.Errorf("%w: %s targets a %s, not a %s", ErrInvalidRequest, in.Action, target, in.TargetType)
	case in.TargetID == uuid.Nil:
		return 0, fmt.Errorf("%w: no target", ErrInvalidRequest)
	case in.RequestedBy == uuid.Nil:
		return 0, fmt.Errorf("%w: no requester", ErrInvalidRequest)
	case utf8.RuneCountInString(reason) < MinReasonLength:
		return 0, fmt.Errorf("%w: the reason must be at least %d characters", ErrInvalidRequest, MinReasonLength)
	case in.TTL < 0 || in.TTL > MaxTTL:
		return 0, fmt.Errorf("%w: the time to live must be between zero and %s", ErrInvalidRequest, MaxTTL)
	}
	if in.TTL == 0 {
		return DefaultTTL, nil
	}
	return in.TTL, nil
}

// lockPending locks the approval and makes sure it is still open. A request
// whose time has passed is marked expired on the spot.
func lockPending(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Approval, error) {
	var overdue bool
	rows, err := tx.Query(ctx,
		`SELECT `+columns+`, clock_timestamp() >= expires_at FROM dual_approvals WHERE id = $1 FOR UPDATE`, id)
	if err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: locking %s: %w", id, err)
	}
	approval, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (Approval, error) {
		return scanApprovalAnd(row, &overdue)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Approval{}, ErrNotFound
	}
	if err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: locking %s: %w", id, err)
	}

	switch {
	case approval.Status == StatusExpired:
		return Approval{}, ErrExpired
	case approval.Status != StatusPending:
		return Approval{}, fmt.Errorf("%w: it was %s", ErrNotPending, approval.Status)
	case overdue:
		if _, err := tx.Exec(ctx, `UPDATE dual_approvals SET status = 'expired' WHERE id = $1`, id); err != nil {
			return Approval{}, fmt.Errorf("dualcontrol: expiring %s: %w", id, err)
		}
		return Approval{}, ErrExpired
	}
	return approval, nil
}

// lockDecidable is lockPending plus the checks every decision shares: a second
// person, who is staff, giving a reason.
func lockDecidable(ctx context.Context, tx pgx.Tx, id, deciderID uuid.UUID, reason string) (Approval, error) {
	approval, err := lockPending(ctx, tx, id)
	if err != nil {
		return Approval{}, err
	}
	if approval.RequestedBy == deciderID {
		return Approval{}, ErrSamePerson
	}
	if reason == "" {
		return Approval{}, ErrReasonRequired
	}
	if err := requireStaff(ctx, tx, deciderID); err != nil {
		return Approval{}, err
	}
	return approval, nil
}
