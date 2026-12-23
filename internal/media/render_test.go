package media_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"regexp"
	"slices"
	"testing"

	"github.com/fahad90f/bettingcar/internal/media"
)

func decodeJPEG(t testing.TB, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("a rendition does not decode: %v", err)
	}
	return img
}

func TestRenditionsAreFixedWidthsAndNeverLargerThanTheOriginal(t *testing.T) {
	t.Parallel()
	tests := []struct {
		width, height int
		want          [][2]int
	}{
		{6000, 4000, [][2]int{{320, 213}, {640, 427}, {960, 640}, {1280, 853}, {1600, 1067}, {1920, 1280}}},
		{1920, 1080, [][2]int{{320, 180}, {640, 360}, {960, 540}, {1280, 720}, {1600, 900}, {1920, 1080}}},
		{1919, 1080, [][2]int{{320, 180}, {640, 360}, {960, 540}, {1280, 720}, {1600, 900}}},
		{1000, 750, [][2]int{{320, 240}, {640, 480}, {960, 720}}},
		{320, 240, [][2]int{{320, 240}}},
		// Narrower than the smallest width: its own size, not scaled up.
		{200, 150, [][2]int{{200, 150}}},
		{1, 1, [][2]int{{1, 1}}},
		// A tall strip keeps at least one pixel of height.
		{4000, 3, [][2]int{{320, 1}, {640, 1}, {960, 1}, {1280, 1}, {1600, 1}, {1920, 1}}},
	}
	for _, tt := range tests {
		if got := media.PlanRenditions(tt.width, tt.height); !slices.Equal(got, tt.want) {
			t.Errorf("PlanRenditions(%d, %d) = %v, want %v", tt.width, tt.height, got, tt.want)
		}
	}
	if !slices.IsSorted(media.RenditionWidths) {
		t.Errorf("the rendition widths must ascend: %v", media.RenditionWidths)
	}
}

// Every one of the eight EXIF orientations ends up the right way round, and the
// renditions say nothing about how the camera was held.
func TestRenderTurnsEveryOrientationUpright(t *testing.T) {
	t.Parallel()
	upright := quadrants(800, 500)
	for orientation := 1; orientation <= 8; orientation++ {
		original := withEXIF(t, encodeJPEG(t, storedFor(upright, orientation)), orientation)
		if got := media.JPEGOrientation(original); got != orientation {
			t.Fatalf("JPEGOrientation = %d, want %d", got, orientation)
		}
		width, height, _, renditions, err := media.RenderImage(original, media.TypeJPEG, nil)
		if err != nil {
			t.Fatalf("orientation %d: %v", orientation, err)
		}
		if width != 800 || height != 500 {
			t.Errorf("orientation %d: the upright original is %dx%d, want 800x500", orientation, width, height)
		}
		if len(renditions) != 2 || renditions[0].Width != 320 || renditions[1].Width != 640 {
			t.Fatalf("orientation %d: renditions %+v, want widths 320 and 640", orientation, renditions)
		}
		for _, r := range renditions {
			img := decodeJPEG(t, r.Data)
			if img.Bounds().Dx() != r.Width || img.Bounds().Dy() != r.Height || r.Height != r.Width*500/800 {
				t.Errorf("orientation %d: a rendition is %v, announced as %dx%d", orientation, img.Bounds(), r.Width, r.Height)
			}
			requireUpright(t, img, "orientation "+string(rune('0'+orientation)))
			requireNoMetadata(t, r.Data, "the rendition")
			if got := media.JPEGOrientation(r.Data); got != 1 {
				t.Errorf("orientation %d: the rendition still carries orientation %d", orientation, got)
			}
		}
	}
}

func TestOrientationIsReadOnlyFromAWellFormedBlock(t *testing.T) {
	t.Parallel()
	plain := encodeJPEG(t, quadrants(64, 64))
	if got := media.JPEGOrientation(plain); got != 1 {
		t.Errorf("a JPEG without EXIF has orientation %d, want 1", got)
	}
	tagged := withEXIF(t, plain, 6)
	// Whatever is cut off or overwritten, the answer is a valid orientation and
	// never a panic.
	for cut := 0; cut < 200 && cut < len(tagged); cut++ {
		if got := media.JPEGOrientation(tagged[:cut]); got < 1 || got > 8 {
			t.Fatalf("truncated at %d: orientation %d", cut, got)
		}
		damaged := bytes.Clone(tagged)
		damaged[cut] ^= 0xFF
		if got := media.JPEGOrientation(damaged); got < 1 || got > 8 {
			t.Fatalf("byte %d flipped: orientation %d", cut, got)
		}
	}
	// A value outside 1 to 8 is not an orientation.
	if got := media.JPEGOrientation(withEXIF(t, plain, 9)); got != 1 {
		t.Errorf("orientation 9 was read as %d, want 1", got)
	}
}

