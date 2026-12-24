// Generates the brand artwork from config/market.json and the self-hosted fonts:
//
//   src/components/brand/brand-paths.ts   vector paths for <Wordmark> and <Monogram>
//   src/app/icon.svg, favicon.ico, apple-icon.png, public/icons/*.png
//
// The wordmark letterforms are real outlines taken from the font files, so the
// artwork never depends on a font being loaded. Re-run after changing
// brand.short_name or brand.descriptor:
//
//   pnpm brand:generate
//   pnpm brand:generate --preview /some/dir   (also writes PNG proofs for review)
//
// The leaf symbol is drawn below from a handful of parameters. It is specific to the
// current working name; a rebrand replaces `leafGeometry` and keeps everything else.
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import path from 'node:path';
import * as fontkit from 'fontkit';
import sharp from 'sharp';

const webDir = path.join(import.meta.dirname, '..');
const fontsDir = path.join(webDir, 'src', 'fonts');
const market = JSON.parse(await readFile(path.join(webDir, '..', 'config', 'market.json'), 'utf8'));

const COLORS = { green: '#134C3F', page: '#F8F8F5', ink: '#18211F' };

// Sturdy enough to hold at 24px tall, still clearly a text-serif rather than a display cut.
const NAME_FACE = {
  file: 'source-serif-4-latin-opsz-normal.woff2',
  variation: { wght: 520, opsz: 32 },
};
const DESCRIPTOR_FACE = { file: 'inter-latin-wght-normal.woff2', variation: { wght: 560 } };

const round = (value) => Math.round(value * 100) / 100;

// ---------------------------------------------------------------------------
// Text outlines
// ---------------------------------------------------------------------------

function loadFace({ file, variation }) {
  const font = fontkit.openSync(path.join(fontsDir, file));
  return {
    font: font.getVariation(variation),
    unitsPerEm: font.unitsPerEm,
    capHeight: font.capHeight,
  };
}

/**
 * Outlines `text` with its baseline on y = 0 (y grows downwards) and the given cap
 * height in output units. `tracking` is extra advance per glyph, in em.
 */
function outlineText(face, text, capHeight, tracking = 0) {
  const scale = capHeight / face.capHeight;
  const run = face.font.layout(text);
  const parts = [];
  let cursor = 0;
  run.glyphs.forEach((glyph, index) => {
    if (glyph.id === 0) {
      throw new Error(`The font has no glyph for "${text[index]}" in "${text}"`);
    }
    const position = run.positions[index];
    const originX = cursor + position.xOffset * scale;
    const originY = -position.yOffset * scale;
    for (const { command, args } of glyph.path.commands) {
      const points = [];
      for (let i = 0; i < args.length; i += 2) {
        points.push(`${round(originX + args[i] * scale)} ${round(originY - args[i + 1] * scale)}`);
      }
      parts.push(SVG_COMMAND[command] + points.join(' '));
    }
    cursor += position.xAdvance * scale + tracking * face.unitsPerEm * scale;
  });
  const width = cursor - tracking * face.unitsPerEm * scale;
  return { d: parts.join(''), width };
}

const SVG_COMMAND = {
  moveTo: 'M',
  lineTo: 'L',
  quadraticCurveTo: 'Q',
  bezierCurveTo: 'C',
  closePath: 'Z',
};

// ---------------------------------------------------------------------------
// Leaf symbol: an alder leaf, round with the notched tip that sets the species apart,
// split by its midrib. Each half is one closed contour, so the shape renders the same
// in every rasteriser with the default fill rule.
// ---------------------------------------------------------------------------

const leafGeometry = {
  // Drawn on a 64-unit grid, centred on x = 32.
  centre: 32,
  notchY: 11.9,
  shoulder: { x: 40.6, y: 9.2 },
  widest: { x: 52, y: 28.4 },
  baseY: 51.6,
  stemEndY: 60,
  veinAngle: 54, // degrees from vertical
};

function cubicPoint(p0, p1, p2, p3, t) {
  const u = 1 - t;
  return {
    x: u ** 3 * p0.x + 3 * u * u * t * p1.x + 3 * u * t * t * p2.x + t ** 3 * p3.x,
    y: u ** 3 * p0.y + 3 * u * u * t * p1.y + 3 * u * t * t * p2.y + t ** 3 * p3.y,
  };
}

