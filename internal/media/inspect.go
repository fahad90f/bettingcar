package media

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
)

// The file types an upload can have. Nothing else is stored.
const (
	TypeJPEG = "image/jpeg"
	TypePNG  = "image/png"
	TypeWebP = "image/webp"
	TypePDF  = "application/pdf"
)

const (
	// maxImagePixels and maxImageSide bound what an image may claim about itself
	// before anything decodes it. A decoder allocates by the header, so a few
	// kilobytes can ask for gigabytes; fifty megapixels covers current cameras.
	maxImagePixels = 50_000_000
	maxImageSide   = 16_000

	// pdfTrailerWindow is how close to its end a complete PDF carries %%EOF.
	pdfTrailerWindow = 1024
)

var (
	// errUnknownType: the bytes do not begin like any accepted type.
	errUnknownType = errors.New("media: the file is not a JPEG, PNG, WebP or PDF")
	// errDamaged: the structure of the file is broken or ends early.
	errDamaged = errors.New("media: the file is damaged or cut short")
	// errTooManyPixels: the image claims more pixels than is decoded.
	errTooManyPixels = errors.New("media: the image has too many pixels")
	// errAnimated: an animation, which the pipeline does not render.
	errAnimated = errors.New("media: animated images are not supported")
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}

// inspection is what a file says about itself, read without decoding it.
type inspection struct {
	contentType string
	// width and height are the pixel dimensions as stored; zero for a PDF.
	width, height int
}

// sniff names the type the first bytes of a file belong to, or "". The declared
// type and the file name play no part.
func sniff(head []byte) string {
	switch {
	case len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF:
		return TypeJPEG
	case bytes.HasPrefix(head, pngSignature):
		return TypePNG
	case len(head) >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		return TypeWebP
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return TypePDF
	}
	return ""
}

// inspect reads a file from its first byte to its last and reports its type, its
// pixel dimensions and whether its structure is complete. It walks the container
// (JPEG segments, PNG chunks, the RIFF frame, the PDF trailer) and never decodes
// pixels, so it runs in constant memory whatever the file claims.
//
// accept is asked as soon as the type is known and its error ends the inspection,
// which lets a caller stop receiving a file it will refuse anyway. The errors are
// errUnknownType, errDamaged, errTooManyPixels, errAnimated, accept's own, and
// any failure of r other than its end.
func inspect(r io.Reader, accept func(contentType string) error) (inspection, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	head, err := br.Peek(12)
	if err != nil && !errors.Is(err, io.EOF) {
		return inspection{}, err
	}
	found := inspection{contentType: sniff(head)}
	if found.contentType == "" {
		return inspection{}, errUnknownType
	}
	if accept != nil {
		if err := accept(found.contentType); err != nil {
			return inspection{}, err
		}
	}
	switch found.contentType {
	case TypeJPEG:
		found.width, found.height, err = walkJPEG(br)
	case TypePNG:
		found.width, found.height, err = walkPNG(br)
	case TypeWebP:
		found.width, found.height, err = walkWebP(br)
	case TypePDF:
		err = walkPDF(br)
	}
	if err != nil {
		return inspection{}, cutShort(err)
	}
	return found, nil
}

// cutShort turns the end of the input in the middle of a structure into
// errDamaged and passes every other error on: a read that failed says nothing
// about the file.
func cutShort(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return errDamaged
	}
	return err
}

// checkDimensions applies the pixel ceiling to what a header claims.
func checkDimensions(width, height int) error {
	switch {
	case width < 1 || height < 1:
		return errDamaged
	case width > maxImageSide || height > maxImageSide || int64(width)*int64(height) > maxImagePixels:
		return errTooManyPixels
	}
	return nil
}

// JPEG markers the walk tells apart.
const (
	jpegSOI  = 0xD8
	jpegEOI  = 0xD9
	jpegSOS  = 0xDA
	jpegTEM  = 0x01
	jpegRST0 = 0xD0
	jpegRST7 = 0xD7
	jpegAPP1 = 0xE1
)

