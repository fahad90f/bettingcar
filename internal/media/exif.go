package media

import "encoding/binary"

// exifOrientationTag is the TIFF tag that says how a camera was held.
const exifOrientationTag = 0x0112

// jpegOrientation returns the EXIF orientation of a JPEG, 1 to 8, or 1 when the
// file has none. It is the only thing ever read from a file's metadata: the
// re-encoded renditions carry none, so without it a photograph taken with the
// phone upright would be published lying on its side. The value says what to do
// with the stored pixels to see the picture as it was taken:
//
//	1 nothing                    5 mirror, then turn a quarter counter-clockwise
//	2 mirror left to right       6 turn a quarter clockwise
//	3 turn half way round        7 mirror, then turn a quarter clockwise
//	4 flip top to bottom         8 turn a quarter counter-clockwise
func jpegOrientation(data []byte) int {
	// The EXIF block is an APP1 segment before the first scan.
	for pos := 2; pos+4 <= len(data); {
		if data[pos] != 0xFF {
			return 1
		}
		marker := data[pos+1]
		switch {
		case marker == 0xFF: // fill byte
			pos++
			continue
		case marker == jpegSOI || marker == jpegTEM || (marker >= jpegRST0 && marker <= jpegRST7):
			pos += 2
			continue
		case marker == jpegSOS || marker == jpegEOI:
			return 1
		}
		length := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if length < 2 || pos+2+length > len(data) {
			return 1
		}
		payload := data[pos+4 : pos+2+length]
		if marker == jpegAPP1 && len(payload) > 6 && string(payload[:6]) == "Exif\x00\x00" {
			return tiffOrientation(payload[6:])
		}
		pos += 2 + length
	}
	return 1
}

// tiffOrientation reads the orientation tag from the first directory of a TIFF
// structure, which is what an EXIF block is.
func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(tiff[2:4]) != 42 {
		return 1
	}
	directory := int64(order.Uint32(tiff[4:8]))
	if directory+2 > int64(len(tiff)) {
		return 1
	}
	entries := int64(order.Uint16(tiff[directory : directory+2]))
	for i := range entries {
		entry := directory + 2 + 12*i
		if entry+12 > int64(len(tiff)) {
			return 1
		}
		if order.Uint16(tiff[entry:entry+2]) != exifOrientationTag {
			continue
		}
		// A SHORT with one value, stored in the entry itself.
		if order.Uint16(tiff[entry+2:entry+4]) != 3 || order.Uint32(tiff[entry+4:entry+8]) != 1 {
			return 1
		}
		if value := int(order.Uint16(tiff[entry+8 : entry+10])); value >= 1 && value <= 8 {
			return value
		}
		return 1
	}
	return 1
}
