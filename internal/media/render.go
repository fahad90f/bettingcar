package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // PNG originals
	"math"

	_ "golang.org/x/image/webp" // WebP originals
)

const (
	// jpegQuality is the quality of every rendition. Above it files grow fast
	// for no visible gain on a photograph of a car.
	jpegQuality = 82

	// redactionBleed is how far, in pixels, a redaction box is widened on the
	// first rendition. Scaling blends each pixel with its neighbours, so the
	// pixels just outside a box would otherwise keep a trace of what is inside.
	redactionBleed = 2
)

// renditionWidths are the widths an image is offered in, for the srcset of a
// responsive image. A rendition is never wider than the original.
var renditionWidths = []int{320, 640, 960, 1280, 1600, 1920}

// errUndecodable means the bytes are not an image the pipeline can render. The
// uploader is told so; retrying cannot help.
var errUndecodable = errors.New("media: the image cannot be decoded")

// Box is a rectangle to cover, in fractions of the upright picture's width and
// height, measured from its top left corner. It is the contract's
// AdminRedactionBox and an element of media_assets.redaction_boxes.
type Box struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// size is the pixel dimensions of one rendition.
type size struct{ width, height int }

// rendition is one encoded rendition.
type rendition struct {
	size
	data []byte
}

// rendering is an image after the pipeline: upright, without metadata, with the
// redaction boxes burned in, in every width it is offered at.
type rendering struct {
	// width and height are those of the upright original.
	width, height int
	// renditions are ordered narrowest first.
	renditions []rendition
	// placeholder is the average colour, "#RRGGBB".
	placeholder string
}

// planRenditions returns the sizes an upright image of width by height is
// rendered at, narrowest first: every fixed width the image reaches, or its own
// size when it is narrower than the smallest of them. Nothing is scaled up.
//
// The plan depends on the dimensions alone, so the renditions of a processed
// asset can be named without having been recorded.
func planRenditions(width, height int) []size {
	if width < 1 || height < 1 {
		return nil
	}
	var plan []size
	for _, w := range renditionWidths {
		if w <= width {
			plan = append(plan, size{w, scaledHeight(width, height, w)})
		}
	}
	if len(plan) == 0 {
		plan = append(plan, size{width, height})
	}
	return plan
}

func scaledHeight(width, height, target int) int {
	return max(1, int((int64(height)*int64(target)+int64(width)/2)/int64(width)))
}

// renderImage turns the bytes of an original into its renditions. The original
// is decoded once; its pixels are scaled, turned upright as its EXIF orientation
// says, covered where boxes say and encoded as baseline JPEG, which has no place
// for the original's metadata: location, device, time and thumbnail are gone.
//
// It returns errUndecodable or errTooManyPixels for an image that will never
// render.
func renderImage(data []byte, contentType string, boxes []Box) (rendering, error) {
	// The header is read first and held to the ceiling: Decode allocates what
	// the header asks for.
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return rendering{}, fmt.Errorf("%w: %v", errUndecodable, err)
	}
	if "image/"+format != contentType {
		return rendering{}, fmt.Errorf("%w: it is %s data in a file detected as %s", errUndecodable, format, contentType)
	}
	if err := checkDimensions(config.Width, config.Height); err != nil {
		if errors.Is(err, errTooManyPixels) {
			return rendering{}, err
		}
		return rendering{}, fmt.Errorf("%w: it has no pixels", errUndecodable)
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return rendering{}, fmt.Errorf("%w: %v", errUndecodable, err)
	}

	orientation := 1
	if contentType == TypeJPEG {
		orientation = jpegOrientation(data)
	}
	bounds := source.Bounds()
	out := rendering{width: bounds.Dx(), height: bounds.Dy()}
	if orientation >= 5 {
		// The stored picture lies on its side.
		out.width, out.height = out.height, out.width
	}
	plan := planRenditions(out.width, out.height)

	// The widest rendition is made from the original; the narrower ones from
	// it, after the boxes are on, so that nothing under a box is in any of them.
	widest := plan[len(plan)-1]
	stored := widest
	if orientation >= 5 {
		stored = size{widest.height, widest.width}
	}
	master := orient(scaleDown(source, stored.width, stored.height), orientation)
	source = nil // the decoded original is the largest thing held; let it go
	redact(master, boxes, redactionBleed)

	for _, target := range plan {
		picture := master
		if target != widest {
			picture = scaleDown(master, target.width, target.height)
			// Again, at this size: the box is then exact to the pixel.
			redact(picture, boxes, 0)
		}
		var encoded bytes.Buffer
		if err := jpeg.Encode(&encoded, picture, &jpeg.Options{Quality: jpegQuality}); err != nil {
			return rendering{}, fmt.Errorf("media: encoding a %d pixel rendition: %w", target.width, err)
		}
		if out.placeholder == "" {
			out.placeholder = averageColour(picture)
		}
		out.renditions = append(out.renditions, rendition{size: target, data: encoded.Bytes()})
	}
	return out, nil
}

