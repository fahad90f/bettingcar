package vehicles_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// Values that must never appear in a response outside the roles the contract
// names. They are unmistakable on purpose: a test that finds one in a body has
// found a leak, not a coincidence.
const (
	sentinelChassis      = "SENTNLVIN7Q9X2ZK4"
	sentinelRegistration = "SNTL-9473"
	// The normalised forms, as they are stored and as a reviewer is shown them.
	sentinelRegistrationStored = "SNTL9473"
	sentinelReserve            = "8431337.00"
	sentinelPickupAddress      = "House 913, Sentinel Street, Block Q"
	sentinelNationalID         = "35201-7654321-8"
	sentinelNationalIDStored   = "3520176543218"
)

// query runs fn's statements against the test database with a deadline.
func ctxFor(t testing.TB) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func exec(t testing.TB, h *testkit.Harness, sql string, args ...any) {
	t.Helper()
	if _, err := h.Pool.Exec(ctxFor(t), sql, args...); err != nil {
		t.Fatalf("exec: %v\n%s", err, sql)
	}
}

func scan(t testing.TB, h *testkit.Harness, sql string, args []any, dest ...any) {
	t.Helper()
	if err := h.Pool.QueryRow(ctxFor(t), sql, args...).Scan(dest...); err != nil {
		t.Fatalf("query: %v\n%s", err, sql)
	}
}

func count(t testing.TB, h *testkit.Harness, sql string, args ...any) int {
	t.Helper()
	var n int
	scan(t, h, sql, args, &n)
	return n
}

// at walks a decoded JSON document: at(t, doc, "identification", "chassis_number_masked").
func at(t testing.TB, doc any, path ...any) any {
	t.Helper()
	current := doc
	for _, step := range path {
		switch key := step.(type) {
		case string:
			object, ok := current.(map[string]any)
			if !ok {
				t.Fatalf("at %v: %q is not in an object: %v", path, key, current)
			}
			value, present := object[key]
			if !present {
				t.Fatalf("at %v: no member %q in %v", path, key, object)
			}
			current = value
		case int:
			list, ok := current.([]any)
			if !ok || key >= len(list) {
				t.Fatalf("at %v: no element %d in %v", path, key, current)
			}
			current = list[key]
		}
	}
	return current
}

func str(t testing.TB, doc any, path ...any) string {
	t.Helper()
	value, ok := at(t, doc, path...).(string)
	if !ok {
		t.Fatalf("%v is not a string: %v", path, at(t, doc, path...))
	}
	return value
}

func num(t testing.TB, doc any, path ...any) int {
	t.Helper()
	value, ok := at(t, doc, path...).(json.Number)
	if !ok {
		t.Fatalf("%v is not a number: %v", path, at(t, doc, path...))
	}
	n, err := value.Int64()
	if err != nil {
		t.Fatalf("%v is not an integer: %v", path, value)
	}
	return int(n)
}

func list(t testing.TB, doc any, path ...any) []any {
	t.Helper()
	value, ok := at(t, doc, path...).([]any)
	if !ok {
		t.Fatalf("%v is not a list: %v", path, at(t, doc, path...))
	}
	return value
}

// requireCode asserts a problem response with the given status and code.
func requireCode(t testing.TB, r *testkit.Response, status int, code string) *testkit.Response {
	t.Helper()
	if r.Status != status || r.Code() != code {
		t.Fatalf("got %d %q, want %d %q\nbody: %s", r.Status, r.Code(), status, code, r.Body)
	}
	return r
}

// fieldErrors returns the "field" of every entry of a problem's errors.
func fieldErrors(t testing.TB, r *testkit.Response) map[string]string {
	t.Helper()
	fields := map[string]string{}
	document, _ := r.JSON.(map[string]any)
	entries, _ := document["errors"].([]any)
	for _, entry := range entries {
		object, _ := entry.(map[string]any)
		field, _ := object["field"].(string)
		code, _ := object["code"].(string)
		fields[field] = code
	}
	return fields
}

// absent fails when body contains any of the confidential values.
func absent(t testing.TB, where string, body []byte, values ...string) {
	t.Helper()
	for _, value := range values {
		if value != "" && strings.Contains(string(body), value) {
			t.Errorf("%s contains the confidential value %q\nbody: %s", where, value, body)
		}
	}
}

// asset describes a media_assets row a test inserts. The media domain owns the
// table and its processing; the tests of this domain put rows in the states its
// rules distinguish.
type asset struct {
	Purpose   string // listing_photo unless set
	Category  string // exterior for a photograph
	Slot      string
	Status    string // ready unless set
	Redaction string // not_required unless set
	Scan      string // clean unless set
}

