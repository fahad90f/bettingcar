package media_test

import (
	"net/http"
	"testing"

	"github.com/fahad90f/bettingcar/internal/media"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The owner of a photograph marks what should be hidden; only a reviewer settles it.
func TestOwnerMarksRegionsToHide(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	owner := h.SignIn(t, seller)
	staff := h.SignIn(t, h.Staff(t, authz.RoleReviewer))
	photo := upload(t, owner, photoInput(listing), photoJPEG(t))
	document := upload(t, owner, documentInput(listing, "ownership_document"), pdfDocument("owner"))
	path := "/v1/media/" + photo.String()

	refused := func(r *testkit.Response, status int, code string) {
		t.Helper()
		if r.RequireStatus(t, status); r.Code() != code {
			t.Errorf("the refusal's code is %q, want %q", r.Code(), code)
		}
	}
	mark := func(boxes any) *testkit.Response {
		return owner.PATCH(t, path, map[string]any{"redaction_boxes": boxes})
	}
	marked := func(r *testkit.Response) (asset, []media.Box) {
		t.Helper()
		var a asset
		var regions struct {
			Boxes []media.Box `json:"redaction_boxes"`
		}
		r.RequireStatus(t, http.StatusOK)
		r.Decode(t, &a)
		r.Decode(t, &regions)
		return a, regions.Boxes
	}
	plate := media.Box{X: 0.4, Y: 0.6, W: 0.2, H: 0.1}

	refused(mark([]media.Box{plate}), http.StatusConflict, "media_not_ready")
	h.RunJobs(t)
	before := getAsset(t, owner, photo)

	// Marked: a reviewer has to look, and nothing about the picture has changed.
	a, boxes := marked(mark([]media.Box{plate}))
	if a.RedactionStatus != "required" || a.Status != "ready" || len(boxes) != 1 || boxes[0] != plate {
		t.Errorf("after marking a region the asset is %+v with %v", a, boxes)
	}
	if a.Preview == nil || len(a.Preview.Sources) != len(before.Preview.Sources) {
		t.Errorf("marking a region changed the preview: %+v", a.Preview)
	}
	if _, listed := marked(owner.GET(t, path)); len(listed) != 1 {
		t.Errorf("the region is not kept: %v", listed)
	}

	// Another property leaves the regions alone; an empty list takes them back.
	if a, boxes := marked(owner.PATCH(t, path, map[string]any{"caption": "By the gate"})); a.RedactionStatus != "required" || len(boxes) != 1 {
		t.Errorf("a new caption changed the regions: %+v with %v", a, boxes)
	}
	if a, boxes := marked(mark([]media.Box{})); a.RedactionStatus != "not_reviewed" || len(boxes) != 0 {
		t.Errorf("after clearing the regions the asset is %+v with %v", a, boxes)
	}

	// A reviewer's "nothing to hide" is open again once the owner marks something,
	// and is not touched by an owner who marks nothing.
	review(t, staff, photo, "not_required")
	if a, _ := marked(mark([]media.Box{})); a.RedactionStatus != "not_required" {
		t.Errorf("an empty list undid the review: %+v", a)
	}
	if a, _ := marked(mark([]media.Box{plate})); a.RedactionStatus != "required" {
		t.Errorf("a region marked after the review is not waiting for a reviewer: %+v", a)
	}

	refused(mark([]media.Box{{X: 0.9, Y: 0.1, W: 0.2, H: 0.1}}), http.StatusBadRequest, "validation_failed")
	refused(mark([]media.Box{{X: 0.1, Y: 0.1}}), http.StatusBadRequest, "validation_failed")
	refused(mark(nil), http.StatusBadRequest, "validation_failed")
	refused(owner.PATCH(t, "/v1/media/"+document.String(), map[string]any{"redaction_boxes": []media.Box{plate}}),
		http.StatusBadRequest, "validation_failed")

	// What staff have hidden stays hidden.
	review(t, staff, photo, "redacted", plate)
	h.RunJobs(t)
	refused(mark([]media.Box{}), http.StatusConflict, "redaction_reviewed")
}
