package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/media/store"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
)

// ErrDemoOnly is returned by ImportTrusted outside a demo environment.
var ErrDemoOnly = errors.New("media: trusted imports exist for demo data only (APP_ENV local or test with DEMO_MODE=true)")

// TrustedImage describes an image the demo seed supplies itself: a photograph
// from its own licensed or illustrative material, attached to a listing.
type TrustedImage struct {
	// ListingID is the listing the image belongs to. It must not be frozen yet:
	// import the images before the listing's auction is published.
	ListingID uuid.UUID
	// Category is the gallery category: exterior, interior, mechanical,
	// documents or faults.
	Category string
	// Slot is the guided photo slot the image fills, or "" for an extra image.
	Slot string
	// AltText and Caption are published with the image. Both are optional.
	AltText string
	Caption string
	// SortOrder places the image among the others of its category.
	SortOrder int
	// CreditAuthor, CreditLicense and CreditSourceURL are the attribution the
	// image's licence requires; all empty for an image that needs none.
	CreditAuthor    string
	CreditLicense   string
	CreditSourceURL string
	// IsIllustrative marks demo imagery, which stands in for a vehicle and is
	// labelled wherever it is shown. It is never evidence of a real car.
	IsIllustrative bool
	// Filename is kept for reference; optional.
	Filename string
	// Redaction lists regions to cover, as a reviewer would have drawn them. The
	// review is recorded as "redacted" with boxes and "not required" without.
	Redaction []Box
	// AwaitReview leaves the image where an upload is after processing: ready,
	// not reviewed for redaction and not published. It is for a listing that is
	// still a draft or under review, whose photographs are not public yet.
	AwaitReview bool
}

// TrustedDocument describes a private document the demo seed supplies itself: a
// page that says it is a demo document, standing where a real one would be.
type TrustedDocument struct {
	// Purpose is one of the private purposes of an upload.
	Purpose string
	// OwnerID is the account the document is recorded as uploaded by.
	OwnerID uuid.UUID
	// ListingID or SettlementID names what the document belongs to, as its
	// purpose requires; both are nil for an account's own document.
	ListingID    *uuid.UUID
	SettlementID *uuid.UUID
	// Filename is kept for reference; optional.
	Filename string
}

// ImportTrusted takes an image of the demo seed through the pipeline in one
// call: the arrival checks, the malware scan, re-encoding without metadata, the
// redaction boxes and publication. It runs the same code as an upload, a
// processing job and a publication job do, in that order, and returns the id of
// the published asset.
//
// Two things are taken on trust, which is why it refuses to run unless
// config.DemoEnabled() is true: that the image needs no redaction beyond the
// boxes given, and that it may be published although no listing review has
// approved it. The asset is recorded as uploaded by the listing's seller.
func (m *Module) ImportTrusted(ctx context.Context, image io.Reader, meta TrustedImage) (uuid.UUID, error) {
	if !m.deps.Config.DemoEnabled() {
		return uuid.Nil, ErrDemoOnly
	}
	rule := purposes[PurposeListingPhoto]
	if !slices.Contains(mediaCategories, meta.Category) {
		return uuid.Nil, fmt.Errorf("media: %q is not a gallery category", meta.Category)
	}
	if meta.Slot != "" {
		slot, known := m.deps.Market.PhotoSlot(meta.Slot)
		if !known || slot.Category != meta.Category {
			return uuid.Nil, fmt.Errorf("media: %q is not a guided photograph of the category %s", meta.Slot, meta.Category)
		}
	}
	if meta.SortOrder < 0 || meta.SortOrder > maxSortOrder {
		return uuid.Nil, fmt.Errorf("media: sort order %d is outside 0 to %d", meta.SortOrder, maxSortOrder)
	}
	if meta.AwaitReview && len(meta.Redaction) > 0 {
		return uuid.Nil, errors.New("media: an image that waits for its review has no redaction boxes yet")
	}
	for _, box := range meta.Redaction {
		if box.X < 0 || box.Y < 0 || box.W <= 0 || box.H <= 0 || box.X+box.W > 1+boxTolerance || box.Y+box.H > 1+boxTolerance {
			return uuid.Nil, fmt.Errorf("media: the redaction box %+v does not lie inside the picture", box)
		}
	}

	q := store.New(m.deps.Pool)
	listing, err := q.GetListingForUpload(ctx, store.GetListingForUploadParams{ID: meta.ListingID, Caller: uuid.Nil, AsReviewer: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, fmt.Errorf("media: listing %s does not exist", meta.ListingID)
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("media: reading listing %s: %w", meta.ListingID, err)
	}
	filename := sanitiseFilename(meta.Filename)
	reserved, err := q.InsertReservation(ctx, store.InsertReservationParams{
		Owner:            listing.SellerUserID,
		ListingID:        &meta.ListingID,
		Purpose:          PurposeListingPhoto,
		Visibility:       visibilityPublic,
		Category:         &meta.Category,
		Slot:             nonEmpty(meta.Slot),
		OriginalFilename: &filename,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("media: reserving an asset on listing %s: %w", meta.ListingID, err)
	}
	id := reserved.ID

	// Arrival: the same single pass an upload gets.
	file, err := m.receive(ctx, id, image, -1, rule, "")
	if err == nil {
		err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
			return markReceived(ctx, tx, id, listing.SellerUserID, file, "", withExtension(filename, file.contentType))
		})
		if err != nil {
			m.discard(ctx, storage.Private, file.key)
		}
	}
	if err != nil {
		// Nothing arrived, so nothing needs a record.
		_, _ = q.DeleteReservation(ctx, id)
		return uuid.Nil, fmt.Errorf("media: importing an image for listing %s: %w", meta.ListingID, err)
	}

	err = m.withAssetLock(ctx, id, func(ctx context.Context) error {
		row, err := m.loadForWork(ctx, id)
		if err != nil {
			return err
		}
		if err := m.scan(ctx, row.MediaAsset); err != nil {
			return err
		}
		if row, err = m.loadForWork(ctx, id); err != nil {
			return err
		}
		if row.MediaAsset.Status != StatusProcessing {
			return fmt.Errorf("media: the image was refused: %s", deref(row.MediaAsset.RejectReason))
		}

		// What a reviewer and the uploader would have added, before rendering,
		// so that the boxes are in the first renditions made.
		if err := m.recordTrusted(ctx, id, meta); err != nil {
			return err
		}
		if row, err = m.loadForWork(ctx, id); err != nil {
			return err
		}
		if err := m.finish(ctx, row.MediaAsset); err != nil {
			return err
		}
		if row, err = m.loadForWork(ctx, id); err != nil {
			return err
		}
		if meta.AwaitReview {
			if row.MediaAsset.Status != StatusReady {
				return fmt.Errorf("media: the image could not be processed (status %s: %s)",
					row.MediaAsset.Status, deref(row.MediaAsset.RejectReason))
			}
			return nil
		}
		published, err := m.publish(ctx, row, true)
		if err != nil {
			return err
		}
		if !published {
			return fmt.Errorf("media: the image could not be published (status %s: %s)",
				row.MediaAsset.Status, deref(row.MediaAsset.RejectReason))
		}
		return nil
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("media: importing an image for listing %s: %w", meta.ListingID, err)
	}
	return id, nil
}

// recordTrusted stores what a trusted import states about its image: the
// published texts, the attribution, the illustrative flag and the outcome of the
// redaction review it stands in for. No member of staff reviewed it, so no
// reviewer is recorded.
func (m *Module) recordTrusted(ctx context.Context, id uuid.UUID, meta TrustedImage) error {
	redaction, boxes := RedactionNotRequired, meta.Redaction
	if len(boxes) > 0 {
		redaction = RedactionRedacted
	} else {
		boxes = []Box{}
	}
	if meta.AwaitReview {
		redaction = RedactionNotReviewed
	}
	encoded, err := json.Marshal(boxes)
	if err != nil {
		return fmt.Errorf("media: encoding redaction boxes: %w", err)
	}
	return pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		err := q.SetTrustedDetails(ctx, store.SetTrustedDetailsParams{
			ID:              id,
			AltText:         nonEmpty(meta.AltText),
			Caption:         nonEmpty(meta.Caption),
			SortOrder:       int32(meta.SortOrder),
			IsIllustrative:  meta.IsIllustrative,
			CreditAuthor:    nonEmpty(meta.CreditAuthor),
			CreditLicense:   nonEmpty(meta.CreditLicense),
			CreditSourceURL: nonEmpty(meta.CreditSourceURL),
		})
		if err != nil {
			return fmt.Errorf("media: recording the details of a trusted image: %w", err)
		}
		err = q.SetRedaction(ctx, store.SetRedactionParams{
			ID: id, RedactionStatus: redaction, RedactionBoxes: encoded, Status: StatusProcessing,
		})
		if err != nil {
			return fmt.Errorf("media: recording the redaction of a trusted image: %w", err)
		}
		return nil
	})
}

