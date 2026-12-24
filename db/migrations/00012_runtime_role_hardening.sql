-- +goose Up
-- Two corrections for a service that runs as the group role "alder_app" (00008)
-- instead of as the owner of the tables.

-- The readiness probe compares the applied migrations with the ones a build was
-- compiled with. The bookkeeping table stays closed to the runtime role; this gives
-- it the applied versions and nothing else.
-- +goose StatementBegin
CREATE FUNCTION alder_applied_migrations() RETURNS SETOF bigint
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
  SELECT DISTINCT version_id FROM public.goose_db_version WHERE is_applied
$$;
-- +goose StatementEnd

-- A bid must be decided at the current database time. Demo data is the exception,
-- under the setting alder.seed_mode, which any role can switch on for itself. It
-- counts only for the owner of the ledger, so that a runtime role cannot date a bid
-- back to before a deadline that has passed.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION alder_seed_mode() RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT coalesce(current_setting('alder.seed_mode', true), '') = 'on'
     AND pg_has_role(current_user, (SELECT relowner FROM pg_class WHERE oid = 'public.bids'::regclass), 'USAGE')
$$;
-- +goose StatementEnd

SELECT alder_apply_app_grants();

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION alder_seed_mode() RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT coalesce(current_setting('alder.seed_mode', true), '') = 'on'
$$;
-- +goose StatementEnd
DROP FUNCTION alder_applied_migrations();

SELECT alder_apply_app_grants();