// insertAsset stores an upload for the listing (or for no listing when listing is
// uuid.Nil) and returns its id.
func insertAsset(t testing.TB, h *testkit.Harness, owner uuid.UUID, listing uuid.UUID, a asset) uuid.UUID {
	t.Helper()
	if a.Purpose == "" {
		a.Purpose = "listing_photo"
	}
	if a.Status == "" {
		a.Status = "ready"
	}
	if a.Redaction == "" {
		a.Redaction = "not_required"
	}
	if a.Scan == "" {
		a.Scan = "clean"
	}
	public := a.Purpose == "listing_photo" || a.Purpose == "listing_document_public"
	visibility, contentType := "private", "application/pdf"
	if public {
		visibility, contentType = "public_after_review", "image/jpeg"
		if a.Category == "" {
			a.Category = "exterior"
		}
	}
	id := uuid.New()
	var listingID *uuid.UUID
	if listing != uuid.Nil {
		listingID = &listing
	}
	// Public renditions are recorded at publication, not before: a processed
	// photograph has private ones, which only the media domain can address.
	derivatives := "[]"
	if public && a.Status == "published" {
		derivatives = publicRenditions(listing, id)
	}
	exec(t, h, `
		INSERT INTO media_assets (
		  id, owner_user_id, listing_id, purpose, visibility, category, slot, status,
		  original_key, original_filename, declared_content_type, detected_content_type, byte_size,
		  width, height, scan_status, scan_engine, scanned_at, metadata_stripped, redaction_status,
		  derivatives, placeholder_color, sort_order, published_at)
		VALUES ($1, $2, $3, $4, $5, nullif($6, ''), nullif($7, ''), $8,
		        $14, 'IMG_SECRET_FILE.jpg', $9, $9, 2400000,
		        CASE WHEN $10 THEN 4000 END, CASE WHEN $10 THEN 3000 END, $11, 'fixture', now(), $10, $12,
		        $13::jsonb, CASE WHEN $10 THEN '#5B6064' END, 0, CASE WHEN $8 = 'published' THEN now() END)`,
		id, owner, listingID, a.Purpose, visibility, a.Category, a.Slot, a.Status,
		contentType, public, a.Scan, a.Redaction, derivatives, "originals/"+id.String())
	return id
}

// publicRenditions is what publication records of a photograph.
func publicRenditions(listing, id uuid.UUID) string {
	return fmt.Sprintf(
		`[{"w":1600,"h":1200,"key":"listings/%[1]s/%[2]s/1600.jpg","bytes":220000,"format":"jpeg"},`+
			`{"w":640,"h":480,"key":"listings/%[1]s/%[2]s/640.jpg","bytes":48000,"format":"jpeg"}]`, listing, id)
}

// publishPhotos publishes the given photographs of a listing, or all of them, the
// way the media domain does once staff have reviewed them.
func publishPhotos(t testing.TB, h *testkit.Harness, listing uuid.UUID, ids ...uuid.UUID) {
	t.Helper()
	if len(ids) == 0 {
		scan(t, h, `SELECT array_agg(id) FROM media_assets WHERE listing_id = $1 AND purpose = 'listing_photo'`, []any{listing}, &ids)
	}
	for _, id := range ids {
		exec(t, h, `UPDATE media_assets SET status = 'published', published_at = now(), metadata_stripped = true, derivatives = $2::jsonb WHERE id = $1`,
			id, publicRenditions(listing, id))
	}
}

// requiredSlots are the guided photographs the market configuration requires.
func requiredSlots(h *testkit.Harness) []string {
	var slots []string
	for _, slot := range h.Market.RequiredPhotoSlots() {
		slots = append(slots, slot.Code)
	}
	return slots
}

// furnish gives a listing what a complete submission has beyond its form: a
// processed photograph in every required slot and the ownership document.
func furnish(t testing.TB, h *testkit.Harness, owner uuid.UUID, listing uuid.UUID) (photos map[string]uuid.UUID, document uuid.UUID) {
	t.Helper()
	photos = map[string]uuid.UUID{}
	for _, slot := range h.Market.RequiredPhotoSlots() {
		photos[slot.Code] = insertAsset(t, h, owner, listing, asset{Slot: slot.Code, Category: slot.Category})
	}
	document = insertAsset(t, h, owner, listing, asset{Purpose: "ownership_document"})
	return photos, document
}