/** The outer edge of the right half as three cubic segments, apex to base. */
function leafEdge(g, halfChannel) {
  const start = { x: g.centre + halfChannel, y: g.notchY };
  const base = { x: g.centre + halfChannel, y: g.baseY };
  return [
    [
      start,
      { x: start.x + 0.9, y: g.notchY - 1.7 },
      { x: g.shoulder.x - 3.4, y: g.shoulder.y },
      g.shoulder,
    ],
    [
      g.shoulder,
      { x: g.shoulder.x + 6.6, y: g.shoulder.y },
      { x: g.widest.x, y: g.widest.y - 11.4 },
      g.widest,
    ],
    [
      g.widest,
      { x: g.widest.x, y: g.widest.y + 12.4 },
      { x: g.centre + 9.6, y: g.baseY - 5.4 },
      base,
    ],
  ];
}

/** Distance from `origin` along `direction` to the leaf edge. */
function distanceToEdge(edge, origin, direction) {
  let best = Infinity;
  for (const segment of edge) {
    let previous = segment[0];
    for (let step = 1; step <= 200; step += 1) {
      const point = cubicPoint(...segment, step / 200);
      const hit = intersectRay(origin, direction, previous, point);
      if (hit !== null && hit < best) best = hit;
      previous = point;
    }
  }
  return best;
}

function intersectRay(origin, direction, a, b) {
  const sx = b.x - a.x;
  const sy = b.y - a.y;
  const denominator = direction.x * sy - direction.y * sx;
  if (Math.abs(denominator) < 1e-9) return null;
  const along = ((a.x - origin.x) * sy - (a.y - origin.y) * sx) / denominator;
  const across = ((a.x - origin.x) * direction.y - (a.y - origin.y) * direction.x) / denominator;
  return along > 0 && across >= 0 && across <= 1 ? along : null;
}

/**
 * @param {{ halfChannel: number, veins: number[], veinHalfWidth: number, veinInset: number }} detail
 * `veins` are the heights at which side veins leave the midrib. Each vein is a slot of
 * `veinHalfWidth` (measured along the midrib) that narrows towards the leaf edge.
 */
const VEIN_TAPER = 0.45;

function leafPath(detail) {
  const g = leafGeometry;
  const { halfChannel, veins, veinHalfWidth, veinInset } = detail;
  const edge = leafEdge(g, halfChannel);
  const angle = (g.veinAngle * Math.PI) / 180;
  const direction = { x: Math.sin(angle), y: -Math.cos(angle) };
  const innerX = g.centre + halfChannel;

  const half = (mirror) => {
    const x = (value) => round(mirror ? 2 * g.centre - value : value);
    const parts = [`M${x(edge[0][0].x)} ${round(edge[0][0].y)}`];
    for (const [, c1, c2, end] of edge) {
      parts.push(
        `C${x(c1.x)} ${round(c1.y)} ${x(c2.x)} ${round(c2.y)} ${x(end.x)} ${round(end.y)}`,
      );
    }
    // Back up the midrib, stepping into each vein on the way.
    for (const y of [...veins].sort((a, b) => b - a)) {
      const origin = { x: innerX, y };
      const reach = distanceToEdge(edge, origin, direction) - veinInset;
      const tip = { x: origin.x + direction.x * reach, y: origin.y + direction.y * reach };
      const tipHalfWidth = veinHalfWidth * VEIN_TAPER;
      parts.push(
        `L${x(innerX)} ${round(y + veinHalfWidth)}`,
        `L${x(tip.x)} ${round(tip.y + tipHalfWidth)}`,
        `L${x(tip.x)} ${round(tip.y - tipHalfWidth)}`,
        `L${x(innerX)} ${round(y - veinHalfWidth)}`,
      );
    }
    parts.push('Z');
    return parts.join('');
  };

  const stemTop = g.baseY - 2.6;
  const stem =
    `M${round(g.centre - halfChannel)} ${round(stemTop)}` +
    `H${round(g.centre + halfChannel)}V${g.stemEndY}H${round(g.centre - halfChannel)}Z`;
  return half(false) + half(true) + stem;
}

const LEAF_BOUNDS = {
  x: 2 * leafGeometry.centre - leafGeometry.widest.x,
  y: leafGeometry.shoulder.y,
  width: 2 * (leafGeometry.widest.x - leafGeometry.centre),
  height: leafGeometry.stemEndY - leafGeometry.shoulder.y,
};

const leaf = {
  // Midrib and three pairs of veins: for sizes of roughly 28px and up.
  detailed: leafPath({
    halfChannel: 0.85,
    veins: [44.4, 36.2, 28, 19.8],
    veinHalfWidth: 0.72,
    veinInset: 3.6,
  }),
  // Midrib only, slightly wider: stays open at favicon sizes.
  simple: leafPath({ halfChannel: 1.35, veins: [], veinHalfWidth: 0, veinInset: 0 }),
};

// ---------------------------------------------------------------------------
// Lockups. Units: the cap height of the name is 100.
// ---------------------------------------------------------------------------

