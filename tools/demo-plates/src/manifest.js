// Assembles seed/demo/media/manifest.json from the plan and the anchor points
// each rendered plate reported.

import { CREDIT_LICENSE } from './plan.js';
import { PLATE_HEIGHT, PLATE_WIDTH } from './lib/style.js';

const fraction = (value) => Math.round(value * 10000) / 10000;

/**
 * Entries that have licensed photographs keep the record written for them in
 * photographs.json; every other entry gets a record of its illustrative plates.
 * @param {Array} plan       from buildPlan
 * @param {Map<string, object>} anchorsByFile  anchors of every rendered plate, keyed by file
 * @param {object} market    config/market.json
 */
export function buildManifest(plan, anchorsByFile, market) {
  const categoryOfSlot = new Map(market.photo_slots.map((slot) => [slot.code, slot.category]));
  const credit = {
    author: `${market.brand.short_name} demo illustration`,
    license: CREDIT_LICENSE,
    source_url: null,
  };
  const manifest = { lots: {}, submissions: {} };

  for (const entry of plan) {
    if (entry.photographed) {
      manifest[entry.group][entry.key] = entry.photographed;
      continue;
    }
    const images = entry.plates.map((plate, i) => ({
      file: plate.file,
      category: plate.category ?? categoryOfSlot.get(plate.slot),
      slot: plate.slot,
      alt: plate.alt,
      caption: plate.caption,
      width: PLATE_WIDTH,
      height: PLATE_HEIGHT,
      is_illustrative: true,
      credit,
      sort_order: i + 1,
    }));
    const findings = entry.findings.map((finding) => {
      const marker = anchorsByFile.get(finding.contextPlate.file)?.[finding.anchor];
      if (!marker) {
        throw new Error(
          `${finding.contextPlate.file} has no anchor "${finding.anchor}" for finding ${finding.seq} of ${entry.dir}`,
        );
      }
      return {
        seq: finding.seq,
        closeup_file: finding.closeupPlate?.file ?? null,
        context_file: finding.contextPlate.file,
        marker_x: fraction(marker.x),
        marker_y: fraction(marker.y),
      };
    });
    manifest[entry.group][entry.key] = { images, findings };
  }
  return manifest;
}
