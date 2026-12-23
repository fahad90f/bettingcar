package admin_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/admin"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// overview reads the overview as the client and returns its two halves.
func overview(t *testing.T, client *testkit.Client) (queues, health map[string]any) {
	t.Helper()
	document := object(t, client.GET(t, "/v1/admin/overview").RequireStatus(t, http.StatusOK))
	queues, _ = document["queues"].(map[string]any)
	health, _ = document["health"].(map[string]any)
	if queues == nil || health == nil {
		t.Fatalf("the overview lacks its queues or its health signals: %v", document)
	}
	return queues, health
}

// count reads one count of the overview, failing the test when it is withheld.
func count(t *testing.T, counts map[string]any, name string) int64 {
	t.Helper()
	value, present := counts[name]
	if !present || value == nil {
		t.Fatalf("%s is missing or withheld: %v", name, counts)
	}
	return number(t, value)
}

// TestOverviewCountsFollowTheQueues puts one record into every queue, watches its
// count rise, takes the record out again the way the queue's owner does, and
// watches the count fall back.
func TestOverviewCountsFollowTheQueues(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	installExecutors(t, h)
	ctx := testContext(t)

	admin := h.Staff(t, authz.RoleAdmin)
	console := h.SignIn(t, admin)
	seller := h.VerifiedSeller(t)

	// Each step makes one queue one longer and returns how to shorten it again.
	steps := []struct {
		queue string
		enter func() (leave func())
	}{
		{"seller_reviews", func() func() {
			applicant := h.VerifiedUser(t)
			exec(t, h, `INSERT INTO seller_profiles (user_id, status, submitted_at) VALUES ($1, 'pending', now())`, applicant.ID)
			return func() {
				exec(t, h, `UPDATE seller_profiles SET status = 'verified', decided_at = now() WHERE user_id = $1`, applicant.ID)
			}
		}},
		{"bidder_reviews", func() func() {
			applicant := h.VerifiedUser(t)
			exec(t, h, `INSERT INTO bidder_profiles (user_id, status, submitted_at) VALUES ($1, 'pending', now())`, applicant.ID)
			return func() {
				exec(t, h, `UPDATE bidder_profiles SET status = 'rejected', decided_at = now() WHERE user_id = $1`, applicant.ID)
			}
		}},
		{"listing_reviews", func() func() {
			listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingSubmitted})
			return func() { exec(t, h, `UPDATE listings SET status = 'changes_requested' WHERE id = $1`, listing.ID) }
		}},
		{"media_redaction_reviews", func() func() {
			listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingSubmitted})
			asset := uuid.New()
			exec(t, h, `
				INSERT INTO media_assets (id, owner_user_id, listing_id, purpose, visibility, category, status,
				                          scan_status, metadata_stripped)
				VALUES ($1, $2, $3, 'listing_photo', 'public_after_review', 'exterior', 'ready', 'clean', true)`,
				asset, seller.ID, listing.ID)
			return func() {
				exec(t, h, `UPDATE media_assets SET redaction_status = 'not_required', redaction_reviewed_at = now() WHERE id = $1`, asset)
				// The listing leaves its own queue too, so that the next step starts clean.
				exec(t, h, `UPDATE listings SET status = 'changes_requested' WHERE id = $1`, listing.ID)
			}
		}},
		{"auctions_awaiting_approval", func() func() {
			listing := h.Listing(t, seller, testkit.ListingOptions{})
			draft := h.DraftAuction(t, listing, testkit.AuctionOptions{StartsIn: time.Hour, EndsIn: 2 * time.Hour})
			return func() {
				schedule, err := market.CurrentFeeSchedule(ctx, h.Pool, draft.Currency)
				if err != nil {
					t.Fatal(err)
				}
				terms, err := market.CurrentTerms(ctx, h.Pool, market.KindBuyerTerms)
				if err != nil {
					t.Fatal(err)
				}
				exec(t, h, `UPDATE listings SET status = 'in_auction', frozen_at = now() WHERE id = $1`, listing.ID)
				exec(t, h, `
					UPDATE auctions SET status = 'scheduled', published_at = now(), published_by = $2,
					                    fee_schedule_id = $3, terms_version_id = $4
					WHERE id = $1`, draft.ID, admin.ID, schedule.ID, terms.ID)
			}
		}},
		{"questions_to_moderate", func() func() {
			auction := liveAuction(t, h)
			question := uuid.New()
			exec(t, h, `INSERT INTO lot_questions (id, auction_id, asker_user_id, body) VALUES ($1, $2, $3, 'Has the timing belt been changed?')`,
				question, auction.ID, h.VerifiedUser(t).ID)
			return func() {
				exec(t, h, `UPDATE lot_questions SET status = 'published', moderated_at = now() WHERE id = $1`, question)
			}
		}},
		{"reports", func() func() {
			c := reportCase(t, h, liveAuction(t, h), "visitor@example.com")
			return func() {
				console.POST(t, "/v1/admin/cases/"+c.ID.String()+"/resolve",
					map[string]any{"resolution_code": "no_action", "reason": reason}).RequireStatus(t, http.StatusOK)
			}
		}},
		{"support_requests", func() func() {
			receipt := object(t, h.NewClient().POST(t, "/v1/support/requests", map[string]any{
				"name": "Ayesha Khan", "email": "ayesha.khan@example.com", "topic": "payments",
				"message": "My transfer has not been matched to the invoice yet.",
			}).RequireStatus(t, http.StatusCreated))
			id := scalar[uuid.UUID](t, h, `SELECT case_id FROM support_requests WHERE id = $1`, receipt["id"])
			return func() {
				console.POST(t, "/v1/admin/cases/"+id.String()+"/resolve",
					map[string]any{"dismiss": true, "reason": reason}).RequireStatus(t, http.StatusOK)
			}
		}},
		// The owners of these four types close their cases through their own
		// resolvers; here the closing is written as it ends up in the table.
		{"suspicious_bidding", closedByOwner(t, h, casework.TypeSuspiciousBidding, admin)},
		{"disputes", closedByOwner(t, h, casework.TypeDispute, admin)},
		{"settlement_exceptions", closedByOwner(t, h, casework.TypeSettlementException, admin)},
		{"default_reviews", closedByOwner(t, h, casework.TypeDefaultReview, admin)},
		{"pending_approvals", func() func() {
			approval, _ := cancellationRequest(t, h)
			return func() {
				console.POST(t, "/v1/admin/approvals/"+approval.ID.String()+"/reject",
					map[string]any{"reason": reason}).RequireStatus(t, http.StatusOK)
			}
		}},
		{"payout_destinations", func() func() {
			destination := pendingPayoutDestination(t, h, h.VerifiedSeller(t))
			return func() {
				// The first seat is taken: the destination now waits in the
				// approvals queue instead.
				approval := requestApproval(t, h, dualcontrol.ActionChangePayoutDestination, destination, h.Staff(t, authz.RoleFinance))
				t.Cleanup(func() {
					exec(t, h, `UPDATE dual_approvals SET status = 'withdrawn', decided_at = now() WHERE id = $1`, approval.ID)
				})
			}
		}},
	}

	for _, step := range steps {
		before, _ := overview(t, console)
		leave := step.enter()
		during, _ := overview(t, console)
		if got, want := count(t, during, step.queue), count(t, before, step.queue)+1; got != want {
			t.Errorf("%s = %d after a record entered the queue, want %d", step.queue, got, want)
		}
		leave()
		after, _ := overview(t, console)
		if got, want := count(t, after, step.queue), count(t, before, step.queue); got != want {
			t.Errorf("%s = %d after the record left the queue, want %d again", step.queue, got, want)
		}
	}
}

