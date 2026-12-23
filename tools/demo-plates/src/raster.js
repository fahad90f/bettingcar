// Rasterises plate SVG to JPEG with headless Chromium. One page is reused for
// every plate; fonts are embedded so the result does not depend on what is
// installed on the machine. The same page reads finished files back, so that
// what is checked is the pixels a viewer will see.

import { readFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { FONT_FAMILY, PAPER, PLATE_HEIGHT, PLATE_WIDTH } from './lib/style.js';

/** Chosen so a typical plate lands between 40 and 110 KB. */
export const JPEG_QUALITY = 86;
export const MIN_JPEG_QUALITY = 70;
export const MAX_PLATE_BYTES = 110_000;
const QUALITY_STEP = 4;

const require = createRequire(import.meta.url);
const FONT_WEIGHTS = [400, 500, 600];

async function fontFaces() {
  const faces = await Promise.all(
    FONT_WEIGHTS.map(async (weight) => {
      const file = require.resolve(`@fontsource/inter/files/inter-latin-${weight}-normal.woff2`);
      const data = (await readFile(file)).toString('base64');
      return `@font-face{font-family:'Inter';font-style:normal;font-weight:${weight};src:url(data:font/woff2;base64,${data}) format('woff2');}`;
    }),
  );
  return faces.join('');
}

export class Rasteriser {
  #browser;
  #page;

  async open() {
    const { chromium } = require('playwright');
    this.#browser = await chromium.launch({
      args: ['--force-color-profile=srgb', '--font-render-hinting=none', '--disable-lcd-text'],
    });
    this.#page = await this.#browser.newPage({
      viewport: { width: PLATE_WIDTH, height: PLATE_HEIGHT },
      deviceScaleFactor: 1,
    });
    await this.#page.setContent(
      `<!doctype html><html><head><meta charset="utf-8"><style>${await fontFaces()}
       html,body{margin:0;background:${PAPER};}svg{display:block;}</style></head><body></body></html>`,
    );
    const ready = await this.#page.evaluate(async (weights) => {
      await Promise.all(weights.map((w) => document.fonts.load(`${w} 24px Inter`)));
      return weights.every((w) => document.fonts.check(`${w} 24px Inter`));
    }, FONT_WEIGHTS);
    if (!ready) throw new Error(`The embedded ${FONT_FAMILY} faces did not load`);
  }

  /** Renders one plate and returns the JPEG bytes at the given quality. */
  async jpeg(svg, quality) {
    await this.#page.evaluate((markup) => {
      document.body.innerHTML = markup;
    }, svg);
    return this.#page.screenshot({ type: 'jpeg', quality });
  }

  /**
   * Renders one plate at the house quality, stepping the quality down only if
   * the file would exceed `maxBytes`. Returns the bytes and the quality used.
   */
  async encode(
    svg,
    { quality = JPEG_QUALITY, maxBytes = MAX_PLATE_BYTES, floor = MIN_JPEG_QUALITY } = {},
  ) {
    let used = quality;
    let bytes = await this.jpeg(svg, used);
    while (bytes.length > maxBytes && used - QUALITY_STEP >= floor) {
      used -= QUALITY_STEP;
      bytes = await this.#page.screenshot({ type: 'jpeg', quality: used });
    }
    return { bytes, quality: used };
  }

  /** Renders markup that may contain `<img>` elements, once they have decoded. */
  async picture(markup, { type = 'png', quality } = {}) {
    await this.#page.evaluate(async (html) => {
      document.body.innerHTML = html;
      await Promise.all([...document.images].map((image) => image.decode()));
    }, markup);
    return this.#page.screenshot({ type, quality });
  }

  /**
   * Decodes an image file and returns the pixels of the given boxes.
   * @param {Buffer} bytes  a JPEG or PNG file
   * @param {Array<{x: number, y: number, width: number, height: number}>} boxes in image pixels
   * @returns {Promise<{width: number, height: number, regions: Buffer[]}>} the image size and
   *   one RGBA buffer per box, row by row
   */
  async readPixels(bytes, boxes) {
    const read = await this.#page.evaluate(
      async ({ file, areas }) => {
        const binary = (text) => Uint8Array.from(atob(text), (ch) => ch.charCodeAt(0));
        const bitmap = await createImageBitmap(new Blob([binary(file)]));
        const regions = areas.map((area) => {
          const canvas = new OffscreenCanvas(area.width, area.height);
          const context = canvas.getContext('2d', { willReadFrequently: true });
          context.drawImage(bitmap, -area.x, -area.y);
          const { data } = context.getImageData(0, 0, area.width, area.height);
          let text = '';
          for (let i = 0; i < data.length; i += 0x8000)
            text += String.fromCharCode(...data.subarray(i, i + 0x8000));
          return btoa(text);
        });
        const size = { width: bitmap.width, height: bitmap.height };
        bitmap.close();
        return { ...size, regions };
      },
      { file: bytes.toString('base64'), areas: boxes },
    );
    return { ...read, regions: read.regions.map((region) => Buffer.from(region, 'base64')) };
  }

  async close() {
    await this.#browser?.close();
  }
}