// isSOF reports whether a marker starts a frame header, which carries the
// dimensions. C4, C8 and CC share the range and are tables.
func isSOF(marker byte) bool {
	return marker >= 0xC0 && marker <= 0xCF && marker != 0xC4 && marker != 0xC8 && marker != 0xCC
}

// walkJPEG follows the segments of a JPEG to its end-of-image marker. Whatever
// follows that marker (a second picture, a motion clip some phones append) is not
// part of the image and is not looked at.
func walkJPEG(br *bufio.Reader) (width, height int, err error) {
	if _, err := br.Discard(2); err != nil {
		return 0, 0, err
	}
	// afterScan is the marker that ended a scan: it was read while skipping the
	// compressed data and is the next segment to handle.
	var afterScan byte
	for {
		marker := afterScan
		afterScan = 0
		if marker == 0 {
			if marker, err = nextJPEGMarker(br); err != nil {
				return 0, 0, err
			}
		}
		switch {
		case marker == jpegEOI:
			if width == 0 {
				return 0, 0, errDamaged // an image without a frame
			}
			return width, height, nil
		case marker == jpegSOI || marker == jpegTEM || (marker >= jpegRST0 && marker <= jpegRST7):
			continue // these stand alone, without a length
		}

		var size [2]byte
		if _, err := io.ReadFull(br, size[:]); err != nil {
			return 0, 0, err
		}
		length := int(binary.BigEndian.Uint16(size[:])) - 2
		if length < 0 {
			return 0, 0, errDamaged
		}
		if isSOF(marker) && width == 0 {
			var frame [5]byte // precision, height, width
			if length < len(frame) {
				return 0, 0, errDamaged
			}
			if _, err := io.ReadFull(br, frame[:]); err != nil {
				return 0, 0, err
			}
			length -= len(frame)
			height = int(binary.BigEndian.Uint16(frame[1:3]))
			width = int(binary.BigEndian.Uint16(frame[3:5]))
			if err := checkDimensions(width, height); err != nil {
				return 0, 0, err
			}
		}
		if _, err := br.Discard(length); err != nil {
			return 0, 0, err
		}
		if marker == jpegSOS {
			// Compressed data follows the scan header. In it a 0xFF is either
			// stuffed (followed by zero), a restart marker, or the next segment.
			if afterScan, err = skipJPEGScan(br); err != nil {
				return 0, 0, err
			}
		}
	}
}

// nextJPEGMarker reads up to the next marker and returns its code. Like libjpeg
// it passes over bytes that should not be there.
func nextJPEGMarker(br *bufio.Reader) (byte, error) {
	for {
		b, err := br.ReadByte()
		if err != nil {
			return 0, err
		}
		if b != 0xFF {
			continue
		}
		for b == 0xFF { // fill bytes
			if b, err = br.ReadByte(); err != nil {
				return 0, err
			}
		}
		if b != 0x00 {
			return b, nil
		}
	}
}

// skipJPEGScan reads past entropy-coded data and returns the marker that ends it.
func skipJPEGScan(br *bufio.Reader) (byte, error) {
	for {
		// ReadSlice finds the next 0xFF with one pass over the buffer.
		if _, err := br.ReadSlice(0xFF); err != nil {
			if errors.Is(err, bufio.ErrBufferFull) {
				continue
			}
			return 0, err
		}
		b, err := br.ReadByte()
		for err == nil && b == 0xFF {
			b, err = br.ReadByte()
		}
		if err != nil {
			return 0, err
		}
		if b == 0x00 || (b >= jpegRST0 && b <= jpegRST7) {
			continue
		}
		return b, nil
	}
}