// closedByOwner returns a step that opens a case of the type and closes it as its
// owning domain's resolution leaves it.
func closedByOwner(t *testing.T, h *testkit.Harness, caseType casework.Type, by testkit.User) func() func() {
	return func() func() {
		c := openCase(t, h, casework.OpenInput{Type: caseType})
		return func() {
			exec(t, h, `
				UPDATE cases SET status = 'resolved', resolution_reason = 'Closed by the owning domain.',
				                 resolved_by = $2, resolved_at = now()
				WHERE id = $1`, c.ID, by.ID)
		}
	}
}

// TestOverviewWithholdsWhatARoleCannotWork gives every queue a record and checks,
// role by role, that a session sees the counts of the queues it can work and null
// for every other.
func TestOverviewWithholdsWhatARoleCannotWork(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	installExecutors(t, h)

	// One cancellation request and one payout request are pending, and one more
	// destination waits for its first seat.
	cancellationRequest(t, h)
	requestApproval(t, h, dualcontrol.ActionChangePayoutDestination,
		pendingPayoutDestination(t, h, h.VerifiedSeller(t)), h.Staff(t, authz.RoleFinance))
	pendingPayoutDestination(t, h, h.VerifiedSeller(t))
	openCase(t, h, casework.OpenInput{Type: casework.TypeDispute})
	openCase(t, h, casework.OpenInput{Type: casework.TypeSupportRequest})

	all := []string{
		"seller_reviews", "bidder_reviews", "listing_reviews", "media_redaction_reviews",
		"auctions_awaiting_approval", "questions_to_moderate", "reports", "suspicious_bidding",
		"disputes", "settlement_exceptions", "default_reviews", "pending_approvals",
		"support_requests", "payout_destinations",
	}
	tests := []struct {
		role    string
		visible map[string]int64 // the queues the role can work; -1 for "any number"
	}{
		{authz.RoleSupport, map[string]int64{"questions_to_moderate": 0, "reports": 0, "support_requests": 1}},
		{authz.RoleReviewer, map[string]int64{
			"seller_reviews": 0, "bidder_reviews": 0, "listing_reviews": 0, "media_redaction_reviews": 0}},
		// Each seat counts the requests of its own action only.
		{authz.RoleAuctionManager, map[string]int64{"auctions_awaiting_approval": 0, "pending_approvals": 1}},
		{authz.RoleFinance, map[string]int64{
			"settlement_exceptions": 0, "default_reviews": 0, "pending_approvals": 1, "payout_destinations": 1}},
		{authz.RoleCompliance, map[string]int64{"suspicious_bidding": 0, "disputes": 1, "pending_approvals": 2}},
	}
	for _, test := range tests {
		t.Run(test.role, func(t *testing.T) {
			queues, health := overview(t, h.SignIn(t, h.Staff(t, test.role)))
			for _, queue := range all {
				value, present := queues[queue]
				if !present {
					t.Errorf("%s is missing from the overview", queue)
					continue
				}
				want, visible := test.visible[queue]
				switch {
				case !visible && value != nil:
					t.Errorf("%s = %v for %s, want it withheld (null)", queue, value, test.role)
				case visible && value == nil:
					t.Errorf("%s is withheld from %s, who can work it", queue, test.role)
				case visible && number(t, value) != want:
					t.Errorf("%s = %v for %s, want %d", queue, value, test.role, want)
				}
			}
			// The health signals are for every member of staff.
			for _, signal := range []string{
				"overdue_auctions", "failed_jobs", "stalled_jobs", "unreconciled_payments", "failed_emails", "expiring_approvals",
			} {
				if _, isNumber := health[signal].(json.Number); !isNumber {
					t.Errorf("health signal %s = %v for %s, want a number", signal, health[signal], test.role)
				}
			}
		})
	}

	t.Run("admin sees every queue", func(t *testing.T) {
		queues, _ := overview(t, h.SignIn(t, h.Staff(t, authz.RoleAdmin)))
		for _, queue := range all {
			if queues[queue] == nil {
				t.Errorf("%s is withheld from an admin", queue)
			}
		}
	})
}

