package vehicles

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
	"github.com/fahad90f/bettingcar/internal/vehicles/store"
)

// A listing's photographs and documents are rows of media_assets, which the media
// domain owns. This domain reads them, because a listing's completeness, its review
// and its read models are made of them. Two moments in a listing's own life also
// change them, inside the listing's transaction: deleting a draft has to release
// its uploads before the row can go, and a relisting starts from copies of the old
// listing's uploads. ListingMedia is that seam.

// ListingMedia is what a listing's life asks of the media domain. The media
// domain may supply its own implementation with Module.SetListingMedia; until it
// does, the SQL implementation in this package is used.
type ListingMedia interface {
	// WithdrawForDeletedDraft releases every upload of a draft that is about to be
	// deleted: the rows are kept, marked removed and detached from the listing.
	WithdrawForDeletedDraft(ctx context.Context, tx pgx.Tx, listingID uuid.UUID, reason string) error
	// CopyForRelisting copies the usable uploads of an ended listing to its new
	// draft and returns the new id of every upload copied. The copies are
	// processed but not reviewed: nothing is public for the new listing until
	// staff have looked at it again.
	CopyForRelisting(ctx context.Context, tx pgx.Tx, fromListingID, toListingID uuid.UUID) (map[uuid.UUID]uuid.UUID, error)
}

// SetListingMedia replaces the built-in implementation of the media seam. Call it
// before the application serves requests.
func (m *Module) SetListingMedia(media ListingMedia) {
	if media != nil {
		m.media = media
	}
}

// sqlListingMedia implements ListingMedia with this package's own queries.
//
// A copy made for a relisting shares the stored original and renditions of the
// upload it was copied from. Storage keys must therefore be released only when no
// media_assets row refers to them any more.
type sqlListingMedia struct{}

func (sqlListingMedia) WithdrawForDeletedDraft(ctx context.Context, tx pgx.Tx, listingID uuid.UUID, reason string) error {
	if err := store.New(tx).DetachListingAssets(ctx, store.DetachListingAssetsParams{Reason: reason, ListingID: listingID}); err != nil {
		return fmt.Errorf("vehicles: withdrawing the uploads of listing %s: %w", listingID, err)
	}
	return nil
}

func (sqlListingMedia) CopyForRelisting(ctx context.Context, tx pgx.Tx, fromListingID, toListingID uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	queries := store.New(tx)
	sources, err := queries.ListCopyableAssets(ctx, fromListingID)
	if err != nil {
		return nil, fmt.Errorf("vehicles: reading the uploads of listing %s: %w", fromListingID, err)
	}
	copies := make(map[uuid.UUID]uuid.UUID, len(sources))
	for _, source := range sources {
		copied, err := queries.CopyAssetToListing(ctx, store.CopyAssetToListingParams{ToListingID: toListingID, AssetID: source})
		if err != nil {
			return nil, fmt.Errorf("vehicles: copying upload %s to listing %s: %w", source, toListingID, err)
		}
		copies[source] = copied
	}
	return copies, nil
}

// Values of media_assets columns this domain reasons about.
const (
	purposeListingPhoto      = "listing_photo"
	purposeOwnershipDocument = "ownership_document"
	purposeAuthorityDocument = "authority_document"
	purposeIdentityDocument  = "identity_document"
	purposeInspectionReport  = "inspection_report"
	purposeServiceEvidence   = "service_evidence"

	visibilityPublic = "public_after_review"

	assetPendingUpload = "pending_upload"
	assetQuarantined   = "quarantined"
	assetProcessing    = "processing"
	assetReady         = "ready"
	assetPublished     = "published"
	assetRejected      = "rejected"
	assetRemoved       = "removed"

	scanClean        = "clean"
	scanSkippedLocal = "skipped_local"

	redactionNotReviewed = "not_reviewed"
	redactionRequired    = "required"
)

// previewTTL is how long the address of an unpublished rendition works. It is a
// bearer link to a photograph that may still show a number plate, so it is short;
// the read models are fetched again when one has expired.
const previewTTL = 15 * time.Minute

// assetUsable reports whether an upload has been processed and may be relied on:
// it is ready or published, and its scan found nothing.
func assetUsable(a store.MediaAsset) bool {
	return (a.Status == assetReady || a.Status == assetPublished) && scanPassed(a.ScanStatus)
}

func scanPassed(status string) bool {
	return status == scanClean || status == scanSkippedLocal
}

// assetInFlight reports whether an upload has arrived and is still being checked
// or processed.
func assetInFlight(a store.MediaAsset) bool {
	return a.Status == assetQuarantined || a.Status == assetProcessing
}

