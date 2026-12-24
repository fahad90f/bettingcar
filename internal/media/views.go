package media

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/media/store"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
)

// Asset is the contract's MediaAsset: an upload as its owner sees it. It has no
// field for a storage key, a hash or anything read from the file's metadata.
type Asset struct {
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
	RedactionBoxes   []Box               `json:"redaction_boxes"`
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

// UserRef is the contract's AdminUserRef. It appears in staff responses only.
type UserRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
}

// StaffRef is the contract's AdminStaffRef.
type StaffRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
}

// AdminAsset is the contract's AdminMediaAsset: an upload and where it stands, as
// staff see it. Like Asset it names no storage key.
type AdminAsset struct {
	ID                  uuid.UUID           `json:"id"`
	Owner               UserRef             `json:"owner"`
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
	RedactionBoxes      []Box               `json:"redaction_boxes"`
	RedactionReviewedBy *StaffRef           `json:"redaction_reviewed_by"`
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

// UploadTicket is the contract's schema of the same name.
type UploadTicket struct {
	AssetID              uuid.UUID `json:"asset_id"`
	UploadPath           string    `json:"upload_path"`
	Method               string    `json:"method"`
	MaxBytes             int64     `json:"max_bytes"`
	AcceptedContentTypes []string  `json:"accepted_content_types"`
	ExpiresAt            time.Time `json:"expires_at"`
}

// Access is the contract's MediaAccess: a signed, short-lived address for one
// private file.
type Access struct {
	URL         string    `json:"url"`
	ExpiresAt   time.Time `json:"expires_at"`
	ContentType string    `json:"content_type"`
	Filename    *string   `json:"filename"`
}

// AdminAccess is the contract's AdminMediaAccess.
type AdminAccess struct {
	AssetID     uuid.UUID `json:"asset_id"`
	URL         string    `json:"url"`
	ExpiresAt   time.Time `json:"expires_at"`
	ContentType string    `json:"content_type"`
	ByteSize    int64     `json:"byte_size"`
	Filename    *string   `json:"filename"`
}

var slotPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// OwnerViews returns the contract's MediaAsset for each of ids that exists, in the
// order of ids. It is for the read models of other domains: the media of a
// seller's listing, the evidence of a settlement.
//
// It does no authorisation. The caller must have established, in its own query,
// that its user may see every one of these assets: an unpublished photograph
// comes with signed addresses of its renditions.
func (m *Module) OwnerViews(ctx context.Context, q pg.DBTX, ids []uuid.UUID) ([]Asset, error) {
	rows, err := store.New(q).ListAssetsByID(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("media: reading assets: %w", err)
	}
	byID := make(map[uuid.UUID]store.ListAssetsByIDRow, len(rows))
	for _, row := range rows {
		byID[row.MediaAsset.ID] = row
	}
	views := make([]Asset, 0, len(rows))
	for _, id := range ids {
		if row, ok := byID[id]; ok {
			views = append(views, m.ownerView(ctx, row.MediaAsset, row.ListingFrozenAt))
			delete(byID, id) // an id given twice is answered once
		}
	}
	return views, nil
}

// StaffViews returns the contract's AdminMediaAsset for each of ids that exists,
// in the order of ids, for the staff read models of other domains. Like
// OwnerViews it does no authorisation: the caller has checked the permission.
func (m *Module) StaffViews(ctx context.Context, q pg.DBTX, ids []uuid.UUID) ([]AdminAsset, error) {
	rows, err := store.New(q).ListAssetsForStaffByID(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("media: reading assets: %w", err)
	}
	byID := make(map[uuid.UUID]store.ListAssetsForStaffByIDRow, len(rows))
	for _, row := range rows {
		byID[row.MediaAsset.ID] = row
	}
	views := make([]AdminAsset, 0, len(rows))
	for _, id := range ids {
		if row, ok := byID[id]; ok {
			views = append(views, m.staffView(ctx, store.GetAssetForStaffRow(row)))
			delete(byID, id)
		}
	}
	return views, nil
}

// ownerView builds the owner's view of a row.
func (m *Module) ownerView(ctx context.Context, a store.MediaAsset, listingFrozenAt *time.Time) Asset {
	view := Asset{
		ID:               a.ID,
		Purpose:          a.Purpose,
		Visibility:       a.Visibility,
		ListingID:        a.ListingID,
		SettlementID:     a.SettlementID,
		Category:         knownCategory(a.Category),
		Slot:             validSlot(a.Slot),
		Status:           a.Status,
		RemovedReason:    a.RemovedReason,
		ScanStatus:       a.ScanStatus,
		RedactionStatus:  a.RedactionStatus,
		RedactionBoxes:   decodeBoxes(a.RedactionBoxes),
		OriginalFilename: a.OriginalFilename,
		ContentType:      acceptedType(a.DetectedContentType),
		ByteSize:         a.ByteSize,
		AltText:          a.AltText,
		Caption:          a.Caption,
		SortOrder:        max(a.SortOrder, 0),
		Preview:          m.preview(ctx, a, true),
		Editable:         a.Status != StatusRemoved && listingFrozenAt == nil,
		CreatedAt:        a.CreatedAt,
		UpdatedAt:        a.UpdatedAt,
		PublishedAt:      a.PublishedAt,
	}
	if a.Status == StatusRejected {
		view.RejectReason = a.RejectReason
	}
	// What the header claimed is kept from the moment the file arrives; the
	// owner is shown dimensions once the file has been through its checks.
	if a.Status != StatusPendingUpload && a.Status != StatusQuarantined {
		view.Width, view.Height = positive(a.Width), positive(a.Height)
	}
	return view
}

// staffView builds the staff view of a row.
func (m *Module) staffView(ctx context.Context, row store.GetAssetForStaffRow) AdminAsset {
	a := row.MediaAsset
	view := AdminAsset{
		ID:                  a.ID,
		Owner:               UserRef{ID: a.OwnerUserID, DisplayName: row.OwnerDisplayName, Email: row.OwnerEmail},
		ListingID:           a.ListingID,
		SettlementID:        a.SettlementID,
		Purpose:             a.Purpose,
		Visibility:          a.Visibility,
		Category:            knownCategory(a.Category),
		Slot:                validSlot(a.Slot),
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
		RedactionBoxes:      decodeBoxes(a.RedactionBoxes),
		RedactionReviewedAt: a.RedactionReviewedAt,
		Preview:             m.preview(ctx, a, false),
		AltText:             a.AltText,
		Caption:             a.Caption,
		SortOrder:           a.SortOrder,
		IsIllustrative:      a.IsIllustrative,
		OriginalAvailable:   a.OriginalKey != nil && a.PurgedAt == nil,
		PurgedAt:            a.PurgedAt,
		PublishedAt:         a.PublishedAt,
		CreatedAt:           a.CreatedAt,
		UpdatedAt:           a.UpdatedAt,
	}
	if a.RedactionReviewedBy != nil && row.ReviewerDisplayName != nil {
		view.RedactionReviewedBy = &StaffRef{ID: *a.RedactionReviewedBy, DisplayName: *row.ReviewerDisplayName}
	}
	return view
}

// preview builds the renditions of a processed photograph or public document, or
// nil when there are none to show: a private asset, one still being processed,
// one that was refused or withdrawn.
//
// A published image is built by lotview, the one place public lot data comes
// from, and its addresses are those of the public bucket. Until then the
// renditions exist in private storage only, and each address is a link signed
// for a few minutes: bearer access for the person this response goes to.
func (m *Module) preview(ctx context.Context, a store.MediaAsset, forOwner bool) *lotview.MediaImage {
	if a.Visibility != visibilityPublic || knownCategory(a.Category) == nil {
		return nil
	}
	if a.Status == StatusPublished {
		image, ok := m.lots.ImageFromAsset(lotview.Asset{
			ID:               a.ID,
			Status:           a.Status,
			Visibility:       a.Visibility,
			Category:         a.Category,
			Slot:             a.Slot,
			Derivatives:      a.Derivatives,
			PlaceholderColor: a.PlaceholderColor,
			AltText:          a.AltText,
			Caption:          a.Caption,
			IsIllustrative:   a.IsIllustrative,
			CreditAuthor:     a.CreditAuthor,
			CreditLicense:    a.CreditLicense,
			CreditSourceURL:  a.CreditSourceURL,
		})
		if !ok {
			return nil
		}
		return &image
	}
	if a.Status != StatusReady || !a.MetadataStripped || a.Width == nil || a.Height == nil {
		return nil
	}
	sources := m.PrivateSources(ctx, a.ID, int(*a.Width), int(*a.Height), accessTTL)
	if len(sources) == 0 {
		return nil
	}
	widest := sources[len(sources)-1]
	image := &lotview.MediaImage{
		ID:             a.ID,
		Alt:            m.previewAlt(a, forOwner),
		Caption:        trimmed(a.Caption),
		Category:       *a.Category,
		Slot:           validSlot(a.Slot),
		Width:          widest.Width,
		Height:         widest.Height,
		IsIllustrative: a.IsIllustrative,
		Credit:         lotview.CreditFrom(a.CreditAuthor, a.CreditLicense, a.CreditSourceURL),
		Sources:        sources,
	}
	if a.PlaceholderColor != nil && colourPattern.MatchString(*a.PlaceholderColor) {
		image.PlaceholderColor = a.PlaceholderColor
	}
	return image
}

// PrivateSources addresses the renditions of a processed image that is not
// published, narrowest first, by signed links that work for ttl. Their names follow
// from the asset and the size of its upright picture; the derivatives column names
// public renditions only. It returns nil when they cannot be addressed: the asset is
// still worth showing without its picture.
//
// It does no authorisation. These are the pictures as uploaded, before anything is
// hidden in them, so only their owner and the staff who review them may be answered
// with these links.
func (m *Module) PrivateSources(ctx context.Context, asset uuid.UUID, width, height int, ttl time.Duration) []lotview.MediaSource {
	plan := planRenditions(width, height)
	sources := make([]lotview.MediaSource, 0, len(plan))
	for _, rendition := range plan {
		link, err := m.signObject(ctx, renditionKey(asset, rendition.width), ttl, storage.SignOptions{ContentType: TypeJPEG, Inline: true})
		if err != nil {
			m.deps.Logger.Error("media: signing a rendition link failed", "asset_id", asset.String(), "error", err.Error())
			return nil
		}
		sources = append(sources, lotview.MediaSource{URL: link, Width: rendition.width, Height: rendition.height})
	}
	return sources
}

var colourPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// previewAlt is the text alternative of an unpublished preview: the uploader's
// text, else the name of the guided slot, else, for the owner alone, the name the
// file was uploaded under. The file name is the uploader's own and may hold a
// name or a number plate, so it is shown to nobody else and never published.
func (m *Module) previewAlt(a store.MediaAsset, forOwner bool) string {
	if alt := trimmed(a.AltText); alt != nil {
		return *alt
	}
	if a.Slot != nil {
		if slot, ok := m.deps.Market.PhotoSlot(*a.Slot); ok && slot.Label != "" {
			return slot.Label
		}
	}
	if name := trimmed(a.OriginalFilename); forOwner && name != nil {
		return *name
	}
	return "Photograph awaiting review"
}

// derivative is one entry of media_assets.derivatives, in the form
// docs/ARCHITECTURE.md fixes (section 10, "Media renditions").
type derivative struct {
	Width  int    `json:"w"`
	Height int    `json:"h"`
	Key    string `json:"key"`
	Bytes  int64  `json:"bytes"`
	Format string `json:"format"`
}

// decodeDerivatives reads the derivatives column. A value it cannot read names
// no renditions.
func decodeDerivatives(raw []byte) []derivative {
	var list []derivative
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil
	}
	return list
}

// decodeBoxes reads the redaction_boxes column; never nil, so that it encodes as
// an array.
func decodeBoxes(raw []byte) []Box {
	boxes := []Box{}
	if err := json.Unmarshal(raw, &boxes); err != nil || boxes == nil {
		return []Box{}
	}
	return boxes
}

func knownCategory(category *string) *string {
	if category == nil || !slices.Contains(mediaCategories, *category) {
		return nil
	}
	return category
}

func validSlot(slot *string) *string {
	if slot == nil || !slotPattern.MatchString(*slot) {
		return nil
	}
	return slot
}

// acceptedType passes on a detected type the contract's enumeration has.
func acceptedType(contentType *string) *string {
	if contentType == nil || !slices.Contains(documentTypes, *contentType) {
		return nil
	}
	return contentType
}

func positive(n *int32) *int32 {
	if n == nil || *n < 1 {
		return nil
	}
	return n
}

// trimmed returns the text of an optional column, or nil when it holds none.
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