// TestOverviewHealthSignals raises each signal from the tables it is counted from
// and clears it again.
func TestOverviewHealthSignals(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	installExecutors(t, h)
	console := h.SignIn(t, h.Staff(t, authz.RoleSupport))

	signal := func(name string) int64 {
		t.Helper()
		_, health := overview(t, console)
		return count(t, health, name)
	}
	expect := func(name string, want int64, when string) {
		t.Helper()
		if got := signal(name); got != want {
			t.Errorf("%s = %d %s, want %d", name, got, when, want)
		}
	}
	for _, name := range []string{
		"overdue_auctions", "failed_jobs", "stalled_jobs", "unreconciled_payments", "failed_emails", "expiring_approvals",
	} {
		expect(name, 0, "on a quiet platform")
	}

	t.Run("an auction past its deadline that nobody closed", func(t *testing.T) {
		seller := h.VerifiedSeller(t)
		overdue := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}),
			testkit.AuctionOptions{StartsIn: -2 * time.Hour, EndsIn: -time.Minute})
		liveAuction(t, h) // still running: not a sign of anything
		expect("overdue_auctions", 1, "with one lot waiting to be closed")
		h.CloseAuctionSQL(t, overdue)
		expect("overdue_auctions", 0, "once it was closed")
	})

	t.Run("jobs that failed, died or wait for nobody", func(t *testing.T) {
		exec(t, h, `INSERT INTO jobs (kind, status, attempts, last_error) VALUES ('test.fails', 'failed', 1, 'boom')`)
		exec(t, h, `INSERT INTO jobs (kind, status, attempts, max_attempts, finished_at) VALUES ('test.dies', 'dead', 8, 8, now())`)
		exec(t, h, `INSERT INTO jobs (kind, status) VALUES ('test.fresh', 'queued')`)
		expect("failed_jobs", 2, "with a failed and a dead job")
		expect("stalled_jobs", 0, "while the only waiting job has just been queued")

		exec(t, h, `INSERT INTO jobs (kind, status, run_at) VALUES ('test.unclaimed', 'queued', now() - interval '6 minutes')`)
		exec(t, h, `INSERT INTO jobs (kind, status, run_at) VALUES ('test.later', 'queued', now() + interval '1 hour')`)
		exec(t, h, `INSERT INTO jobs (kind, status, locked_at, locked_by) VALUES ('test.hung', 'running', now() - interval '6 minutes', 'gone')`)
		expect("stalled_jobs", 2, "with a job nobody took and one that hangs")

		exec(t, h, `UPDATE jobs SET status = 'done', finished_at = now() WHERE kind LIKE 'test.%'`)
		expect("failed_jobs", 0, "once every job was done")
		expect("stalled_jobs", 0, "once every job was done")
	})

	t.Run("payment events that could not be applied", func(t *testing.T) {
		sold := soldLot(t, h)
		order := uuid.New()
		exec(t, h, `
			INSERT INTO payment_orders (id, settlement_id, provider, provider_ref, amount_minor, currency, status)
			VALUES ($1, $2, 'sandbox', 'sbx_pay_1', 800000000, 'PKR', 'pending')`, order, sold.SettlementID)
		exec(t, h, `
			INSERT INTO payment_events (provider, provider_event_id, event_type, provider_ref, order_id, outcome)
			VALUES ('sandbox', 'evt_1', 'payment.succeeded', 'sbx_pay_1', $1, 'mismatch')`, order)
		// The provider repeats itself: still one payment in disagreement.
		exec(t, h, `
			INSERT INTO payment_events (provider, provider_event_id, event_type, provider_ref, order_id, outcome)
			VALUES ('sandbox', 'evt_2', 'payment.succeeded', 'sbx_pay_1', $1, 'mismatch')`, order)
		exec(t, h, `
			INSERT INTO payment_events (provider, provider_event_id, event_type, provider_ref, outcome)
			VALUES ('sandbox', 'evt_3', 'payment.succeeded', 'sbx_pay_unknown', 'unknown_order')`)
		exec(t, h, `
			INSERT INTO payment_events (provider, provider_event_id, event_type, provider_ref, outcome)
			VALUES ('sandbox', 'evt_4', 'payment.created', 'sbx_pay_other', 'ignored')`)
		expect("unreconciled_payments", 2, "with one mismatched order and one event for no order")

		exec(t, h, `
			INSERT INTO payment_events (provider, provider_event_id, event_type, provider_ref, order_id, outcome)
			VALUES ('sandbox', 'evt_5', 'payment.succeeded', 'sbx_pay_1', $1, 'applied')`, order)
		expect("unreconciled_payments", 1, "once a later event was applied to the order")

		exec(t, h, `
			INSERT INTO payment_events (provider, provider_event_id, event_type, provider_ref, outcome, received_at)
			VALUES ('sandbox', 'evt_6', 'payment.succeeded', 'sbx_pay_old', 'unknown_order', now() - interval '8 days')`)
		expect("unreconciled_payments", 1, "with an unmatched event from before the window")
	})

	t.Run("emails that failed", func(t *testing.T) {
		exec(t, h, `
			INSERT INTO email_messages (to_address, template, subject, body_text, status, error)
			VALUES ('someone@example.com', 'test', 'Subject', 'Body', 'failed', 'relay refused')`)
		exec(t, h, `
			INSERT INTO email_messages (to_address, template, subject, body_text, status)
			VALUES ('someone@example.com', 'test', 'Subject', 'Body', 'captured')`)
		exec(t, h, `
			INSERT INTO email_messages (to_address, template, subject, body_text, status, created_at)
			VALUES ('someone@example.com', 'test', 'Subject', 'Body', 'failed', now() - interval '2 days')`)
		expect("failed_emails", 1, "with one failure today and one two days ago")
	})

	t.Run("approvals about to expire", func(t *testing.T) {
		approval, _ := cancellationRequest(t, h)
		expect("expiring_approvals", 0, "with a request that has a day left")
		exec(t, h, `UPDATE dual_approvals SET expires_at = now() + interval '30 minutes' WHERE id = $1`, approval.ID)
		expect("expiring_approvals", 1, "with half an hour left")
		exec(t, h, `UPDATE dual_approvals SET expires_at = now() - interval '1 minute' WHERE id = $1`, approval.ID)
		expect("expiring_approvals", 0, "once its time has passed")
	})
}

