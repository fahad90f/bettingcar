-- +goose Up
-- Sellers, vehicle listings (the seller submission), media and the evidence that
-- describes a vehicle's condition. Material details freeze when the auction is published.

CREATE TABLE seller_profiles (
  user_id               uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  seller_type           text NOT NULL DEFAULT 'individual' CHECK (seller_type IN ('individual','dealer')),
  legal_name            text,
  business_name         text,
  national_id_encrypted bytea,
  national_id_hmac      bytea,
  national_id_last4     text,
  address_line          text,
  city                  text,
  id_document_asset_id  uuid,               -- FK added below
  status                text NOT NULL DEFAULT 'draft'
                        CHECK (status IN ('draft','pending','verified','rejected','suspended')),
  submitted_at          timestamptz,
  decided_at            timestamptz,
  decided_by            uuid REFERENCES users(id),
  decision_reason       text,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX seller_profiles_status_idx ON seller_profiles (status, submitted_at);
CREATE TRIGGER seller_profiles_set_updated_at BEFORE UPDATE ON seller_profiles
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Accounts associated with a seller (agents, dealership staff). They may never bid
-- on that seller's lots.
CREATE TABLE seller_team_members (
  seller_user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  member_user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role           text NOT NULL DEFAULT 'agent' CHECK (role IN ('agent','staff')),
  added_at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (seller_user_id, member_user_id),
  CONSTRAINT seller_team_members_distinct CHECK (seller_user_id <> member_user_id)
);
CREATE INDEX seller_team_members_member_idx ON seller_team_members (member_user_id);

-- Where sale proceeds are sent. A new or changed destination only becomes active
-- through a two-person approval (see dual_approvals).
CREATE TABLE payout_destinations (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seller_user_id  uuid NOT NULL REFERENCES users(id),
  method          text NOT NULL DEFAULT 'bank_transfer' CHECK (method IN ('bank_transfer')),
  bank_name       text NOT NULL,
  account_title   text NOT NULL,
  iban_encrypted  bytea NOT NULL,
  iban_hmac       bytea NOT NULL,
  iban_last4      text NOT NULL,
  status          text NOT NULL DEFAULT 'pending_approval'
                  CHECK (status IN ('pending_approval','active','superseded','rejected','withdrawn')),
  approval_id     uuid,                     -- FK to dual_approvals added in 00007
  requested_at    timestamptz NOT NULL DEFAULT now(),
  activated_at    timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX payout_destinations_one_active ON payout_destinations (seller_user_id) WHERE status = 'active';
CREATE UNIQUE INDEX payout_destinations_one_pending ON payout_destinations (seller_user_id) WHERE status = 'pending_approval';
CREATE TRIGGER payout_destinations_set_updated_at BEFORE UPDATE ON payout_destinations
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------------
-- Listings: one row per submission of a vehicle. Drafts are sparse; completeness is
-- validated by the application on submit.
-- ---------------------------------------------------------------------------
CREATE TABLE listings (
  id                        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seller_user_id            uuid NOT NULL REFERENCES users(id),
  status                    text NOT NULL DEFAULT 'draft'
                            CHECK (status IN ('draft','submitted','changes_requested','approved',
                                              'in_auction','completed','withdrawn','rejected','cancelled')),
  revision                  integer NOT NULL DEFAULT 0,   -- incremented on each (re)submission
  version                   integer NOT NULL DEFAULT 1,   -- optimistic lock for autosave
  draft_step                text,                         -- last wizard step the seller reached

  -- Vehicle identity (confidential in full)
  vin_encrypted             bytea,
  vin_hmac                  bytea,                        -- keyed blind index: duplicate detection without plaintext
  vin_last6                 text,
  registration_no_encrypted bytea,
  registration_no_hmac      bytea,
  registration_region       text,                         -- public: e.g. "Punjab (Lahore)"
  registration_year         integer,
  registration_status       text CHECK (registration_status IN ('registered','unregistered','applied_for')),

  -- Specification
  make                      text,
  model                     text,
  trim                      text,
  model_year                integer CHECK (model_year BETWEEN 1900 AND 2100),
  body_type                 text CHECK (body_type IN ('sedan','hatchback','suv','crossover','pickup','coupe','convertible','wagon','van','other')),
  fuel_type                 text CHECK (fuel_type IN ('petrol','diesel','hybrid','plug_in_hybrid','electric','cng','lpg','other')),
  transmission              text CHECK (transmission IN ('manual','automatic','cvt','automated_manual','dual_clutch')),
  drivetrain                text CHECK (drivetrain IN ('fwd','rwd','awd','4wd')),
  engine_cc                 integer CHECK (engine_cc IS NULL OR engine_cc BETWEEN 0 AND 20000),
  exterior_color            text,
  interior_color            text,
  seats                     integer CHECK (seats IS NULL OR seats BETWEEN 1 AND 20),
  assembly                  text CHECK (assembly IN ('local','imported')),
  mileage_km                integer CHECK (mileage_km IS NULL OR mileage_km >= 0),

  -- Ownership, authority and history (seller statements unless verified separately)
  authority_to_sell         text CHECK (authority_to_sell IN ('registered_owner','authorised_agent','dealer_stock')),
  owners_count              integer CHECK (owners_count IS NULL OR owners_count >= 1),  -- NULL is shown as "Unknown"
  ownership_notes           text,
  accident_history          text CHECK (accident_history IN ('none_declared','declared','unknown')),
  lien_status               text CHECK (lien_status IN ('none_declared','declared','unknown')),
  service_history_summary   text,
  seller_description        text,
  known_faults_summary      text,

  -- Collection
  pickup_city               text,
  pickup_address_private    text,                         -- shared only inside a settlement
  viewing_available         boolean NOT NULL DEFAULT false,
  viewing_notes             text,

  -- Reserve and schedule proposal
  reserve_choice            text CHECK (reserve_choice IN ('no_reserve','reserve')),
  reserve_minor             bigint CHECK (reserve_minor IS NULL OR reserve_minor > 0),  -- confidential
  proposed_opening_minor    bigint CHECK (proposed_opening_minor IS NULL OR proposed_opening_minor > 0),
  proposed_start_at         timestamptz,
  proposed_duration_days    integer CHECK (proposed_duration_days IS NULL OR proposed_duration_days BETWEEN 1 AND 30),
  estimate_sale_minor       bigint,                       -- sale price the seller used for the proceeds estimate
  seller_terms_version_id   uuid REFERENCES terms_versions(id),
  seller_terms_accepted_at  timestamptz,

  -- Workflow
  submitted_at              timestamptz,
  approved_at               timestamptz,
  approved_by               uuid REFERENCES users(id),
  frozen_at                 timestamptz,                  -- set when the auction is published
  relisted_from_listing_id  uuid REFERENCES listings(id),
  closed_reason             text,
  is_demo                   boolean NOT NULL DEFAULT false,
  created_at                timestamptz NOT NULL DEFAULT now(),
  updated_at                timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT listings_reserve_consistent CHECK (
    reserve_choice IS DISTINCT FROM 'no_reserve' OR reserve_minor IS NULL)
);
-- One active listing per vehicle.
CREATE UNIQUE INDEX listings_active_vehicle_key ON listings (vin_hmac)
  WHERE vin_hmac IS NOT NULL AND status IN ('submitted','changes_requested','approved','in_auction');
CREATE INDEX listings_seller_idx ON listings (seller_user_id, updated_at DESC);
CREATE INDEX listings_status_idx ON listings (status, submitted_at);
CREATE INDEX listings_make_model_idx ON listings (lower(make), lower(model));
CREATE INDEX listings_search_trgm_idx ON listings USING gin (
  (lower(coalesce(make,'') || ' ' || coalesce(model,'') || ' ' || coalesce(trim,''))) gin_trgm_ops);
CREATE TRIGGER listings_set_updated_at BEFORE UPDATE ON listings
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Once frozen, only workflow columns may change. A material error is corrected by an
-- audited cancellation and a relisting (a new row with relisted_from_listing_id).
-- +goose StatementBegin
CREATE FUNCTION listings_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  workflow_cols text[] := ARRAY['status','updated_at','version','closed_reason','draft_step'];
BEGIN
  IF TG_OP = 'DELETE' THEN
    IF OLD.status <> 'draft' THEN
      RAISE EXCEPTION 'listing % has been submitted and cannot be deleted', OLD.id
        USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN OLD;
  END IF;
  IF OLD.frozen_at IS NOT NULL
     AND (to_jsonb(NEW) - workflow_cols) IS DISTINCT FROM (to_jsonb(OLD) - workflow_cols) THEN
    RAISE EXCEPTION 'listing % is frozen: material details cannot change after publication', OLD.id
      USING ERRCODE = 'restrict_violation';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER listings_freeze BEFORE UPDATE OR DELETE ON listings
  FOR EACH ROW EXECUTE FUNCTION listings_guard();

-- Each review round: the decision and, for changes requested, the itemised requests.
CREATE TABLE listing_reviews (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  listing_id  uuid NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
  revision    integer NOT NULL,
  reviewer_id uuid NOT NULL REFERENCES users(id),
  decision    text NOT NULL CHECK (decision IN ('approved','changes_requested','rejected')),
  reason      text NOT NULL CHECK (char_length(reason) >= 3),
  items       jsonb NOT NULL DEFAULT '[]',  -- [{section, message}]
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX listing_reviews_listing_idx ON listing_reviews (listing_id, created_at DESC);
CREATE TRIGGER listing_reviews_append_only BEFORE UPDATE OR DELETE ON listing_reviews
  FOR EACH ROW EXECUTE FUNCTION forbid_mutation();

-- ---------------------------------------------------------------------------
-- Media: every upload is quarantined, checked, scanned and re-encoded before use.
-- Originals stay in the private bucket; only reviewed derivatives are public.
-- ---------------------------------------------------------------------------
CREATE TABLE media_assets (
  id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  owner_user_id         uuid NOT NULL REFERENCES users(id),
  listing_id            uuid REFERENCES listings(id),
  settlement_id         uuid,               -- FK added in 00006 (handover / transfer / dispute evidence)
  purpose               text NOT NULL CHECK (purpose IN (
                          'listing_photo','listing_document_public',
                          'ownership_document','authority_document','identity_document',
                          'inspection_report','service_evidence',
                          'handover_evidence','transfer_evidence','dispute_evidence','payment_receipt')),
  visibility            text NOT NULL CHECK (visibility IN ('private','public_after_review')),
  category              text CHECK (category IN ('exterior','interior','mechanical','documents','faults')),
  slot                  text,               -- guided capture slot, e.g. front_three_quarter, odometer
  status                text NOT NULL DEFAULT 'pending_upload' CHECK (status IN (
                          'pending_upload','quarantined','processing','ready','published','rejected','removed')),
  reject_reason         text,
  removed_reason        text,
  original_key          text,               -- private bucket key
  original_filename     text,
  declared_content_type text,
  detected_content_type text,               -- from the file signature, never from the client
  byte_size             bigint CHECK (byte_size IS NULL OR byte_size >= 0),
  sha256                bytea,
  width                 integer,
  height                integer,
  scan_status           text NOT NULL DEFAULT 'pending'
                        CHECK (scan_status IN ('pending','clean','infected','error','skipped_local')),
  scan_engine           text,
  scanned_at            timestamptz,
  metadata_stripped     boolean NOT NULL DEFAULT false,
  redaction_status      text NOT NULL DEFAULT 'not_reviewed'
                        CHECK (redaction_status IN ('not_reviewed','not_required','required','redacted')),
  redaction_boxes       jsonb NOT NULL DEFAULT '[]',  -- [{x,y,w,h}] as fractions of the image
  redaction_reviewed_by uuid REFERENCES users(id),
  redaction_reviewed_at timestamptz,
  derivatives           jsonb NOT NULL DEFAULT '[]',  -- public renditions: [{w,h,key,bytes,format}]
  placeholder_color     text,
  alt_text              text,
  caption               text,
  sort_order            integer NOT NULL DEFAULT 0,
  is_illustrative       boolean NOT NULL DEFAULT false, -- demo imagery: never evidence of a real car
  credit_author         text,
  credit_license        text,
  credit_source_url     text,
  purged_at             timestamptz,        -- original deleted under the retention schedule
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  published_at          timestamptz,
  CONSTRAINT media_assets_public_category CHECK (
    visibility = 'private' OR category IS NOT NULL),
  CONSTRAINT media_assets_private_purposes CHECK (
    (purpose IN ('listing_photo','listing_document_public')) = (visibility = 'public_after_review')),
  CONSTRAINT media_assets_publishable CHECK (
    status <> 'published' OR (visibility = 'public_after_review'
                              AND scan_status IN ('clean','skipped_local')
                              AND metadata_stripped
                              AND redaction_status IN ('not_required','redacted')))
);
CREATE INDEX media_assets_listing_idx ON media_assets (listing_id, category, sort_order) WHERE listing_id IS NOT NULL;
CREATE INDEX media_assets_owner_idx ON media_assets (owner_user_id, created_at DESC);
CREATE INDEX media_assets_processing_idx ON media_assets (status, created_at) WHERE status IN ('quarantined','processing');
CREATE TRIGGER media_assets_set_updated_at BEFORE UPDATE ON media_assets
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- +goose StatementBegin
CREATE FUNCTION media_assets_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  frozen timestamptz;
  takedown_cols text[] := ARRAY['status','removed_reason','updated_at','purged_at'];
BEGIN
  IF TG_OP = 'DELETE' THEN
    IF OLD.status <> 'pending_upload' THEN
      RAISE EXCEPTION 'media asset % cannot be deleted; mark it removed instead', OLD.id
        USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN OLD;
  END IF;
  IF TG_OP = 'INSERT' THEN
    IF NEW.listing_id IS NOT NULL AND NEW.visibility = 'public_after_review' THEN
      SELECT l.frozen_at INTO frozen FROM listings l WHERE l.id = NEW.listing_id;
      IF frozen IS NOT NULL THEN
        RAISE EXCEPTION 'listing % is frozen: public media cannot be added', NEW.listing_id
          USING ERRCODE = 'restrict_violation';
      END IF;
    END IF;
    RETURN NEW;
  END IF;
  IF OLD.listing_id IS NOT NULL AND OLD.visibility = 'public_after_review' THEN
    SELECT l.frozen_at INTO frozen FROM listings l WHERE l.id = OLD.listing_id;
    IF frozen IS NOT NULL THEN
      -- A privacy take-down stays possible; everything else is frozen.
      IF (to_jsonb(NEW) - takedown_cols) IS DISTINCT FROM (to_jsonb(OLD) - takedown_cols)
         OR NEW.status NOT IN (OLD.status, 'removed') THEN
        RAISE EXCEPTION 'listing % is frozen: public media cannot change', OLD.listing_id
          USING ERRCODE = 'restrict_violation';
      END IF;
    END IF;
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER media_assets_freeze BEFORE INSERT OR UPDATE OR DELETE ON media_assets
  FOR EACH ROW EXECUTE FUNCTION media_assets_guard();

ALTER TABLE bidder_profiles
  ADD CONSTRAINT bidder_profiles_id_document_fk FOREIGN KEY (id_document_asset_id) REFERENCES media_assets(id);
ALTER TABLE seller_profiles
  ADD CONSTRAINT seller_profiles_id_document_fk FOREIGN KEY (id_document_asset_id) REFERENCES media_assets(id);

-- ---------------------------------------------------------------------------
-- Vehicle evidence. Each row records its source so the public page can distinguish a
-- seller statement from an independent inspection.
-- ---------------------------------------------------------------------------
-- +goose StatementBegin
CREATE FUNCTION forbid_when_listing_frozen() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  target uuid;
  frozen timestamptz;
BEGIN
  IF TG_OP = 'DELETE' THEN target := OLD.listing_id; ELSE target := NEW.listing_id; END IF;
  SELECT l.frozen_at INTO frozen FROM listings l WHERE l.id = target;
  IF frozen IS NOT NULL THEN
    RAISE EXCEPTION 'listing % is frozen: % cannot change after publication', target, TG_TABLE_NAME
      USING ERRCODE = 'restrict_violation';
  END IF;
  IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

-- The Condition index: numbered findings, each linked to its close-up where one exists.
CREATE TABLE condition_findings (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  listing_id       uuid NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
  seq              integer NOT NULL CHECK (seq > 0),
  area             text NOT NULL,           -- "Left rear door"
  finding          text NOT NULL,           -- "Paint scratch"
  severity         text NOT NULL DEFAULT 'minor' CHECK (severity IN ('info','minor','moderate','major')),
  description      text,
  source           text NOT NULL CHECK (source IN ('seller_statement','independent_inspection')),
  closeup_asset_id uuid REFERENCES media_assets(id),   -- NULL is shown as "No photograph provided"
  context_asset_id uuid REFERENCES media_assets(id),   -- the wider view
  marker_x         numeric(5,4) CHECK (marker_x IS NULL OR marker_x BETWEEN 0 AND 1),
  marker_y         numeric(5,4) CHECK (marker_y IS NULL OR marker_y BETWEEN 0 AND 1),
  created_at       timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT condition_findings_listing_seq_key UNIQUE (listing_id, seq)
);
CREATE TRIGGER condition_findings_freeze BEFORE INSERT OR UPDATE OR DELETE ON condition_findings
  FOR EACH ROW EXECUTE FUNCTION forbid_when_listing_frozen();

CREATE TABLE service_records (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  listing_id        uuid NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
  serviced_on       date,
  odometer_km       integer CHECK (odometer_km IS NULL OR odometer_km >= 0),
  provider          text,
  summary           text NOT NULL,
  source            text NOT NULL CHECK (source IN ('seller_statement','document_seen')),
  evidence_asset_id uuid REFERENCES media_assets(id),
  created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX service_records_listing_idx ON service_records (listing_id, serviced_on DESC);
CREATE TRIGGER service_records_freeze BEFORE INSERT OR UPDATE OR DELETE ON service_records
  FOR EACH ROW EXECUTE FUNCTION forbid_when_listing_frozen();

CREATE TABLE disclosures (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  listing_id  uuid NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
  kind        text NOT NULL CHECK (kind IN ('accident','repair','repaint','flood','modification','lien','import_history','other')),
  occurred_on date,
  description text NOT NULL,
  source      text NOT NULL CHECK (source IN ('seller_statement','independent_inspection','document_seen')),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX disclosures_listing_idx ON disclosures (listing_id);
CREATE TRIGGER disclosures_freeze BEFORE INSERT OR UPDATE OR DELETE ON disclosures
  FOR EACH ROW EXECUTE FUNCTION forbid_when_listing_frozen();

CREATE TABLE inspections (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  listing_id      uuid NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
  source          text NOT NULL CHECK (source IN ('independent','seller_provided')),
  inspector_org   text,
  inspector_name  text,
  inspected_on    date NOT NULL,
  summary         text,
  overall_grade   text,
  checklist       jsonb NOT NULL DEFAULT '[]',  -- [{section, item, result, note}]
  report_asset_id uuid REFERENCES media_assets(id),
  created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX inspections_listing_idx ON inspections (listing_id, inspected_on DESC);
CREATE TRIGGER inspections_freeze BEFORE INSERT OR UPDATE OR DELETE ON inspections
  FOR EACH ROW EXECUTE FUNCTION forbid_when_listing_frozen();

-- Verification labels. Each code has a published definition of exactly what it covers.
CREATE TABLE listing_verifications (
  listing_id  uuid NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
  code        text NOT NULL CHECK (code IN ('seller_identity_checked','ownership_document_seen',
                                            'chassis_number_matched','registration_checked',
                                            'independent_inspection')),
  verified_by uuid NOT NULL REFERENCES users(id),
  verified_at timestamptz NOT NULL DEFAULT now(),
  note        text,
  PRIMARY KEY (listing_id, code)
);
CREATE TRIGGER listing_verifications_freeze BEFORE INSERT OR UPDATE OR DELETE ON listing_verifications
  FOR EACH ROW EXECUTE FUNCTION forbid_when_listing_frozen();

-- +goose Down
DROP TABLE listing_verifications;
DROP TABLE inspections;
DROP TABLE disclosures;
DROP TABLE service_records;
DROP TABLE condition_findings;
DROP FUNCTION forbid_when_listing_frozen();
ALTER TABLE seller_profiles DROP CONSTRAINT seller_profiles_id_document_fk;
ALTER TABLE bidder_profiles DROP CONSTRAINT bidder_profiles_id_document_fk;
DROP TABLE media_assets;
DROP FUNCTION media_assets_guard();
DROP TABLE listing_reviews;
DROP TABLE listings;
DROP FUNCTION listings_guard();
DROP TABLE payout_destinations;
DROP TABLE seller_team_members;
DROP TABLE seller_profiles;
