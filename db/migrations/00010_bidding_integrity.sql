-- +goose Up
-- Two gaps in what the schema enforces about auctions.
--
-- 1. bids and audit_log refuse TRUNCATE; the other append-only records of an auction
--    refused UPDATE and DELETE only, and row triggers do not see a TRUNCATE. Where the
--    application connects as the schema owner, one statement could empty them.
-- 2. A cancellation is an outcome like the others, but its row was accepted for a lot
--    whose bidding had opened without the approval of a second person, and after the
--    deadline. The auction row itself was protected; the outcome alone was enough to
--    tell the public the lot was cancelled while it still took bids, and to keep the
--    closing worker from ever recording the sale.

CREATE TRIGGER bid_commands_no_truncate BEFORE TRUNCATE ON bid_commands
  FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();
CREATE TRIGGER auction_events_no_truncate BEFORE TRUNCATE ON auction_events
  FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();
CREATE TRIGGER auction_outcomes_no_truncate BEFORE TRUNCATE ON auction_outcomes
  FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();
CREATE TRIGGER auction_bidders_no_truncate BEFORE TRUNCATE ON auction_bidders
  FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION auction_outcomes_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  a auctions%ROWTYPE;
  expected text;
  decided timestamptz;
BEGIN
  SELECT * INTO a FROM auctions WHERE id = NEW.auction_id FOR UPDATE;
  IF a.status NOT IN ('scheduled','live') THEN
    RAISE EXCEPTION 'auction % cannot receive an outcome in status %', a.id, a.status USING ERRCODE = 'check_violation';
  END IF;
  decided := clock_timestamp();
  IF NEW.result = 'cancelled' THEN
    IF NEW.winning_bid_id IS NOT NULL OR NEW.winner_user_id IS NOT NULL THEN
      RAISE EXCEPTION 'a cancelled auction has no winner' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.final_amount_minor IS NOT NULL AND NEW.final_amount_minor IS DISTINCT FROM a.current_bid_minor THEN
      RAISE EXCEPTION 'the amount recorded with a cancellation must be the highest accepted bid' USING ERRCODE = 'check_violation';
    END IF;
    -- From the deadline on the result follows from the ledger, recorded or not.
    IF decided >= a.ends_at THEN
      RAISE EXCEPTION 'auction % has passed its deadline % and can no longer be cancelled', a.id, a.ends_at USING ERRCODE = 'check_violation';
    END IF;
    -- A lot that has opened for bidding needs two distinct authorised staff members,
    -- as auctions_guard demands of the auction row.
    IF (a.status = 'live' OR decided >= a.starts_at)
       AND NOT EXISTS (SELECT 1 FROM dual_approvals d
                       WHERE d.action = 'cancel_live_auction' AND d.target_id = a.id AND d.status = 'approved'
                         AND d.decided_by IS NOT NULL AND d.decided_by <> d.requested_by) THEN
      RAISE EXCEPTION 'cancelling live auction % requires an approved two-person approval', a.id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
  END IF;
  IF decided < a.ends_at THEN
    RAISE EXCEPTION 'auction % cannot close before its deadline %', a.id, a.ends_at USING ERRCODE = 'check_violation';
  END IF;
  expected := CASE
    WHEN a.bid_count = 0 THEN 'unsold_no_bids'
    WHEN a.reserve_minor IS NOT NULL AND a.current_bid_minor < a.reserve_minor THEN 'unsold_reserve_not_met'
    ELSE 'sold' END;
  IF NEW.result <> expected THEN
    RAISE EXCEPTION 'outcome % does not follow from the bid ledger (expected %)', NEW.result, expected USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.final_amount_minor IS DISTINCT FROM a.current_bid_minor THEN
    RAISE EXCEPTION 'final amount must equal the highest accepted bid' USING ERRCODE = 'check_violation';
  END IF;
  IF expected = 'sold'
     AND (NEW.winning_bid_id IS DISTINCT FROM a.current_bid_id OR NEW.winner_user_id IS DISTINCT FROM a.leader_user_id) THEN
    RAISE EXCEPTION 'the winner must be the highest accepted bid' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

SELECT alder_apply_app_grants();

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION auction_outcomes_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  a auctions%ROWTYPE;
  expected text;
BEGIN
  SELECT * INTO a FROM auctions WHERE id = NEW.auction_id FOR UPDATE;
  IF a.status NOT IN ('scheduled','live') THEN
    RAISE EXCEPTION 'auction % cannot receive an outcome in status %', a.id, a.status USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.result = 'cancelled' THEN
    IF NEW.winning_bid_id IS NOT NULL OR NEW.winner_user_id IS NOT NULL THEN
      RAISE EXCEPTION 'a cancelled auction has no winner' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
  END IF;
  IF clock_timestamp() < a.ends_at THEN
    RAISE EXCEPTION 'auction % cannot close before its deadline %', a.id, a.ends_at USING ERRCODE = 'check_violation';
  END IF;
  expected := CASE
    WHEN a.bid_count = 0 THEN 'unsold_no_bids'
    WHEN a.reserve_minor IS NOT NULL AND a.current_bid_minor < a.reserve_minor THEN 'unsold_reserve_not_met'
    ELSE 'sold' END;
  IF NEW.result <> expected THEN
    RAISE EXCEPTION 'outcome % does not follow from the bid ledger (expected %)', NEW.result, expected USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.final_amount_minor IS DISTINCT FROM a.current_bid_minor THEN
    RAISE EXCEPTION 'final amount must equal the highest accepted bid' USING ERRCODE = 'check_violation';
  END IF;
  IF expected = 'sold'
     AND (NEW.winning_bid_id IS DISTINCT FROM a.current_bid_id OR NEW.winner_user_id IS DISTINCT FROM a.leader_user_id) THEN
    RAISE EXCEPTION 'the winner must be the highest accepted bid' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
DROP TRIGGER auction_bidders_no_truncate ON auction_bidders;
DROP TRIGGER auction_outcomes_no_truncate ON auction_outcomes;
DROP TRIGGER auction_events_no_truncate ON auction_events;
DROP TRIGGER bid_commands_no_truncate ON bid_commands;

SELECT alder_apply_app_grants();
