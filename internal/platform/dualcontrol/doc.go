// Package dualcontrol implements two-person approvals over the dual_approvals
// table: one member of staff requests an exceptional action, a different one
// approves it, and only then is the action carried out.
//
// The domain that owns an action registers its executor once at start-up:
//
//	approvals.Register(dualcontrol.ActionCancelLiveAuction,
//		func(ctx context.Context, tx pgx.Tx, a dualcontrol.Approval) error {
//			return svc.cancelAuction(ctx, tx, a.TargetID, a.ID, a.Reason)
//		})
//
// A request and its decision are then two calls in two staff members' requests,
// each inside that request's transaction:
//
//	approval, err := approvals.Request(ctx, tx, dualcontrol.RequestInput{
//		Action: dualcontrol.ActionCancelLiveAuction, TargetType: dualcontrol.TargetAuction,
//		TargetID: auctionID, Reason: reason, RequestedBy: managerID,
//	})
//	...
//	approval, err = approvals.Approve(ctx, tx, approval.ID, complianceID, reason)
//
// Approve locks the row, marks it approved, runs the executor in the same
// transaction and stamps executed_at. The approval is marked before the executor
// runs because the tables it changes check for an approved row themselves. If the
// executor fails, the approval and everything the executor did are rolled back to
// a savepoint: the request stays pending and the caller's transaction remains
// usable.
//
// # What is enforced where
//
// Who may request or approve which action is authorisation, and that is the
// caller's job. This package enforces what makes the control meaningful: the two
// seats are different people, both are staff, a request is decided once, an
// expired request cannot be approved, and at most one request is pending per
// action and target. The database enforces the same rules again with constraints
// and a trigger, so no other code path can bypass them.
//
// Failures the caller is expected to handle are typed: ErrSamePerson,
// ErrNotPending, ErrExpired, ErrAlreadyPending, ErrNoExecutor, ErrNotStaff,
// ErrNotRequester, ErrNotFound, ErrReasonRequired and ErrInvalidRequest. When one
// of them is returned no error was raised in the database, so the caller may
// continue to use its transaction.
package dualcontrol
