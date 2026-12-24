package media_test

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/media"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func with(base map[string]any, overrides map[string]any) map[string]any {
	out := maps.Clone(base)
	for k, v := range overrides {
		if v == nil {
			delete(out, k)
		} else {
			out[k] = v
		}
	}
	return out
}

// fieldErrors returns "field:code" for each field error of a validation problem.
func fieldErrors(r *testkit.Response) []string {
	document, _ := r.JSON.(map[string]any)
	list, _ := document["errors"].([]any)
	var out []string
	for _, item := range list {
		e, _ := item.(map[string]any)
		out = append(out, fmt.Sprintf("%v:%v", e["field"], e["code"]))
	}
	return out
}

func TestCreateUploadFollowsTheTableOfPurposes(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	sale := soldSettlement(t, h)
	owner, buyer := h.SignIn(t, seller), h.SignIn(t, sale.Buyer)

	// Every purpose reserves with what its row of the table asks for, and the
	// ticket states that row's limits.
	accepted := []struct {
		client *testkit.Client
		input  map[string]any
	}{
		{owner, photoInput(listing)},
		{owner, with(photoInput(listing), map[string]any{"slot": nil, "category": "faults", "content_type": "image/webp"})},
		{owner, with(photoInput(listing), map[string]any{"purpose": "listing_document_public", "slot": nil, "category": "documents", "content_type": "image/png"})},
		{owner, documentInput(listing, "ownership_document")},
		{owner, documentInput(listing, "authority_document")},
		{owner, documentInput(listing, "inspection_report")},
		{owner, with(documentInput(listing, "service_evidence"), map[string]any{"content_type": "image/jpeg"})},
		{owner, identityInput()},
		{owner, with(identityInput(), map[string]any{"content_type": "application/pdf"})},
		{buyer, evidenceInput(sale.ID, "handover_evidence")},
		{buyer, evidenceInput(sale.ID, "transfer_evidence")},
		{buyer, evidenceInput(sale.ID, "dispute_evidence")},
		{buyer, evidenceInput(sale.ID, "payment_receipt")},
	}
	for _, tt := range accepted {
		purpose := tt.input["purpose"].(string)
		tk := reserve(t, tt.client, tt.input)
		maxBytes, _, types := media.PurposeLimits(purpose)
		if tk.MaxBytes != maxBytes || strings.Join(tk.AcceptedContentTypes, ",") != strings.Join(types, ",") {
			t.Errorf("%s: ticket limits %d %v, want %d %v", purpose, tk.MaxBytes, tk.AcceptedContentTypes, maxBytes, types)
		}
		if until := time.Until(tk.ExpiresAt); until < 25*time.Minute || until > 31*time.Minute {
			t.Errorf("%s: the reservation expires in %s", purpose, until)
		}
		got := getAsset(t, tt.client, tk.AssetID)
		wantVisibility := purpose == "listing_photo" || purpose == "listing_document_public"
		if got.Status != "pending_upload" || (got.Category != nil) != wantVisibility {
			t.Errorf("%s: reserved as %+v", purpose, got)
		}
	}
	// The purpose alone decides whether a file can ever be public.
	var public, private int
	err := h.Pool.QueryRow(context.Background(), `
		SELECT count(*) FILTER (WHERE visibility = 'public_after_review'),
		       count(*) FILTER (WHERE visibility = 'private') FROM media_assets`).Scan(&public, &private)
	if err != nil || public != 3 || private != 10 {
		t.Errorf("visibility: %d public, %d private, %v; want 3 and 10", public, private, err)
	}

	refused := []struct {
		name  string
		input map[string]any
		want  string
	}{
		{"unknown purpose", with(photoInput(listing), map[string]any{"purpose": "avatar"}), "purpose:unknown_purpose"},
		{"photo without a listing", with(photoInput(listing), map[string]any{"listing_id": nil}), "listing_id:required"},
		{"photo with a settlement", with(photoInput(listing), map[string]any{"settlement_id": sale.ID}), "settlement_id:not_allowed"},
		{"photo without a category", with(photoInput(listing), map[string]any{"category": nil, "slot": nil}), "category:required"},
		{"photo with an unknown category", with(photoInput(listing), map[string]any{"category": "glamour", "slot": nil}), "category:unknown_category"},
		{"photo of an unknown slot", with(photoInput(listing), map[string]any{"slot": "selfie"}), "slot:unknown_slot"},
		{"slot in the wrong category", with(photoInput(listing), map[string]any{"category": "interior"}), "slot:category_mismatch"},
		{"photo as a PDF", with(photoInput(listing), map[string]any{"content_type": "application/pdf"}), "content_type:not_accepted"},
		{"photo as a GIF", with(photoInput(listing), map[string]any{"content_type": "image/gif"}), "content_type:unknown_type"},
		{"photo over its limit", with(photoInput(listing), map[string]any{"byte_size": 15<<20 + 1}), "byte_size:too_large"},
		{"file over every limit", with(documentInput(listing, "ownership_document"), map[string]any{"byte_size": 25<<20 + 1}), "byte_size:out_of_range"},
		{"empty file", with(photoInput(listing), map[string]any{"byte_size": 0}), "byte_size:out_of_range"},
		{"file name with a path", with(photoInput(listing), map[string]any{"filename": "../../etc/passwd"}), "filename:invalid_filename"},
		{"file name with a control character", with(photoInput(listing), map[string]any{"filename": "a\nb.jpg"}), "filename:invalid_filename"},
		{"empty file name", with(photoInput(listing), map[string]any{"filename": ""}), "filename:invalid_filename"},
		{"document with a category", with(documentInput(listing, "ownership_document"), map[string]any{"category": "documents"}), "category:not_allowed"},
		{"document with a slot", with(documentInput(listing, "ownership_document"), map[string]any{"slot": "odometer"}), "slot:not_allowed"},
		{"identity document with a listing", with(identityInput(), map[string]any{"listing_id": listing.ID}), "listing_id:not_allowed"},
		{"evidence without a settlement", with(evidenceInput(sale.ID, "handover_evidence"), map[string]any{"settlement_id": nil}), "settlement_id:required"},
		{"evidence with a listing", with(evidenceInput(sale.ID, "handover_evidence"), map[string]any{"listing_id": listing.ID}), "listing_id:not_allowed"},
		{"listing id that is not a UUID", with(photoInput(listing), map[string]any{"listing_id": "42"}), "listing_id:invalid_uuid"},
		{"unknown property", with(photoInput(listing), map[string]any{"visibility": "public"}), "visibility:unknown_field"},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			r := owner.POST(t, "/v1/uploads", tt.input).RequireStatus(t, http.StatusBadRequest)
			if got := fieldErrors(r); r.Code() != "validation_failed" || !strings.Contains(strings.Join(got, " "), tt.want) {
				t.Errorf("code %s, errors %v; want %s", r.Code(), got, tt.want)
			}
		})
	}
}