const CAP = 100;
const nameFace = loadFace(NAME_FACE);
const descriptorFace = loadFace(DESCRIPTOR_FACE);

const name = outlineText(nameFace, market.brand.short_name, CAP);
const DESCRIPTOR_CAP = 43;
const descriptor = outlineText(
  descriptorFace,
  market.brand.descriptor.toLocaleUpperCase('en'),
  DESCRIPTOR_CAP,
  0.15,
);

// The leaf blade stands on the baseline and rises a little above the capitals; the stem
// hangs below, the only descender in the lockup.
const LEAF_BLADE_HEIGHT = CAP * 1.16;
const leafScale = LEAF_BLADE_HEIGHT / (leafGeometry.baseY - leafGeometry.shoulder.y);
const leafBox = {
  width: LEAF_BOUNDS.width * leafScale,
  top: -LEAF_BLADE_HEIGHT,
  bottom: (leafGeometry.stemEndY - leafGeometry.baseY) * leafScale,
};
const leafTransform = (offsetX) =>
  `translate(${round(offsetX - LEAF_BOUNDS.x * leafScale)} ${round(-leafGeometry.baseY * leafScale)}) scale(${round(leafScale * 1000) / 1000})`;

const ASCENDER = (nameFace.font.ascent / nameFace.capHeight) * CAP * 0.74; // tallest lowercase stroke
const top = -Math.max(LEAF_BLADE_HEIGHT, ASCENDER);
const bottom = leafBox.bottom;
const GAP_MARK = 30;
const nameX = leafBox.width + GAP_MARK;
const RULE = { gap: 44, width: 3 };
const ruleX = nameX + name.width + RULE.gap;
const descriptorX = ruleX + RULE.width + RULE.gap;

function lockup(width) {
  return {
    viewBox: `0 ${round(top)} ${round(width)} ${round(bottom - top)}`,
    width: round(width),
    height: round(bottom - top),
    // Distance from the top edge to the baseline of the lettering.
    baseline: round(-top),
  };
}

const translate = (d, x) => ({ d, transform: `translate(${round(x)} 0)` });

const artwork = {
  /** Accessible name of every lockup. */
  label: market.brand.name,
  mark: {
    viewBox: `${round(LEAF_BOUNDS.x)} ${round(LEAF_BOUNDS.y)} ${round(LEAF_BOUNDS.width)} ${round(LEAF_BOUNDS.height)}`,
    width: round(LEAF_BOUNDS.width),
    height: round(LEAF_BOUNDS.height),
    detailed: leaf.detailed,
    simple: leaf.simple,
  },
  compact: {
    ...lockup(nameX + name.width),
    markTransform: leafTransform(0),
    name: translate(name.d, nameX),
  },
  full: {
    ...lockup(descriptorX + descriptor.width),
    markTransform: leafTransform(0),
    name: translate(name.d, nameX),
    rule: { x: round(ruleX), y: -CAP, width: RULE.width, height: CAP },
    descriptor: translate(descriptor.d, descriptorX),
  },
};

// ---------------------------------------------------------------------------
// Outputs
// ---------------------------------------------------------------------------

const banner = `// GENERATED by scripts/generate-brand.mjs from config/market.json. Do not edit.
// Run \`pnpm brand:generate\` after changing the brand name or descriptor.
`;

await mkdir(path.join(webDir, 'src', 'components', 'brand'), { recursive: true });
await writeFile(
  path.join(webDir, 'src', 'components', 'brand', 'brand-paths.ts'),
  `${banner}\nexport const brandArtwork = ${JSON.stringify(artwork, null, 2)} as const;\n`,
);

/** Square app icon: the leaf in the page colour on a deep green tile. */
function tileSvg({ size, detail, radius, bleed }) {
  // `bleed` leaves the safe zone that maskable icons need around the symbol.
  const symbol = size * (bleed ? 0.5 : 0.68);
  const scale = symbol / LEAF_BOUNDS.height;
  const x = (size - LEAF_BOUNDS.width * scale) / 2 - LEAF_BOUNDS.x * scale;
  const y = (size - symbol) / 2 - LEAF_BOUNDS.y * scale;
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${size} ${size}" width="${size}" height="${size}">` +
    `<rect width="${size}" height="${size}" rx="${radius}" fill="${COLORS.green}"/>` +
    `<path transform="translate(${round(x)} ${round(y)}) scale(${round(scale * 1000) / 1000})" fill="${COLORS.page}" d="${leaf[detail]}"/>` +
    `</svg>\n`
  );
}

const png = (svg, size) =>
  sharp(Buffer.from(svg), { density: 384 }).resize(size, size).png().toBuffer();

