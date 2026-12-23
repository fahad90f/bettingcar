// Draws each finding's numbered marker on its context plate, exactly where the
// manifest places it, so that the placement can be checked by eye. The
// pictures are for review only and are written outside the media directory.

import { mkdir, readFile, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { FONT_FAMILY, INK, MATERIAL, PAPER, PLATE_HEIGHT, PLATE_WIDTH } from './lib/style.js';
import { circle, el, escapeText, group, rect, text } from './lib/svg.js';

const RING = 30;
const type = (size, weight, extra = {}) => ({
  'font-family': FONT_FAMILY,
  'font-size': size,
  'font-weight': weight,
  fill: INK,
  ...extra,
});

function marker(finding) {
  const x = finding.marker_x * PLATE_WIDTH;
  const y = finding.marker_y * PLATE_HEIGHT;
  const badge = { x: x + RING * 0.9, y: y - RING * 0.9 };
  return group(
    null,
    circle(x, y, RING, { fill: 'none', stroke: PAPER, 'stroke-width': 9, opacity: 0.9 }),
    circle(x, y, RING, { fill: 'none', stroke: MATERIAL.marker, 'stroke-width': 4 }),
    circle(x, y, 4, { fill: MATERIAL.marker, stroke: PAPER, 'stroke-width': 1.5 }),
    circle(badge.x, badge.y, 17, { fill: MATERIAL.marker, stroke: PAPER, 'stroke-width': 3 }),
    text(
      badge.x,
      badge.y + 8,
      finding.seq,
      type(22, 600, { fill: PAPER, 'text-anchor': 'middle' }),
    ),
  );
}

function legend(lines) {
  const height = 26 + lines.length * 34;
  return group(
    null,
    rect(40, 40, 900, height, {
      fill: PAPER,
      stroke: INK,
      'stroke-width': 1.5,
      opacity: 0.92,
      rx: 8,
    }),
    lines.map((line, i) => text(60, 82 + i * 34, line, type(24, 500))),
  );
}

function markup(jpeg, findings, described) {
  const size = { width: PLATE_WIDTH, height: PLATE_HEIGHT };
  const lines = findings.map((finding) => {
    const { area, finding: what } = described[finding.seq - 1];
    return `${finding.seq}  ${area}: ${what}`;
  });
  return (
    `<div style="position:relative;width:${PLATE_WIDTH}px;height:${PLATE_HEIGHT}px">` +
    `<img src="data:image/jpeg;base64,${jpeg.toString('base64')}" alt="${escapeText(lines.join('; '))}" ` +
    `width="${PLATE_WIDTH}" height="${PLATE_HEIGHT}" style="display:block">${el(
      'svg',
      {
        ...size,
        style: 'position:absolute;left:0;top:0',
        viewBox: `0 0 ${PLATE_WIDTH} ${PLATE_HEIGHT}`,
      },
      legend(lines),
      findings.map(marker),
    )}</div>`
  );
}

/**
 * @param {object} options
 * @param {object} options.inventory seed/demo/inventory.json, for the wording of each finding
 * @param {object} options.manifest  manifest.json
 * @param {string} options.mediaDir  the directory the manifest describes
 * @param {string} options.toDir     where the review pictures go
 * @param {object} options.raster    an open Rasteriser
 * @returns {Promise<string[]>} the files written, one per context plate that carries a marker
 */
export async function drawOverlays({ inventory, manifest, mediaDir, toDir, raster }) {
  await mkdir(toDir, { recursive: true });
  const written = [];
  for (const lot of inventory.lots) {
    const record = manifest.lots?.[String(lot.lot)];
    if (!record?.findings.length) continue;
    const byContext = new Map();
    for (const finding of record.findings) {
      byContext.set(finding.context_file, [
        ...(byContext.get(finding.context_file) ?? []),
        finding,
      ]);
    }
    for (const [file, findings] of byContext) {
      const jpeg = await readFile(join(mediaDir, file));
      const picture = await raster.picture(markup(jpeg, findings, lot.findings), {
        type: 'jpeg',
        quality: 82,
      });
      const target = join(toDir, file.replace('/', '--'));
      await writeFile(target, picture);
      written.push(target);
    }
  }
  return written;
}