func TestCreateUploadChecksWhoMayAttachToWhat(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller, other := h.VerifiedSeller(t), h.VerifiedSeller(t)
	draft := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	owner, stranger := h.SignIn(t, seller), h.SignIn(t, other)

	// Somebody else's listing does not exist, and neither does one that never did.
	if r := stranger.POST(t, "/v1/uploads", photoInput(draft)).RequireStatus(t, http.StatusNotFound); r.Code() != "not_found" {
		t.Errorf("another seller's listing: %s", r.Code())
	}
	unknown := photoInput(draft)
	unknown["listing_id"] = uuid.New()
	owner.POST(t, "/v1/uploads", unknown).RequireStatus(t, http.StatusNotFound)

	// Linking an account to a seller gives it no access to the seller's listings,
	// neither to add a file nor to see one.
	agent := h.VerifiedUser(t)
	exec(t, h, `INSERT INTO seller_team_members (seller_user_id, member_user_id) VALUES ($1, $2)`, seller.ID, agent.ID)
	agentClient := h.SignIn(t, agent)
	for _, input := range []map[string]any{photoInput(draft), documentInput(draft, "ownership_document")} {
		if r := agentClient.POST(t, "/v1/uploads", input).RequireStatus(t, http.StatusNotFound); r.Code() != "not_found" {
			t.Errorf("a member of the seller's team: %s", r.Code())
		}
	}
	byOwner := reserve(t, owner, photoInput(draft))
	assetPath := "/v1/media/" + byOwner.AssetID.String()
	owner.GET(t, assetPath).RequireStatus(t, http.StatusOK)
	agentClient.GET(t, assetPath).RequireStatus(t, http.StatusNotFound)

	// The listing takes files only while its seller can still edit it.
	for status, want := range map[string]int{
		testkit.ListingDraft: http.StatusCreated, testkit.ListingChangesRequested: http.StatusCreated,
		testkit.ListingSubmitted: http.StatusConflict, testkit.ListingApproved: http.StatusConflict, testkit.ListingRejected: http.StatusConflict,
	} {
		listing := h.Listing(t, seller, testkit.ListingOptions{Status: status})
		r := owner.POST(t, "/v1/uploads", photoInput(listing)).RequireStatus(t, want)
		if want == http.StatusConflict && r.Code() != "listing_not_editable" {
			t.Errorf("a %s listing: %s", status, r.Code())
		}
	}
	// Once its auction is published the listing is frozen, for private files too.
	frozen := h.Listing(t, seller, testkit.ListingOptions{})
	h.PublishedAuction(t, frozen, testkit.AuctionOptions{})
	for _, input := range []map[string]any{photoInput(frozen), documentInput(frozen, "ownership_document")} {
		if r := owner.POST(t, "/v1/uploads", input).RequireStatus(t, http.StatusConflict); r.Code() != "listing_not_editable" {
			t.Errorf("a frozen listing: %s", r.Code())
		}
	}

	// A settlement takes evidence from its two parties and from nobody else.
	sale := soldSettlement(t, h)
	reserve(t, h.SignIn(t, sale.Buyer), evidenceInput(sale.ID, "handover_evidence"))
	reserve(t, h.SignIn(t, sale.Seller), evidenceInput(sale.ID, "transfer_evidence"))
	if r := stranger.POST(t, "/v1/uploads", evidenceInput(sale.ID, "handover_evidence")).RequireStatus(t, http.StatusNotFound); r.Code() != "not_found" {
		t.Errorf("a stranger's evidence: %s", r.Code())
	}
	// A settlement is not a place for listing purposes, whoever asks.
	h.SignIn(t, sale.Buyer).POST(t, "/v1/uploads", with(evidenceInput(sale.ID, "handover_evidence"), map[string]any{"purpose": "ownership_document"})).
		RequireStatus(t, http.StatusBadRequest)
	for _, closed := range []string{"cancelled", "refunded"} {
		exec(t, h, `UPDATE settlements SET status = $2 WHERE id = $1`, sale.ID, closed)
		r := h.SignIn(t, sale.Buyer).POST(t, "/v1/uploads", evidenceInput(sale.ID, "dispute_evidence")).RequireStatus(t, http.StatusConflict)
		if r.Code() != "settlement_not_open" {
			t.Errorf("a %s settlement: %s", closed, r.Code())
		}
	}
}

