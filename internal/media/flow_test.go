package media_test

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/media"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The whole life of a photograph: reserved, received into quarantine, scanned and
// re-encoded by the worker, reviewed by staff and published with its listing.
func TestPhotographFromUploadToPublication(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	owner := h.SignIn(t, seller)
	original := withEXIF(t, photoJPEG(t), 1)

	// Reserved.
	tk := reserve(t, owner, photoInput(listing))
	if tk.Method != "PUT" || tk.UploadPath != "/v1/uploads/"+tk.AssetID.String()+"/content" || tk.MaxBytes != 15<<20 {
		t.Errorf("ticket = %+v", tk)
	}
	if got := getAsset(t, owner, tk.AssetID); got.Status != "pending_upload" || got.ScanStatus != "pending" || got.Preview != nil || !got.Editable {
		t.Errorf("a reserved upload is %+v", got)
	}

	// Received: in quarantine, in the private bucket only, nothing decoded yet.
	var received asset
	send(t, owner, tk, "image/jpeg", original).RequireStatus(t, http.StatusOK).Decode(t, &received)
	if received.Status != "quarantined" || received.ScanStatus != "pending" || received.RedactionStatus != "not_reviewed" ||
		received.Preview != nil || *received.ContentType != "image/jpeg" || *received.ByteSize != int64(len(original)) {
		t.Errorf("a received upload is %+v", received)
	}
	if received.Width != nil || received.Height != nil {
		t.Errorf("dimensions are shown before the file has been checked: %v x %v", received.Width, received.Height)
	}
	private := objects(t, h, storage.Private)
	if len(private) != 1 || !strings.HasPrefix(private[0], media.QuarantinePrefix+tk.AssetID.String()+"/") {
		t.Fatalf("after the upload the private bucket holds %v, want one quarantine object", private)
	}
	if public := objects(t, h, storage.Public); len(public) != 0 {
		t.Fatalf("the public bucket holds %v before any review", public)
	}
	if !bytes.Equal(fetch(t, h, storage.Private, private[0]), original) {
		t.Error("the quarantined object is not the file that was sent")
	}

	// Processed by the worker.
	h.RunJobs(t)
	ready := getAsset(t, owner, tk.AssetID)
	if ready.Status != "ready" || ready.ScanStatus != "skipped_local" || *ready.Width != 1300 || *ready.Height != 900 {
		t.Fatalf("after processing the upload is %+v", ready)
	}
	if ready.Preview == nil || len(ready.Preview.Sources) != 4 || ready.Preview.Width != 1280 || ready.Preview.PlaceholderColor == nil {
		t.Fatalf("the preview of a processed photograph is %+v", ready.Preview)
	}
	if ready.Preview.Alt != "Front three-quarter" {
		t.Errorf("without alt text the preview is described by its slot; got %q", ready.Preview.Alt)
	}
	for _, key := range objects(t, h, storage.Private) {
		if strings.HasPrefix(key, media.QuarantinePrefix) {
			t.Errorf("an object is still in quarantine after the scan: %s", key)
		}
	}
	if public := objects(t, h, storage.Public); len(public) != 0 {
		t.Fatalf("the public bucket holds %v before any review", public)
	}
	// The owner's preview links are signed and serve the re-encoded picture.
	for _, source := range ready.Preview.Sources {
		if !strings.Contains(source.URL, "signature=") {
			t.Errorf("an unpublished rendition has an unsigned address: %s", source.URL)
		}
		rendition := owner.GET(t, source.URL).RequireStatus(t, http.StatusOK)
		requireNoMetadata(t, rendition.Body, "the preview rendition")
		if rendition.Header.Get("Content-Type") != "image/jpeg" || !strings.Contains(rendition.Header.Get("Cache-Control"), "no-store") {
			t.Errorf("preview headers: %v", rendition.Header)
		}
	}

	// Reviewed by staff, then published when the listing is approved.
	staff := h.SignIn(t, h.Staff(t, authz.RoleReviewer))
	// Both sides see the same picture where they look at the whole listing.
	for where, read := range map[string]*testkit.Response{
		"the seller's media list":  owner.GET(t, "/v1/seller/listings/"+listing.ID.String()+"/media"),
		"the listing under review": staff.GET(t, "/v1/admin/listings/"+listing.ID.String()),
	} {
		body := string(read.RequireStatus(t, http.StatusOK).Body)
		if !strings.Contains(body, tk.AssetID.String()+"/1280.jpg") || !strings.Contains(body, "signature=") {
			t.Errorf("%s has no signed preview of an unpublished photograph: %s", where, body)
		}
	}
	if got := review(t, staff, tk.AssetID, "not_required"); got.Status != "ready" || got.RedactionStatus != "not_required" {
		t.Fatalf("after the review the asset is %+v", got)
	}
	approve(t, h, listing)
	published, err := media.New(h.Deps).PublishListing(context.Background(), listing.ID)
	if err != nil || published != 1 {
		t.Fatalf("PublishListing = %d, %v; want 1", published, err)
	}

	final := getAsset(t, owner, tk.AssetID)
	if final.Status != "published" || final.PublishedAt == nil || final.Preview == nil || len(final.Preview.Sources) != 4 {
		t.Fatalf("after publication the asset is %+v", final)
	}
	list := derivatives(t, h, tk.AssetID)
	if len(list) != 4 || list[0].W != 1280 || list[3].W != 320 {
		t.Fatalf("derivatives are not listed widest first: %+v", list)
	}
	for i, d := range list {
		if d.Format != "jpeg" || d.Bytes <= 0 || d.H != d.W*900/1300 && d.H != d.W*900/1300+1 {
			t.Errorf("derivative %d = %+v", i, d)
		}
		if !strings.HasPrefix(d.Key, "listings/"+listing.ID.String()+"/"+tk.AssetID.String()+"/") {
			t.Errorf("derivative %d is stored under %q", i, d.Key)
		}
		data := fetch(t, h, storage.Public, d.Key)
		if int64(len(data)) != d.Bytes {
			t.Errorf("derivative %d is %d bytes, recorded as %d", i, len(data), d.Bytes)
		}
		requireNoMetadata(t, data, "the published rendition")
	}
	// The public addresses are plain, cacheable and say nothing of the original.
	originalKey := column[string](t, h, tk.AssetID, "original_key")
	if !strings.HasPrefix(originalKey, media.OriginalsPrefix) {
		t.Errorf("the original is stored under %q", originalKey)
	}
	for _, source := range final.Preview.Sources {
		if strings.Contains(source.URL, "signature") || strings.Contains(source.URL, originalKey) || strings.Contains(source.URL, "/private/") {
			t.Errorf("the public address of a rendition is %s", source.URL)
		}
		// Not the token of the original either, in any part of the address.
		if token := originalKey[strings.LastIndex(originalKey, "/")+1:]; strings.Contains(source.URL, token) {
			t.Errorf("the public address %s contains the token of the original", source.URL)
		}
		public := h.NewClient().GET(t, source.URL).RequireStatus(t, http.StatusOK)
		if !strings.Contains(public.Header.Get("Cache-Control"), "immutable") {
			t.Errorf("a published rendition is served with Cache-Control %q", public.Header.Get("Cache-Control"))
		}
	}
	if n := auditEntries(t, h, "media.published", tk.AssetID); n != 1 {
		t.Errorf("%d audit entries for the publication, want 1", n)
	}
	// Publishing again changes nothing.
	if again, err := media.New(h.Deps).PublishListing(context.Background(), listing.ID); err != nil || again != 0 {
		t.Errorf("a second PublishListing = %d, %v", again, err)
	}
	if after := derivatives(t, h, tk.AssetID); after[0].Key != list[0].Key {
		t.Error("a second publication rewrote the renditions")
	}
}

