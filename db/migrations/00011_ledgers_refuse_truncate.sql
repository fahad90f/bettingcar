-- +goose Up
-- The append-only records of settlements, consent, reviews and cases refused UPDATE
-- and DELETE, but not TRUNCATE, which row triggers do not see. The application's role
-- has no TRUNCATE right (00008); these triggers hold for the owner of the tables too,
-- as they already do for bids and the audit log.
-- +goose StatementBegin
DO $$
DECLARE
  ledger text;
BEGIN
  FOREACH ledger IN ARRAY ARRAY['terms_acceptances','listing_reviews','settlement_lines',
                                'invoices','payment_events','case_events'] LOOP
    EXECUTE format('CREATE TRIGGER %I BEFORE TRUNCATE ON %I
                    FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation()', ledger || '_no_truncate', ledger);
  END LOOP;
END
$$;
-- +goose StatementEnd

SELECT alder_apply_app_grants();

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE
  ledger text;
BEGIN
  FOREACH ledger IN ARRAY ARRAY['terms_acceptances','listing_reviews','settlement_lines',
                                'invoices','payment_events','case_events'] LOOP
    EXECUTE format('DROP TRIGGER %I ON %I', ledger || '_no_truncate', ledger);
  END LOOP;
END
$$;
-- +goose StatementEnd
