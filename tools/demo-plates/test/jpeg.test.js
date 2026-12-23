import assert from 'node:assert/strict';
import { test } from 'node:test';
import { jpegCommentBytes, jpegComments, jpegSize, withJpegComment } from '../src/jpeg.js';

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

const NOTE = 'Illustration \u2014 demo vehicle, not a photograph';
const COMMENT = 0xfe;

test('a comment is written after the leading application segments and read back', () => {
  const app0 = segment(0xe0, Buffer.from('JFIF\0\x01\x01\0\0\x01\0\x01\0\0', 'binary'));
  const app2 = segment(0xe2, Buffer.alloc(30, 7));
  const rest = Buffer.concat([segment(0xdb, Buffer.alloc(65)), frame(0xc0, 1600, 1200)]);
  const plain = Buffer.concat([SOI, app0, app2, rest]);
  assert.deepEqual(jpegComments(plain), []);

  const labelled = withJpegComment(plain, NOTE);
  assert.deepEqual(jpegComments(labelled), [NOTE]);
  assert.deepEqual(jpegSize(labelled), { width: 1600, height: 1200 });
  // Everything else is byte for byte what it was, in the same order.
  const comment = segment(COMMENT, Buffer.from(NOTE, 'utf8'));
  assert.deepEqual(labelled, Buffer.concat([SOI, app0, app2, comment, rest]));
  assert.equal(labelled.length, plain.length + comment.length);
  assert.equal(jpegCommentBytes(NOTE), comment.length);
});

test('a file without application segments takes the comment right after the start marker', () => {
  const labelled = withJpegComment(Buffer.concat([SOI, frame(0xc0, 8, 8)]), 'note');
  assert.equal(labelled[3], COMMENT);
  assert.deepEqual(jpegComments(labelled), ['note']);
});

test('comments are not looked for in the image data', () => {
  const scan = segment(0xda, Buffer.alloc(10));
  const hidden = segment(COMMENT, Buffer.from(NOTE, 'utf8'));
  assert.deepEqual(jpegComments(Buffer.concat([SOI, frame(0xc0, 8, 8), scan, hidden])), []);
});

test('an empty or oversized comment and a file that is not a JPEG are refused', () => {
  const jpeg = Buffer.concat([SOI, frame(0xc0, 8, 8)]);
  assert.throws(() => withJpegComment(jpeg, ''), /between 1 and 65533 bytes/);
  assert.throws(() => withJpegComment(jpeg, 'x'.repeat(65534)), /between 1 and 65533 bytes/);
  assert.throws(() => withJpegComment(Buffer.from('GIF89a'), NOTE), /Not a JPEG/);
  assert.throws(() => jpegComments(Buffer.from('GIF89a')), /Not a JPEG/);
});