// A member of staff opens a private document through a short-lived link, and why they
// did so is on the record.
func TestStaffOpenADocumentWithAReason(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	document := upload(t, h.SignIn(t, seller), documentInput(listing, "ownership_document"), []byte("%PDF-1.4\n%%EOF\n"))
	h.RunJobs(t)

	path := "/v1/admin/media/" + document.String() + "/access"
	reviewer := h.SignIn(t, h.Staff(t, authz.RoleReviewer))
	reviewer.GET(t, path+"?reason="+strings.Repeat("a", 501)).RequireStatus(t, http.StatusBadRequest)
	if n := auditEntries(t, h, "document.accessed", document); n != 0 {
		t.Errorf("%d audit entries for a refused request, want 0", n)
	}
	var access struct {
		URL string `json:"url"`
	}
	reviewer.GET(t, path+"?reason=Comparing+the+chassis+number.").RequireStatus(t, http.StatusOK).Decode(t, &access)
	if !strings.Contains(access.URL, "signature=") {
		t.Errorf("the link to a private document is not signed: %s", access.URL)
	}
	var reason string
	if err := h.Pool.QueryRow(context.Background(),
		`SELECT reason FROM audit_log WHERE action = 'document.accessed' AND target_id = $1`, document.String()).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if reason != "Comparing the chassis number." {
		t.Errorf("the audit log says %q", reason)
	}
	// Finance works with money, not with a seller's papers.
	h.SignIn(t, h.Staff(t, authz.RoleFinance)).GET(t, path).RequireStatus(t, http.StatusForbidden)
}