// completeDetails is an autosave body that fills every section of the form.
func completeDetails(version int, chassis, registration string) map[string]any {
	return map[string]any{
		"version":    version,
		"draft_step": "review",
		"authority": map[string]any{
			"authority_to_sell": "registered_owner",
			"owners_count":      1,
			"ownership_notes":   "Bought new by the seller in 2022.",
		},
		"identification": map[string]any{
			"chassis_number":      chassis,
			"registration_number": registration,
			"registration_region": "Punjab",
			"registration_year":   2022,
			"registration_status": "registered",
		},
		"specification": map[string]any{
			"make": "Honda", "model": "Civic", "trim": "RS", "year": 2022,
			"body_type": "sedan", "fuel_type": "petrol", "transmission": "cvt", "drivetrain": "fwd",
			"engine_cc": 1498, "exterior_color": "Meteoroid Grey", "interior_color": "Black with red stitching",
			"seats": 5, "assembly": "local", "mileage_km": 38400,
		},
		"history": map[string]any{
			"accident_history":        "none_declared",
			"lien_status":             "none_declared",
			"service_history_summary": "Serviced by the authorised dealer every 10,000 km. Last service at 36,900 km.",
			"seller_description":      "Used for the daily commute and garaged at night. Selling because I am moving abroad.",
			"known_faults_summary":    "Stone chips on the front bumper and kerb rash on one wheel.",
		},
		"collection": map[string]any{
			"pickup_city":       "Lahore",
			"pickup_address":    sentinelPickupAddress,
			"viewing_available": true,
			"viewing_notes":     "Weekday evenings in Lahore, by appointment.",
		},
		"reserve": map[string]any{
			"reserve_choice":         "reserve",
			"reserve":                sentinelReserve,
			"proposed_opening_bid":   "7900000",
			"proposed_start_at":      "2027-01-17T13:00:00Z",
			"proposed_duration_days": 7,
			"estimate_sale_price":    "8475000",
		},
	}
}

// draft is a listing a test drives through the API.
type draft struct {
	ID      uuid.UUID
	Path    string
	Version int
}

// newDraft starts a draft as the signed-in seller.
func newDraft(t testing.TB, seller *testkit.Client) draft {
	t.Helper()
	created := seller.POST(t, "/v1/seller/listings", nil).RequireStatus(t, http.StatusCreated)
	id := uuid.MustParse(str(t, created.JSON, "id"))
	return draft{ID: id, Path: "/v1/seller/listings/" + id.String(), Version: num(t, created.JSON, "version")}
}

// save sends an autosave and moves the draft's version on.
func (d *draft) save(t testing.TB, seller *testkit.Client, body map[string]any) *testkit.Response {
	t.Helper()
	body["version"] = d.Version
	saved := seller.PATCH(t, d.Path, body).RequireStatus(t, http.StatusOK)
	d.Version = num(t, saved.JSON, "version")
	return saved
}

// completeDraft creates a draft with every section filled in and everything a
// submission needs attached, for the given vehicle.
func completeDraft(t testing.TB, h *testkit.Harness, user testkit.User, seller *testkit.Client, chassis, registration string) draft {
	t.Helper()
	d := newDraft(t, seller)
	d.save(t, seller, completeDetails(d.Version, chassis, registration))
	furnish(t, h, user.ID, d.ID)
	return d
}

// sellerTermsVersion is the seller terms version in force.
func sellerTermsVersion(t testing.TB, h *testkit.Harness) string {
	t.Helper()
	var version string
	scan(t, h, `SELECT version FROM terms_versions WHERE kind = 'seller_terms' AND status = 'published'`, nil, &version)
	return version
}

// submit hands the draft to staff and returns the response.
func (d *draft) submit(t testing.TB, h *testkit.Harness, seller *testkit.Client) *testkit.Response {
	t.Helper()
	response := seller.POST(t, d.Path+"/submit", map[string]any{
		"version": d.Version, "accept_seller_terms_version": sellerTermsVersion(t, h),
	})
	if response.Status == http.StatusOK {
		d.Version = num(t, response.JSON, "version")
	}
	return response
}

// randomChassis returns a chassis number no other test listing has.
func randomChassis() string {
	return strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", ""))[:17]
}

// validIBAN returns a Pakistani IBAN with correct check digits for the given
// sixteen-digit account number.
func validIBAN(account string) string {
	const bank = "ALDR"
	rearranged := bank + account + "PK00"
	remainder := 0
	for _, c := range rearranged {
		if c >= 'A' {
			remainder = (remainder*100 + int(c-'A') + 10) % 97
		} else {
			remainder = (remainder*10 + int(c-'0')) % 97
		}
	}
	return fmt.Sprintf("PK%02d%s%s", 98-remainder, bank, account)
}

// auditActions lists the actions recorded for a target, oldest first.
func auditActions(t testing.TB, h *testkit.Harness, targetType string, targetID uuid.UUID) []string {
	t.Helper()
	rows, err := h.Pool.Query(ctxFor(t), `
		SELECT action FROM audit_log WHERE target_type = $1 AND target_id = $2 ORDER BY id`, targetType, targetID.String())
	if err != nil {
		t.Fatalf("reading the audit log: %v", err)
	}
	defer rows.Close()
	var actions []string
	for rows.Next() {
		var action string
		if err := rows.Scan(&action); err != nil {
			t.Fatalf("reading the audit log: %v", err)
		}
		actions = append(actions, action)
	}
	return actions
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// notices counts the notification jobs enqueued for a user of a given type.
func notices(t testing.TB, h *testkit.Harness, user uuid.UUID, kind string) int {
	t.Helper()
	return count(t, h, `
		SELECT count(*) FROM jobs
		WHERE kind = 'notification.dispatch' AND payload->>'user_id' = $1 AND payload->>'type' = $2`,
		user.String(), kind)
}