// assetGone reports whether an upload no longer counts for anything.
func assetGone(a store.MediaAsset) bool {
	return a.Status == assetRemoved || a.Status == assetRejected
}

var (
	slotCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	uploadTypes     = []string{"image/jpeg", "image/png", "image/webp", "application/pdf"}
	mediaCategories = []string{"exterior", "interior", "mechanical", "documents", "faults"}
)

// ownerAsset is the contract's MediaAsset: an upload as its owner sees it. It has
// no field for the storage key of the original.
type ownerAsset struct {
	ID               uuid.UUID           `json:"id"`
	Purpose          string              `json:"purpose"`
	Visibility       string              `json:"visibility"`
	ListingID        *uuid.UUID          `json:"listing_id"`
	SettlementID     *uuid.UUID          `json:"settlement_id"`
	Category         *string             `json:"category"`
	Slot             *string             `json:"slot"`
	Status           string              `json:"status"`
	RejectReason     *string             `json:"reject_reason"`
	RemovedReason    *string             `json:"removed_reason"`
	ScanStatus       string              `json:"scan_status"`
	RedactionStatus  string              `json:"redaction_status"`
	OriginalFilename *string             `json:"original_filename"`
	ContentType      *string             `json:"content_type"`
	ByteSize         *int64              `json:"byte_size"`
	Width            *int32              `json:"width"`
	Height           *int32              `json:"height"`
	AltText          *string             `json:"alt_text"`
	Caption          *string             `json:"caption"`
	SortOrder        int32               `json:"sort_order"`
	Preview          *lotview.MediaImage `json:"preview"`
	Editable         bool                `json:"editable"`
	CreatedAt        time.Time           `json:"created_at"`
	UpdatedAt        time.Time           `json:"updated_at"`
	PublishedAt      *time.Time          `json:"published_at"`
}

// adminUserRef and adminStaffRef name an account in a staff view.
type adminUserRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
}

type adminStaffRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
}

type redactionBox struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// adminAsset is the contract's AdminMediaAsset.
type adminAsset struct {
	ID                  uuid.UUID           `json:"id"`
	Owner               adminUserRef        `json:"owner"`
	ListingID           *uuid.UUID          `json:"listing_id"`
	SettlementID        *uuid.UUID          `json:"settlement_id"`
	Purpose             string              `json:"purpose"`
	Visibility          string              `json:"visibility"`
	Category            *string             `json:"category"`
	Slot                *string             `json:"slot"`
	Status              string              `json:"status"`
	RejectReason        *string             `json:"reject_reason"`
	RemovedReason       *string             `json:"removed_reason"`
	OriginalFilename    *string             `json:"original_filename"`
	DeclaredContentType *string             `json:"declared_content_type"`
	ContentType         *string             `json:"content_type"`
	ByteSize            *int64              `json:"byte_size"`
	Width               *int32              `json:"width"`
	Height              *int32              `json:"height"`
	ScanStatus          string              `json:"scan_status"`
	ScanEngine          *string             `json:"scan_engine"`
	ScannedAt           *time.Time          `json:"scanned_at"`
	MetadataStripped    bool                `json:"metadata_stripped"`
	RedactionStatus     string              `json:"redaction_status"`
	RedactionBoxes      []redactionBox      `json:"redaction_boxes"`
	RedactionReviewedBy *adminStaffRef      `json:"redaction_reviewed_by"`
	RedactionReviewedAt *time.Time          `json:"redaction_reviewed_at"`
	Preview             *lotview.MediaImage `json:"preview"`
	AltText             *string             `json:"alt_text"`
	Caption             *string             `json:"caption"`
	SortOrder           int32               `json:"sort_order"`
	IsIllustrative      bool                `json:"is_illustrative"`
	OriginalAvailable   bool                `json:"original_available"`
	PurgedAt            *time.Time          `json:"purged_at"`
	PublishedAt         *time.Time          `json:"published_at"`
	CreatedAt           time.Time           `json:"created_at"`
	UpdatedAt           time.Time           `json:"updated_at"`
}