// ImportTrustedDocument takes a private document of the demo seed through the
// pipeline in one call: the arrival checks and the malware scan, the same code an
// upload and its processing job run. It returns the id of the ready asset. Like
// ImportTrusted it refuses to run unless config.DemoEnabled() is true.
func (m *Module) ImportTrustedDocument(ctx context.Context, document io.Reader, meta TrustedDocument) (uuid.UUID, error) {
	if !m.deps.Config.DemoEnabled() {
		return uuid.Nil, ErrDemoOnly
	}
	rule, known := purposes[meta.Purpose]
	switch {
	case !known || rule.public:
		return uuid.Nil, fmt.Errorf("media: %q is not the purpose of a private document", meta.Purpose)
	case (rule.target == targetListing) != (meta.ListingID != nil),
		(rule.target == targetSettlement) != (meta.SettlementID != nil):
		return uuid.Nil, fmt.Errorf("media: a document of purpose %q is attached to something else than it was given", meta.Purpose)
	}

	q := store.New(m.deps.Pool)
	filename := sanitiseFilename(meta.Filename)
	reserved, err := q.InsertReservation(ctx, store.InsertReservationParams{
		Owner:            meta.OwnerID,
		ListingID:        meta.ListingID,
		SettlementID:     meta.SettlementID,
		Purpose:          meta.Purpose,
		Visibility:       visibilityPrivate,
		OriginalFilename: &filename,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("media: reserving a %s: %w", meta.Purpose, err)
	}
	id := reserved.ID
	file, err := m.receive(ctx, id, document, -1, rule, "")
	if err == nil {
		err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
			return markReceived(ctx, tx, id, meta.OwnerID, file, "", withExtension(filename, file.contentType))
		})
		if err != nil {
			m.discard(ctx, storage.Private, file.key)
		}
	}
	if err != nil {
		_, _ = q.DeleteReservation(ctx, id)
		return uuid.Nil, fmt.Errorf("media: importing a %s: %w", meta.Purpose, err)
	}
	if err := m.processAsset(ctx, id); err != nil {
		return uuid.Nil, fmt.Errorf("media: importing a %s: %w", meta.Purpose, err)
	}
	row, err := q.GetAsset(ctx, id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("media: reading asset %s: %w", id, err)
	}
	if row.MediaAsset.Status != StatusReady {
		return uuid.Nil, fmt.Errorf("media: the %s was refused (status %s: %s)",
			meta.Purpose, row.MediaAsset.Status, deref(row.MediaAsset.RejectReason))
	}
	return id, nil
}
