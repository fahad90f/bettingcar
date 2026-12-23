package media_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/media"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The four corners of the test picture, as it is meant to be seen.
var (
	topLeft     = color.RGBA{R: 220, A: 255}                 // red
	topRight    = color.RGBA{G: 200, A: 255}                 // green
	bottomLeft  = color.RGBA{B: 220, A: 255}                 // blue
	bottomRight = color.RGBA{R: 240, G: 240, B: 240, A: 255} // near white
)

// quadrants draws the test picture: four plain quadrants, one colour each.
func quadrants(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			c := topLeft
			switch {
			case x >= width/2 && y < height/2:
				c = topRight
			case x < width/2 && y >= height/2:
				c = bottomLeft
			case x >= width/2 && y >= height/2:
				c = bottomRight
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// noise draws a picture with detail in every block, so that its JPEG is not tiny
// and a covered region stands out from what surrounds it.
func noise(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	state := uint32(2463534242)
	for y := range height {
		for x := range width {
			state ^= state << 13
			state ^= state >> 17
			state ^= state << 5
			img.SetRGBA(x, y, color.RGBA{R: 96 + uint8(state>>8)%128, G: 96 + uint8(state>>16)%128, B: 96 + uint8(state>>24)%128, A: 255})
		}
	}
	return img
}

func encodeJPEG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encoding a test JPEG: %v", err)
	}
	return out.Bytes()
}

func encodePNG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatalf("encoding a test PNG: %v", err)
	}
	return out.Bytes()
}

// A photograph a seller might upload: 1300 by 900, upright, no metadata.
func photoJPEG(t testing.TB) []byte {
	t.Helper()
	return encodeJPEG(t, quadrants(1300, 900))
}

// tinyWebP is a complete one-pixel lossless WebP.
var tinyWebP = []byte{
	'R', 'I', 'F', 'F', 0x1a, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P', '8', 'L', 0x0d, 0x00, 0x00, 0x00,
	0x2f, 0x00, 0x00, 0x00, 0x10, 0x07, 0x10, 0x11, 0x11, 0x88, 0x88, 0xfe, 0x07, 0x00,
}

// pdfDocument is a minimal PDF with body somewhere inside it.
func pdfDocument(body string) []byte {
	return []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n% " + body + "\ntrailer\n<< /Root 1 0 R >>\n%%EOF\n")
}

// exifMarker is a string planted in the metadata of a test photograph. It must
// not be found in anything made from that photograph.
const exifMarker = "ALDER-TEST-CAMERA-SERIAL-7741"

// withEXIF inserts an EXIF block into a JPEG: the camera make (exifMarker), the
// orientation and a GPS position in Lahore.
func withEXIF(t testing.TB, jpegData []byte, orientation int) []byte {
	t.Helper()
	if len(jpegData) < 2 || jpegData[0] != 0xFF || jpegData[1] != 0xD8 {
		t.Fatal("withEXIF needs a JPEG")
	}
	be := binary.BigEndian
	makeValue := append([]byte(exifMarker), 0)

	// Layout of the TIFF structure: header (8), IFD0 with three entries, the
	// make string, the GPS IFD with four entries, six rationals.
	const ifd0 = 8
	ifd0Size := 2 + 3*12 + 4
	makeOffset := ifd0 + ifd0Size
	gpsIFD := makeOffset + len(makeValue) + len(makeValue)%2
	gpsSize := 2 + 4*12 + 4
	latOffset := gpsIFD + gpsSize
	lonOffset := latOffset + 24

	tiff := make([]byte, lonOffset+24)
	copy(tiff, "MM")
	be.PutUint16(tiff[2:], 42)
	be.PutUint32(tiff[4:], ifd0)
	entry := func(at int, tag, kind uint16, count uint32, value []byte) {
		be.PutUint16(tiff[at:], tag)
		be.PutUint16(tiff[at+2:], kind)
		be.PutUint32(tiff[at+4:], count)
		copy(tiff[at+8:at+12], value)
	}
	offset := func(n int) []byte { return be.AppendUint32(nil, uint32(n)) }
	const ascii, short, long, rational = 2, 3, 4, 5

	be.PutUint16(tiff[ifd0:], 3)
	entry(ifd0+2, 0x010F, ascii, uint32(len(makeValue)), offset(makeOffset)) // Make
	entry(ifd0+14, 0x0112, short, 1, []byte{0, byte(orientation), 0, 0})     // Orientation
	entry(ifd0+26, 0x8825, long, 1, offset(gpsIFD))                          // GPS IFD
	copy(tiff[makeOffset:], makeValue)

	be.PutUint16(tiff[gpsIFD:], 4)
	entry(gpsIFD+2, 0x0001, ascii, 2, []byte("N\x00"))
	entry(gpsIFD+14, 0x0002, rational, 3, offset(latOffset))
	entry(gpsIFD+26, 0x0003, ascii, 2, []byte("E\x00"))
	entry(gpsIFD+38, 0x0004, rational, 3, offset(lonOffset))
	for i, v := range []uint32{31, 31, 13, 74, 20, 37} { // 31°31'13"N 74°20'37"E
		at := latOffset + 8*i
		be.PutUint32(tiff[at:], v)
		be.PutUint32(tiff[at+4:], 1)
	}

	payload := append([]byte("Exif\x00\x00"), tiff...)
	segment := []byte{0xFF, 0xE1, 0, 0}
	be.PutUint16(segment[2:], uint16(len(payload)+2))
	out := append([]byte{0xFF, 0xD8}, segment...)
	out = append(out, payload...)
	return append(out, jpegData[2:]...)
}

