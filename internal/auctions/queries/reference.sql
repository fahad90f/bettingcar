-- Legal documents and fee schedules: reference data that changes only when a
-- deployment publishes a new version.

-- name: ListCurrentTerms :many
-- The published version of each kind, without the text, in the order of the
-- contract's TermsKind enumeration.
SELECT t.kind, t.version, t.title, t.needs_legal_review, t.status, t.published_at
FROM terms_versions t
WHERE t.status = 'published'
ORDER BY array_position(ARRAY['buyer_terms', 'seller_terms', 'auction_rules', 'privacy_notice'], t.kind);

-- name: ListTermsVersions :many
-- The current version of a kind and the versions it superseded, newest first. A
-- draft is never served.
SELECT t.kind, t.version, t.title, t.needs_legal_review, t.status, t.published_at
FROM terms_versions t
WHERE t.kind = sqlc.arg(kind) AND t.status <> 'draft'
ORDER BY t.published_at DESC, t.version DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountTermsVersions :one
SELECT count(*) FROM terms_versions t WHERE t.kind = sqlc.arg(kind) AND t.status <> 'draft';

-- name: GetTermsVersion :one
-- One version with its text. An auction keeps the version it was published with,
-- so a superseded version stays readable; a draft does not exist for the public.
SELECT t.kind, t.version, t.title, t.needs_legal_review, t.status, t.published_at,
       t.body_markdown, t.content_sha256
FROM terms_versions t
WHERE t.kind = sqlc.arg(kind) AND t.version = sqlc.arg(version) AND t.status <> 'draft';

-- name: GetFeeSchedulePublishedAt :one
SELECT f.published_at FROM fee_schedules f WHERE f.id = $1 AND f.status = 'published';
