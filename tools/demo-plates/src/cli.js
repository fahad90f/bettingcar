#!/usr/bin/env node
// Command line entry point.
//   generate  draw every plate, write the JPEGs and manifest.json, then validate
//   validate  check an existing output directory against the inventory
//   overlay   draw the finding markers on their context plates, for review by eye

import { mkdir, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { dirname, join, relative, resolve } from 'node:path';
import { parseArgs } from 'node:util';
import { MEDIA_DIR, loadInventory, loadMarket } from './inventory.js';
import { jpegCommentBytes, withJpegComment } from './jpeg.js';
import { noticeOf } from './lib/plate.js';
import { buildManifest } from './manifest.js';
import { drawOverlays } from './overlay.js';
import { loadPhotographs } from './photographs.js';
import { checkPixels } from './pixels.js';
import { buildPlan } from './plan.js';
import { JPEG_QUALITY, MAX_PLATE_BYTES, Rasteriser } from './raster.js';
import { validateMedia } from './validate.js';

const GENERATED_DIR = /^(lot-\d{3}|submission-[a-z0-9-]+)$/;
const MANIFEST = 'manifest.json';

const megabytes = (bytes) => `${(bytes / 1_000_000).toFixed(2)} MB`;
const kilobytes = (bytes) => `${Math.round(bytes / 1000)} KB`;

// Only directories this tool names are removed; photographs and anything else stay.
async function clearGenerated(outDir) {
  await mkdir(outDir, { recursive: true });
  for (const dirent of await readdir(outDir, { withFileTypes: true })) {
    if (dirent.isDirectory() && GENERATED_DIR.test(dirent.name))
      await rm(join(outDir, dirent.name), { recursive: true });
  }
}

async function withRasteriser(work) {
  const raster = new Rasteriser();
  await raster.open();
  try {
    return await work(raster);
  } finally {
    await raster.close();
  }
}

async function drawEntry(entry, raster, outDir, anchorsByFile) {
  let bytesWritten = 0;
  let reduced = 0;
  const plates = [...entry.plates, ...entry.replacements.map((replacement) => replacement.plate)];
  for (const plate of plates) {
    const { svg, anchors } = plate.render();
    anchorsByFile.set(plate.file, anchors);
    // The notice drawn into the plate also travels with the file as a comment,
    // which counts towards the size a plate may have.
    const notice = noticeOf(svg);
    const { bytes, quality } = await raster.encode(svg, {
      maxBytes: MAX_PLATE_BYTES - jpegCommentBytes(notice),
    });
    if (quality < JPEG_QUALITY) reduced += 1;
    const labelled = withJpegComment(bytes, notice);
    const target = join(outDir, plate.file);
    await mkdir(dirname(target), { recursive: true });
    await writeFile(target, labelled);
    bytesWritten += labelled.length;
  }
  return { count: plates.length, bytesWritten, reduced };
}

async function generate({ outDir, only, pixels }) {
  const [inventory, market, photographs] = await Promise.all([
    loadInventory(),
    loadMarket(),
    loadPhotographs(outDir),
  ]);
  const fullPlan = buildPlan(inventory, market, photographs);
  const plan = fullPlan.filter((entry) => !only || only.includes(entry.dir));
  if (only && plan.length !== only.length) {
    const known = fullPlan.map((entry) => entry.dir).join(', ');
    console.error(`error: --only names an unknown entry; known: ${known}`);
    return false;
  }
  if (!only) await clearGenerated(outDir);

  const anchorsByFile = new Map();
  let reduced = 0;
  await withRasteriser(async (raster) => {
    for (const entry of plan) {
      if (entry.photographed) {
        console.log(`${entry.dir.padEnd(30)} photographed: not drawn`);
        continue;
      }
      const drawn = await drawEntry(entry, raster, outDir, anchorsByFile);
      reduced += drawn.reduced;
      const count = String(drawn.count).padStart(2);
      console.log(`${entry.dir.padEnd(30)} ${count} plates  ${megabytes(drawn.bytesWritten)}`);
    }
  });
  if (reduced) {
    console.log(
      `${reduced} plate(s) encoded below quality ${JPEG_QUALITY} to stay within the size limit`,
    );
  }
  if (only) {
    console.log('Partial run: manifest.json was not rewritten.');
    return true;
  }
  const manifest = buildManifest(plan, anchorsByFile, market);
  await writeFile(join(outDir, MANIFEST), `${JSON.stringify(manifest, null, 2)}\n`);
  return validate({ outDir, pixels });
}

async function readManifest(outDir) {
  try {
    return JSON.parse(await readFile(join(outDir, MANIFEST), 'utf8'));
  } catch (error) {
    if (error.code !== 'ENOENT') throw error;
    console.error(`error: no ${MANIFEST} in ${outDir}; run "generate" first`);
    return null;
  }
}

async function validate({ outDir, pixels }) {
  const [inventory, market] = await Promise.all([loadInventory(), loadMarket()]);
  const manifest = await readManifest(outDir);
  if (!manifest) return false;
  const { errors, warnings, stats } = await validateMedia({
    inventory,
    market,
    manifest,
    mediaDir: outDir,
  });
  const { lots, submissions } = inventory;
  const report = [
    `Entries:      ${stats.entries} (${lots.length} lots, ${submissions.length} submissions)`,
    `Plates:       ${stats.plates} illustrative (${stats.replacements} of them a replacement outside the image lists), ${stats.photographs} licensed photographs`,
    `Findings:     ${stats.findings}: ${stats.closeups} with a close-up, ${stats.findings - stats.closeups} without one by design`,
    `Plates total: ${stats.totalBytes} bytes (${megabytes(stats.totalBytes)})`,
    `Plate size:   ${kilobytes(stats.smallestBytes)} smallest, ${kilobytes(stats.medianBytes)} median, ${kilobytes(stats.largestBytes)} largest; ${stats.outsideTypical} outside 40-110 KB`,
    `Directory:    ${stats.directoryBytes} bytes (${megabytes(stats.directoryBytes)}) with the manifest and README`,
  ];
  if (pixels) {
    // Read the files back as pictures: the notice has to be in the pixels.
    try {
      const seen = await withRasteriser((raster) =>
        checkPixels({ manifest, mediaDir: outDir, raster }),
      );
      errors.push(...seen.errors);
      report.push(
        `Pixels:       notice read in ${seen.stats.plates} plates (largest difference ${seen.stats.worstNotice.toFixed(1)}), ${seen.stats.markers} finding markers sampled`,
      );
    } catch (error) {
      // Not being able to look is a failure, never a pass.
      report.push('Pixels:       could not be read');
      errors.push(
        `the files could not be read back as pictures (${error.message.split('\n')[0]}); install the browser, or pass --no-pixels to check everything else`,
      );
    }
  } else {
    report.push('Pixels:       not read (--no-pixels)');
  }
  console.log(report.join('\n'));
  for (const warning of warnings) console.warn(`warning: ${warning}`);
  for (const error of errors) console.error(`error: ${error}`);
  console.log(
    errors.length
      ? `FAILED with ${errors.length} error(s)`
      : 'Manifest and media are consistent with the inventory.',
  );
  return errors.length === 0;
}

async function overlay({ outDir, toDir }) {
  // Review pictures in the media directory would be files the manifest does not know.
  const target = toDir && resolve(toDir);
  if (!target || !relative(outDir, target).startsWith('..')) {
    console.error('error: overlay needs --to <dir>, a directory outside the media directory');
    return false;
  }
  const inventory = await loadInventory();
  const manifest = await readManifest(outDir);
  if (!manifest) return false;
  const written = await withRasteriser((raster) =>
    drawOverlays({ inventory, manifest, mediaDir: outDir, toDir: target, raster }),
  );
  console.log(`${written.length} context plates with their markers written to ${target}`);
  return true;
}

const USAGE = `Usage: node src/cli.js <generate|validate|overlay> [--out <dir>] [--only <dir,dir>] [--no-pixels] [--to <dir>]

  generate     draw every plate into --out (default seed/demo/media), write manifest.json, validate
  validate     check --out against seed/demo/inventory.json and config/market.json
  overlay      draw the finding markers of --out on their context plates, into --to
  --only       with generate: redraw only the named entries (e.g. lot-024); the manifest is left alone
  --no-pixels  with generate or validate: skip reading the files back in the browser`;

function parseCommandLine() {
  try {
    return parseArgs({
      allowPositionals: true,
      options: {
        out: { type: 'string' },
        only: { type: 'string' },
        to: { type: 'string' },
        'no-pixels': { type: 'boolean' },
        help: { type: 'boolean', short: 'h' },
      },
    });
  } catch (error) {
    console.error(`error: ${error.message}`);
    return { values: {}, positionals: [] };
  }
}

const { values, positionals } = parseCommandLine();
const outDir = resolve(values.out ?? MEDIA_DIR);
const pixels = !values['no-pixels'];
const commands = {
  generate: () => generate({ outDir, only: values.only?.split(','), pixels }),
  validate: () => validate({ outDir, pixels }),
  overlay: () => overlay({ outDir, toDir: values.to }),
};
const run = commands[positionals[0]];

if (values.help || !run) {
  console.log(USAGE);
  process.exitCode = values.help ? 0 : 2;
} else {
  process.exitCode = (await run()) ? 0 : 1;
}