func TestCreateUploadNeedsAVerifiedSession(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	if r := h.POST(t, "/v1/uploads", identityInput()).RequireStatus(t, http.StatusUnauthorized); r.Code() != "unauthenticated" {
		t.Errorf("without a session: %s", r.Code())
	}
	unverified := h.SignIn(t, h.User(t))
	if r := unverified.POST(t, "/v1/uploads", identityInput()).RequireStatus(t, http.StatusForbidden); r.Code() != "verification_required" {
		t.Errorf("without a verified email address: %s", r.Code())
	}
	verified := h.SignIn(t, h.VerifiedUser(t))
	if r := verified.POST(t, "/v1/uploads", identityInput(), testkit.WithoutCSRF()).RequireStatus(t, http.StatusForbidden); r.Code() != "csrf_invalid" {
		t.Errorf("without the CSRF token: %s", r.Code())
	}
	var rows int
	if err := h.Pool.QueryRow(context.Background(), `SELECT count(*) FROM media_assets`).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("%d assets were reserved by refused requests (%v)", rows, err)
	}
}

func TestCreateUploadEnforcesLimitsPerTargetAndPurpose(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)
	client := h.SignIn(t, user)
	_, limit, _ := media.PurposeLimits("identity_document")

	var last ticket
	for range limit {
		last = reserve(t, client, identityInput())
	}
	if r := client.POST(t, "/v1/uploads", identityInput()).RequireStatus(t, http.StatusConflict); r.Code() != "media_limit_reached" {
		t.Errorf("one more than the limit: %s", r.Code())
	}
	// Another account has its own allowance.
	reserve(t, h.SignIn(t, h.VerifiedUser(t)), identityInput())

	// A withdrawn file, a refused one and a reservation that has run out each
	// make room again.
	client.DELETE(t, "/v1/media/"+last.AssetID.String()).RequireStatus(t, http.StatusOK)
	second := reserve(t, client, identityInput())
	client.POST(t, "/v1/uploads", identityInput()).RequireStatus(t, http.StatusConflict)

	exec(t, h, `UPDATE media_assets SET created_at = now() - interval '31 minutes' WHERE id = $1`, second.AssetID)
	third := reserve(t, client, identityInput())
	client.POST(t, "/v1/uploads", identityInput()).RequireStatus(t, http.StatusConflict)

	send(t, client, third, "image/jpeg", photoJPEG(t)).RequireStatus(t, http.StatusOK)
	exec(t, h, `UPDATE media_assets SET status = 'rejected', reject_reason = 'Unreadable.' WHERE id = $1`, third.AssetID)
	reserve(t, client, identityInput())

	// A listing counts each purpose by itself, and a second listing separately.
	seller := h.VerifiedSeller(t)
	owner := h.SignIn(t, seller)
	first := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	_, documents, _ := media.PurposeLimits("authority_document")
	for range documents {
		reserve(t, owner, documentInput(first, "authority_document"))
	}
	if r := owner.POST(t, "/v1/uploads", documentInput(first, "authority_document")).RequireStatus(t, http.StatusConflict); r.Code() != "media_limit_reached" {
		t.Errorf("one document more than the limit: %s", r.Code())
	}
	reserve(t, owner, documentInput(first, "ownership_document"))
	reserve(t, owner, documentInput(h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft}), "authority_document"))

	// And the listing as a whole has a ceiling whatever the purposes.
	full := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	exec(t, h, `
		INSERT INTO media_assets (owner_user_id, listing_id, purpose, visibility, status)
		SELECT $1, $2, 'service_evidence', 'private', 'ready' FROM generate_series(1, $3)`,
		seller.ID, full.ID, 30)
	exec(t, h, `
		INSERT INTO media_assets (owner_user_id, listing_id, purpose, visibility, category, status)
		SELECT $1, $2, 'listing_photo', 'public_after_review', 'exterior', 'ready' FROM generate_series(1, $3)`,
		seller.ID, full.ID, media.MaxListingFiles-30-1)
	reserve(t, owner, documentInput(full, "ownership_document"))
	if r := owner.POST(t, "/v1/uploads", documentInput(full, "authority_document")).RequireStatus(t, http.StatusConflict); r.Code() != "media_limit_reached" {
		t.Errorf("a full listing: %s", r.Code())
	}
}