// storedFor returns the pixels a camera would store for the upright picture when
// it records the given EXIF orientation: the inverse of what a viewer applies.
func storedFor(upright *image.RGBA, orientation int) *image.RGBA {
	w, h := upright.Bounds().Dx(), upright.Bounds().Dy()
	sw, sh := w, h
	if orientation >= 5 {
		sw, sh = h, w
	}
	stored := image.NewRGBA(image.Rect(0, 0, sw, sh))
	for y := range h {
		for x := range w {
			// (x, y) of the upright picture is shown from this stored pixel.
			var sx, sy int
			switch orientation {
			case 1:
				sx, sy = x, y
			case 2:
				sx, sy = sw-1-x, y
			case 3:
				sx, sy = sw-1-x, sh-1-y
			case 4:
				sx, sy = x, sh-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, sh-1-x
			case 7:
				sx, sy = sw-1-y, sh-1-x
			case 8:
				sx, sy = sw-1-y, x
			}
			stored.SetRGBA(sx, sy, upright.RGBAAt(x, y))
		}
	}
	return stored
}

// craftedPNG is a PNG whose header claims width by height, with a single short
// data chunk: a few dozen bytes that ask a decoder for the whole canvas.
func craftedPNG(width, height uint32) []byte {
	chunk := func(kind string, data []byte) []byte {
		out := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
		out = append(out, kind...)
		out = append(out, data...)
		return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[4:]))
	}
	ihdr := binary.BigEndian.AppendUint32(nil, width)
	ihdr = binary.BigEndian.AppendUint32(ihdr, height)
	ihdr = append(ihdr, 8, 2, 0, 0, 0) // 8 bits, RGB
	out := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}
	out = append(out, chunk("IHDR", ihdr)...)
	out = append(out, chunk("IDAT", []byte{0x78, 0x9C, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01})...)
	return append(out, chunk("IEND", nil)...)
}

// closeTo reports whether two colours are the same but for JPEG compression.
func closeTo(got color.Color, want color.RGBA) bool {
	r, g, b, _ := got.RGBA()
	near := func(a uint32, b uint8) bool {
		d := int(a>>8) - int(b)
		return d > -40 && d < 40
	}
	return near(r, want.R) && near(g, want.G) && near(b, want.B)
}

// requireUpright fails unless img shows the test picture the right way up.
func requireUpright(t testing.TB, img image.Image, what string) {
	t.Helper()
	b := img.Bounds()
	corners := []struct {
		name string
		x, y int
		want color.RGBA
	}{
		{"top left", b.Min.X + b.Dx()/4, b.Min.Y + b.Dy()/4, topLeft},
		{"top right", b.Min.X + 3*b.Dx()/4, b.Min.Y + b.Dy()/4, topRight},
		{"bottom left", b.Min.X + b.Dx()/4, b.Min.Y + 3*b.Dy()/4, bottomLeft},
		{"bottom right", b.Min.X + 3*b.Dx()/4, b.Min.Y + 3*b.Dy()/4, bottomRight},
	}
	for _, corner := range corners {
		if got := img.At(corner.x, corner.y); !closeTo(got, corner.want) {
			t.Errorf("%s: the %s quadrant is %v, want about %v", what, corner.name, got, corner.want)
		}
	}
}

