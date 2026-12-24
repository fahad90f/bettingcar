-- name: ListUserRefs :many
-- What names an account in a staff view. Nothing else about the account is read.
SELECT u.id, u.display_name, u.email
FROM users u
WHERE u.id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: ListAuctionRefs :many
-- What names a lot in a staff view, drafts included. The reserve is never selected.
SELECT a.id, a.lot_number, a.slug, a.status, l.model_year, l.make, l.model, l.trim
FROM auctions a
JOIN listings l ON l.id = a.listing_id
WHERE a.id = ANY(sqlc.arg(auction_ids)::uuid[]);

-- name: ListSettlementRefs :many
SELECT s.id, s.status, s.payout_status
FROM settlements s
WHERE s.id = ANY(sqlc.arg(settlement_ids)::uuid[]);

-- name: ListStaffRoles :many
-- The roles of an account that is active. An account that is suspended or closed, or
-- holds no role, yields no rows.
SELECT r.role
FROM staff_roles r
JOIN users u ON u.id = r.user_id
WHERE r.user_id = $1 AND u.status = 'active'
ORDER BY r.role;
