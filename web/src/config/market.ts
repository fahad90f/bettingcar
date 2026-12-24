/*
 * Typed view of config/market.json, the single source of truth for brand, market,
 * locale, currency, time zone, fee rules and legal documents. The Go API embeds the
 * same file. Nothing else in the web application may hard-code these values.
 *
 * Keys keep the JSON spelling (snake_case), the same as API payloads.
 */
import marketJson from '../../../config/market.json';

export interface Brand {
  name: string;
  short_name: string;
  descriptor: string;
  tagline: string;
  legal_entity: string;
  support_email: string;
  privacy_email: string;
  /** True while the name is a placeholder; the footer says so. */
  is_working_name: boolean;
}

export interface Market {
  code: string;
  country: string;
  /** BCP 47 locale used for every number and date. */
  locale: string;
  language: string;
  /** ISO 4217 code. */
  currency: string;
  currency_minor_digits: number;
  /** IANA zone in which all times are shown. */
  time_zone: string;
  /** Short label printed after every time, for example "PKT". */
  time_zone_label: string;
  utc_offset_label: string;
  distance_unit: string;
  phone_country_code: string;
  cities: readonly string[];
  registration_regions: readonly string[];
}

export interface IncrementStep {
  up_to_minor: number | null;
  increment_minor: number;
}

export interface Bidding {
  extension_window_seconds: number;
  extension_seconds: number;
  bid_unit_minor: number;
  quote_ttl_seconds: number;
  /** Bids from this amount need a verification that is at most this old. */
  high_bid: { from_minor: number; verified_within_seconds: number };
  default_increment_ladder: readonly IncrementStep[];
}

export interface FeeRate {
  rate_bps: number;
  min_minor: number;
  max_minor: number | null;
}

export interface FixedFee {
  code: string;
  label: string;
  amount_minor: number;
}

export interface FeeSchedule {
  code: string;
  version: number;
  label: string;
  currency: string;
  is_sample: boolean;
  buyer_fee: FeeRate;
  seller_commission: FeeRate;
  seller_fixed_fees: readonly FixedFee[];
  payment_window_hours: number;
  excluded_costs: readonly string[];
}

export type LegalDocumentKind = 'buyer_terms' | 'seller_terms' | 'auction_rules' | 'privacy_notice';

export interface LegalDocument {
  kind: LegalDocumentKind;
  version: string;
  title: string;
  file: string;
  needs_legal_review: boolean;
}

export interface VerificationLabel {
  code: string;
  label: string;
  covers: string;
  does_not_cover: string;
}

export interface PhotoSlot {
  code: string;
  label: string;
  category: 'exterior' | 'interior' | 'mechanical';
  required: boolean;
  guidance: string;
}

export interface HandoverStep {
  code: string;
  label: string;
  responsible: 'buyer' | 'seller' | 'both' | 'staff';
}

export interface Settlement {
  handover_steps: readonly HandoverStep[];
  pickup_window_days: number;
  transfer_window_days: number;
}

export const brand: Brand = marketJson.brand;
export const market: Market = marketJson.market;
export const bidding: Bidding = marketJson.bidding;
export const feeSchedules: readonly FeeSchedule[] = marketJson.fee_schedules;

// JSON modules widen string literals, so the unions below are asserted here and
// verified against the file by src/config/market.test.ts.
export const legalDocuments = marketJson.legal_documents as readonly LegalDocument[];
export const verificationLabels: readonly VerificationLabel[] = marketJson.verification_labels;
export const photoSlots = marketJson.photo_slots as readonly PhotoSlot[];
export const settlement = marketJson.settlement as Settlement;
