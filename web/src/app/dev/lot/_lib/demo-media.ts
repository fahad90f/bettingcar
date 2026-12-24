/*
 * Reads the demo plates in seed/demo/media for the local lot preview. Nothing here
 * decides whether the request may be served: the route handler does that first.
 */
import 'server-only';

import { createReadStream } from 'node:fs';
import { readFile, stat } from 'node:fs/promises';
import path from 'node:path';
import { Readable } from 'node:stream';

/** Widths the preview offers besides the full plate, as the lot fixture lists them. */
export const RENDITION_WIDTHS: readonly number[] = [480, 960];

/** seed/demo/media, which sits beside this package in the repository. */
function mediaRoot(): string {
  return path.resolve(/* turbopackIgnore: true */ process.cwd(), '..', 'seed', 'demo', 'media');
}

interface ManifestEntry {
  images: { file: string }[];
}

interface Manifest {
  lots: Record<string, ManifestEntry>;
  submissions: Record<string, ManifestEntry>;
}

let knownFiles: Promise<ReadonlySet<string>> | undefined;

/**
 * The files the manifest lists. A request is only ever answered with one of these, so
 * no path taken from a URL reaches the file system unchecked.
 */
function listedFiles(): Promise<ReadonlySet<string>> {
  knownFiles ??= readFile(path.join(mediaRoot(), 'manifest.json'), 'utf8')
    .then((text) => {
      const manifest = JSON.parse(text) as Manifest;
      const entries = [...Object.values(manifest.lots), ...Object.values(manifest.submissions)];
      return new Set(entries.flatMap((entry) => entry.images.map((image) => image.file)));
    })
    .catch((error: unknown) => {
      knownFiles = undefined;
      throw error;
    });
  return knownFiles;
}

export interface DemoPlate {
  body: ReadableStream<Uint8Array> | Uint8Array<ArrayBuffer>;
  byteLength: number;
}

const renditions = new Map<string, Uint8Array<ArrayBuffer>>();

/**
 * One plate, whole or scaled down to `width`. Null when the manifest does not list
 * `file`. The full plate is streamed from disk; a narrower rendition is made once and
 * kept in memory, which a few hundred small JPEGs do not strain.
 */
export async function readDemoPlate(file: string, width?: number): Promise<DemoPlate | null> {
  if (!(await listedFiles()).has(file)) return null;
  const absolute = path.join(mediaRoot(), file);

  if (width === undefined) {
    const { size } = await stat(absolute);
    const body = Readable.toWeb(createReadStream(absolute)) as ReadableStream<Uint8Array>;
    return { body, byteLength: size };
  }

  const key = `${file}@${width}`;
  let rendition = renditions.get(key);
  if (!rendition) {
    // The image library is a development dependency, loaded only when a rendition is
    // asked for; production servers never reach this line.
    const { default: sharp } = await import('sharp');
    const encoded = await sharp(absolute).resize({ width }).jpeg({ quality: 82 }).toBuffer();
    rendition = new Uint8Array(encoded);
    renditions.set(key, rendition);
  }
  return { body: rendition, byteLength: rendition.byteLength };
}