// ownerAssetOf builds the owner's view of an upload. frozen says whether the
// listing's auction is published, after which nothing about its media changes.
func (m *Module) ownerAssetOf(ctx context.Context, a store.MediaAsset, frozen bool) ownerAsset {
	return ownerAsset{
		ID:               a.ID,
		Purpose:          a.Purpose,
		Visibility:       a.Visibility,
		ListingID:        a.ListingID,
		SettlementID:     a.SettlementID,
		Category:         knownCategory(a.Category),
		Slot:             knownSlotCode(a.Slot),
		Status:           a.Status,
		RejectReason:     a.RejectReason,
		RemovedReason:    a.RemovedReason,
		ScanStatus:       a.ScanStatus,
		RedactionStatus:  a.RedactionStatus,
		OriginalFilename: a.OriginalFilename,
		ContentType:      uploadType(a.DetectedContentType),
		ByteSize:         a.ByteSize,
		Width:            positive(a.Width),
		Height:           positive(a.Height),
		AltText:          a.AltText,
		Caption:          a.Caption,
		SortOrder:        max(a.SortOrder, 0),
		Preview:          m.previewOf(ctx, a),
		Editable:         !frozen && a.Status != assetRemoved,
		CreatedAt:        a.CreatedAt,
		UpdatedAt:        a.UpdatedAt,
		PublishedAt:      a.PublishedAt,
	}
}

// adminAssetOf builds the staff view of an upload.
func (m *Module) adminAssetOf(ctx context.Context, row store.ListListingAssetsRow) adminAsset {
	a := row.MediaAsset
	asset := adminAsset{
		ID:                  a.ID,
		Owner:               adminUserRef{ID: a.OwnerUserID, DisplayName: row.OwnerDisplayName, Email: row.OwnerEmail},
		ListingID:           a.ListingID,
		SettlementID:        a.SettlementID,
		Purpose:             a.Purpose,
		Visibility:          a.Visibility,
		Category:            knownCategory(a.Category),
		Slot:                knownSlotCode(a.Slot),
		Status:              a.Status,
		RejectReason:        a.RejectReason,
		RemovedReason:       a.RemovedReason,
		OriginalFilename:    a.OriginalFilename,
		DeclaredContentType: a.DeclaredContentType,
		ContentType:         a.DetectedContentType,
		ByteSize:            a.ByteSize,
		Width:               positive(a.Width),
		Height:              positive(a.Height),
		ScanStatus:          a.ScanStatus,
		ScanEngine:          a.ScanEngine,
		ScannedAt:           a.ScannedAt,
		MetadataStripped:    a.MetadataStripped,
		RedactionStatus:     a.RedactionStatus,
		RedactionBoxes:      redactionBoxes(a.RedactionBoxes),
		RedactionReviewedAt: a.RedactionReviewedAt,
		Preview:             m.previewOf(ctx, a),
		AltText:             a.AltText,
		Caption:             a.Caption,
		SortOrder:           a.SortOrder,
		IsIllustrative:      a.IsIllustrative,
		OriginalAvailable:   a.OriginalKey != nil && *a.OriginalKey != "" && a.PurgedAt == nil,
		PurgedAt:            a.PurgedAt,
		PublishedAt:         a.PublishedAt,
		CreatedAt:           a.CreatedAt,
		UpdatedAt:           a.UpdatedAt,
	}
	if a.RedactionReviewedBy != nil && row.ReviewerDisplayName != nil {
		asset.RedactionReviewedBy = &adminStaffRef{ID: *a.RedactionReviewedBy, DisplayName: *row.ReviewerDisplayName}
	}
	return asset
}

// previewOf returns the renditions of a processed photograph or public document,
// or nil for anything else. A private document never has one: its original is
// opened through the media domain, one audited request at a time.
//
// A published image is built by lotview, like everywhere else. One that is
// processed but not published yet is a private shape: its renditions are addressed
// by short-lived signed links to the private bucket, for the owner and for staff
// only, and it is never part of anything public.
func (m *Module) previewOf(ctx context.Context, a store.MediaAsset) *lotview.MediaImage {
	if a.Visibility != visibilityPublic {
		return nil
	}
	category := knownCategory(a.Category)
	if category == nil {
		return nil
	}
	switch a.Status {
	case assetPublished:
		image, ok := m.lots.ImageFromAsset(lotview.Asset{
			ID: a.ID, Status: a.Status, Visibility: a.Visibility, Category: a.Category, Slot: a.Slot,
			Derivatives: a.Derivatives, PlaceholderColor: a.PlaceholderColor, AltText: a.AltText,
			Caption: a.Caption, IsIllustrative: a.IsIllustrative,
			CreditAuthor: a.CreditAuthor, CreditLicense: a.CreditLicense, CreditSourceURL: a.CreditSourceURL,
		})
		if ok {
			return &image
		}
	case assetReady:
		sources := m.signedSources(ctx, a.Derivatives)
		if len(sources) == 0 {
			return nil
		}
		widest := sources[len(sources)-1]
		image := lotview.MediaImage{
			ID:             a.ID,
			Alt:            m.altOf(a),
			Caption:        trimmed(a.Caption),
			Category:       *category,
			Slot:           knownSlotCode(a.Slot),
			Width:          widest.Width,
			Height:         widest.Height,
			IsIllustrative: a.IsIllustrative,
			Credit:         lotview.CreditFrom(a.CreditAuthor, a.CreditLicense, a.CreditSourceURL),
			Sources:        sources,
		}
		if color := trimmed(a.PlaceholderColor); color != nil && placeholderPattern.MatchString(*color) {
			image.PlaceholderColor = color
		}
		return &image
	}
	return nil
}

var placeholderPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// altOf is the text alternative of an unpublished preview: the uploader's text,
// else the label of the guided slot, else the file's own name, which its owner and
// staff may see.
func (m *Module) altOf(a store.MediaAsset) string {
	if alt := trimmed(a.AltText); alt != nil {
		return *alt
	}
	if slot := knownSlotCode(a.Slot); slot != nil {
		if definition, ok := m.deps.Market.PhotoSlot(*slot); ok && definition.Label != "" {
			return definition.Label
		}
	}
	if name := trimmed(a.OriginalFilename); name != nil {
		return *name
	}
	return "Photograph"
}

// rendition is one entry of media_assets.derivatives.
type rendition struct {
	Width  int    `json:"w"`
	Height int    `json:"h"`
	Key    string `json:"key"`
	Format string `json:"format"`
}

// signedSources addresses the renditions of an unpublished image through signed
// links: one format, ascending by width, as the contract's MediaImage requires.
// The column lists them widest first; the format of the widest is the one served.
func (m *Module) signedSources(ctx context.Context, derivatives []byte) []lotview.MediaSource {
	var entries []json.RawMessage
	if err := json.Unmarshal(derivatives, &entries); err != nil {
		return nil
	}
	var renditions []rendition
	for _, entry := range entries {
		var d rendition
		if err := json.Unmarshal(entry, &d); err != nil || d.Width < 1 || d.Height < 1 || storage.ValidateKey(d.Key) != nil {
			continue
		}
		renditions = append(renditions, d)
	}
	if len(renditions) == 0 {
		return nil
	}
	slices.SortStableFunc(renditions, func(a, b rendition) int { return cmp.Compare(a.Width, b.Width) })
	widest := renditions[len(renditions)-1].Width
	format := renditions[slices.IndexFunc(renditions, func(d rendition) bool { return d.Width == widest })].Format

	sources := make([]lotview.MediaSource, 0, len(renditions))
	for _, d := range renditions {
		if d.Format != format {
			continue
		}
		if n := len(sources); n > 0 && sources[n-1].Width == d.Width {
			continue
		}
		address, err := m.deps.Blob.SignedURL(ctx, d.Key, previewTTL, storage.SignOptions{
			ContentType: imageType(d.Format), Inline: true,
		})
		if err != nil || address == "" {
			continue
		}
		sources = append(sources, lotview.MediaSource{URL: address, Width: d.Width, Height: d.Height})
	}
	return sources
}

// imageType maps a rendition's format to the media type it is served as. An
// unknown format is served as a download, never guessed.
func imageType(format string) string {
	switch strings.ToLower(format) {
	case "jpeg", "jpg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	case "avif":
		return "image/avif"
	}
	return ""
}

func redactionBoxes(raw []byte) []redactionBox {
	boxes := []redactionBox{}
	var stored []redactionBox
	if err := json.Unmarshal(raw, &stored); err != nil {
		return boxes
	}
	for _, box := range stored {
		// Only what the contract can express: a rectangle inside the picture.
		if box.X < 0 || box.X > 1 || box.Y < 0 || box.Y > 1 || box.W <= 0 || box.W > 1 || box.H <= 0 || box.H > 1 {
			continue
		}
		boxes = append(boxes, box)
	}
	return boxes
}

func knownCategory(category *string) *string {
	if category != nil && slices.Contains(mediaCategories, *category) {
		return category
	}
	return nil
}

func knownSlotCode(slot *string) *string {
	if slot != nil && slotCodePattern.MatchString(*slot) {
		return slot
	}
	return nil
}

func uploadType(detected *string) *string {
	if detected != nil && slices.Contains(uploadTypes, *detected) {
		return detected
	}
	return nil
}

func positive(n *int32) *int32 {
	if n != nil && *n > 0 {
		return n
	}
	return nil
}

// trimmed returns the text of an optional column without surrounding space, or
// nil when it holds nothing.
func trimmed(value *string) *string {
	if value == nil {
		return nil
	}
	text := strings.TrimSpace(*value)
	if text == "" {
		return nil
	}
	return &text
}