// scaleDown reduces an image to width by height by averaging: every pixel of the
// result is the mean of the source pixels it covers, weighted by how much of
// each it covers. That is exact for any ratio, does not ring at edges and needs
// memory for the result only. Transparency is flattened onto white, because a
// JPEG has none. The target must not be larger than the source.
func scaleDown(src image.Image, width, height int) *image.RGBA {
	bounds := src.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	if srcW < 1 || srcH < 1 || width < 1 || height < 1 {
		return dst
	}
	read := rowReader(src)

	// Lengths are counted in units of 1/(srcW*width) of the picture's width, in
	// which a source pixel is `width` wide and a target pixel `srcW`, so every
	// overlap is a whole number. Likewise downwards.
	row := make([]uint8, 3*srcW)
	across := make([]uint32, 3*width) // one source row, summed into target columns
	sums := make([]uint64, 3*width)   // the target row being filled
	area := uint64(srcW) * uint64(srcH)

	y, filled := 0, 0 // the target row and how much of its height has been summed
	for sy := range srcH {
		read(sy, row)
		clear(across)
		x, used := 0, 0
		for sx := range srcW {
			r, g, b := uint32(row[3*sx]), uint32(row[3*sx+1]), uint32(row[3*sx+2])
			for rest := width; rest > 0; {
				take := min(rest, srcW-used)
				across[3*x] += r * uint32(take)
				across[3*x+1] += g * uint32(take)
				across[3*x+2] += b * uint32(take)
				rest -= take
				if used += take; used == srcW {
					x, used = x+1, 0
				}
			}
		}
		for rest := height; rest > 0; {
			take := min(rest, srcH-filled)
			for i, v := range across {
				sums[i] += uint64(v) * uint64(take)
			}
			rest -= take
			if filled += take; filled == srcH {
				line := dst.Pix[y*dst.Stride : y*dst.Stride+4*width]
				for i := range width {
					line[4*i] = uint8((sums[3*i] + area/2) / area)
					line[4*i+1] = uint8((sums[3*i+1] + area/2) / area)
					line[4*i+2] = uint8((sums[3*i+2] + area/2) / area)
					line[4*i+3] = 0xFF
				}
				clear(sums)
				y, filled = y+1, 0
			}
		}
	}
	return dst
}

