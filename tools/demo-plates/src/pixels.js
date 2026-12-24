// Looks at the pixels of the finished files, which no check of the manifest
// can do: that the illustration notice is legible in every plate, where a
// viewer will see it, and that no finding marker points at empty paper.

import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { CAPTION_BAND, noticeFor, plate } from './lib/plate.js';
import { PAPER, PLATE_HEIGHT, PLATE_WIDTH } from './lib/style.js';

/**
 * Mean difference in lightness, on a scale of 0 to 255, tolerated between the
 * notice in a plate and the notice as drawn, both averaged over small cells so
 * that anti-aliasing and JPEG noise cancel. A sound plate stays below 2; a
 * missing, cut, covered, faint, blurred or reworded notice is above 15.
 */
export const NOTICE_TOLERANCE = 6;
const CELL = 4;
/** Colour distance from the paper below which a marker counts as pointing at nothing. */
export const PAPER_TOLERANCE = 3;
const MARKER_PATCH = 11;
const INK_THRESHOLD = 16;

const channels = (hex) => [1, 3, 5].map((at) => parseInt(hex.slice(at, at + 2), 16));
const PAPER_RGB = channels(PAPER);
const lightness = (rgba, at) => 0.299 * rgba[at] + 0.587 * rgba[at + 1] + 0.114 * rgba[at + 2];

const band = {
  x: 0,
  y: CAPTION_BAND.top,
  width: PLATE_WIDTH,
  height: CAPTION_BAND.bottom - CAPTION_BAND.top,
};

// The notice as the generator draws it, on an otherwise empty plate: the band
// of pixels it occupies and the box within that band that holds the lettering.
async function drawnNotice(raster, notice) {
  const png = await raster.picture(plate({ content: '', label: '', notice }));
  const { regions } = await raster.readPixels(png, [band]);
  const [pixels] = regions;
  const paper = lightness(PAPER_RGB, 0);
  let [left, right, top, bottom] = [band.width, -1, band.height, -1];
  for (let y = 0; y < band.height; y += 1) {
    for (let x = 0; x < band.width; x += 1) {
      if (paper - lightness(pixels, (y * band.width + x) * 4) < INK_THRESHOLD) continue;
      left = Math.min(left, x);
      right = Math.max(right, x);
      top = Math.min(top, y);
      bottom = Math.max(bottom, y);
    }
  }
  if (right < 0) throw new Error(`The notice "${notice}" did not draw`);
  return { pixels, box: { left, right, top, bottom } };
}

/** Mean lightness difference between a plate's caption band and the drawn notice, cell by cell. */
function noticeDifference(pixels, reference) {
  const { left, right, top, bottom } = reference.box;
  let sum = 0;
  let cells = 0;
  // Whole cells only, so that every cell weighs the same and none leaves the band.
  for (let y = top; y + CELL <= Math.min(bottom + CELL, band.height); y += CELL) {
    for (let x = left; x + CELL <= Math.min(right + CELL, band.width); x += CELL) {
      let cell = 0;
      for (let dy = 0; dy < CELL; dy += 1) {
        for (let dx = 0; dx < CELL; dx += 1) {
          const at = ((y + dy) * band.width + x + dx) * 4;
          cell += lightness(pixels, at) - lightness(reference.pixels, at);
        }
      }
      sum += Math.abs(cell) / (CELL * CELL);
      cells += 1;
    }
  }
  return sum / cells;
}

function markerPatch(finding) {
  const half = Math.floor(MARKER_PATCH / 2);
  const clamp = (value, size) => Math.max(0, Math.min(size - MARKER_PATCH, value - half));
  return {
    x: clamp(Math.round(finding.marker_x * PLATE_WIDTH), PLATE_WIDTH),
    y: clamp(Math.round(finding.marker_y * PLATE_HEIGHT), PLATE_HEIGHT),
    width: MARKER_PATCH,
    height: MARKER_PATCH,
  };
}

function distanceFromPaper(patch) {
  const mean = [0, 1, 2].map((channel) => {
    let sum = 0;
    for (let at = channel; at < patch.length; at += 4) sum += patch[at];
    return sum / (patch.length / 4);
  });
  return Math.hypot(...mean.map((value, channel) => value - PAPER_RGB[channel]));
}

/**
 * @param {object} options
 * @param {object} options.manifest  manifest.json
 * @param {string} options.mediaDir  the directory it describes
 * @param {object} options.raster    an open Rasteriser
 * @returns {Promise<{errors: string[], stats: {plates: number, markers: number, worstNotice: number}}>}
 */
export async function checkPixels({ manifest, mediaDir, raster }) {
  const errors = [];
  const stats = { plates: 0, markers: 0, worstNotice: 0 };
  const references = new Map();
  const reference = async (notice) => {
    if (!references.has(notice)) references.set(notice, await drawnNotice(raster, notice));
    return references.get(notice);
  };

  for (const group of ['lots', 'submissions']) {
    for (const [key, record] of Object.entries(manifest[group] ?? {})) {
      const markers = new Map();
      for (const finding of record.findings ?? []) {
        markers.set(finding.context_file, [...(markers.get(finding.context_file) ?? []), finding]);
      }
      for (const image of [...record.images, ...(record.replacements ?? [])]) {
        if (image.is_illustrative === false) continue;
        let bytes;
        try {
          bytes = await readFile(join(mediaDir, image.file));
        } catch {
          continue; // a missing file is reported by the manifest checks
        }
        const located = markers.get(image.file) ?? [];
        const { width, height, regions } = await raster.readPixels(bytes, [
          band,
          ...located.map(markerPatch),
        ]);
        if (width !== PLATE_WIDTH || height !== PLATE_HEIGHT) continue; // reported likewise
        const difference = noticeDifference(regions[0], await reference(noticeFor(image.category)));
        stats.plates += 1;
        stats.worstNotice = Math.max(stats.worstNotice, difference);
        // Written so that anything other than a small number fails.
        if (!(difference <= NOTICE_TOLERANCE)) {
          errors.push(
            `${group}.${key}: ${image.file}: the illustration notice is not legible in the image (differs from the drawn notice by ${difference.toFixed(1)})`,
          );
        }
        located.forEach((finding, i) => {
          stats.markers += 1;
          if (distanceFromPaper(regions[i + 1]) < PAPER_TOLERANCE) {
            errors.push(
              `${group}.${key}: finding ${finding.seq}: the marker on ${image.file} points at empty paper`,
            );
          }
        });
      }
    }
  }
  return { errors, stats };
}