// jpegSegments lists the markers of a JPEG up to its first scan.
func jpegSegments(t testing.TB, data []byte) []byte {
	t.Helper()
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		t.Fatal("not a JPEG")
	}
	var markers []byte
	for pos := 2; pos+4 <= len(data); {
		if data[pos] != 0xFF {
			t.Fatalf("no marker at offset %d", pos)
		}
		marker := data[pos+1]
		markers = append(markers, marker)
		if marker == 0xDA {
			break
		}
		pos += 2 + int(binary.BigEndian.Uint16(data[pos+2:]))
	}
	return markers
}

// requireNoMetadata fails if a rendition carries anything but image data.
func requireNoMetadata(t testing.TB, data []byte, what string) {
	t.Helper()
	for _, marker := range jpegSegments(t, data) {
		// E0 to EF are the application segments (EXIF, XMP, ICC, IPTC); FE is
		// a comment.
		if (marker >= 0xE0 && marker <= 0xEF) || marker == 0xFE {
			t.Errorf("%s has a metadata segment (marker %#x)", what, marker)
		}
	}
	for _, trace := range []string{"Exif", exifMarker, "GPS", "http://ns.adobe.com"} {
		if bytes.Contains(data, []byte(trace)) {
			t.Errorf("%s contains %q", what, trace)
		}
	}
}

// --- the application ---------------------------------------------------------

// ticket is the contract's UploadTicket.
type ticket struct {
	AssetID              uuid.UUID `json:"asset_id"`
	UploadPath           string    `json:"upload_path"`
	Method               string    `json:"method"`
	MaxBytes             int64     `json:"max_bytes"`
	AcceptedContentTypes []string  `json:"accepted_content_types"`
	ExpiresAt            time.Time `json:"expires_at"`
}

// asset is the part of the contract's MediaAsset and AdminMediaAsset the tests
// read.
type asset struct {
	ID               uuid.UUID  `json:"id"`
	Purpose          string     `json:"purpose"`
	Status           string     `json:"status"`
	ScanStatus       string     `json:"scan_status"`
	ScanEngine       *string    `json:"scan_engine"`
	RedactionStatus  string     `json:"redaction_status"`
	RejectReason     *string    `json:"reject_reason"`
	RemovedReason    *string    `json:"removed_reason"`
	OriginalFilename *string    `json:"original_filename"`
	ContentType      *string    `json:"content_type"`
	ByteSize         *int64     `json:"byte_size"`
	Width            *int       `json:"width"`
	Height           *int       `json:"height"`
	AltText          *string    `json:"alt_text"`
	Caption          *string    `json:"caption"`
	Category         *string    `json:"category"`
	SortOrder        int        `json:"sort_order"`
	Editable         bool       `json:"editable"`
	MetadataStripped bool       `json:"metadata_stripped"`
	PublishedAt      *time.Time `json:"published_at"`
	Preview          *preview   `json:"preview"`
	RedactionBoxes   []media.Box
}

