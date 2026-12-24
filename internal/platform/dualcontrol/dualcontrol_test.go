package dualcontrol

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fahad90f/bettingcar/internal/platform/jobs/scratchdb"
)

func TestMain(m *testing.M) { scratchdb.Main(m) }

const validReason = "Seller reported the vehicle stolen overnight."

// fixture is a database with two members of staff and a service whose executors
// count their calls and touch nothing.
type fixture struct {
	db        *scratchdb.DB
	svc       *Service
	requester uuid.UUID
	approver  uuid.UUID
	executed  atomic.Int32
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := scratchdb.New(t)
	f := &fixture{db: db, svc: New(), requester: db.Staff(t, "auction_manager"), approver: db.Staff(t, "compliance")}
	count := func(context.Context, pgx.Tx, Approval) error {
		f.executed.Add(1)
		return nil
	}
	f.svc.Register(ActionCancelLiveAuction, count)
	f.svc.Register(ActionChangePayoutDestination, count)
	return f
}

// inTx runs fn in a transaction that commits when fn returns nil and rolls back
// otherwise, as a request handler would.
func inTx(db *scratchdb.DB, fn func(tx pgx.Tx) error) error {
	ctx := context.Background()
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func (f *fixture) request(t *testing.T, in RequestInput) (Approval, error) {
	t.Helper()
	if in.Action == "" {
		in.Action = ActionCancelLiveAuction
	}
	if in.TargetID == uuid.Nil {
		in.TargetID = uuid.New()
	}
	if in.Reason == "" {
		in.Reason = validReason
	}
	if in.RequestedBy == uuid.Nil {
		in.RequestedBy = f.requester
	}
	var approval Approval
	err := inTx(f.db, func(tx pgx.Tx) (err error) {
		approval, err = f.svc.Request(context.Background(), tx, in)
		return err
	})
	return approval, err
}

func (f *fixture) mustRequest(t *testing.T, in RequestInput) Approval {
	t.Helper()
	approval, err := f.request(t, in)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	return approval
}

func (f *fixture) approve(t *testing.T, id, by uuid.UUID) (Approval, error) {
	t.Helper()
	var approval Approval
	err := inTx(f.db, func(tx pgx.Tx) (err error) {
		approval, err = f.svc.Approve(context.Background(), tx, id, by, "Confirmed with the police report.")
		return err
	})
	return approval, err
}

func (f *fixture) get(t *testing.T, id uuid.UUID) Approval {
	t.Helper()
	approval, err := f.svc.Get(context.Background(), f.db.Pool, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return approval
}

func (f *fixture) makeOverdue(t *testing.T, id uuid.UUID) {
	t.Helper()
	if _, err := f.db.Pool.Exec(context.Background(),
		`UPDATE dual_approvals SET expires_at = now() - interval '1 minute' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
}

func pgCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func TestRequestCreatesAPendingApproval(t *testing.T) {
	f := newFixture(t)
	target := uuid.New()
	got := f.mustRequest(t, RequestInput{
		Action: ActionCancelLiveAuction, TargetType: TargetAuction, TargetID: target,
		Payload: map[string]any{"notify_bidders": true}, Reason: "  " + validReason + "  ",
	})

	if got.ID == uuid.Nil || got.Status != StatusPending || got.Action != ActionCancelLiveAuction ||
		got.TargetType != "auction" || got.TargetID != target || got.RequestedBy != f.requester {
		t.Fatalf("approval = %+v", got)
	}
	if got.Reason != validReason || got.DecidedBy != nil || got.DecidedAt != nil || got.ExecutedAt != nil || got.DecisionReason != "" {
		t.Fatalf("a new request must be undecided: %+v", got)
	}
	if open := got.ExpiresAt.Sub(got.RequestedAt); open < DefaultTTL-time.Minute || open > DefaultTTL+time.Minute {
		t.Fatalf("request stays open for %s, want the default %s", open, DefaultTTL)
	}
	var payload struct {
		NotifyBidders bool `json:"notify_bidders"`
	}
	if err := got.DecodePayload(&payload); err != nil || !payload.NotifyBidders {
		t.Fatalf("payload = %s (%v)", got.Payload, err)
	}
	if stored := f.get(t, got.ID); stored.ID != got.ID || stored.Status != StatusPending {
		t.Fatalf("stored approval = %+v", stored)
	}

	custom := f.mustRequest(t, RequestInput{TTL: 2 * time.Hour})
	if open := custom.ExpiresAt.Sub(custom.RequestedAt); open < 119*time.Minute || open > 121*time.Minute {
		t.Fatalf("custom TTL gave %s", open)
	}
	if string(custom.Payload) != "{}" || custom.TargetType != "auction" {
		t.Fatalf("defaults: payload %s, target type %s", custom.Payload, custom.TargetType)
	}
}

func TestRequestRejectsMalformedInput(t *testing.T) {
	f := newFixture(t)
	outsider := f.db.User(t)
	cases := map[string]struct {
		in   RequestInput
		want error
	}{
		"unknown action":       {RequestInput{Action: "delete_everything"}, ErrInvalidRequest},
		"wrong target type":    {RequestInput{TargetType: TargetPayoutDestination}, ErrInvalidRequest},
		"reason too short":     {RequestInput{Reason: "too short"}, ErrInvalidRequest},
		"reason of spaces":     {RequestInput{Reason: "             "}, ErrInvalidRequest},
		"negative ttl":         {RequestInput{TTL: -time.Hour}, ErrInvalidRequest},
		"ttl beyond a week":    {RequestInput{TTL: MaxTTL + time.Second}, ErrInvalidRequest},
		"payload not a object": {RequestInput{Payload: []string{"x"}}, ErrInvalidRequest},
		"requester not staff":  {RequestInput{RequestedBy: outsider}, ErrNotStaff},
	}
	for name, c := range cases {
		if _, err := f.request(t, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	all, err := f.svc.List(context.Background(), f.db.Pool, Filter{})
	if err != nil || len(all) != 0 {
		t.Fatalf("%d approvals were created from malformed input (err %v)", len(all), err)
	}
}

func TestOnlyOnePendingRequestPerActionAndTarget(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	target := uuid.New()
	first := f.mustRequest(t, RequestInput{TargetID: target})

	// The refusal is typed and leaves the caller's transaction usable.
	err := inTx(f.db, func(tx pgx.Tx) error {
		if _, err := f.svc.Request(ctx, tx, RequestInput{
			Action: ActionCancelLiveAuction, TargetID: target, Reason: validReason, RequestedBy: f.approver,
		}); !errors.Is(err, ErrAlreadyPending) {
			t.Errorf("second request: err = %v, want ErrAlreadyPending", err)
		}
		_, err := tx.Exec(ctx, `INSERT INTO system_settings (key, value) VALUES ('still_usable', 'true')`)
		return err
	})
	if err != nil {
		t.Fatalf("the transaction was poisoned by the refusal: %v", err)
	}

	// Another target, or another action on the same target, is independent.
	f.mustRequest(t, RequestInput{TargetID: uuid.New()})
	f.mustRequest(t, RequestInput{Action: ActionChangePayoutDestination, TargetID: target})

	// Once the first is decided, the target can be requested again.
	if err := inTx(f.db, func(tx pgx.Tx) error {
		_, err := f.svc.Reject(ctx, tx, first.ID, f.approver, "The report was withdrawn.")
		return err
	}); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	f.mustRequest(t, RequestInput{TargetID: target})
}

func TestApproveMarksExecutesAndStamps(t *testing.T) {
	f := newFixture(t)
	pending := f.mustRequest(t, RequestInput{})

	got, err := f.approve(t, pending.ID, f.approver)
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if got.Status != StatusApproved || got.DecidedBy == nil || *got.DecidedBy != f.approver ||
		got.DecidedAt == nil || got.ExecutedAt == nil || got.DecisionReason != "Confirmed with the police report." {
		t.Fatalf("approved approval = %+v", got)
	}
	if got.ExecutedAt.Before(*got.DecidedAt) {
		t.Fatalf("executed %s before decided %s", got.ExecutedAt, got.DecidedAt)
	}
	if f.executed.Load() != 1 {
		t.Fatalf("executor ran %d times", f.executed.Load())
	}
	if stored := f.get(t, pending.ID); stored.Status != StatusApproved || stored.ExecutedAt == nil {
		t.Fatalf("stored approval = %+v", stored)
	}
}

func TestTheRequesterCannotApproveOrRejectTheirOwnRequest(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	pending := f.mustRequest(t, RequestInput{})

	// Refused by the service ...
	if _, err := f.approve(t, pending.ID, f.requester); !errors.Is(err, ErrSamePerson) {
		t.Fatalf("Approve by the requester: err = %v, want ErrSamePerson", err)
	}
	err := inTx(f.db, func(tx pgx.Tx) error {
		_, err := f.svc.Reject(ctx, tx, pending.ID, f.requester, "Changed my mind.")
		return err
	})
	if !errors.Is(err, ErrSamePerson) {
		t.Fatalf("Reject by the requester: err = %v, want ErrSamePerson", err)
	}
	if got := f.get(t, pending.ID); got.Status != StatusPending || got.DecidedBy != nil || f.executed.Load() != 0 {
		t.Fatalf("the request changed: %+v (executed %d)", got, f.executed.Load())
	}

	// ... and, for any code that bypasses the service, by the database.
	for _, status := range []string{"approved", "rejected"} {
		_, err := f.db.Pool.Exec(ctx, `
			UPDATE dual_approvals SET status = $2, decided_by = requested_by, decided_at = now()
			WHERE id = $1`, pending.ID, status)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != "dual_approvals_distinct_people" {
			t.Fatalf("database accepted the requester as decider (%s): %v", status, err)
		}
	}
}

func TestExecutorFailureRollsEverythingBack(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	requester, approver := db.Staff(t, "finance"), db.Staff(t, "compliance")
	boom := errors.New("ledger is not balanced")

	svc := New()
	svc.Register(ActionChangePayoutDestination, func(ctx context.Context, tx pgx.Tx, a Approval) error {
		// Real work that must not survive the failure ...
		if _, err := tx.Exec(ctx, `INSERT INTO system_settings (key, value) VALUES ('executor_ran', 'true')`); err != nil {
			return err
		}
		// ... followed, in one variant, by a statement that puts the transaction
		// into the aborted state, as a constraint violation inside a real executor would.
		var p struct{ BreakTx bool }
		if err := a.DecodePayload(&p); err != nil {
			return err
		}
		if p.BreakTx {
			if _, err := tx.Exec(ctx, `INSERT INTO system_settings (key, value) VALUES ('executor_ran', 'true')`); err != nil {
				return err
			}
		}
		return boom
	})

	for name, breakTx := range map[string]bool{"executor returns an error": false, "executor hits a database error": true} {
		t.Run(name, func(t *testing.T) {
			var pending Approval
			if err := inTx(db, func(tx pgx.Tx) (err error) {
				pending, err = svc.Request(ctx, tx, RequestInput{
					Action: ActionChangePayoutDestination, TargetID: uuid.New(), Reason: validReason,
					RequestedBy: requester, Payload: map[string]bool{"BreakTx": breakTx},
				})
				return err
			}); err != nil {
				t.Fatal(err)
			}

			marker := "caller_work_" + pending.ID.String()
			err := inTx(db, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `INSERT INTO system_settings (key, value) VALUES ($1, '1')`, marker); err != nil {
					return err
				}
				_, err := svc.Approve(ctx, tx, pending.ID, approver, "Looks right.")
				if err == nil {
					t.Fatal("Approve succeeded although the executor failed")
				}
				if !breakTx && !errors.Is(err, boom) {
					t.Errorf("Approve error = %v, want it to wrap the executor's", err)
				}
				if breakTx && pgCode(err) != "23505" {
					t.Errorf("Approve error = %v, want the unique violation from the executor", err)
				}
				// The caller decides to carry on and commit its own work.
				_, err = tx.Exec(ctx, `UPDATE system_settings SET value = '2' WHERE key = $1`, marker)
				return err
			})
			if err != nil {
				t.Fatalf("the caller's transaction did not survive the executor failure: %v", err)
			}

			got, err := svc.Get(ctx, db.Pool, pending.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != StatusPending || got.DecidedBy != nil || got.DecidedAt != nil || got.ExecutedAt != nil || got.DecisionReason != "" {
				t.Fatalf("the approval was not rolled back: %+v", got)
			}
			var executorRows, callerValue int
			if err := db.Pool.QueryRow(ctx, `
				SELECT (SELECT count(*) FROM system_settings WHERE key = 'executor_ran'),
				       (SELECT (value #>> '{}')::int FROM system_settings WHERE key = $1)`, marker).
				Scan(&executorRows, &callerValue); err != nil {
				t.Fatal(err)
			}
			if executorRows != 0 {
				t.Fatal("the executor's writes survived its failure")
			}
			if callerValue != 2 {
				t.Fatalf("the caller's own work was lost: value %d", callerValue)
			}
		})
	}
}

func TestExpiredRequestsCannotBeApproved(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	target := uuid.New()
	overdue := f.mustRequest(t, RequestInput{TargetID: target})
	f.makeOverdue(t, overdue.ID)

	// The database refuses it on its own ...
	_, err := f.db.Pool.Exec(ctx, `
		UPDATE dual_approvals SET status = 'approved', decided_by = $2, decided_at = now() WHERE id = $1`,
		overdue.ID, f.approver)
	if pgCode(err) != "23514" || !strings.Contains(err.Error(), "has expired") {
		t.Fatalf("database approved an overdue request: %v", err)
	}

	// ... and the service answers with a typed error, recording the expiry when
	// the caller commits.
	err = inTx(f.db, func(tx pgx.Tx) error {
		if _, err := f.svc.Approve(ctx, tx, overdue.ID, f.approver, "Late, but fine."); !errors.Is(err, ErrExpired) {
			t.Errorf("Approve: err = %v, want ErrExpired", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.get(t, overdue.ID); got.Status != StatusExpired || got.DecidedBy != nil {
		t.Fatalf("overdue request = %+v", got)
	}
	if f.executed.Load() != 0 {
		t.Fatal("the executor ran for an expired request")
	}
	if _, err := f.approve(t, overdue.ID, f.approver); !errors.Is(err, ErrExpired) {
		t.Fatalf("Approve of an expired request: err = %v, want ErrExpired", err)
	}
	err = inTx(f.db, func(tx pgx.Tx) error {
		_, err := f.svc.Withdraw(ctx, tx, overdue.ID, f.requester, "No longer needed.")
		return err
	})
	if !errors.Is(err, ErrExpired) {
		t.Fatalf("Withdraw of an expired request: err = %v, want ErrExpired", err)
	}
}

// A request can run out of time between the service's own check and the UPDATE
// that approves it. The database then refuses, and the caller must still get
// the typed error rather than a raw constraint failure.
func TestApprovalThatExpiresAtTheLastMomentIsReportedAsExpired(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// Slow the approving UPDATE down inside the database. The trigger's name
	// sorts before the guard's, so it fires first and the guard then looks at a
	// clock that has passed the deadline.
	for _, statement := range []string{
		`CREATE FUNCTION test_slow_update() RETURNS trigger LANGUAGE plpgsql AS $$
		 BEGIN
		   IF NEW.status = 'approved' THEN PERFORM pg_sleep(0.6); END IF;
		   RETURN NEW;
		 END $$`,
		`CREATE TRIGGER a_test_slow_update BEFORE UPDATE ON dual_approvals
		 FOR EACH ROW EXECUTE FUNCTION test_slow_update()`,
	} {
		if _, err := f.db.Pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	pending := f.mustRequest(t, RequestInput{TTL: 400 * time.Millisecond})

	err := inTx(f.db, func(tx pgx.Tx) error {
		if _, err := f.svc.Approve(ctx, tx, pending.ID, f.approver, "Just in time?"); !errors.Is(err, ErrExpired) {
			t.Errorf("Approve: err = %v, want ErrExpired", err)
		}
		// Still usable, so the expiry it recorded can be committed.
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.get(t, pending.ID); got.Status != StatusExpired || got.DecidedBy != nil || f.executed.Load() != 0 {
		t.Fatalf("request = %+v, executor ran %d times", got, f.executed.Load())
	}
}

func TestExpireDueSweepsOnlyOverdueRequests(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// Approved in time; its expiry time then passes, which must not matter.
	decided := f.mustRequest(t, RequestInput{TTL: 2 * time.Second})
	if _, err := f.approve(t, decided.ID, f.approver); err != nil {
		t.Fatal(err)
	}
	overdueA := f.mustRequest(t, RequestInput{})
	overdueB := f.mustRequest(t, RequestInput{})
	open := f.mustRequest(t, RequestInput{})
	f.makeOverdue(t, overdueA.ID)
	f.makeOverdue(t, overdueB.ID)
	time.Sleep(time.Until(decided.ExpiresAt) + 100*time.Millisecond)

	expired, err := f.svc.ExpireDue(ctx, f.db.Pool)
	if err != nil {
		t.Fatalf("ExpireDue: %v", err)
	}
	if len(expired) != 2 {
		t.Fatalf("ExpireDue returned %d approvals, want 2", len(expired))
	}
	for _, a := range expired {
		if (a.ID != overdueA.ID && a.ID != overdueB.ID) || a.Status != StatusExpired {
			t.Fatalf("unexpected expired approval %+v", a)
		}
	}
	if f.get(t, open.ID).Status != StatusPending || f.get(t, decided.ID).Status != StatusApproved {
		t.Fatal("ExpireDue touched a request that was open or already decided")
	}
	if again, err := f.svc.ExpireDue(ctx, f.db.Pool); err != nil || len(again) != 0 {
		t.Fatalf("second sweep returned %d (err %v)", len(again), err)
	}
}

func TestAnOverdueRequestDoesNotBlockANewOne(t *testing.T) {
	f := newFixture(t)
	target := uuid.New()
	stale := f.mustRequest(t, RequestInput{TargetID: target})
	f.makeOverdue(t, stale.ID)

	fresh := f.mustRequest(t, RequestInput{TargetID: target}) // nobody has swept yet
	if fresh.ID == stale.ID || fresh.Status != StatusPending {
		t.Fatalf("fresh request = %+v", fresh)
	}
	if got := f.get(t, stale.ID); got.Status != StatusExpired {
		t.Fatalf("stale request is %s, want expired", got.Status)
	}
}

func TestAnApprovalIsDecidedOnlyOnce(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	second := f.db.Staff(t, "admin")
	pending := f.mustRequest(t, RequestInput{})

	if _, err := f.approve(t, pending.ID, f.approver); err != nil {
		t.Fatalf("first Approve: %v", err)
	}
	if _, err := f.approve(t, pending.ID, second); !errors.Is(err, ErrNotPending) {
		t.Fatalf("second Approve: err = %v, want ErrNotPending", err)
	}
	err := inTx(f.db, func(tx pgx.Tx) error {
		_, err := f.svc.Reject(ctx, tx, pending.ID, second, "Too late to object.")
		return err
	})
	if !errors.Is(err, ErrNotPending) {
		t.Fatalf("Reject after approval: err = %v, want ErrNotPending", err)
	}
	if f.executed.Load() != 1 {
		t.Fatalf("executor ran %d times, want once", f.executed.Load())
	}

	// The database keeps decided records final too.
	_, err = f.db.Pool.Exec(ctx, `UPDATE dual_approvals SET decision_reason = 'rewritten' WHERE id = $1`, pending.ID)
	if pgCode(err) != "23001" {
		t.Fatalf("a decided approval was rewritten: %v", err)
	}
	_, err = f.db.Pool.Exec(ctx, `DELETE FROM dual_approvals WHERE id = $1`, pending.ID)
	if pgCode(err) != "23001" {
		t.Fatalf("an approval was deleted: %v", err)
	}
}

func TestConcurrentApprovalsExecuteOnce(t *testing.T) {
	f := newFixture(t)
	pending := f.mustRequest(t, RequestInput{})
	approvers := []uuid.UUID{f.approver, f.db.Staff(t, "admin"), f.db.Staff(t, "compliance"), f.db.Staff(t, "finance")}

	errs := make([]error, len(approvers))
	var wg sync.WaitGroup
	for i, approver := range approvers {
		wg.Go(func() { _, errs[i] = f.approve(t, pending.ID, approver) })
	}
	wg.Wait()

	var succeeded int
	for i, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case !errors.Is(err, ErrNotPending):
			t.Errorf("approver %d: err = %v, want nil or ErrNotPending", i, err)
		}
	}
	if succeeded != 1 || f.executed.Load() != 1 {
		t.Fatalf("%d approvals succeeded and the executor ran %d times; want exactly one of each", succeeded, f.executed.Load())
	}
}

func TestRejectAndWithdraw(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	t.Run("reject", func(t *testing.T) {
		pending := f.mustRequest(t, RequestInput{})
		var got Approval
		if err := inTx(f.db, func(tx pgx.Tx) (err error) {
			got, err = f.svc.Reject(ctx, tx, pending.ID, f.approver, " Evidence is insufficient. ")
			return err
		}); err != nil {
			t.Fatalf("Reject: %v", err)
		}
		if got.Status != StatusRejected || got.DecidedBy == nil || *got.DecidedBy != f.approver ||
			got.DecidedAt == nil || got.DecisionReason != "Evidence is insufficient." || got.ExecutedAt != nil {
			t.Fatalf("rejected approval = %+v", got)
		}
		if _, err := f.approve(t, pending.ID, f.approver); !errors.Is(err, ErrNotPending) {
			t.Fatalf("Approve after rejection: err = %v", err)
		}
	})

	t.Run("withdraw", func(t *testing.T) {
		pending := f.mustRequest(t, RequestInput{})
		withdraw := func(by uuid.UUID, reason string) (got Approval, err error) {
			err = inTx(f.db, func(tx pgx.Tx) (err error) {
				got, err = f.svc.Withdraw(ctx, tx, pending.ID, by, reason)
				return err
			})
			return got, err
		}
		if _, err := withdraw(f.approver, "Not mine to withdraw."); !errors.Is(err, ErrNotRequester) {
			t.Fatalf("Withdraw by someone else: err = %v, want ErrNotRequester", err)
		}
		if _, err := withdraw(f.requester, "  "); !errors.Is(err, ErrReasonRequired) {
			t.Fatalf("Withdraw without a reason: err = %v, want ErrReasonRequired", err)
		}
		got, err := withdraw(f.requester, "Raised against the wrong lot.")
		if err != nil {
			t.Fatalf("Withdraw: %v", err)
		}
		if got.Status != StatusWithdrawn || got.DecidedBy != nil || got.DecidedAt == nil ||
			got.DecisionReason != "Raised against the wrong lot." {
			t.Fatalf("withdrawn approval = %+v", got)
		}
		if _, err := withdraw(f.requester, "Again."); !errors.Is(err, ErrNotPending) {
			t.Fatalf("second Withdraw: err = %v, want ErrNotPending", err)
		}
	})
	if f.executed.Load() != 0 {
		t.Fatal("an executor ran for a rejected or withdrawn request")
	}
}

func TestDecisionsNeedAReasonAStaffMemberAndAnExecutor(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	pending := f.mustRequest(t, RequestInput{})
	outsider := f.db.User(t)

	decide := func(svc *Service, by uuid.UUID, reason string) error {
		return inTx(f.db, func(tx pgx.Tx) error {
			_, err := svc.Approve(ctx, tx, pending.ID, by, reason)
			return err
		})
	}
	if err := decide(f.svc, f.approver, " \t "); !errors.Is(err, ErrReasonRequired) {
		t.Errorf("no reason: err = %v, want ErrReasonRequired", err)
	}
	if err := decide(f.svc, outsider, "I am not staff."); !errors.Is(err, ErrNotStaff) {
		t.Errorf("non-staff approver: err = %v, want ErrNotStaff", err)
	}
	if err := decide(f.svc, uuid.New(), "I do not exist."); !errors.Is(err, ErrNotStaff) {
		t.Errorf("unknown approver: err = %v, want ErrNotStaff", err)
	}
	// A process in which the owning domain never registered its executor.
	if err := decide(New(), f.approver, "Fine by me."); !errors.Is(err, ErrNoExecutor) {
		t.Errorf("no executor: err = %v, want ErrNoExecutor", err)
	}
	if err := inTx(f.db, func(tx pgx.Tx) error {
		_, err := New().Request(ctx, tx, RequestInput{
			Action: ActionCancelLiveAuction, TargetID: uuid.New(), Reason: validReason, RequestedBy: f.requester,
		})
		return err
	}); !errors.Is(err, ErrNoExecutor) {
		t.Errorf("Request without an executor: err = %v, want ErrNoExecutor", err)
	}
	if got := f.get(t, pending.ID); got.Status != StatusPending || f.executed.Load() != 0 {
		t.Fatalf("a refused decision changed the request: %+v", got)
	}

	missing := uuid.New()
	if err := inTx(f.db, func(tx pgx.Tx) error {
		_, err := f.svc.Approve(ctx, tx, missing, f.approver, "Fine by me.")
		return err
	}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown approval: err = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.Get(ctx, f.db.Pool, missing); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get of an unknown approval: err = %v, want ErrNotFound", err)
	}
}

func TestListFilters(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	other := f.db.Staff(t, "finance")
	target := uuid.New()

	a := f.mustRequest(t, RequestInput{TargetID: target})
	b := f.mustRequest(t, RequestInput{Action: ActionChangePayoutDestination, TargetID: target, RequestedBy: other})
	c := f.mustRequest(t, RequestInput{})
	if _, err := f.approve(t, c.ID, f.approver); err != nil {
		t.Fatal(err)
	}

	ids := func(filter Filter) []uuid.UUID {
		t.Helper()
		approvals, err := f.svc.List(ctx, f.db.Pool, filter)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		out := make([]uuid.UUID, len(approvals))
		for i, approval := range approvals {
			out[i] = approval.ID
		}
		return out
	}
	contains := func(got []uuid.UUID, want ...uuid.UUID) bool {
		if len(got) != len(want) {
			return false
		}
		for _, w := range want {
			found := false
			for _, g := range got {
				found = found || g == w
			}
			if !found {
				return false
			}
		}
		return true
	}

	if got := ids(Filter{}); !contains(got, a.ID, b.ID, c.ID) {
		t.Errorf("everything: %v", got)
	}
	if got := ids(Filter{Status: StatusPending}); !contains(got, a.ID, b.ID) {
		t.Errorf("pending: %v", got)
	}
	if got := ids(Filter{Status: StatusApproved}); !contains(got, c.ID) {
		t.Errorf("approved: %v", got)
	}
	if got := ids(Filter{Action: ActionChangePayoutDestination}); !contains(got, b.ID) {
		t.Errorf("by action: %v", got)
	}
	if got := ids(Filter{TargetID: &target}); !contains(got, a.ID, b.ID) {
		t.Errorf("by target: %v", got)
	}
	if got := ids(Filter{RequestedBy: &other}); !contains(got, b.ID) {
		t.Errorf("by requester: %v", got)
	}
	if got := ids(Filter{TargetID: &target, Action: ActionCancelLiveAuction, Status: StatusPending}); !contains(got, a.ID) {
		t.Errorf("the pending cancellation of one auction: %v", got)
	}
	if got := ids(Filter{Limit: 2}); len(got) != 2 {
		t.Errorf("limit 2 returned %d", len(got))
	}
	if got := ids(Filter{Limit: 2, Offset: 2}); len(got) != 1 {
		t.Errorf("second page returned %d", len(got))
	}

	// Requests are created in order a, b, c; each transaction has a later now().
	newest, oldest := ids(Filter{}), ids(Filter{OldestFirst: true})
	if newest[0] != c.ID || newest[2] != a.ID || oldest[0] != a.ID || oldest[2] != c.ID {
		t.Errorf("ordering: newest first %v, oldest first %v", newest, oldest)
	}
}

func TestRegisterPanicsOnWiringMistakes(t *testing.T) {
	noop := func(context.Context, pgx.Tx, Approval) error { return nil }
	for name, misuse := range map[string]func(s *Service){
		"unknown action": func(s *Service) { s.Register("delete_everything", noop) },
		"nil executor":   func(s *Service) { s.Register(ActionCancelLiveAuction, nil) },
		"registered twice": func(s *Service) {
			s.Register(ActionCancelLiveAuction, noop)
			s.Register(ActionCancelLiveAuction, noop)
		},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			misuse(New())
		}()
	}
}
