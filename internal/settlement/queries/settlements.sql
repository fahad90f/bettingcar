-- name: GetSettlement :one
-- A settlement with its parties, frozen amounts and state.
SELECT id, auction_id, buyer_user_id, seller_user_id, currency, hammer_minor,
       buyer_total_minor, seller_net_minor, status, payout_status, payment_due_at, created_at
FROM settlements
WHERE id = $1;
