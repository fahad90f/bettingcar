-- The catalogue reads the views public_auctions and public_listings only: the views
-- are where the reserve value, the seller and the bidders are left out. Every query
-- here returns ids and counts; what a lot may say is built by internal/lotview.

-- name: SearchCatalogue :many
-- One page of the lots that match a set of catalogue filters, with the number of
-- matches in all. It is one statement, so the page and the total describe the same
-- moment. A page past the end still returns one row, which carries the total and no
-- lot.
--
-- The same statement decides whether one lot matches a saved search
-- (only_auction_id), so that an alert can never disagree with the search it was
-- saved from.
--
-- display_minor is the price a card shows (lotview's display_price): the highest
-- bid or the opening bid until there is a result, afterwards the sale price or the
-- final offer, and nothing for a lot that ended without a bid. The price filter and
-- the price sorts use it, so a lot with no price to show never matches a price.
--
-- The free-text terms are matched against "make model trim" in lower case: each
-- term must be part of it, or close to one of its words by trigram similarity,
-- which forgives a typing mistake in a word of four letters or more.
WITH lots AS (
  SELECT
    pa.auction_id, pa.lot_number, pa.phase, pa.result, pa.reserve_status, pa.currency,
    pa.starts_at, pa.ends_at, pa.published_at,
    COALESCE(pa.closed_at, pa.cancelled_at) AS ended_at,
    CASE WHEN pa.result IS NULL THEN COALESCE(pa.current_bid_minor, pa.opening_minor)
         ELSE COALESCE(pa.final_amount_minor, pa.current_bid_minor)
    END AS display_minor,
    pl.make, pl.model, pl.model_year, pl.pickup_city, pl.mileage_km,
    pl.transmission, pl.fuel_type, pl.body_type,
    lower(coalesce(pl.make, '') || ' ' || coalesce(pl.model, '') || ' ' || coalesce(pl.trim, '')) AS haystack
  FROM public_auctions pa
  JOIN public_listings pl ON pl.listing_id = pa.listing_id
),
matched AS (
  SELECT l.auction_id, l.lot_number, l.starts_at, l.ends_at, l.published_at, l.ended_at,
         l.display_minor, l.mileage_km, l.model_year
  FROM lots l
  WHERE l.phase = ANY(sqlc.arg(phases)::text[])
    AND (sqlc.narg(only_auction_id)::uuid IS NULL OR l.auction_id = sqlc.narg(only_auction_id)::uuid)
    AND (cardinality(sqlc.arg(results)::text[]) = 0 OR l.result = ANY(sqlc.arg(results)::text[]))
    AND (cardinality(sqlc.arg(makes)::text[]) = 0 OR lower(l.make) = ANY(sqlc.arg(makes)::text[]))
    AND (cardinality(sqlc.arg(models)::text[]) = 0 OR lower(l.model) = ANY(sqlc.arg(models)::text[]))
    AND (cardinality(sqlc.arg(cities)::text[]) = 0 OR lower(l.pickup_city) = ANY(sqlc.arg(cities)::text[]))
    AND (cardinality(sqlc.arg(fuel_types)::text[]) = 0 OR l.fuel_type = ANY(sqlc.arg(fuel_types)::text[]))
    AND (cardinality(sqlc.arg(body_types)::text[]) = 0 OR l.body_type = ANY(sqlc.arg(body_types)::text[]))
    AND (sqlc.narg(year_min)::integer IS NULL OR l.model_year >= sqlc.narg(year_min)::integer)
    AND (sqlc.narg(year_max)::integer IS NULL OR l.model_year <= sqlc.narg(year_max)::integer)
    AND (sqlc.narg(mileage_max)::integer IS NULL OR l.mileage_km <= sqlc.narg(mileage_max)::integer)
    AND (sqlc.narg(price_min_minor)::bigint IS NULL
         OR (l.currency = sqlc.arg(currency)::text AND l.display_minor >= sqlc.narg(price_min_minor)::bigint))
    AND (sqlc.narg(price_max_minor)::bigint IS NULL
         OR (l.currency = sqlc.arg(currency)::text AND l.display_minor <= sqlc.narg(price_max_minor)::bigint))
    AND (sqlc.narg(transmission)::text IS NULL
         OR (sqlc.narg(transmission)::text = 'manual') = (l.transmission = 'manual'))
    AND (sqlc.narg(reserve)::text IS NULL OR l.reserve_status = sqlc.narg(reserve)::text)
    AND NOT EXISTS (
      SELECT 1
      FROM unnest(sqlc.arg(terms)::text[]) AS term
      WHERE NOT (strpos(l.haystack, term) > 0
                 OR (char_length(term) >= 4 AND word_similarity(term, l.haystack) >= 0.5)))
),
page AS (
  SELECT m.auction_id,
         row_number() OVER (
           ORDER BY
             CASE WHEN sqlc.arg(sort)::text = 'ending_soon' THEN m.ends_at END ASC,
             CASE WHEN sqlc.arg(sort)::text = 'starting_soon' THEN m.starts_at END ASC,
             CASE WHEN sqlc.arg(sort)::text = 'recently_closed' THEN m.ended_at END DESC NULLS LAST,
             CASE WHEN sqlc.arg(sort)::text = 'newest' THEN m.published_at END DESC NULLS LAST,
             CASE WHEN sqlc.arg(sort)::text = 'price_asc' THEN m.display_minor END ASC NULLS LAST,
             CASE WHEN sqlc.arg(sort)::text = 'price_desc' THEN m.display_minor END DESC NULLS LAST,
             CASE WHEN sqlc.arg(sort)::text = 'mileage_asc' THEN m.mileage_km END ASC NULLS LAST,
             CASE WHEN sqlc.arg(sort)::text = 'year_desc' THEN m.model_year END DESC NULLS LAST,
             m.lot_number ASC
         ) AS position
  FROM matched m
  ORDER BY position
  LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset)
)
SELECT t.total::bigint AS total,
       COALESCE(p.auction_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS auction_id,
       (p.auction_id IS NOT NULL)::boolean AS has_lot
FROM (SELECT count(*) AS total FROM matched) t
LEFT JOIN page p ON true
ORDER BY p.position;

-- name: FacetSummary :one
-- The size of a catalogue view and the ranges its lots span. The price range is the
-- displayed price, as in SearchCatalogue, in the market currency. A range means
-- something only when its with_ count is above zero: a view without lots has no
-- ranges, and a view whose lots all ended without a bid has no price range.
SELECT
  count(*)::bigint AS total,
  count(pl.model_year)::bigint AS with_year,
  COALESCE(min(pl.model_year), 0)::integer AS year_min,
  COALESCE(max(pl.model_year), 0)::integer AS year_max,
  count(pl.mileage_km)::bigint AS with_mileage,
  COALESCE(min(pl.mileage_km), 0)::integer AS mileage_min,
  COALESCE(max(pl.mileage_km), 0)::integer AS mileage_max,
  (count(d.display_minor) FILTER (WHERE pa.currency = sqlc.arg(currency)::text))::bigint AS with_price,
  COALESCE(min(d.display_minor) FILTER (WHERE pa.currency = sqlc.arg(currency)::text), 0)::bigint AS price_min_minor,
  COALESCE(max(d.display_minor) FILTER (WHERE pa.currency = sqlc.arg(currency)::text), 0)::bigint AS price_max_minor
FROM public_auctions pa
JOIN public_listings pl ON pl.listing_id = pa.listing_id
CROSS JOIN LATERAL (
  SELECT CASE WHEN pa.result IS NULL THEN COALESCE(pa.current_bid_minor, pa.opening_minor)
              ELSE COALESCE(pa.final_amount_minor, pa.current_bid_minor)
         END AS display_minor
) d
WHERE pa.phase = ANY(sqlc.arg(phases)::text[]);

-- name: FacetMakeModels :many
-- Makes and their models with the number of lots, in alphabetical order. Spellings
-- that differ only in case are one value, shown the way most lots write it, because
-- the filter matches without regard to case.
SELECT
  (mode() WITHIN GROUP (ORDER BY pl.make))::text AS make,
  (mode() WITHIN GROUP (ORDER BY pl.model))::text AS model,
  count(*)::bigint AS lots
FROM public_auctions pa
JOIN public_listings pl ON pl.listing_id = pa.listing_id
WHERE pa.phase = ANY(sqlc.arg(phases)::text[])
  AND pl.make IS NOT NULL AND pl.model IS NOT NULL
GROUP BY lower(pl.make), lower(pl.model)
ORDER BY lower(pl.make), lower(pl.model);

-- name: FacetCities :many
SELECT (mode() WITHIN GROUP (ORDER BY pl.pickup_city))::text AS city, count(*)::bigint AS lots
FROM public_auctions pa
JOIN public_listings pl ON pl.listing_id = pa.listing_id
WHERE pa.phase = ANY(sqlc.arg(phases)::text[])
  AND pl.pickup_city IS NOT NULL
GROUP BY lower(pl.pickup_city)
ORDER BY lower(pl.pickup_city);

-- name: FacetBodyTypes :many
-- The most common value first; equal counts in alphabetical order.
SELECT pl.body_type::text AS value, count(*)::bigint AS lots
FROM public_auctions pa
JOIN public_listings pl ON pl.listing_id = pa.listing_id
WHERE pa.phase = ANY(sqlc.arg(phases)::text[])
  AND pl.body_type IS NOT NULL
GROUP BY pl.body_type
ORDER BY lots DESC, value;

-- name: FacetFuelTypes :many
SELECT pl.fuel_type::text AS value, count(*)::bigint AS lots
FROM public_auctions pa
JOIN public_listings pl ON pl.listing_id = pa.listing_id
WHERE pa.phase = ANY(sqlc.arg(phases)::text[])
  AND pl.fuel_type IS NOT NULL
GROUP BY pl.fuel_type
ORDER BY lots DESC, value;

-- name: FacetTransmissions :many
-- The two values of the transmission filter: manual, or any two-pedal transmission.
SELECT (CASE WHEN pl.transmission = 'manual' THEN 'manual' ELSE 'automatic' END)::text AS value,
       count(*)::bigint AS lots
FROM public_auctions pa
JOIN public_listings pl ON pl.listing_id = pa.listing_id
WHERE pa.phase = ANY(sqlc.arg(phases)::text[])
  AND pl.transmission IS NOT NULL
GROUP BY 1
ORDER BY lots DESC, value;

-- name: FacetReserveStatuses :many
-- Counted from the view's reserve_status, the only thing about a reserve that is
-- public. The reserve value is not a column of the view.
SELECT pa.reserve_status::text AS value, count(*)::bigint AS lots
FROM public_auctions pa
JOIN public_listings pl ON pl.listing_id = pa.listing_id
WHERE pa.phase = ANY(sqlc.arg(phases)::text[])
GROUP BY pa.reserve_status
ORDER BY lots DESC, value;

-- name: ListHomeLots :many
-- The lots of the home page, by section. A featured lot is one staff gave a rank:
-- the best-ranked one that is live or, when none is live, the next one to start.
-- Ending soon is open lots only: a lot whose deadline has passed is being
-- confirmed, not ending. Recent results are closed lots; a cancelled lot is no
-- result.
(SELECT 'featured_live'::text AS section, pa.auction_id, 1::bigint AS position
 FROM public_auctions pa
 WHERE pa.featured_rank IS NOT NULL AND pa.phase = 'live'
 ORDER BY pa.featured_rank, pa.ends_at, pa.lot_number
 LIMIT 1)
UNION ALL
(SELECT 'featured_upcoming'::text, pa.auction_id, 1::bigint
 FROM public_auctions pa
 WHERE pa.featured_rank IS NOT NULL AND pa.phase = 'upcoming'
 ORDER BY pa.starts_at, pa.featured_rank, pa.lot_number
 LIMIT 1)
UNION ALL
(SELECT 'ending_soon'::text, pa.auction_id, row_number() OVER (ORDER BY pa.ends_at, pa.lot_number)
 FROM public_auctions pa
 WHERE pa.phase = 'live'
 ORDER BY pa.ends_at, pa.lot_number
 LIMIT sqlc.arg(section_size)::integer)
UNION ALL
(SELECT 'upcoming'::text, pa.auction_id, row_number() OVER (ORDER BY pa.starts_at, pa.lot_number)
 FROM public_auctions pa
 WHERE pa.phase = 'upcoming'
 ORDER BY pa.starts_at, pa.lot_number
 LIMIT sqlc.arg(section_size)::integer)
UNION ALL
(SELECT 'recent_results'::text, pa.auction_id, row_number() OVER (ORDER BY pa.closed_at DESC, pa.lot_number)
 FROM public_auctions pa
 WHERE pa.phase = 'closed'
 ORDER BY pa.closed_at DESC, pa.lot_number
 LIMIT sqlc.arg(section_size)::integer)
ORDER BY 1, 3;

-- name: CountHomeLots :one
-- The sizes of the live and upcoming views, as the catalogue counts them.
SELECT
  count(*) FILTER (WHERE pa.phase IN ('live', 'confirming'))::bigint AS live,
  count(*) FILTER (WHERE pa.phase = 'upcoming')::bigint AS upcoming
FROM public_auctions pa
JOIN public_listings pl ON pl.listing_id = pa.listing_id;

-- name: GetPublicAuction :one
-- What this domain needs to know about a published lot before it lets someone act
-- on it. A draft has no row in the view.
SELECT pa.auction_id, pa.lot_number, pa.slug, pa.listing_id, pa.status, pa.phase, pa.currency,
       pa.bid_unit_minor, pa.fee_schedule_id, pa.starts_at, pa.ends_at, pa.current_bid_minor,
       pl.viewing_available
FROM public_auctions pa
JOIN public_listings pl ON pl.listing_id = pa.listing_id
WHERE pa.auction_id = $1;

-- name: ListSitemapLots :many
-- Every published lot that is not cancelled, in lot-number order. A page changes
-- when the lot is published, when bidding opens, with every bid and when it closes.
SELECT pa.lot_number, pa.slug, pa.phase,
       GREATEST(pa.published_at, pa.closed_at, lb.accepted_at,
                CASE WHEN pa.starts_at <= now() THEN pa.starts_at END)::timestamptz AS last_modified
FROM public_auctions pa
LEFT JOIN public_bids lb ON lb.auction_id = pa.auction_id AND lb.seq = pa.bid_count
WHERE pa.phase <> 'cancelled'
ORDER BY pa.lot_number
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountSitemapLots :one
SELECT count(*) FROM public_auctions pa WHERE pa.phase <> 'cancelled';

-- name: ListPhotoCredits :many
-- The credits of the images shown on public lot pages: one row for each lot and
-- each credit its published images carry, newest lot first. Only what the gallery
-- shows is counted (a published image with a category and a rendition), and an
-- image without a credit is not listed.
SELECT pa.auction_id,
       btrim(coalesce(m.credit_author, ''))::text AS credit_author,
       btrim(coalesce(m.credit_license, ''))::text AS credit_license,
       btrim(coalesce(m.credit_source_url, ''))::text AS credit_source_url,
       m.is_illustrative,
       count(*)::bigint AS image_count
FROM public_auctions pa
JOIN media_assets m ON m.listing_id = pa.listing_id
WHERE m.status = 'published'
  AND m.visibility = 'public_after_review'
  AND m.category IS NOT NULL
  AND m.derivatives <> '[]'::jsonb
  AND (btrim(coalesce(m.credit_author, '')) <> '' OR btrim(coalesce(m.credit_license, '')) <> '')
GROUP BY pa.auction_id, pa.lot_number, 2, 3, 4, m.is_illustrative
ORDER BY pa.lot_number DESC, 2, 3, 4, m.is_illustrative
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountPhotoCredits :one
SELECT count(*) FROM (
  SELECT 1
  FROM public_auctions pa
  JOIN media_assets m ON m.listing_id = pa.listing_id
  WHERE m.status = 'published'
    AND m.visibility = 'public_after_review'
    AND m.category IS NOT NULL
    AND m.derivatives <> '[]'::jsonb
    AND (btrim(coalesce(m.credit_author, '')) <> '' OR btrim(coalesce(m.credit_license, '')) <> '')
  GROUP BY pa.auction_id, btrim(coalesce(m.credit_author, '')), btrim(coalesce(m.credit_license, '')),
           btrim(coalesce(m.credit_source_url, '')), m.is_illustrative
) credits;
