package media_test

import (
	"bytes"
	"errors"
	"image"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/media"
)

func TestInspectReadsTypeAndDimensionsFromTheFileItself(t *testing.T) {
	t.Parallel()
	jpeg := encodeJPEG(t, quadrants(640, 480))
	tests := []struct {
		name          string
		data          []byte
		wantType      string
		width, height int
	}{
		{"JPEG", jpeg, media.TypeJPEG, 640, 480},
		{"JPEG with EXIF before the frame", withEXIF(t, jpeg, 6), media.TypeJPEG, 640, 480},
		{"JPEG followed by other data", append(bytes.Clone(jpeg), []byte("a motion clip appended by the camera")...), media.TypeJPEG, 640, 480},
		{"PNG", encodePNG(t, quadrants(31, 17)), media.TypePNG, 31, 17},
		{"greyscale PNG", encodePNG(t, image.NewGray(image.Rect(0, 0, 9, 4))), media.TypePNG, 9, 4},
		{"WebP", tinyWebP, media.TypeWebP, 1, 1},
		{"PDF", pdfDocument("a registration book"), media.TypePDF, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotType, width, height, err := media.Inspect(bytes.NewReader(tt.data))
			if err != nil {
				t.Fatalf("Inspect: %v", err)
			}
			if gotType != tt.wantType || width != tt.width || height != tt.height {
				t.Errorf("Inspect = %s %dx%d, want %s %dx%d", gotType, width, height, tt.wantType, tt.width, tt.height)
			}
		})
	}
}