// Redaction boxes are black in every rendition, to the pixel, and nothing of what
// they cover survives beside them.
func TestRenderBurnsRedactionBoxesIntoEveryRendition(t *testing.T) {
	t.Parallel()
	original := encodeJPEG(t, noise(2400, 1600))
	boxes := []media.Box{{X: 0.41, Y: 0.58, W: 0.18, H: 0.07}, {X: 0.9, Y: 0.9, W: 0.1, H: 0.1}}
	_, _, _, renditions, err := media.RenderImage(original, media.TypeJPEG, boxes)
	if err != nil {
		t.Fatal(err)
	}
	if len(renditions) != 6 {
		t.Fatalf("%d renditions, want one per width", len(renditions))
	}
	for _, r := range renditions {
		img := decodeJPEG(t, r.Data)
		for _, box := range boxes {
			x0, x1 := int(box.X*float64(r.Width))+1, int((box.X+box.W)*float64(r.Width))-1
			y0, y1 := int(box.Y*float64(r.Height))+1, int((box.Y+box.H)*float64(r.Height))-1
			if x1 <= x0 || y1 <= y0 {
				t.Fatalf("the box is too small to check at width %d", r.Width)
			}
			brightest := uint32(0)
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					red, green, blue, _ := img.At(x, y).RGBA()
					brightest = max(brightest, red>>8, green>>8, blue>>8)
				}
			}
			// The noise around the box is never darker than 96.
			if brightest > 24 {
				t.Errorf("width %d: a pixel inside the box %+v has a channel at %d; the box is not black", r.Width, box, brightest)
			}
		}
		// And the picture outside the boxes is still there.
		if red, _, _, _ := img.At(r.Width/10, r.Height/10).RGBA(); red>>8 < 60 {
			t.Errorf("width %d: the picture outside the boxes is dark", r.Width)
		}
	}
}

func TestRenderFlattensTransparencyAndReportsAPlaceholderColour(t *testing.T) {
	t.Parallel()
	transparent := image.NewNRGBA(image.Rect(0, 0, 400, 300))
	for y := range 300 {
		for x := range 400 {
			if x < 200 {
				transparent.SetNRGBA(x, y, color.NRGBA{R: 200, A: 255})
			} // the right half stays fully transparent
		}
	}
	width, height, placeholder, renditions, err := media.RenderImage(encodePNG(t, transparent), media.TypePNG, nil)
	if err != nil {
		t.Fatal(err)
	}
	if width != 400 || height != 300 || len(renditions) != 1 {
		t.Fatalf("%dx%d with %d renditions", width, height, len(renditions))
	}
	img := decodeJPEG(t, renditions[0].Data)
	if got := img.At(240, 150); !closeTo(got, color.RGBA{R: 255, G: 255, B: 255}) {
		t.Errorf("transparency became %v, want white", got)
	}
	if got := img.At(80, 150); !closeTo(got, color.RGBA{R: 200}) {
		t.Errorf("the opaque half is %v, want red", got)
	}
	if !regexp.MustCompile(`^#[0-9A-F]{6}$`).MatchString(placeholder) {
		t.Errorf("placeholder colour = %q", placeholder)
	}
	// Half red, half white.
	if placeholder < "#E0" || placeholder[3:5] < "70" || placeholder[3:5] > "90" {
		t.Errorf("placeholder colour %s is not the average of red and white", placeholder)
	}
}

func TestRenderHandlesEveryAcceptedImageType(t *testing.T) {
	t.Parallel()
	grey := image.NewGray(image.Rect(0, 0, 500, 400))
	for i := range grey.Pix {
		grey.Pix[i] = 128
	}
	deep := image.NewNRGBA64(image.Rect(0, 0, 330, 220))
	for y := range 220 {
		for x := range 330 {
			deep.SetNRGBA64(x, y, color.NRGBA64{R: 0x8000, G: 0x4000, B: 0xC000, A: 0xFFFF})
		}
	}
	tests := []struct {
		name        string
		data        []byte
		contentType string
		widths      []int
	}{
		{"greyscale JPEG", encodeJPEG(t, grey), media.TypeJPEG, []int{320}},
		{"greyscale PNG", encodePNG(t, grey), media.TypePNG, []int{320}},
		{"16-bit PNG", encodePNG(t, deep), media.TypePNG, []int{320}},
		{"WebP", tinyWebP, media.TypeWebP, []int{1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, _, renditions, err := media.RenderImage(tt.data, tt.contentType, nil)
			if err != nil {
				t.Fatal(err)
			}
			var widths []int
			for _, r := range renditions {
				widths = append(widths, r.Width)
				decodeJPEG(t, r.Data)
			}
			if !slices.Equal(widths, tt.widths) {
				t.Errorf("widths %v, want %v", widths, tt.widths)
			}
		})
	}
	// The 16-bit picture keeps its colour through the generic reader.
	_, _, _, renditions, _ := media.RenderImage(encodePNG(t, deep), media.TypePNG, nil)
	if got := decodeJPEG(t, renditions[0].Data).At(100, 100); !closeTo(got, color.RGBA{R: 0x80, G: 0x40, B: 0xC0}) {
		t.Errorf("the 16-bit picture rendered as %v", got)
	}
}

func TestRenderRefusesWhatItCannotDecode(t *testing.T) {
	t.Parallel()
	photo := encodeJPEG(t, noise(300, 200))
	tests := []struct {
		name        string
		data        []byte
		contentType string
		want        error
	}{
		{"cut short", photo[:len(photo)/2], media.TypeJPEG, media.ErrUndecodable},
		{"not an image", []byte("MZ\x90\x00 This program cannot be run in DOS mode."), media.TypeJPEG, media.ErrUndecodable},
		{"a PNG stored as a JPEG", encodePNG(t, noise(20, 20)), media.TypeJPEG, media.ErrUndecodable},
		{"a header that asks for too much", craftedPNG(60000, 60000), media.TypePNG, media.ErrTooManyPixels},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, _, _, err := media.RenderImage(tt.data, tt.contentType, nil); !errors.Is(err, tt.want) {
				t.Errorf("RenderImage = %v, want %v", err, tt.want)
			}
		})
	}
}

// Scaling by averaging keeps a flat colour flat and a sharp edge in place.
func TestRenderScalesByAveraging(t *testing.T) {
	t.Parallel()
	_, _, _, renditions, err := media.RenderImage(encodeJPEG(t, quadrants(1300, 900)), media.TypeJPEG, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range renditions {
		requireUpright(t, decodeJPEG(t, r.Data), "the rendition")
	}
}
