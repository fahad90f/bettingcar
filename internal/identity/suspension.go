package identity

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
)

// errSuspensionBlocked refuses a case decision that would suspend somebody a case
// may not suspend. The whole decision is rolled back.
var errSuspensionBlocked = apperr.New("resolution_blocked", http.StatusUnprocessableEntity,
	"One of these accounts is a staff account or your own. Suspend the others from their own records.")

// SuspendAccounts suspends each of userIDs as the outcome of a case, inside the
// transaction that resolves it (bidding.AccountSuspender). The caller has checked
// that by may suspend accounts. An account that is suspended or closed already is
// left as it is; a staff account, or the account of the person deciding, refuses
// the whole decision: those need the operation on the account's own record, which
// checks more.
func (m *Module) SuspendAccounts(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID, by uuid.UUID, reason string) error {
	q := m.q.WithTx(tx)
	for _, id := range userIDs {
		target, err := q.LockUserStanding(ctx, id)
		if err != nil {
			return fmt.Errorf("identity: reading an account to suspend: %w", err)
		}
		if target.IsStaff || id == by {
			return errSuspensionBlocked
		}
		if target.Status != statusActive {
			continue
		}
		revoked, err := m.suspend(ctx, tx, q, target, reason)
		if err != nil {
			return err
		}
		err = audit.Record(ctx, tx, audit.Entry{
			ActorUserID: &by,
			ActorKind:   audit.ActorStaff,
			Action:      audit.ActionUserSuspended,
			TargetType:  audit.TargetUser,
			TargetID:    id.String(),
			Reason:      reason,
			Metadata:    map[string]any{"previous_status": target.Status, "status": statusSuspended, "sessions_revoked": revoked, "from_case": true},
		})
		if err != nil {
			return err
		}
		if err := m.tellSuspended(ctx, tx, target, reason); err != nil {
			return err
		}
	}
	return nil
}

// suspend marks an account suspended, ends its sessions and withdraws its links:
// recovery, a pending sign-in, a pending change of address. It returns how many
// sessions it ended.
func (m *Module) suspend(ctx context.Context, tx pgx.Tx, q *store.Queries, target store.LockUserStandingRow, reason string) (int64, error) {
	if err := q.SetUserStatus(ctx, store.SetUserStatusParams{ID: target.ID, Status: statusSuspended, StatusReason: &reason}); err != nil {
		return 0, fmt.Errorf("identity: suspending an account: %w", err)
	}
	revoked, err := m.deps.Auth.Sessions.RevokeAllForUser(ctx, tx, target.ID, uuid.Nil, revokedSuspended)
	if err != nil {
		return 0, err
	}
	err = withdrawTokens(ctx, q, target.ID, purposePasswordReset, purposePendingSignIn, purposeEmailChange, purposeEmailVerify, purposePhoneCode)
	return int64(revoked), err
}

// tellSuspended emails the holder. A suspended account cannot read its
// notifications, so email is the only way to say it.
func (m *Module) tellSuspended(ctx context.Context, tx pgx.Tx, target store.LockUserStandingRow, reason string) error {
	if m.emailDelivery() == deliveryUnavailable {
		return nil
	}
	return m.queueEmail(ctx, tx, m.suspendedMessage(target.Email, target.DisplayName, target.ID, reason))
}