type preview struct {
	Alt              string  `json:"alt"`
	Width            int     `json:"width"`
	Height           int     `json:"height"`
	PlaceholderColor *string `json:"placeholder_color"`
	IsIllustrative   bool    `json:"is_illustrative"`
	Sources          []struct {
		URL    string `json:"url"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"sources"`
}

// photoInput is a reservation for a guided photograph of a listing.
func photoInput(listing testkit.Listing) map[string]any {
	return map[string]any{
		"purpose": "listing_photo", "listing_id": listing.ID, "category": "exterior", "slot": "front_three_quarter",
		"filename": "IMG_2041.jpg", "content_type": "image/jpeg", "byte_size": 4183220,
	}
}

// documentInput is a reservation for a private document of a listing.
func documentInput(listing testkit.Listing, purpose string) map[string]any {
	return map[string]any{
		"purpose": purpose, "listing_id": listing.ID,
		"filename": "registration-book.pdf", "content_type": "application/pdf", "byte_size": 48211,
	}
}

func identityInput() map[string]any {
	return map[string]any{
		"purpose": "identity_document", "filename": "cnic-front.jpg", "content_type": "image/jpeg", "byte_size": 100000,
	}
}

func evidenceInput(settlement uuid.UUID, purpose string) map[string]any {
	return map[string]any{
		"purpose": purpose, "settlement_id": settlement,
		"filename": "handover.pdf", "content_type": "application/pdf", "byte_size": 20000,
	}
}

// reserve reserves an upload and returns its ticket.
func reserve(t testing.TB, c *testkit.Client, input map[string]any) ticket {
	t.Helper()
	var tk ticket
	c.POST(t, "/v1/uploads", input).RequireStatus(t, http.StatusCreated).Decode(t, &tk)
	return tk
}

// send sends the file of a reserved upload.
func send(t testing.TB, c *testkit.Client, tk ticket, contentType string, data []byte) *testkit.Response {
	t.Helper()
	return c.PUT(t, tk.UploadPath, testkit.RawBody{ContentType: contentType, Data: data})
}

// upload reserves an upload and sends its file, which must be accepted.
func upload(t testing.TB, c *testkit.Client, input map[string]any, data []byte) uuid.UUID {
	t.Helper()
	tk := reserve(t, c, input)
	send(t, c, tk, input["content_type"].(string), data).RequireStatus(t, http.StatusOK)
	return tk.AssetID
}

// getAsset reads an upload as its owner.
func getAsset(t testing.TB, c *testkit.Client, id uuid.UUID) asset {
	t.Helper()
	var a asset
	c.GET(t, "/v1/media/"+id.String()).RequireStatus(t, http.StatusOK).Decode(t, &a)
	return a
}

// adminAsset reads an asset as a member of staff.
func adminAsset(t testing.TB, c *testkit.Client, id uuid.UUID) asset {
	t.Helper()
	response := c.GET(t, "/v1/admin/media/"+id.String()).RequireStatus(t, http.StatusOK)
	var a asset
	response.Decode(t, &a)
	var boxes struct {
		RedactionBoxes []media.Box `json:"redaction_boxes"`
	}
	response.Decode(t, &boxes)
	a.RedactionBoxes = boxes.RedactionBoxes
	return a
}

// review records a redaction review and returns the asset afterwards.
func review(t testing.TB, staff *testkit.Client, id uuid.UUID, status string, boxes ...media.Box) asset {
	t.Helper()
	body := map[string]any{"status": status, "reason": "Checked for number plates and personal details."}
	if boxes != nil {
		body["boxes"] = boxes
	}
	var a asset
	staff.POST(t, "/v1/admin/media/"+id.String()+"/redaction", body).RequireStatus(t, http.StatusOK).Decode(t, &a)
	return a
}

// approve marks a listing approved, as the listing review of the vehicles domain
// does.
func approve(t testing.TB, h *testkit.Harness, listing testkit.Listing) {
	t.Helper()
	exec(t, h, `UPDATE listings SET status = 'approved', approved_at = now() WHERE id = $1`, listing.ID)
}

func exec(t testing.TB, h *testkit.Harness, sql string, args ...any) {
	t.Helper()
	if _, err := h.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", strings.Join(strings.Fields(sql), " "), err)
	}
}

// column reads one column of one asset.
func column[T any](t testing.TB, h *testkit.Harness, id uuid.UUID, name string) T {
	t.Helper()
	var value T
	// The column name comes from the test itself.
	if err := h.Pool.QueryRow(context.Background(), `SELECT `+name+` FROM media_assets WHERE id = $1`, id).Scan(&value); err != nil {
		t.Fatalf("reading media_assets.%s: %v", name, err)
	}
	return value
}

// derivative is one entry of media_assets.derivatives.
type derivative struct {
	W      int    `json:"w"`
	H      int    `json:"h"`
	Key    string `json:"key"`
	Bytes  int64  `json:"bytes"`
	Format string `json:"format"`
}

