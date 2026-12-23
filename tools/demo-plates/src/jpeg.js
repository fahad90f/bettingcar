// Reads the pixel dimensions of a JPEG from its frame header, so validation
// needs no image library.

const SOI = 0xffd8;
// Start-of-frame markers (baseline, progressive, …), excluding DHT, JPG and DAC.
const isFrameHeader = (marker) =>
  marker >= 0xc0 && marker <= 0xcf && ![0xc4, 0xc8, 0xcc].includes(marker);

/**
 * @param {Buffer} bytes
 * @returns {{width: number, height: number}}
 */
export function jpegSize(bytes) {
  if (bytes.length < 4 || bytes.readUInt16BE(0) !== SOI) throw new Error('Not a JPEG file');
  let offset = 2;
  while (offset + 4 <= bytes.length) {
    if (bytes[offset] !== 0xff) throw new Error('Corrupt JPEG: marker expected');
    const marker = bytes[offset + 1];
    if (marker === 0xff) {
      offset += 1;
      continue;
    }
    const length = bytes.readUInt16BE(offset + 2);
    if (isFrameHeader(marker)) {
      return { height: bytes.readUInt16BE(offset + 5), width: bytes.readUInt16BE(offset + 7) };
    }
    offset += 2 + length;
  }
  throw new Error('Corrupt JPEG: no frame header');
}
