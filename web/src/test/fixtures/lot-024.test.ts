// @vitest-environment node
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { devLotMediaPath } from '@/lib/routes';
import { chassisAlwaysMasked, privacyFindings } from '@/test/privacy';
import { lot024, lot024Questions, verificationLabelDefinitions } from './lot-024';
import { lotVariants } from './lot-variants';

/*
 * The fixture is written by hand from the demo seed. These tests keep the two from
 * drifting apart, and keep everything confidential in the seed out of the fixture.
 */

const seedDir = join(import.meta.dirname, '..', '..', '..', '..', 'seed', 'demo');

interface SeedFinding {
  area: string;
  finding: string;
  severity: string;
  source: string;
  detail?: string;
  evidence?: string;
}

interface SeedLot {
  lot: number;
  vehicle: Record<string, string | number>;
  terms: { opening: number; increment: number; reserve: number };
  history: { current: number; bids: number };
  findings: SeedFinding[];
}

interface ManifestImage {
  file: string;
  category: string;
  slot: string | null;
  alt: string;
  caption: string;
  width: number;
  height: number;
  is_illustrative: boolean;
  credit: Schema<'MediaCredit'>;
  sort_order: number;
}

interface ManifestFinding {
  seq: number;
  closeup_file: string | null;
  context_file: string;
  marker_x: number;
  marker_y: number;
}

const inventory = JSON.parse(readFileSync(join(seedDir, 'inventory.json'), 'utf8')) as {
  lots: SeedLot[];
};
const manifest = JSON.parse(readFileSync(join(seedDir, 'media', 'manifest.json'), 'utf8')) as {
  lots: Record<string, { images: ManifestImage[]; findings: ManifestFinding[] }>;
};

const seedLot = inventory.lots.find((entry) => entry.lot === 24)!;
const seedMedia = manifest.lots['24']!;

/** The plate an image is served from: the path of its largest rendition, under the preview's media route. */
function fileOf(image: Schema<'MediaImage'>): string {
  const largest = image.sources.at(-1)!;
  return largest.url.replace(`${devLotMediaPath('')}`, '');
}

const galleryImages = lot024.media.groups.flatMap((group) => group.images);

