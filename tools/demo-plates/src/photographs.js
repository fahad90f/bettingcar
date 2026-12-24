// Licensed photographs, when a lot has them. A lot listed in
// seed/demo/media/photographs.json is not illustrated: its record is taken
// from that file as written and its pictures live under photographs/, a
// directory the generator never touches. A lot is either illustrated or
// photographed, never both, so an illustration can not sit beside evidence.

import { readFile } from 'node:fs/promises';
import { join } from 'node:path';

export const PHOTOGRAPHS_FILE = 'photographs.json';
export const PHOTOGRAPHS_DIR = 'photographs';

const GROUPS = ['lots', 'submissions'];

/**
 * @param {string} mediaDir seed/demo/media
 * @returns {Promise<{lots: object, submissions: object}>} records keyed like the manifest; empty when the file is absent
 */
export async function loadPhotographs(mediaDir) {
  let text;
  try {
    text = await readFile(join(mediaDir, PHOTOGRAPHS_FILE), 'utf8');
  } catch (error) {
    if (error.code === 'ENOENT') return { lots: {}, submissions: {} };
    throw error;
  }
  const parsed = JSON.parse(text);
  const photographs = { lots: {}, submissions: {} };
  for (const group of GROUPS) {
    for (const [key, record] of Object.entries(parsed[group] ?? {})) {
      if (!Array.isArray(record.images) || !Array.isArray(record.findings)) {
        throw new Error(
          `${PHOTOGRAPHS_FILE}: ${group}.${key} needs "images" and "findings" arrays`,
        );
      }
      for (const image of record.images) {
        if (!String(image.file).startsWith(`${PHOTOGRAPHS_DIR}/`)) {
          throw new Error(`${PHOTOGRAPHS_FILE}: ${image.file} must be under ${PHOTOGRAPHS_DIR}/`);
        }
      }
      photographs[group][key] = record;
    }
  }
  return photographs;
}
