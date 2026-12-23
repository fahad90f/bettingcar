-- +goose Up
-- Least-privilege grants for the runtime role.
--
-- Migrations run as the schema owner. The API and workers should connect as a member
-- of the group role "alder_app", which can read and write application data but cannot
-- change the schema, and has no UPDATE/DELETE/TRUNCATE on append-only records. The
-- triggers remain the backstop for every role, including the owner.
--
-- The role is created by a database administrator (see docs/deployment.md). When it
-- does not exist, for example in a throwaway local database, this migration is a no-op.

-- +goose StatementBegin
CREATE FUNCTION alder_apply_app_grants() RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  append_only text[] := ARRAY[
    'audit_log','bids','bid_commands','auction_events','auction_outcomes','auction_bidders',
    'terms_acceptances','listing_reviews','settlement_lines','invoices','payment_events','case_events'];
  t text;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'alder_app') THEN
    RETURN;
  END IF;
  EXECUTE 'GRANT USAGE ON SCHEMA public TO alder_app';
  EXECUTE 'GRANT USAGE ON SCHEMA sandbox_psp TO alder_app';
  EXECUTE 'GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO alder_app';
  EXECUTE 'GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA sandbox_psp TO alder_app';
  EXECUTE 'GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO alder_app';
  EXECUTE 'REVOKE TRUNCATE, REFERENCES, TRIGGER ON ALL TABLES IN SCHEMA public FROM alder_app';
  FOREACH t IN ARRAY append_only LOOP
    EXECUTE format('REVOKE UPDATE, DELETE ON TABLE public.%I FROM alder_app', t);
  END LOOP;
  -- Published fee schedules and terms are reference data: the runtime role may add
  -- versions (via bootstrap) but never rewrite them. The immutability triggers also apply.
  EXECUTE 'REVOKE DELETE ON TABLE public.fee_schedules, public.terms_versions FROM alder_app';
  -- The goose bookkeeping table belongs to the migration role alone.
  IF to_regclass('public.goose_db_version') IS NOT NULL THEN
    EXECUTE 'REVOKE ALL ON TABLE public.goose_db_version FROM alder_app';
  END IF;
END
$$;
-- +goose StatementEnd

SELECT alder_apply_app_grants();

-- +goose Down
DROP FUNCTION alder_apply_app_grants();