// TestHealthWatch runs the periodic task that puts the health signals in the log:
// silent while there is nothing to say, one warning when a signal rises, nothing
// more while it stays as it is, and one line when everything is back to zero. The
// log carries counts and nothing else.
func TestHealthWatch(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx := testContext(t)

	var log bytes.Buffer
	deps := h.Deps
	deps.Logger = slog.New(slog.NewTextHandler(&log, nil))
	watch := admin.New(deps)
	run := func() string {
		t.Helper()
		log.Reset()
		if err := watch.WatchHealth(ctx); err != nil {
			t.Fatalf("the health watch failed: %v", err)
		}
		return log.String()
	}

	if out := run(); out != "" {
		t.Errorf("the watch logged on a quiet platform: %s", out)
	}
	exec(t, h, `INSERT INTO jobs (kind, status, attempts, max_attempts, finished_at) VALUES ('test.dies', 'dead', 8, 8, now())`)
	if out := run(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, "failed_jobs=1") {
		t.Errorf("the watch did not warn about the dead job: %q", out)
	}
	if out := run(); out != "" {
		t.Errorf("the watch repeated an unchanged warning at once: %s", out)
	}
	exec(t, h, `INSERT INTO jobs (kind, status, attempts, last_error) VALUES ('test.fails', 'failed', 1, 'boom')`)
	if out := run(); !strings.Contains(out, "failed_jobs=2") {
		t.Errorf("the watch did not report the change: %q", out)
	}
	exec(t, h, `UPDATE jobs SET status = 'done', finished_at = now() WHERE kind LIKE 'test.%'`)
	if out := run(); !strings.Contains(out, "level=INFO") || !strings.Contains(out, "back to zero") {
		t.Errorf("the watch did not say that the signals cleared: %q", out)
	}

	// The worker starts the task as soon as it runs; it must be registered and
	// harmless at any moment.
	h.RunJobs(t)
}
