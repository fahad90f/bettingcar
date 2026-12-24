package admin

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/fahad90f/bettingcar/internal/admin/store"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
)

const (
	taskHealthWatch  = "admin.health_watch"
	healthWatchEvery = time.Minute
	// healthReminder is how often an unchanged set of raised signals is logged
	// again. A change is logged at once.
	healthReminder = 15 * time.Minute
)

// overviewResponse is the contract's AdminOverview.
type overviewResponse struct {
	Queues      queueCounts   `json:"queues"`
	Health      healthSignals `json:"health"`
	GeneratedAt time.Time     `json:"generated_at"`
}

// queueCounts is AdminQueueCounts. A count the session's roles may not work is
// null: the number of waiting disputes is not for someone who cannot open one.
type queueCounts struct {
	SellerReviews            *int64 `json:"seller_reviews"`
	BidderReviews            *int64 `json:"bidder_reviews"`
	ListingReviews           *int64 `json:"listing_reviews"`
	MediaRedactionReviews    *int64 `json:"media_redaction_reviews"`
	AuctionsAwaitingApproval *int64 `json:"auctions_awaiting_approval"`
	QuestionsToModerate      *int64 `json:"questions_to_moderate"`
	Reports                  *int64 `json:"reports"`
	SuspiciousBidding        *int64 `json:"suspicious_bidding"`
	Disputes                 *int64 `json:"disputes"`
	SettlementExceptions     *int64 `json:"settlement_exceptions"`
	DefaultReviews           *int64 `json:"default_reviews"`
	PendingApprovals         *int64 `json:"pending_approvals"`
	SupportRequests          *int64 `json:"support_requests"`
	PayoutDestinations       *int64 `json:"payout_destinations"`
}

// healthSignals is AdminHealthSignals.
type healthSignals struct {
	OverdueAuctions      int64 `json:"overdue_auctions"`
	FailedJobs           int64 `json:"failed_jobs"`
	StalledJobs          int64 `json:"stalled_jobs"`
	UnreconciledPayments int64 `json:"unreconciled_payments"`
	FailedEmails         int64 `json:"failed_emails"`
	ExpiringApprovals    int64 `json:"expiring_approvals"`
}

// raised reports whether any signal is above zero.
func (h healthSignals) raised() bool { return h != healthSignals{} }

func (m *Module) getOverview(w http.ResponseWriter, r *http.Request) error {
	p, err := staff(r)
	if err != nil {
		return err
	}
	ctx := r.Context()

	queues, err := m.queueCounts(ctx, p)
	if err != nil {
		return err
	}
	health, generatedAt, err := m.healthSignals(ctx)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, overviewResponse{Queues: queues, Health: health, GeneratedAt: generatedAt})
}

// queueCounts counts each queue and keeps only the counts the session may work.
func (m *Module) queueCounts(ctx context.Context, p authn.Principal) (queueCounts, error) {
	plain, err := m.queries.CountQueues(ctx)
	if err != nil {
		return queueCounts{}, fmt.Errorf("admin: counting the review queues: %w", err)
	}
	cases, err := m.deps.Cases.CountsByType(ctx, m.deps.Pool)
	if err != nil {
		return queueCounts{}, err
	}
	activeCases := func(caseType casework.Type) int64 { return int64(cases[caseType].Active()) }

	// A count is given only with the permission the contract names for it.
	visible := func(count int64, permission authz.Permission) *int64 {
		if !p.Can(permission) {
			return nil
		}
		return &count
	}
	counts := queueCounts{
		SellerReviews:            visible(plain.SellerReviews, authz.ReviewSellers),
		BidderReviews:            visible(plain.BidderReviews, authz.ReviewBidders),
		ListingReviews:           visible(plain.ListingReviews, authz.ReviewListings),
		MediaRedactionReviews:    visible(plain.MediaRedactionReviews, authz.ReviewMedia),
		AuctionsAwaitingApproval: visible(plain.AuctionsAwaitingApproval, authz.ManageAuctions),
		QuestionsToModerate:      visible(plain.QuestionsToModerate, authz.ModerateQuestions),
		Reports:                  visible(activeCases(casework.TypeReport), casePermissions[casework.TypeReport]),
		SuspiciousBidding:        visible(activeCases(casework.TypeSuspiciousBidding), casePermissions[casework.TypeSuspiciousBidding]),
		Disputes:                 visible(activeCases(casework.TypeDispute), casePermissions[casework.TypeDispute]),
		SettlementExceptions:     visible(activeCases(casework.TypeSettlementException), casePermissions[casework.TypeSettlementException]),
		DefaultReviews:           visible(activeCases(casework.TypeDefaultReview), casePermissions[casework.TypeDefaultReview]),
		SupportRequests:          visible(activeCases(casework.TypeSupportRequest), casePermissions[casework.TypeSupportRequest]),
		PayoutDestinations:       visible(plain.PayoutDestinations, authz.RequestPayoutDestinationChange),
	}

	// The approvals queue is the requests of the actions the session has a seat in.
	if actions := visibleApprovalActions(p); len(actions) > 0 {
		pending, err := m.queries.CountPendingApprovals(ctx, actions)
		if err != nil {
			return queueCounts{}, fmt.Errorf("admin: counting pending approvals: %w", err)
		}
		counts.PendingApprovals = &pending
	}
	return counts, nil
}

// healthSignals counts the signs of trouble and returns the database time they were
// counted at.
func (m *Module) healthSignals(ctx context.Context) (healthSignals, time.Time, error) {
	row, err := m.queries.HealthSignals(ctx)
	if err != nil {
		return healthSignals{}, time.Time{}, fmt.Errorf("admin: reading the health signals: %w", err)
	}
	return healthFromRow(row), row.GeneratedAt.UTC(), nil
}

func healthFromRow(row store.HealthSignalsRow) healthSignals {
	return healthSignals{
		OverdueAuctions:      row.OverdueAuctions,
		FailedJobs:           row.FailedJobs,
		StalledJobs:          row.StalledJobs,
		UnreconciledPayments: row.UnreconciledPayments,
		FailedEmails:         row.FailedEmails,
		ExpiringApprovals:    row.ExpiringApprovals,
	}
}

// watchHealth is the periodic task behind the overview's health signals: it puts
// them in the log, where alerting can see them without anybody opening the staff
// console. Raised signals are logged when they change and then every healthReminder
// while they stay as they are; their return to zero is logged once. The entry holds
// counts only.
func (m *Module) watchHealth(ctx context.Context) error {
	// The database's time paces the reminders too: the task may move from one
	// worker to another, and their clocks need not agree.
	health, now, err := m.healthSignals(ctx)
	if err != nil {
		return err
	}

	m.watch.mu.Lock()
	changed := health != m.watch.last
	due := health.raised() && now.Sub(m.watch.loggedAt) >= healthReminder
	if changed || due {
		m.watch.last, m.watch.loggedAt = health, now
	}
	m.watch.mu.Unlock()

	if !changed && !due {
		return nil
	}
	if !health.raised() {
		m.deps.Logger.InfoContext(ctx, "health signals are back to zero")
		return nil
	}
	m.deps.Logger.WarnContext(ctx, "health signals need attention",
		slog.Int64("overdue_auctions", health.OverdueAuctions),
		slog.Int64("failed_jobs", health.FailedJobs),
		slog.Int64("stalled_jobs", health.StalledJobs),
		slog.Int64("unreconciled_payments", health.UnreconciledPayments),
		slog.Int64("failed_emails", health.FailedEmails),
		slog.Int64("expiring_approvals", health.ExpiringApprovals))
	return nil
}
