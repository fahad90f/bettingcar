-- name: ListAdminSettlements :many
-- By payment deadline, earliest first.
SELECT sqlc.embed(s),
       a.lot_number, a.slug, a.status AS auction_status,
       l.model_year, l.make, l.model, l.trim,
       bu.display_name AS buyer_display_name, bu.email AS buyer_email,
       su.display_name AS seller_display_name, su.email AS seller_email,
       (SELECT count(*) FROM cases c
        WHERE c.settlement_id = s.id AND c.status IN ('open', 'in_review', 'awaiting_approval')) AS open_cases
FROM settlements s
JOIN auctions a ON a.id = s.auction_id
JOIN listings l ON l.id = s.listing_id
JOIN users bu ON bu.id = s.buyer_user_id
JOIN users su ON su.id = s.seller_user_id
WHERE (sqlc.narg('status')::text IS NULL OR s.status = sqlc.narg('status'))
  AND (sqlc.narg('payout_status')::text IS NULL OR s.payout_status = sqlc.narg('payout_status'))
  AND (sqlc.narg('pattern')::text IS NULL
       OR a.lot_number = sqlc.narg('lot_number')::integer
       OR EXISTS (SELECT 1 FROM invoices i WHERE i.settlement_id = s.id AND i.number ILIKE sqlc.narg('pattern'))
       OR bu.display_name ILIKE sqlc.narg('pattern') OR bu.legal_name ILIKE sqlc.narg('pattern')
       OR bu.email::text ILIKE sqlc.narg('pattern')
       OR su.display_name ILIKE sqlc.narg('pattern') OR su.legal_name ILIKE sqlc.narg('pattern')
       OR su.email::text ILIKE sqlc.narg('pattern'))
ORDER BY s.payment_due_at, s.id
LIMIT @page_limit OFFSET @page_offset;

-- name: CountAdminSettlements :one
SELECT count(*)
FROM settlements s
JOIN auctions a ON a.id = s.auction_id
JOIN users bu ON bu.id = s.buyer_user_id
JOIN users su ON su.id = s.seller_user_id
WHERE (sqlc.narg('status')::text IS NULL OR s.status = sqlc.narg('status'))
  AND (sqlc.narg('payout_status')::text IS NULL OR s.payout_status = sqlc.narg('payout_status'))
  AND (sqlc.narg('pattern')::text IS NULL
       OR a.lot_number = sqlc.narg('lot_number')::integer
       OR EXISTS (SELECT 1 FROM invoices i WHERE i.settlement_id = s.id AND i.number ILIKE sqlc.narg('pattern'))
       OR bu.display_name ILIKE sqlc.narg('pattern') OR bu.legal_name ILIKE sqlc.narg('pattern')
       OR bu.email::text ILIKE sqlc.narg('pattern')
       OR su.display_name ILIKE sqlc.narg('pattern') OR su.legal_name ILIKE sqlc.narg('pattern')
       OR su.email::text ILIKE sqlc.narg('pattern'));

-- name: ListAuctionRefs :many
-- What names an auction in a staff view.
SELECT a.id AS auction_id, a.lot_number, a.slug, a.status, l.model_year, l.make, l.model, l.trim
FROM auctions a
JOIN listings l ON l.id = a.listing_id
WHERE a.id = ANY(@auction_ids::uuid[]);

-- name: HasStakeInSale :one
-- Whether an account is a party to a sale: its buyer, its seller or somebody on the
-- seller's team. Such a member of staff does not decide about it.
SELECT EXISTS (
  SELECT 1 FROM settlements s
  WHERE s.id = @settlement_id
    AND (s.buyer_user_id = @user_id OR s.seller_user_id = @user_id
         OR EXISTS (SELECT 1 FROM seller_team_members t
                    WHERE t.seller_user_id = s.seller_user_id AND t.member_user_id = @user_id)));
