// Reads the pixel dimensions and the comment of a JPEG from its header
// segments, and writes a comment into one, so validation needs no image
// library. The comment is where every plate repeats, as text a program can
// read, the notice that is drawn into its pixels.

const SOI = 0xffd8;
const SOS = 0xda;
const COM = 0xfe;
const MAX_SEGMENT_PAYLOAD = 0xffff - 2;
// Start-of-frame markers (baseline, progressive, …), excluding DHT, JPG and DAC.
const isFrameHeader = (marker) =>
  marker >= 0xc0 && marker <= 0xcf && ![0xc4, 0xc8, 0xcc].includes(marker);
const isApplicationData = (marker) => marker >= 0xe0 && marker <= 0xef;

function assertJpeg(bytes) {
  if (bytes.length < 4 || bytes.readUInt16BE(0) !== SOI) throw new Error('Not a JPEG file');
}

/** The header segments in file order, up to and including the start of the scan. */
function* headerSegments(bytes) {
  assertJpeg(bytes);
  let offset = 2;
  while (offset + 4 <= bytes.length) {
    if (bytes[offset] !== 0xff) throw new Error('Corrupt JPEG: marker expected');
    const marker = bytes[offset + 1];
    if (marker === 0xff) {
      offset += 1;
      continue;
    }
    const length = bytes.readUInt16BE(offset + 2);
    yield { marker, offset, payload: bytes.subarray(offset + 4, offset + 2 + length) };
    if (marker === SOS) return;
    offset += 2 + length;
  }
}

/**
 * @param {Buffer} bytes
 * @returns {{width: number, height: number}}
 */
export function jpegSize(bytes) {
  for (const { marker, payload } of headerSegments(bytes)) {
    if (isFrameHeader(marker)) {
      return { height: payload.readUInt16BE(1), width: payload.readUInt16BE(3) };
    }
  }
  throw new Error('Corrupt JPEG: no frame header');
}

/**
 * @param {Buffer} bytes
 * @returns {string[]} the text of every comment segment, in file order
 */
export function jpegComments(bytes) {
  const comments = [];
  for (const { marker, payload } of headerSegments(bytes)) {
    if (marker === COM) comments.push(payload.toString('utf8'));
  }
  return comments;
}

/** How many bytes a comment segment holding `text` adds to a file. */
export const jpegCommentBytes = (text) => Buffer.byteLength(text, 'utf8') + 4;

/**
 * Returns a copy of the JPEG with `text` as a comment segment, placed after
 * the application segments that must lead the file. The image data is untouched.
 * @param {Buffer} bytes
 * @param {string} text
 */
export function withJpegComment(bytes, text) {
  assertJpeg(bytes);
  const payload = Buffer.from(text, 'utf8');
  if (!payload.length || payload.length > MAX_SEGMENT_PAYLOAD)
    throw new Error('A JPEG comment must be between 1 and 65533 bytes');
  let offset = 2;
  for (const segment of headerSegments(bytes)) {
    if (!isApplicationData(segment.marker)) break;
    offset = segment.offset + 4 + segment.payload.length;
  }
  const header = Buffer.from([0xff, COM, (payload.length + 2) >> 8, (payload.length + 2) & 0xff]);
  return Buffer.concat([bytes.subarray(0, offset), header, payload, bytes.subarray(offset)]);
}