describe('the Lot 024 fixture', () => {
  it('describes the vehicle of the demo inventory', () => {
    const { vehicle } = lot024;
    expect({
      year: vehicle.year,
      make: vehicle.make,
      model: vehicle.model,
      trim: vehicle.trim,
      body_type: vehicle.body_type,
      fuel_type: vehicle.fuel_type,
      transmission: vehicle.transmission,
      drivetrain: vehicle.drivetrain,
      engine_cc: vehicle.engine_cc,
      exterior_color: vehicle.exterior_color,
      interior_color: vehicle.interior_color,
      seats: vehicle.seats,
      assembly: vehicle.assembly,
      mileage_km: vehicle.mileage_km,
      city: vehicle.pickup_city,
      registration_region: vehicle.registration_region,
      registration_year: vehicle.registration_year,
      owners_count: lot024.history.owners_count,
    }).toEqual(
      Object.fromEntries(Object.entries(seedLot.vehicle).filter(([key]) => key !== 'paint_hex')),
    );
    expect(lot024.lot_number).toBe(seedLot.lot);
  });

  it('carries the public auction figures of the inventory', () => {
    const whole = (amount: Schema<'Money'> | null) => Number(amount?.amount);
    expect(whole(lot024.state.opening_bid)).toBe(seedLot.terms.opening);
    expect(whole(lot024.state.increment)).toBe(seedLot.terms.increment);
    expect(whole(lot024.state.current_bid)).toBe(seedLot.history.current);
    expect(lot024.state.bid_count).toBe(seedLot.history.bids);
  });

  it('lists every plate of the manifest, in order, with its own text and credit', () => {
    expect(galleryImages.map(fileOf)).toEqual(seedMedia.images.map((image) => image.file));
    expect(lot024.media.total).toBe(seedMedia.images.length);

    for (const [index, image] of galleryImages.entries()) {
      const plate = seedMedia.images[index]!;
      expect(
        {
          category: image.category,
          slot: image.slot,
          alt: image.alt,
          caption: image.caption,
          width: image.width,
          height: image.height,
          is_illustrative: image.is_illustrative,
          credit: image.credit,
        },
        plate.file,
      ).toEqual({
        category: plate.category,
        slot: plate.slot,
        alt: plate.alt,
        caption: plate.caption,
        width: plate.width,
        height: plate.height,
        is_illustrative: plate.is_illustrative,
        credit: plate.credit,
      });
    }
  });

  it('groups the plates by category and leads with the cover', () => {
    for (const group of lot024.media.groups) {
      expect(group.images.length).toBeGreaterThan(0);
      for (const image of group.images) expect(image.category).toBe(group.category);
    }
    expect(lot024.media.cover?.id).toBe(galleryImages[0]?.id);
  });

  it('points every rendition at a plate that exists, with the size it claims', () => {
    for (const image of galleryImages) {
      expect(existsSync(join(seedDir, 'media', fileOf(image))), fileOf(image)).toBe(true);
      const widths = image.sources.map((source) => source.width);
      expect(widths).toEqual([...widths].sort((a, b) => a - b));
      for (const source of image.sources) {
        expect(source.width / source.height).toBeCloseTo(image.width / image.height, 5);
      }
      expect(image.sources.at(-1)).toMatchObject({ width: image.width, height: image.height });
    }
  });

  it('marks every image as illustrative: none of them is a photograph of a real car', () => {
    const everyImage = [
      ...galleryImages,
      ...lot024.condition.findings.flatMap((finding) => [finding.closeup, finding.context]),
    ].filter((image) => image !== null);
    for (const image of everyImage) expect(image.is_illustrative, image.alt).toBe(true);
  });

  it('has the findings of the inventory, located as the manifest says', () => {
    const { findings } = lot024.condition;
    expect(findings).toHaveLength(seedLot.findings.length);

    for (const [index, finding] of findings.entries()) {
      const seed = seedLot.findings[index]!;
      const located = seedMedia.findings.find((entry) => entry.seq === finding.seq)!;
      expect(finding.seq).toBe(index + 1);
      expect({
        area: finding.area,
        finding: finding.finding,
        severity: finding.severity,
        source: finding.source,
        description: finding.description,
      }).toEqual({
        area: seed.area,
        finding: seed.finding,
        severity: seed.severity,
        source: seed.source,
        description: seed.detail ?? null,
      });

      expect(finding.closeup ? fileOf(finding.closeup) : null).toBe(located.closeup_file);
      expect(finding.context ? fileOf(finding.context) : null).toBe(located.context_file);
      expect(finding.marker).toEqual({ x: located.marker_x, y: located.marker_y });
    }
  });

  it('never substitutes a picture for evidence that was not provided', () => {
    for (const [index, finding] of lot024.condition.findings.entries()) {
      const withoutEvidence = seedLot.findings[index]!.evidence === 'none';
      expect(finding.evidence_status).toBe(withoutEvidence ? 'not_provided' : 'photographed');
      expect(finding.closeup === null).toBe(withoutEvidence);
    }
  });

  it('uses only verification labels that the market configuration defines', () => {
    const codes = verificationLabelDefinitions.map((label) => label.code);
    for (const label of lot024.verification_labels) expect(codes).toContain(label.code);
  });
});

describe('what the fixtures keep out', () => {
  const everything = JSON.stringify([lot024, lot024Questions, lotVariants]);

  it('does not contain the reserve of the inventory in any form', () => {
    const { reserve } = seedLot.terms;
    expect(reserve).toBeGreaterThan(0);
    expect(everything.replaceAll(/[,\s]/g, '')).not.toContain(String(reserve));
    expect(everything).not.toMatch(/"reserve(?!_status|_met|_not_met)/);
  });

  it('contains no full chassis or registration number and no contact details', () => {
    expect(privacyFindings(everything)).toEqual([]);
    expect(chassisAlwaysMasked(everything, '204531')).toBe(true);
  });

  it('masks the chassis number the way the contract requires', () => {
    for (const { lot } of Object.values(lotVariants)) {
      const masked = lot.vehicle.chassis_number_masked;
      if (masked !== null) expect(masked).toMatch(/^\*{6}[A-Z0-9-]{1,6}$/);
    }
  });

  it('names nobody: questions are asked under an alias', () => {
    const questions = Object.values(lotVariants).flatMap((variant) => variant.questions);
    for (const question of questions) {
      expect(question.asked_by).toMatch(/^(Bidder( [1-9][0-9]*)?|Member)$/);
    }
  });
});