/** An .ico container holding PNG images (supported by every current browser). */
function ico(images) {
  const header = Buffer.alloc(6 + 16 * images.length);
  header.writeUInt16LE(1, 2);
  header.writeUInt16LE(images.length, 4);
  let offset = header.length;
  images.forEach(({ size, data }, index) => {
    const entry = 6 + 16 * index;
    header.writeUInt8(size === 256 ? 0 : size, entry);
    header.writeUInt8(size === 256 ? 0 : size, entry + 1);
    header.writeUInt16LE(1, entry + 4);
    header.writeUInt16LE(32, entry + 6);
    header.writeUInt32LE(data.length, entry + 8);
    header.writeUInt32LE(offset, entry + 12);
    offset += data.length;
  });
  return Buffer.concat([header, ...images.map((image) => image.data)]);
}

const appDir = path.join(webDir, 'src', 'app');
const iconsDir = path.join(webDir, 'public', 'icons');
await mkdir(iconsDir, { recursive: true });

await writeFile(path.join(appDir, 'icon.svg'), tileSvg({ size: 64, detail: 'simple', radius: 14 }));
await writeFile(
  path.join(appDir, 'favicon.ico'),
  ico(
    await Promise.all(
      [16, 32, 48].map(async (size) => ({
        size,
        data: await png(tileSvg({ size: 64, detail: 'simple', radius: 14 }), size),
      })),
    ),
  ),
);
await writeFile(
  path.join(appDir, 'apple-icon.png'),
  await png(tileSvg({ size: 180, detail: 'detailed', radius: 0 }), 180),
);
for (const size of [192, 512]) {
  await writeFile(
    path.join(iconsDir, `icon-${size}.png`),
    await png(tileSvg({ size, detail: 'detailed', radius: size * 0.22 }), size),
  );
}
await writeFile(
  path.join(iconsDir, 'icon-maskable-512.png'),
  await png(tileSvg({ size: 512, detail: 'detailed', radius: 0, bleed: true }), 512),
);

console.log(`Brand artwork generated for "${market.brand.name}"`);

// ---------------------------------------------------------------------------
// Optional proofs
// ---------------------------------------------------------------------------

const previewFlag = process.argv.indexOf('--preview');
if (previewFlag !== -1) {
  const previewDir = process.argv[previewFlag + 1];
  if (!previewDir) throw new Error('--preview needs a directory');
  await mkdir(previewDir, { recursive: true });

  const lockupSvg = (art, height, withDescriptor) => {
    const width = (art.width / art.height) * height;
    return (
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${art.viewBox}" width="${round(width)}" height="${height}">` +
      `<path transform="${art.markTransform}" fill="${COLORS.green}" d="${height < 40 ? leaf.simple : leaf.detailed}"/>` +
      `<path transform="${art.name.transform}" fill="${COLORS.ink}" d="${art.name.d}"/>` +
      (withDescriptor
        ? `<rect x="${art.rule.x}" y="${art.rule.y}" width="${art.rule.width}" height="${art.rule.height}" fill="#74827C"/>` +
          `<path transform="${art.descriptor.transform}" fill="#53615C" d="${art.descriptor.d}"/>`
        : '') +
      `</svg>`
    );
  };

  const rows = [
    ...[24, 32, 48, 96].map((height) => lockupSvg(artwork.compact, height, false)),
    ...[24, 28, 40, 72].map((height) => lockupSvg(artwork.full, height, true)),
    ...[16, 32, 64, 128].map((size) =>
      tileSvg({ size, detail: size < 48 ? 'simple' : 'detailed', radius: size * 0.22 }),
    ),
  ];
  let y = 24;
  const placed = rows.map((svg) => {
    const height = Number(/height="([\d.]+)"/.exec(svg)[1]);
    const element = svg.replace('<svg ', `<svg x="24" y="${y}" `);
    y += height + 28;
    return element;
  });
  const sheet =
    `<svg xmlns="http://www.w3.org/2000/svg" width="900" height="${y}">` +
    `<rect width="900" height="${y}" fill="${COLORS.page}"/>${placed.join('')}</svg>`;
  await sharp(Buffer.from(sheet), { density: 144 })
    .png()
    .toFile(path.join(previewDir, 'brand-proof.png'));
  await sharp(
    Buffer.from(
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${artwork.mark.viewBox}" width="${artwork.mark.width * 10}" height="${artwork.mark.height * 10}"><path fill="${COLORS.green}" d="${leaf.detailed}"/></svg>`,
    ),
  )
    .flatten({ background: COLORS.page })
    .png()
    .toFile(path.join(previewDir, 'brand-mark-large.png'));
  console.log(`Proofs written to ${previewDir}`);
}
