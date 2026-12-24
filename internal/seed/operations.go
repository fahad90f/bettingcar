package seed

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The work waiting for staff. The pending bidder and seller profiles, the listing
// under review and the question to moderate are part of the history above. The rest
// is opened here, moments before the seed ends, by the code that opens it in the
// product:
//
//   - the report, the dispute and the request to cancel a live lot are sent to the
//     application as the person concerned;
//   - the suspicious-bidding check looks at every bid of the ledger and finds the lot
//     on which two accounts traded all bids;
//   - the default review comes from the settlement domain's own periodic task, when
//     the worker runs (deliver).

const (
	lotReported         = 35
	lotOfDispute        = 15
	lotOfDefaultReview  = 16
	lotOfCancellation   = 38
	reportDetails       = "The listing gives 2021 as the registration year, but the car is a 2018 model. Please check whether the year or the registration is wrong."
	disputeDetails      = "The air conditioning worked at the handover and stopped cooling two days later. The listing said it works. A workshop told me the compressor has been leaking for some time. I have paused the transfer until this is settled."
	cancellationDetails = "The seller called: the soft top no longer closes since last night's storm. The listing describes it as closing and locking, so the lot should not go on."
)

// seedOperations opens the work items that did not come about with the history.
func (s *seeder) seedOperations(ctx context.Context) error {
	reported, err := s.lot(lotReported)
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	err = s.actAs(ctx, s.accounts["omar"], http.MethodPost, "/v1/auctions/"+reported.id.String()+"/reports",
		map[string]any{"reason_code": "inaccurate_description", "details": reportDetails}, nil)
	if err != nil {
		return err
	}

	disputed, err := s.lot(lotOfDispute)
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	var settlementID uuid.UUID
	if err := s.deps.Pool.QueryRow(ctx, `SELECT id FROM settlements WHERE auction_id = $1`, disputed.id).Scan(&settlementID); err != nil {
		return fmt.Errorf("seed: reading the settlement of lot %d: %w", lotOfDispute, err)
	}
	err = s.actAs(ctx, s.accounts[disputed.spec.lastBidder()], http.MethodPost, "/v1/me/settlements/"+settlementID.String()+"/disputes",
		map[string]any{"reason_code": "not_as_described", "details": disputeDetails, "evidence_asset_ids": []string{}}, nil)
	if err != nil {
		return err
	}

	cancelled, err := s.lot(lotOfCancellation)
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	err = s.actAs(ctx, s.accounts["auctions"], http.MethodPost, "/v1/admin/auctions/"+cancelled.id.String()+"/cancel",
		map[string]any{"reason": cancellationDetails}, nil)
	if err != nil {
		return err
	}
	return s.analyseBids(ctx)
}

// analyseBids has the bidding domain examine every bid, as it does after each one is
// accepted. The history is made so that one lot, and only that one, gives it a
// reason to raise a flag.
func (s *seeder) analyseBids(ctx context.Context) error {
	rows, err := s.deps.Pool.Query(ctx, `SELECT id FROM bids ORDER BY accepted_at, id`)
	if err != nil {
		return fmt.Errorf("seed: listing the bids: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return fmt.Errorf("seed: listing the bids: %w", err)
	}
	for _, id := range ids {
		if err := s.bidding.AnalyseBid(ctx, id); err != nil {
			return fmt.Errorf("seed: %w", err)
		}
	}
	return nil
}

// deliver runs the worker once: the notifications of the history are delivered and
// then given their dates, and the overdue sale gets its review.
func (s *seeder) deliver(ctx context.Context) error {
	if err := s.queueNotices(ctx); err != nil {
		return err
	}
	overdue, err := s.lot(lotOfDefaultReview)
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	err = s.runWorker(ctx, func(ctx context.Context) (bool, error) {
		var opened bool
		err := s.deps.Pool.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM cases WHERE auction_id = $1 AND type = 'default_review')`, overdue.id).Scan(&opened)
		if err != nil {
			return false, fmt.Errorf("seed: looking for the default review: %w", err)
		}
		return opened, nil
	})
	if err != nil {
		return err
	}
	return s.dateNotices(ctx)
}
