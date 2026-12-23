-- +goose Up
-- Versioned fee schedules and legal terms. A published row is immutable; every
-- auction references exactly one of each, frozen at publication.

CREATE TABLE fee_schedules (
  id                          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  code                        text NOT NULL,
  version                     integer NOT NULL CHECK (version > 0),
  label                       text NOT NULL,
  currency                    char(3) NOT NULL,
  -- Buyer side
  buyer_fee_bps               integer NOT NULL CHECK (buyer_fee_bps BETWEEN 0 AND 10000),
  buyer_fee_min_minor         bigint NOT NULL DEFAULT 0 CHECK (buyer_fee_min_minor >= 0),
  buyer_fee_max_minor         bigint,
  buyer_taxes                 jsonb NOT NULL DEFAULT '[]',  -- [{code,label,base:"buyer_fee"|"hammer",rate_bps}]
  -- Seller side
  seller_commission_bps       integer NOT NULL CHECK (seller_commission_bps BETWEEN 0 AND 10000),
  seller_commission_min_minor bigint NOT NULL DEFAULT 0 CHECK (seller_commission_min_minor >= 0),
  seller_commission_max_minor bigint,
  seller_fixed_fees           jsonb NOT NULL DEFAULT '[]',  -- [{code,label,amount_minor}]
  seller_taxes                jsonb NOT NULL DEFAULT '[]',  -- [{code,label,base:"seller_commission"|"hammer",rate_bps}]
  -- Rounding: every computed charge is rounded half-up to a multiple of rounding_unit_minor.
  rounding_mode               text NOT NULL DEFAULT 'half_up' CHECK (rounding_mode IN ('half_up')),
  rounding_unit_minor         integer NOT NULL DEFAULT 1 CHECK (rounding_unit_minor > 0),
  payment_window_hours        integer NOT NULL CHECK (payment_window_hours > 0),
  -- Deposits are optional and disabled by default.
  deposit_enabled             boolean NOT NULL DEFAULT false,
  deposit_minor               bigint,
  deposit_rules_markdown      text,
  excluded_costs              jsonb NOT NULL DEFAULT '[]',  -- costs outside the platform total, e.g. transfer fees
  is_sample                   boolean NOT NULL DEFAULT false,
  status                      text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published','retired')),
  published_at                timestamptz,
  created_at                  timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT fee_schedules_code_version_key UNIQUE (code, version),
  CONSTRAINT fee_schedules_buyer_max CHECK (buyer_fee_max_minor IS NULL OR buyer_fee_max_minor >= buyer_fee_min_minor),
  CONSTRAINT fee_schedules_seller_max CHECK (seller_commission_max_minor IS NULL OR seller_commission_max_minor >= seller_commission_min_minor),
  CONSTRAINT fee_schedules_deposit CHECK (
    NOT deposit_enabled OR (deposit_minor IS NOT NULL AND deposit_minor > 0 AND deposit_rules_markdown IS NOT NULL)),
  CONSTRAINT fee_schedules_published CHECK ((status = 'draft') = (published_at IS NULL))
);

-- +goose StatementBegin
CREATE FUNCTION fee_schedules_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    IF OLD.status <> 'draft' THEN
      RAISE EXCEPTION 'published fee schedule % v% cannot be deleted', OLD.code, OLD.version
        USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN OLD;
  END IF;
  IF OLD.status <> 'draft' THEN
    -- Only retirement is permitted once published.
    IF (to_jsonb(NEW) - 'status') IS DISTINCT FROM (to_jsonb(OLD) - 'status')
       OR NEW.status NOT IN (OLD.status, 'retired') THEN
      RAISE EXCEPTION 'fee schedule % v% is published and immutable', OLD.code, OLD.version
        USING ERRCODE = 'restrict_violation';
    END IF;
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER fee_schedules_immutable BEFORE UPDATE OR DELETE ON fee_schedules
  FOR EACH ROW EXECUTE FUNCTION fee_schedules_guard();

CREATE TABLE terms_versions (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  kind             text NOT NULL CHECK (kind IN ('buyer_terms','seller_terms','auction_rules','privacy_notice')),
  version          text NOT NULL,
  title            text NOT NULL,
  body_markdown    text NOT NULL,
  content_sha256   bytea NOT NULL,
  needs_legal_review boolean NOT NULL DEFAULT true,  -- draft policy text flagged for review before launch
  status           text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published','superseded')),
  published_at     timestamptz,
  created_at       timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT terms_versions_kind_version_key UNIQUE (kind, version),
  CONSTRAINT terms_versions_published CHECK ((status = 'draft') = (published_at IS NULL))
);
-- At most one current published version per kind.
CREATE UNIQUE INDEX terms_versions_current_key ON terms_versions (kind) WHERE status = 'published';

-- +goose StatementBegin
CREATE FUNCTION terms_versions_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    IF OLD.status <> 'draft' THEN
      RAISE EXCEPTION 'published terms % % cannot be deleted', OLD.kind, OLD.version
        USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN OLD;
  END IF;
  IF OLD.status <> 'draft' THEN
    IF (to_jsonb(NEW) - 'status') IS DISTINCT FROM (to_jsonb(OLD) - 'status')
       OR NEW.status NOT IN (OLD.status, 'superseded') THEN
      RAISE EXCEPTION 'terms % % are published and immutable', OLD.kind, OLD.version
        USING ERRCODE = 'restrict_violation';
    END IF;
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER terms_versions_immutable BEFORE UPDATE OR DELETE ON terms_versions
  FOR EACH ROW EXECUTE FUNCTION terms_versions_guard();

-- Who accepted which version, and when.
CREATE TABLE terms_acceptances (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id          uuid NOT NULL REFERENCES users(id),
  terms_version_id uuid NOT NULL REFERENCES terms_versions(id),
  accepted_at      timestamptz NOT NULL DEFAULT now(),
  ip               inet,
  user_agent       text,
  CONSTRAINT terms_acceptances_user_version_key UNIQUE (user_id, terms_version_id)
);
CREATE TRIGGER terms_acceptances_append_only BEFORE UPDATE OR DELETE ON terms_acceptances
  FOR EACH ROW EXECUTE FUNCTION forbid_mutation();

-- +goose Down
DROP TABLE terms_acceptances;
DROP TABLE terms_versions;
DROP FUNCTION terms_versions_guard();
DROP TABLE fee_schedules;
DROP FUNCTION fee_schedules_guard();
