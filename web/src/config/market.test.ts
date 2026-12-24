import { describe, expect, it } from 'vitest';
import { z } from 'zod';
import marketJson from '../../../config/market.json';
import {
  bidding,
  brand,
  feeSchedules,
  legalDocuments,
  market,
  photoSlots,
  settlement,
} from './market';

/*
 * config/market.json is shared with the API and edited by hand. These checks fail
 * the build if it stops matching the types the web application relies on.
 */

const minor = z.number().int().nonnegative();

const schema = z.object({
  brand: z.object({
    name: z.string().min(1),
    short_name: z.string().min(1),
    descriptor: z.string().min(1),
    tagline: z.string().min(1),
    legal_entity: z.string().min(1),
    support_email: z.email(),
    privacy_email: z.email(),
    is_working_name: z.boolean(),
  }),
  market: z.object({
    code: z.string().length(2),
    country: z.string().min(1),
    locale: z.string().regex(/^[a-z]{2}-[A-Z]{2}$/),
    language: z.string().length(2),
    currency: z.string().regex(/^[A-Z]{3}$/),
    currency_minor_digits: z.number().int().min(0).max(4),
    time_zone: z.string().min(1),
    time_zone_label: z.string().min(1),
    utc_offset_label: z.string().min(1),
    distance_unit: z.string().min(1),
    phone_country_code: z.string().regex(/^\+\d+$/),
    cities: z.array(z.string().min(1)).min(1),
    registration_regions: z.array(z.string().min(1)).min(1),
  }),
  bidding: z.object({
    extension_window_seconds: z.number().int().positive(),
    extension_seconds: z.number().int().positive(),
    bid_unit_minor: minor,
    quote_ttl_seconds: z.number().int().positive(),
    high_bid: z.object({
      from_minor: z.number().int().positive(),
      verified_within_seconds: z.number().int().positive(),
    }),
    default_increment_ladder: z.array(
      z.object({ up_to_minor: minor.nullable(), increment_minor: minor }),
    ),
  }),
  fee_schedules: z.array(
    z.looseObject({
      code: z.string(),
      version: z.number().int(),
      currency: z.string(),
      is_sample: z.boolean(),
      buyer_fee: z.object({
        rate_bps: z.number().int(),
        min_minor: minor,
        max_minor: minor.nullable(),
      }),
      seller_commission: z.object({
        rate_bps: z.number().int(),
        min_minor: minor,
        max_minor: minor.nullable(),
      }),
      seller_fixed_fees: z.array(
        z.object({ code: z.string(), label: z.string(), amount_minor: minor }),
      ),
      payment_window_hours: z.number().int().positive(),
      excluded_costs: z.array(z.string()),
    }),
  ),
  legal_documents: z.array(
    z.object({
      kind: z.enum(['buyer_terms', 'seller_terms', 'auction_rules', 'privacy_notice']),
      version: z.string().min(1),
      title: z.string().min(1),
      file: z.string().min(1),
      needs_legal_review: z.boolean(),
    }),
  ),
  verification_labels: z.array(
    z.object({
      code: z.string(),
      label: z.string(),
      covers: z.string(),
      does_not_cover: z.string(),
    }),
  ),
  photo_slots: z.array(
    z.object({
      code: z.string(),
      label: z.string(),
      category: z.enum(['exterior', 'interior', 'mechanical']),
      required: z.boolean(),
      guidance: z.string(),
    }),
  ),
  settlement: z.object({
    handover_steps: z.array(
      z.object({
        code: z.string(),
        label: z.string(),
        responsible: z.enum(['buyer', 'seller', 'both', 'staff']),
      }),
    ),
    pickup_window_days: z.number().int().positive(),
    transfer_window_days: z.number().int().positive(),
  }),
});

describe('config/market.json', () => {
  it('has the shape the typed exports claim', () => {
    const result = schema.safeParse(marketJson);
    expect(result.error?.issues ?? []).toEqual([]);
  });

  it('names a locale, currency and time zone that this runtime understands', () => {
    expect(
      () => new Intl.NumberFormat(market.locale, { style: 'currency', currency: market.currency }),
    ).not.toThrow();
    expect(
      () => new Intl.DateTimeFormat(market.locale, { timeZone: market.time_zone }),
    ).not.toThrow();
    expect(Intl.NumberFormat.supportedLocalesOf(market.locale)).toEqual([market.locale]);
  });

  it('is re-exported without changes', () => {
    expect(brand).toBe(marketJson.brand);
    expect(market).toBe(marketJson.market);
    expect(bidding).toBe(marketJson.bidding);
    expect(feeSchedules).toBe(marketJson.fee_schedules);
    expect(legalDocuments).toHaveLength(marketJson.legal_documents.length);
    expect(photoSlots.every((slot) => slot.code.length > 0)).toBe(true);
    expect(settlement.handover_steps.length).toBeGreaterThan(0);
  });
});