// walkPNG follows the chunks of a PNG from IHDR to IEND.
func walkPNG(br *bufio.Reader) (width, height int, err error) {
	if _, err := br.Discard(len(pngSignature)); err != nil {
		return 0, 0, err
	}
	sawData := false
	for first := true; ; first = false {
		var header [8]byte
		if _, err := io.ReadFull(br, header[:]); err != nil {
			return 0, 0, err
		}
		length := binary.BigEndian.Uint32(header[:4])
		kind := string(header[4:])
		if length > 1<<31-1 {
			return 0, 0, errDamaged
		}
		if first {
			var ihdr [13]byte
			if kind != "IHDR" || length != uint32(len(ihdr)) {
				return 0, 0, errDamaged
			}
			if _, err := io.ReadFull(br, ihdr[:]); err != nil {
				return 0, 0, err
			}
			w, h := binary.BigEndian.Uint32(ihdr[0:4]), binary.BigEndian.Uint32(ihdr[4:8])
			if w > 1<<31-1 || h > 1<<31-1 {
				return 0, 0, errTooManyPixels
			}
			width, height = int(w), int(h)
			if err := checkDimensions(width, height); err != nil {
				return 0, 0, err
			}
			length = 0
		}
		// The chunk's data, then its checksum.
		if _, err := io.CopyN(io.Discard, br, int64(length)+4); err != nil {
			return 0, 0, err
		}
		switch kind {
		case "IDAT":
			sawData = true
		case "IEND":
			if !sawData {
				return 0, 0, errDamaged
			}
			return width, height, nil
		}
	}
}

// walkWebP reads the dimensions from the first chunk of a WebP and checks that
// the file is as long as its RIFF frame says.
func walkWebP(br *bufio.Reader) (width, height int, err error) {
	var riff [12]byte
	if _, err := io.ReadFull(br, riff[:]); err != nil {
		return 0, 0, err
	}
	// The frame size counts everything after itself: "WEBP" and the chunks.
	remaining := int64(binary.LittleEndian.Uint32(riff[4:8])) - 4

	var chunk [8]byte
	if _, err := io.ReadFull(br, chunk[:]); err != nil {
		return 0, 0, err
	}
	var payload [10]byte
	need := 0
	switch string(chunk[:4]) {
	case "VP8 ", "VP8X":
		need = 10
	case "VP8L":
		need = 5
	default:
		return 0, 0, errDamaged
	}
	if _, err := io.ReadFull(br, payload[:need]); err != nil {
		return 0, 0, err
	}
	remaining -= int64(len(chunk) + need)
	if remaining < 0 {
		return 0, 0, errDamaged
	}

	switch string(chunk[:4]) {
	case "VP8 ": // lossy: frame tag, start code, 14-bit width and height
		if payload[3] != 0x9D || payload[4] != 0x01 || payload[5] != 0x2A {
			return 0, 0, errDamaged
		}
		width = int(binary.LittleEndian.Uint16(payload[6:8]) & 0x3FFF)
		height = int(binary.LittleEndian.Uint16(payload[8:10]) & 0x3FFF)
	case "VP8L": // lossless: signature, then width-1 and height-1 in 14 bits each
		if payload[0] != 0x2F {
			return 0, 0, errDamaged
		}
		bits := binary.LittleEndian.Uint32(payload[1:5])
		width = int(bits&0x3FFF) + 1
		height = int((bits>>14)&0x3FFF) + 1
	case "VP8X": // extended: flags, then the canvas size minus one in 24 bits each
		if payload[0]&0x02 != 0 {
			return 0, 0, errAnimated
		}
		width = int(uint32(payload[4])|uint32(payload[5])<<8|uint32(payload[6])<<16) + 1
		height = int(uint32(payload[7])|uint32(payload[8])<<8|uint32(payload[9])<<16) + 1
	}
	if err := checkDimensions(width, height); err != nil {
		return 0, 0, err
	}
	if _, err := io.CopyN(io.Discard, br, remaining); err != nil {
		return 0, 0, err
	}
	return width, height, nil
}

// walkPDF reads a PDF to its end and looks for the end-of-file marker where a
// complete document has it.
func walkPDF(br *bufio.Reader) error {
	tail := make([]byte, 0, 2*pdfTrailerWindow)
	buf := make([]byte, 32<<10)
	for {
		n, err := br.Read(buf)
		tail = append(tail, buf[:n]...)
		if len(tail) > pdfTrailerWindow {
			tail = append(tail[:0], tail[len(tail)-pdfTrailerWindow:]...)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	if !bytes.Contains(tail, []byte("%%EOF")) {
		return errDamaged
	}
	return nil
}