// New photographs go to the end of their category.
func TestCreateUploadAppendsWithinTheCategory(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	owner := h.SignIn(t, seller)
	extra := with(photoInput(listing), map[string]any{"slot": nil})

	for want := range 3 {
		if got := getAsset(t, owner, reserve(t, owner, extra).AssetID).SortOrder; got != want {
			t.Errorf("photograph %d of the category has sort order %d", want+1, got)
		}
	}
	interior := with(extra, map[string]any{"category": "interior"})
	if got := getAsset(t, owner, reserve(t, owner, interior).AssetID).SortOrder; got != 0 {
		t.Errorf("the first photograph of another category has sort order %d", got)
	}
}

// What must never be stored is refused on arrival, with the contract's code, and
// nothing of it is left in storage. The reservation stays usable.
func TestUploadContentRefusesBadFilesAndKeepsNothing(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	owner := h.SignIn(t, seller)
	photo := photoJPEG(t)
	executable := append([]byte("MZ\x90\x00\x03\x00\x00\x00\x04\x00\x00\x00\xff\xff\x00\x00\xb8\x00\x00\x00"), bytes.Repeat([]byte("This program cannot be run in DOS mode. "), 400)...)

	oversized := make([]byte, 10<<20+1)
	copy(oversized, photo)

	tests := []struct {
		name        string
		input       map[string]any
		contentType string
		data        []byte
		status      int
		code        string
	}{
		{"an executable renamed .jpg", with(photoInput(listing), map[string]any{"filename": "holiday.jpg"}),
			"image/jpeg", executable, http.StatusUnprocessableEntity, "file_type_mismatch"},
		{"a PDF declared as an image", photoInput(listing),
			"image/jpeg", pdfDocument("not a photograph"), http.StatusUnprocessableEntity, "file_type_mismatch"},
		{"a PDF declared as an image where PDFs are accepted", documentInput(listing, "ownership_document"),
			"image/png", pdfDocument("registration book"), http.StatusUnprocessableEntity, "file_type_mismatch"},
		{"a PNG declared as a JPEG", photoInput(listing),
			"image/jpeg", encodePNG(t, quadrants(64, 64)), http.StatusUnprocessableEntity, "file_type_mismatch"},
		{"a web page declared as a PDF", documentInput(listing, "ownership_document"),
			"application/pdf", []byte("<!DOCTYPE html><script>fetch('/v1/me')</script>"), http.StatusUnprocessableEntity, "file_type_mismatch"},
		{"an oversized file", identityInput(),
			"image/jpeg", oversized, http.StatusRequestEntityTooLarge, "payload_too_large"},
		{"an image with absurd dimensions", with(photoInput(listing), map[string]any{"content_type": "image/png"}),
			"image/png", craftedPNG(60000, 60000), http.StatusUnprocessableEntity, "image_too_large"},
		{"a truncated JPEG", photoInput(listing),
			"image/jpeg", photo[:len(photo)/2], http.StatusUnprocessableEntity, "file_unreadable"},
		{"a truncated PNG", with(photoInput(listing), map[string]any{"content_type": "image/png"}),
			"image/png", encodePNG(t, noise(200, 200))[:9000], http.StatusUnprocessableEntity, "file_unreadable"},
		{"a truncated PDF", documentInput(listing, "ownership_document"),
			"application/pdf", pdfDocument("deed")[:40], http.StatusUnprocessableEntity, "file_unreadable"},
		{"a type the purpose does not take", photoInput(listing),
			"application/pdf", pdfDocument("deed"), http.StatusUnsupportedMediaType, "unsupported_media_type"},
		{"a type nothing takes", photoInput(listing),
			"application/x-msdownload", executable, http.StatusUnsupportedMediaType, "unsupported_media_type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tk := reserve(t, owner, tt.input)
			r := send(t, owner, tk, tt.contentType, tt.data).RequireStatus(t, tt.status)
			if r.Code() != tt.code {
				t.Errorf("code = %s, want %s", r.Code(), tt.code)
			}
			requireEmpty(t, h)
			if got := getAsset(t, owner, tk.AssetID); got.Status != "pending_upload" || got.ByteSize != nil || got.ContentType != nil {
				t.Errorf("after the refusal the reservation is %+v", got)
			}
			var queued int
			if err := h.Pool.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE kind = $1`, media.JobProcess).Scan(&queued); err != nil || queued != 0 {
				t.Errorf("%d processing jobs were queued for a refused file (%v)", queued, err)
			}
		})
	}

	// The reservation of a refused file takes the right one afterwards.
	tk := reserve(t, owner, photoInput(listing))
	send(t, owner, tk, "image/jpeg", executable).RequireStatus(t, http.StatusUnprocessableEntity)
	send(t, owner, tk, "image/jpeg", photo).RequireStatus(t, http.StatusOK)
	if keys := objects(t, h, storage.Private); len(keys) != 1 {
		t.Errorf("the private bucket holds %v, want the one accepted file", keys)
	}
}

func TestUploadContentRecordsWhatArrived(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	owner := h.SignIn(t, seller)

	// The name is kept sanitised and made to end the way the content does; the
	// declared type is kept beside the detected one for staff.
	tk := reserve(t, owner, with(documentInput(listing, "ownership_document"), map[string]any{"filename": "  scan of   book.jpg ", "content_type": "image/jpeg"}))
	document := pdfDocument("registration book")
	send(t, owner, tk, "application/pdf", document).RequireStatus(t, http.StatusOK)
	got := getAsset(t, owner, tk.AssetID)
	if *got.OriginalFilename != "scan of book.jpg.pdf" || *got.ContentType != "application/pdf" || *got.ByteSize != int64(len(document)) {
		t.Errorf("recorded as %+v", got)
	}
	if declared := column[string](t, h, tk.AssetID, "declared_content_type"); declared != "application/pdf" {
		t.Errorf("declared type = %q", declared)
	}
	if sum := column[[]byte](t, h, tk.AssetID, "sha256"); len(sum) != 32 {
		t.Errorf("the SHA-256 is %d bytes", len(sum))
	}
	// The key is random: it cannot be worked out from anything the owner is told.
	key := column[string](t, h, tk.AssetID, "original_key")
	if !strings.HasPrefix(key, media.QuarantinePrefix+tk.AssetID.String()+"/") || len(key) < len(media.QuarantinePrefix)+36+1+32 {
		t.Errorf("quarantine key = %q", key)
	}
	if strings.Contains(key, "scan") || strings.Contains(key, "book") {
		t.Errorf("the file name leaked into the storage key %q", key)
	}

	// A second file for the same reservation is refused, and so is any file
	// once the asset has moved on.
	if r := send(t, owner, tk, "application/pdf", document).RequireStatus(t, http.StatusConflict); r.Code() != "upload_already_received" {
		t.Errorf("a second file: %s", r.Code())
	}
	if keys := objects(t, h, storage.Private); len(keys) != 1 {
		t.Errorf("the refused second file was stored: %v", keys)
	}
	var jobs int
	if err := h.Pool.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE kind = $1`, media.JobProcess).Scan(&jobs); err != nil || jobs != 1 {
		t.Errorf("%d processing jobs for one received file (%v)", jobs, err)
	}

	// Every accepted type arrives.
	for contentType, data := range map[string][]byte{
		"image/png": encodePNG(t, quadrants(40, 30)), "image/webp": tinyWebP, "image/jpeg": photoJPEG(t),
	} {
		id := upload(t, owner, with(photoInput(listing), map[string]any{"slot": nil, "content_type": contentType}), data)
		if got := getAsset(t, owner, id); got.Status != "quarantined" || *got.ContentType != contentType {
			t.Errorf("%s arrived as %+v", contentType, got)
		}
	}
}

func TestUploadContentBelongsToWhoeverReservedIt(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	owner := h.SignIn(t, seller)
	tk := reserve(t, owner, photoInput(listing))
	photo := photoJPEG(t)

	// Another account, and even the seller's own team, cannot fill the reservation.
	agent := h.VerifiedUser(t)
	exec(t, h, `INSERT INTO seller_team_members (seller_user_id, member_user_id) VALUES ($1, $2)`, seller.ID, agent.ID)
	for name, client := range map[string]*testkit.Client{"a stranger": h.SignIn(t, h.VerifiedSeller(t)), "a team member": h.SignIn(t, agent)} {
		if r := send(t, client, tk, "image/jpeg", photo).RequireStatus(t, http.StatusNotFound); r.Code() != "not_found" {
			t.Errorf("%s: %s", name, r.Code())
		}
	}
	h.PUT(t, tk.UploadPath, testkit.RawBody{ContentType: "image/jpeg", Data: photo}).RequireStatus(t, http.StatusUnauthorized)
	send(t, owner, ticket{UploadPath: "/v1/uploads/" + uuid.NewString() + "/content"}, "image/jpeg", photo).RequireStatus(t, http.StatusNotFound)
	owner.PUT(t, "/v1/uploads/not-a-uuid/content", testkit.RawBody{ContentType: "image/jpeg", Data: photo}).RequireStatus(t, http.StatusBadRequest)
	requireEmpty(t, h)

	// The listing must still be editable when the file arrives.
	exec(t, h, `UPDATE listings SET status = 'submitted', submitted_at = now() WHERE id = $1`, listing.ID)
	if r := send(t, owner, tk, "image/jpeg", photo).RequireStatus(t, http.StatusConflict); r.Code() != "listing_not_editable" {
		t.Errorf("after submission: %s", r.Code())
	}
	exec(t, h, `UPDATE listings SET status = 'draft' WHERE id = $1`, listing.ID)

	// A reservation is discarded at its expiry.
	exec(t, h, `UPDATE media_assets SET created_at = now() - interval '31 minutes' WHERE id = $1`, tk.AssetID)
	send(t, owner, tk, "image/jpeg", photo).RequireStatus(t, http.StatusNotFound)
	requireEmpty(t, h)
}

// A reviewer may attach the report of an independent inspection to a listing
// under review, which is the only way such a report gets in.
func TestReviewerUploadsAnInspectionReport(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingSubmitted})
	reviewer := h.SignIn(t, h.Staff(t, authz.RoleReviewer))

	id := upload(t, reviewer, documentInput(listing, "inspection_report"), pdfDocument("inspection"))
	// Nothing else, and not on a draft, and not without the permission.
	reviewer.POST(t, "/v1/uploads", documentInput(listing, "ownership_document")).RequireStatus(t, http.StatusNotFound)
	reviewer.POST(t, "/v1/uploads", photoInput(listing)).RequireStatus(t, http.StatusNotFound)
	draft := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	if r := reviewer.POST(t, "/v1/uploads", documentInput(draft, "inspection_report")).RequireStatus(t, http.StatusConflict); r.Code() != "listing_not_editable" {
		t.Errorf("a draft: %s", r.Code())
	}
	h.SignIn(t, h.Staff(t, authz.RoleSupport)).POST(t, "/v1/uploads", documentInput(listing, "inspection_report")).RequireStatus(t, http.StatusNotFound)

	// The report is the reviewer's: the seller neither sees nor withdraws it.
	owner := h.SignIn(t, seller)
	owner.GET(t, "/v1/media/"+id.String()).RequireStatus(t, http.StatusNotFound)
	owner.DELETE(t, "/v1/media/"+id.String()).RequireStatus(t, http.StatusNotFound)
	if got := getAsset(t, reviewer, id); got.Status != "quarantined" {
		t.Errorf("the report is %+v", got)
	}
}

