import assert from 'node:assert/strict';
import { test } from 'node:test';
import { jpegSize } from '../src/jpeg.js';

const segment = (marker, payload) =>
  Buffer.concat([
    Buffer.from([0xff, marker, (payload.length + 2) >> 8, (payload.length + 2) & 0xff]),
    payload,
  ]);
const frame = (marker, width, height) =>
  segment(
    marker,
    Buffer.from([
      8,
      height >> 8,
      height & 0xff,
      width >> 8,
      width & 0xff,
      3,
      1,
      0x22,
      0,
      2,
      0x11,
      1,
      3,
      0x11,
      1,
    ]),
  );
const SOI = Buffer.from([0xff, 0xd8]);

test('reads the size from a baseline frame after other segments', () => {
  const bytes = Buffer.concat([
    SOI,
    segment(0xe0, Buffer.from('JFIF\0\x01\x01\0\0\x01\0\x01\0\0', 'binary')),
    segment(0xdb, Buffer.alloc(65)),
    frame(0xc0, 1600, 1200),
  ]);
  assert.deepEqual(jpegSize(bytes), { width: 1600, height: 1200 });
});

test('reads the size from a progressive frame and skips Huffman tables', () => {
  const bytes = Buffer.concat([SOI, segment(0xc4, Buffer.alloc(20)), frame(0xc2, 320, 240)]);
  assert.deepEqual(jpegSize(bytes), { width: 320, height: 240 });
});

test('rejects files that are not JPEGs or have no frame', () => {
  assert.throws(() => jpegSize(Buffer.from('\x89PNG\r\n\x1a\n', 'binary')), /Not a JPEG/);
  assert.throws(
    () => jpegSize(Buffer.concat([SOI, segment(0xe0, Buffer.alloc(4))])),
    /no frame header/,
  );
});