func TestInspectRefusesWhatIsNotAnAcceptedFile(t *testing.T) {
	t.Parallel()
	jpeg := encodeJPEG(t, noise(400, 300))
	png := encodePNG(t, noise(64, 64))
	pdf := pdfDocument("ownership")

	// A WebP whose extended header announces an animation.
	animated := []byte("RIFF\x1e\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x02\x00\x00\x00\x0f\x00\x00\x0f\x00\x00ANIM\x00\x00")
	animated[4] = byte(len(animated) - 8)

	tests := []struct {
		name string
		data []byte
		want error
	}{
		{"empty file", nil, media.ErrUnknownType},
		{"Windows executable", []byte("MZ\x90\x00\x03\x00\x00\x00\x04\x00\x00\x00\xff\xff\x00\x00 This program cannot be run in DOS mode."), media.ErrUnknownType},
		{"HTML", []byte("<!DOCTYPE html><script>alert(1)</script>"), media.ErrUnknownType},
		{"SVG", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`), media.ErrUnknownType},
		{"GIF", []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00"), media.ErrUnknownType},
		{"ZIP", []byte("PK\x03\x04\x14\x00\x00\x00\x08\x00"), media.ErrUnknownType},
		{"PDF marker not at the start", append([]byte("junk "), pdf...), media.ErrUnknownType},

		{"JPEG cut in its header", jpeg[:20], media.ErrDamaged},
		{"JPEG cut in its image data", jpeg[:len(jpeg)/2], media.ErrDamaged},
		{"JPEG without its last two bytes", jpeg[:len(jpeg)-2], media.ErrDamaged},
		{"JPEG signature and nothing else", []byte{0xFF, 0xD8, 0xFF}, media.ErrDamaged},
		{"PNG cut in its data", png[:len(png)/2], media.ErrDamaged},
		{"PNG without its end chunk", png[:len(png)-12], media.ErrDamaged},
		{"PNG signature and nothing else", png[:8], media.ErrDamaged},
		{"WebP shorter than its frame says", tinyWebP[:len(tinyWebP)-3], media.ErrDamaged},
		{"PDF without its end marker", []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n"), media.ErrDamaged},
		{"PDF with its end marker far from the end", append(pdfDocument("x"), bytes.Repeat([]byte(" "), 2000)...), media.ErrDamaged},

		{"PNG claiming 60000 by 60000", craftedPNG(60000, 60000), media.ErrTooManyPixels},
		{"PNG wider than any side may be", craftedPNG(uint32(media.MaxImageSide+1), 1), media.ErrTooManyPixels},
		{"PNG just over the pixel ceiling", craftedPNG(10000, 5001), media.ErrTooManyPixels},
		{"PNG claiming four billion pixels a side", craftedPNG(0xFFFFFFFF, 0xFFFFFFFF), media.ErrTooManyPixels},
		{"PNG without pixels", craftedPNG(0, 10), media.ErrDamaged},
		{"animated WebP", animated, media.ErrAnimated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, _, err := media.Inspect(bytes.NewReader(tt.data))
			if !errors.Is(err, tt.want) {
				t.Errorf("Inspect = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestInspectAcceptsAnImageAtThePixelCeiling(t *testing.T) {
	t.Parallel()
	if _, w, h, err := media.Inspect(bytes.NewReader(craftedPNG(10000, 5000))); err != nil || w != 10000 || h != 5000 {
		t.Errorf("a %d pixel image = %dx%d, %v; the ceiling is %d", 10000*5000, w, h, err, media.MaxImagePixels)
	}
}

// The declared name and type play no part: the same bytes are the same file
// whatever they are called.
func TestInspectIgnoresEverythingButTheBytes(t *testing.T) {
	t.Parallel()
	got, _, _, err := media.Inspect(strings.NewReader("%PDF-1.7\n%%EOF"))
	if err != nil || got != media.TypePDF {
		t.Errorf("Inspect = %q, %v", got, err)
	}
}

func TestSanitiseFilename(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"IMG_2041.jpg", "IMG_2041.jpg"},
		{"  front   three quarter .JPG ", "front three quarter .JPG"},
		{`C:\Users\sana\Desktop\car.png`, "car.png"},
		{"../../etc/passwd", "passwd"},
		{"..", "upload"},
		{"", "upload"},
		{"civic\x00\r\n.jpg", "civic.jpg"},
		{`a<b>c:d"e|f?g*h.pdf`, "abcdefgh.pdf"},
		{".htaccess", "htaccess"},
		{"سوک کی تصویر.jpg", "سوک کی تصویر.jpg"},
		{strings.Repeat("a", 300) + ".jpeg", strings.Repeat("a", 115) + ".jpeg"},
	}
	for _, tt := range tests {
		if got := media.SanitiseFilename(tt.in); got != tt.want {
			t.Errorf("SanitiseFilename(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// A download is never saved under a name that claims another kind of file.
func TestWithExtensionFollowsTheContent(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, contentType, want string }{
		{"car.jpg", media.TypeJPEG, "car.jpg"},
		{"car.JPEG", media.TypeJPEG, "car.JPEG"},
		{"invoice.exe", media.TypeJPEG, "invoice.exe.jpg"},
		{"scan.jpg", media.TypePDF, "scan.jpg.pdf"},
		{"upload", media.TypeWebP, "upload.webp"},
		{"photo.png", media.TypePNG, "photo.png"},
	}
	for _, tt := range tests {
		if got := media.WithExtension(tt.name, tt.contentType); got != tt.want {
			t.Errorf("WithExtension(%q, %s) = %q, want %q", tt.name, tt.contentType, got, tt.want)
		}
	}
}

func TestContactDetailsAreRecognisedInPublishedText(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"Call 0300 1234567 for the price", "whatsapp +92-300-123-4567", "sana@example.com", "see www.example.pk",
		"https://example.com/car", "details on mycars.com",
	} {
		if !media.ContainsContact(text) {
			t.Errorf("%q carries contact details", text)
		}
	}
	for _, text := range []string{
		"Left side of the car, full length", "Odometer showing 38,400 km", "2022 Honda Civic RS 1.5 turbo",
		"Service stamp dated 12-03-2024", "Tyre size 215/50 R17", "Chip on the bumper, about 2 cm",
	} {
		if media.ContainsContact(text) {
			t.Errorf("%q does not carry contact details", text)
		}
	}
}