// rowReader returns a function that writes row y of img into out as RGB, three
// bytes a pixel, flattened onto white. The common decoder outputs are read from
// their pixel buffers directly; anything else goes through the image interface.
func rowReader(img image.Image) func(y int, out []uint8) {
	bounds := img.Bounds()
	minX, minY, w := bounds.Min.X, bounds.Min.Y, bounds.Dx()
	switch src := img.(type) {
	case *image.YCbCr:
		return func(y int, out []uint8) {
			for x := range w {
				yi := src.YOffset(minX+x, minY+y)
				ci := src.COffset(minX+x, minY+y)
				out[3*x], out[3*x+1], out[3*x+2] = color.YCbCrToRGB(src.Y[yi], src.Cb[ci], src.Cr[ci])
			}
		}
	case *image.RGBA:
		return func(y int, out []uint8) {
			line := src.Pix[src.PixOffset(minX, minY+y):]
			for x := range w {
				// Premultiplied: what shows through is white times (1 - alpha).
				under := 0xFF - line[4*x+3]
				out[3*x], out[3*x+1], out[3*x+2] = line[4*x]+under, line[4*x+1]+under, line[4*x+2]+under
			}
		}
	case *image.NRGBA:
		return func(y int, out []uint8) {
			line := src.Pix[src.PixOffset(minX, minY+y):]
			for x := range w {
				a := uint32(line[4*x+3])
				out[3*x] = overWhite(line[4*x], a)
				out[3*x+1] = overWhite(line[4*x+1], a)
				out[3*x+2] = overWhite(line[4*x+2], a)
			}
		}
	case *image.Gray:
		return func(y int, out []uint8) {
			line := src.Pix[src.PixOffset(minX, minY+y):]
			for x := range w {
				out[3*x], out[3*x+1], out[3*x+2] = line[x], line[x], line[x]
			}
		}
	}
	if src, ok := img.(image.RGBA64Image); ok {
		return func(y int, out []uint8) {
			for x := range w {
				c := src.RGBA64At(minX+x, minY+y)
				under := 0xFFFF - uint32(c.A)
				out[3*x] = uint8((uint32(c.R) + under) >> 8)
				out[3*x+1] = uint8((uint32(c.G) + under) >> 8)
				out[3*x+2] = uint8((uint32(c.B) + under) >> 8)
			}
		}
	}
	return func(y int, out []uint8) {
		for x := range w {
			r, g, b, a := img.At(minX+x, minY+y).RGBA()
			under := 0xFFFF - a
			out[3*x], out[3*x+1], out[3*x+2] = uint8((r+under)>>8), uint8((g+under)>>8), uint8((b+under)>>8)
		}
	}
}

// overWhite blends one straight (not premultiplied) channel onto white.
func overWhite(c uint8, alpha uint32) uint8 {
	return uint8((uint32(c)*alpha + 0xFF*(0xFF-alpha) + 0x7F) / 0xFF)
}

// orient returns img turned and mirrored as an EXIF orientation says, so that it
// shows the picture as it was taken. For 1, and for a value outside 1 to 8, that
// is img itself.
func orient(img *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return img
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	outW, outH := w, h
	if orientation >= 5 {
		outW, outH = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, outW, outH))
	for y := range outH {
		for x := range outW {
			// The source pixel shown at (x, y) of the upright picture.
			var sx, sy int
			switch orientation {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			copy(out.Pix[y*out.Stride+4*x:y*out.Stride+4*x+4], img.Pix[sy*img.Stride+4*sx:sy*img.Stride+4*sx+4])
		}
	}
	return out
}

// redact paints every box black on img. A box covers each pixel it touches,
// however little of it, plus bleed pixels on every side.
func redact(img *image.RGBA, boxes []Box, bleed int) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	for _, box := range boxes {
		x0 := max(0, int(math.Floor(box.X*float64(w)))-bleed)
		y0 := max(0, int(math.Floor(box.Y*float64(h)))-bleed)
		x1 := min(w, int(math.Ceil((box.X+box.W)*float64(w)))+bleed)
		y1 := min(h, int(math.Ceil((box.Y+box.H)*float64(h)))+bleed)
		for y := y0; y < y1; y++ {
			line := img.Pix[y*img.Stride+4*x0 : y*img.Stride+4*x1]
			for i := 0; i+3 < len(line); i += 4 {
				line[i], line[i+1], line[i+2], line[i+3] = 0, 0, 0, 0xFF
			}
		}
	}
}

// averageColour returns the mean colour of img as "#RRGGBB": what a page paints
// in the image's place while it loads.
func averageColour(img *image.RGBA) string {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w < 1 || h < 1 {
		return ""
	}
	var r, g, b uint64
	for y := range h {
		line := img.Pix[y*img.Stride : y*img.Stride+4*w]
		for i := 0; i < len(line); i += 4 {
			r, g, b = r+uint64(line[i]), g+uint64(line[i+1]), b+uint64(line[i+2])
		}
	}
	n := uint64(w) * uint64(h)
	return fmt.Sprintf("#%02X%02X%02X", (r+n/2)/n, (g+n/2)/n, (b+n/2)/n)
}
