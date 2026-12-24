package media_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/fahad90f/bettingcar/internal/media"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The images of the demo go through the whole pipeline in one call: published at
// once for an approved listing, or left waiting for their review.
func TestTrustedImages(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	module := media.New(h.Deps)
	seller := h.VerifiedSeller(t)
	image := media.TrustedImage{Category: "exterior", Slot: "left_side", AltText: "Illustration", IsIllustrative: true,
		CreditAuthor: "Somebody", CreditLicense: "Made for this test"}

	image.ListingID = h.Listing(t, seller, testkit.ListingOptions{}).ID
	id, err := module.ImportTrusted(t.Context(), bytes.NewReader(photoJPEG(t)), image)
	if err != nil {
		t.Fatal(err)
	}
	if got := column[string](t, h, id, "status"); got != media.StatusPublished || len(derivatives(t, h, id)) == 0 {
		t.Errorf("the image of an approved listing is %s with %d renditions", got, len(derivatives(t, h, id)))
	}
	published := len(objects(t, h, storage.Public))

	image.ListingID = h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingSubmitted}).ID
	image.AwaitReview = true
	if id, err = module.ImportTrusted(t.Context(), bytes.NewReader(photoJPEG(t)), image); err != nil {
		t.Fatal(err)
	}
	if status, redaction := column[string](t, h, id, "status"), column[string](t, h, id, "redaction_status"); status != media.StatusReady || redaction != media.RedactionNotReviewed {
		t.Errorf("the image that waits for its review is %s, redaction %s", status, redaction)
	}
	if !column[bool](t, h, id, "metadata_stripped") || !column[bool](t, h, id, "is_illustrative") {
		t.Error("the image that waits was not processed, or not marked as an illustration")
	}
	if now := len(objects(t, h, storage.Public)); now != published {
		t.Errorf("an image that waits for its review put %d files into public storage", now-published)
	}
	image.Redaction = []media.Box{{X: 0.1, Y: 0.1, W: 0.2, H: 0.2}}
	if _, err := module.ImportTrusted(t.Context(), bytes.NewReader(photoJPEG(t)), image); err == nil {
		t.Error("an image was accepted that is both reviewed and waiting for its review")
	}
}

func TestTrustedDocuments(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	module := media.New(h.Deps)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingSubmitted})
	page := pdfDocument("a demo document")

	for name, document := range map[string]media.TrustedDocument{
		"an account's own": {Purpose: media.PurposeIdentityDocument, OwnerID: seller.ID, Filename: "identity.pdf"},
		"of a listing":     {Purpose: media.PurposeOwnershipDocument, OwnerID: seller.ID, ListingID: &listing.ID},
	} {
		id, err := module.ImportTrustedDocument(t.Context(), bytes.NewReader(page), document)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if status, visibility := column[string](t, h, id, "status"), column[string](t, h, id, "visibility"); status != media.StatusReady || visibility != "private" {
			t.Errorf("%s: %s and %s", name, status, visibility)
		}
	}
	before := len(objects(t, h, storage.Private))
	for name, refused := range map[string]struct {
		document media.TrustedDocument
		content  []byte
	}{
		"a public purpose":           {media.TrustedDocument{Purpose: media.PurposeListingPhoto, OwnerID: seller.ID, ListingID: &listing.ID}, photoJPEG(t)},
		"no such purpose":            {media.TrustedDocument{Purpose: "holiday_photo", OwnerID: seller.ID}, page},
		"a listing it does not take": {media.TrustedDocument{Purpose: media.PurposeIdentityDocument, OwnerID: seller.ID, ListingID: &listing.ID}, page},
		"no listing":                 {media.TrustedDocument{Purpose: media.PurposeOwnershipDocument, OwnerID: seller.ID}, page},
		"not a document":             {media.TrustedDocument{Purpose: media.PurposeIdentityDocument, OwnerID: seller.ID}, []byte("plain text")},
	} {
		if _, err := module.ImportTrustedDocument(t.Context(), bytes.NewReader(refused.content), refused.document); err == nil {
			t.Errorf("%s: the document was accepted", name)
		}
	}
	if after := len(objects(t, h, storage.Private)); after != before {
		t.Errorf("the refused documents left %d files behind", after-before)
	}
}

func TestTrustedImportsNeedDemoMode(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithConfig(func(cfg *config.Config) { cfg.DemoMode = false }))
	module := media.New(h.Deps)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{})
	if _, err := module.ImportTrusted(t.Context(), bytes.NewReader(photoJPEG(t)), media.TrustedImage{ListingID: listing.ID, Category: "exterior"}); !errors.Is(err, media.ErrDemoOnly) {
		t.Errorf("an image: %v", err)
	}
	document := media.TrustedDocument{Purpose: media.PurposeIdentityDocument, OwnerID: seller.ID}
	if _, err := module.ImportTrustedDocument(t.Context(), bytes.NewReader(pdfDocument("x")), document); !errors.Is(err, media.ErrDemoOnly) {
		t.Errorf("a document: %v", err)
	}
	requireEmpty(t, h)
}
