-- name: SearchRecords :many
-- One page of the records a staff search matches, grouped by type and newest first
-- within a type. Each kind of match has its own argument, and an argument that is
-- NULL (or an empty list) matches nothing. Private identifiers are compared whole:
-- an email address and a phone number by equality, a chassis number through its
-- keyed index. What is selected only names a record; nothing private is returned.
-- total is the number of matches, repeated on every row.
WITH matches AS (
  SELECT 1 AS type_rank, 'user'::text AS record_type, u.id AS record_id,
         u.display_name AS label, u.email::text AS party, NULL::text AS place,
         NULL::integer AS model_year, NULL::text AS make, NULL::text AS model, NULL::text AS trim,
         u.status AS record_status, NULL::integer AS lot_number, NULL::integer AS case_number,
         u.created_at AS sort_at
  FROM users u
  WHERE sqlc.arg(include_users)::boolean
    AND (u.email = sqlc.narg(email)::citext
         OR u.phone_e164 = ANY(sqlc.arg(phones)::text[])
         OR u.display_name ILIKE sqlc.narg(pattern)::text
         OR u.legal_name ILIKE sqlc.narg(pattern)::text)
  UNION ALL
  SELECT 2, 'listing', l.id,
         NULL, lu.display_name, l.pickup_city,
         l.model_year, l.make, l.model, l.trim,
         l.status, la.lot_number, NULL,
         l.created_at
  FROM listings l
  JOIN users lu ON lu.id = l.seller_user_id
  LEFT JOIN auctions la ON la.listing_id = l.id
  WHERE sqlc.arg(include_listings)::boolean
    AND (la.lot_number = sqlc.narg(number)::integer
         OR l.vin_hmac = sqlc.narg(vin_hmac)::bytea
         OR l.vin_last6 = sqlc.narg(vin_last6)::text
         OR lower(coalesce(l.make, '') || ' ' || coalesce(l.model, '') || ' ' || coalesce(l.trim, ''))
            LIKE sqlc.narg(pattern)::text)
  UNION ALL
  SELECT 3, 'auction', a.id,
         NULL, au.display_name, al.pickup_city,
         al.model_year, al.make, al.model, al.trim,
         a.status, a.lot_number, NULL,
         a.created_at
  FROM auctions a
  JOIN listings al ON al.id = a.listing_id
  JOIN users au ON au.id = a.seller_user_id
  WHERE sqlc.arg(include_auctions)::boolean
    AND (a.lot_number = sqlc.narg(number)::integer
         OR lower(coalesce(al.make, '') || ' ' || coalesce(al.model, '') || ' ' || coalesce(al.trim, ''))
            LIKE sqlc.narg(pattern)::text)
  UNION ALL
  SELECT 4, 'settlement', s.id,
         NULL, sb.display_name, NULL,
         sl.model_year, sl.make, sl.model, sl.trim,
         s.status, sa.lot_number, NULL,
         s.created_at
  FROM settlements s
  JOIN auctions sa ON sa.id = s.auction_id
  JOIN listings sl ON sl.id = s.listing_id
  JOIN users sb ON sb.id = s.buyer_user_id
  WHERE sqlc.arg(include_settlements)::boolean
    AND (sa.lot_number = sqlc.narg(number)::integer
         OR EXISTS (SELECT 1 FROM invoices i
                     WHERE i.settlement_id = s.id AND upper(i.number) = upper(sqlc.narg(document_number)::text)))
  UNION ALL
  SELECT 5, 'case', c.id,
         c.title, c.type, NULL,
         NULL, NULL, NULL, NULL,
         c.status, NULL, c.case_number,
         c.created_at
  FROM cases c
  WHERE c.type = ANY(sqlc.arg(case_types)::text[])
    AND (c.case_number = sqlc.narg(number)::integer
         OR c.title ILIKE sqlc.narg(pattern)::text)
)
SELECT m.record_type, m.record_id,
       COALESCE(m.label, '')::text AS label, COALESCE(m.party, '')::text AS party, m.place,
       m.model_year, m.make, m.model, m.trim,
       m.record_status, m.lot_number, m.case_number,
       count(*) OVER () AS total
FROM matches m
ORDER BY m.type_rank, m.sort_at DESC, m.record_id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);
