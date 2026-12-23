#!/usr/bin/env node
// Command line entry point.
//   generate  draw every plate, write the JPEGs and manifest.json, then validate
//   validate  check an existing output directory against the inventory

import { mkdir, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { dirname, join, resolve } from 'node:path';
import { parseArgs } from 'node:util';
import { MEDIA_DIR, loadInventory, loadMarket } from './inventory.js';
import { buildManifest } from './manifest.js';
import { loadPhotographs } from './photographs.js';
import { buildPlan } from './plan.js';
import { JPEG_QUALITY, Rasteriser } from './raster.js';
import { validateMedia } from './validate.js';

const GENERATED_DIR = /^(lot-\d{3}|submission-[a-z0-9-]+)$/;
const MANIFEST = 'manifest.json';

const megabytes = (bytes) => `${(bytes / 1024 / 1024).toFixed(2)} MB`;
const kilobytes = (bytes) => `${Math.round(bytes / 1024)} KB`;

// Only directories this tool names are removed; photographs and anything else stay.
async function clearGenerated(outDir) {
  await mkdir(outDir, { recursive: true });
  for (const dirent of await readdir(outDir, { withFileTypes: true })) {
    if (dirent.isDirectory() && GENERATED_DIR.test(dirent.name))
      await rm(join(outDir, dirent.name), { recursive: true });
  }
}

async function drawEntry(entry, raster, outDir, anchorsByFile) {
  let bytesWritten = 0;
  let reduced = 0;
  for (const plate of entry.plates) {
    const { svg, anchors } = plate.render();
    anchorsByFile.set(plate.file, anchors);
    const { bytes, quality } = await raster.encode(svg);
    if (quality < JPEG_QUALITY) reduced += 1;
    const target = join(outDir, plate.file);
    await mkdir(dirname(target), { recursive: true });
    await writeFile(target, bytes);
    bytesWritten += bytes.length;
  }
  return { bytesWritten, reduced };
}

async function generate({ outDir, only }) {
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

  const raster = new Rasteriser();
  await raster.open();
  const anchorsByFile = new Map();
  let reduced = 0;
  try {
    for (const entry of plan) {
      if (entry.photographed) {
        console.log(`${entry.dir.padEnd(30)} photographed: not drawn`);
        continue;
      }
      const drawn = await drawEntry(entry, raster, outDir, anchorsByFile);
      reduced += drawn.reduced;
      const count = String(entry.plates.length).padStart(2);
      console.log(`${entry.dir.padEnd(30)} ${count} plates  ${megabytes(drawn.bytesWritten)}`);
    }
  } finally {
    await raster.close();
  }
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
  return validate({ outDir });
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

async function validate({ outDir }) {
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
  console.log(
    [
      `Entries:      ${stats.entries} (${lots.length} lots, ${submissions.length} submissions)`,
      `Plates:       ${stats.plates} illustrative, ${stats.photographs} licensed photographs`,
      `Findings:     ${stats.findings}: ${stats.closeups} with a close-up, ${stats.findings - stats.closeups} without one by design`,
      `Plates total: ${stats.totalBytes} bytes (${megabytes(stats.totalBytes)})`,
      `Plate size:   ${kilobytes(stats.smallestBytes)} smallest, ${kilobytes(stats.medianBytes)} median, ${kilobytes(stats.largestBytes)} largest; ${stats.outsideTypical} outside 40-110 KB`,
    ].join('\n'),
  );
  for (const warning of warnings) console.warn(`warning: ${warning}`);
  for (const error of errors) console.error(`error: ${error}`);
  console.log(
    errors.length
      ? `FAILED with ${errors.length} error(s)`
      : 'Manifest and media are consistent with the inventory.',
  );
  return errors.length === 0;
}

const USAGE = `Usage: node src/cli.js <generate|validate> [--out <dir>] [--only <dir,dir>]

  generate   draw every plate into --out (default seed/demo/media), write manifest.json, validate
  validate   check --out against seed/demo/inventory.json
  --only     with generate: redraw only the named entries (e.g. lot-024); the manifest is left alone`;

function parseCommandLine() {
  try {
    return parseArgs({
      allowPositionals: true,
      options: {
        out: { type: 'string' },
        only: { type: 'string' },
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
const commands = {
  generate: () => generate({ outDir, only: values.only?.split(',') }),
  validate: () => validate({ outDir }),
};
const run = commands[positionals[0]];

if (values.help || !run) {
  console.log(USAGE);
  process.exitCode = values.help ? 0 : 2;
} else {
  process.exitCode = (await run()) ? 0 : 1;
}