func TestUploadsAreRateLimitedPerAccount(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithRealRateLimits())
	client := h.SignIn(t, h.VerifiedUser(t))

	// The policy allows a burst of 120 reservations. The requests are refused
	// for their content, which costs the same as one that is accepted.
	invalid := map[string]any{"purpose": "nothing"}
	for i := range 120 {
		if r := client.POST(t, "/v1/uploads", invalid); r.Status != http.StatusBadRequest {
			t.Fatalf("request %d: status %d, want the validation error", i+1, r.Status)
		}
	}
	limited := client.POST(t, "/v1/uploads", invalid).RequireStatus(t, http.StatusTooManyRequests)
	if limited.Code() != "rate_limited" || limited.Header.Get("Retry-After") == "" {
		t.Errorf("the 121st request: code %s, Retry-After %q", limited.Code(), limited.Header.Get("Retry-After"))
	}
	// A valid reservation is turned away as well, before anything is stored.
	client.POST(t, "/v1/uploads", identityInput()).RequireStatus(t, http.StatusTooManyRequests)
	var rows int
	if err := h.Pool.QueryRow(context.Background(), `SELECT count(*) FROM media_assets`).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("%d assets were reserved past the limit (%v)", rows, err)
	}

	// The limit is the account's, not the address's: another account is served,
	// and sending files has an allowance of its own.
	other := h.SignIn(t, h.VerifiedUser(t))
	tk := reserve(t, other, identityInput())
	path := "/v1/uploads/" + uuid.NewString() + "/content"
	for i := range 120 {
		if r := other.PUT(t, path, testkit.RawBody{ContentType: "image/jpeg", Data: []byte("x")}); r.Status != http.StatusNotFound {
			t.Fatalf("file %d: status %d", i+1, r.Status)
		}
	}
	if r := send(t, other, tk, "image/jpeg", photoJPEG(t)).RequireStatus(t, http.StatusTooManyRequests); r.Code() != "rate_limited" {
		t.Errorf("the 121st file: %s", r.Code())
	}
	requireEmpty(t, h)
}