func derivatives(t testing.TB, h *testkit.Harness, id uuid.UUID) []derivative {
	t.Helper()
	var list []derivative
	if err := json.Unmarshal(column[[]byte](t, h, id, "derivatives"), &list); err != nil {
		t.Fatalf("decoding derivatives: %v", err)
	}
	return list
}

// objects lists the keys stored in a bucket of the file-system driver.
func objects(t testing.TB, h *testkit.Harness, bucket storage.Bucket) []string {
	t.Helper()
	root := filepath.Join(h.Config.StorageFSRoot, string(bucket))
	var keys []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		// Names that start with a dot are the driver's own: content types and
		// writes in progress.
		if !strings.HasPrefix(d.Name(), ".") {
			rel, _ := filepath.Rel(root, path)
			keys = append(keys, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("listing the %s bucket: %v", bucket, err)
	}
	return keys
}

// requireEmpty fails if anything is stored in either bucket.
func requireEmpty(t testing.TB, h *testkit.Harness) {
	t.Helper()
	for _, bucket := range []storage.Bucket{storage.Private, storage.Public} {
		if keys := objects(t, h, bucket); len(keys) > 0 {
			t.Errorf("the %s bucket holds %d objects, want none: %v", bucket, len(keys), keys)
		}
	}
}

// fetch reads a stored object through the storage driver.
func fetch(t testing.TB, h *testkit.Harness, bucket storage.Bucket, key string) []byte {
	t.Helper()
	rc, _, err := h.Deps.Blob.Get(context.Background(), bucket, key)
	if err != nil {
		t.Fatalf("reading a stored object: %v", err)
	}
	defer func() { _ = rc.Close() }()
	var out bytes.Buffer
	if _, err := out.ReadFrom(rc); err != nil {
		t.Fatalf("reading a stored object: %v", err)
	}
	return out.Bytes()
}

// auditEntries counts the audit entries of an action about an asset.
func auditEntries(t testing.TB, h *testkit.Harness, action string, id uuid.UUID) int {
	t.Helper()
	var n int
	err := h.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM audit_log WHERE action = $1 AND target_type = 'media_asset' AND target_id = $2`,
		action, id.String()).Scan(&n)
	if err != nil {
		t.Fatalf("counting audit entries: %v", err)
	}
	return n
}

// settlement is a sale between a seller and a buyer, as the settlement domain
// opens one when a lot sells.
type settlement struct {
	ID     uuid.UUID
	Seller testkit.User
	Buyer  testkit.User
}

// soldSettlement takes a lot through bidding and closing and opens its
// settlement, by the rows the settlement domain writes.
func soldSettlement(t testing.TB, h *testkit.Harness) settlement {
	t.Helper()
	seller, buyer := h.VerifiedSeller(t), h.ApprovedBidder(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{})
	auction := h.PublishedAuction(t, listing, testkit.AuctionOptions{StartsIn: -2 * time.Hour, EndsIn: -time.Minute})
	h.AcceptTerms(t, buyer, auction)
	h.PlaceBidSQLAt(t, auction, buyer, auction.OpeningMinor, time.Now().Add(-time.Hour))
	outcome := h.CloseAuctionSQL(t, auction)
	if outcome.Result != "sold" {
		t.Fatalf("the fixture lot is %s, want sold", outcome.Result)
	}

	s := settlement{ID: uuid.New(), Seller: seller, Buyer: buyer}
	ctx := context.Background()
	err := pg.InTx(ctx, h.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO settlements (id, auction_id, listing_id, buyer_user_id, seller_user_id, winning_bid_id,
			                         fee_schedule_id, currency, hammer_minor, buyer_fee_minor, buyer_total_minor,
			                         seller_commission_minor, seller_net_minor, payment_due_at)
			SELECT $1, a.id, a.listing_id, $2, a.seller_user_id, $3, a.fee_schedule_id, a.currency,
			       $4, 0, $4, 0, $4, now() + interval '3 days'
			FROM auctions a WHERE a.id = $5`,
			s.ID, buyer.ID, outcome.WinningBidID, *outcome.FinalAmountMinor, auction.ID)
		return err
	})
	if err != nil {
		t.Fatalf("opening the fixture settlement: %v", err)
	}
	return s
}
