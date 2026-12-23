-- name: GetPublicAuctionByLotNumber :one
-- The public state of one lot. Public endpoints read the public_* views only.
SELECT *
FROM public_auctions
WHERE lot_number = $1;
