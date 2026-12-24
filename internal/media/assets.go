package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/media/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
)

const (
	maxTextRunes = 300
	maxSortOrder = 999
)

// getAsset returns one of the caller's uploads.
func (m *Module) getAsset(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	principal, ok := authn.PrincipalFrom(ctx)
	if !ok {
		return apperr.Unauthenticated()
	}
	id, err := httpx.PathUUID(r, "asset_id")
	if err != nil {
		return err
	}
	row, err := store.New(m.deps.Pool).GetAssetForCaller(ctx, store.GetAssetForCallerParams{ID: id, Caller: principal.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("upload")
	}
	if err != nil {
		return fmt.Errorf("media: reading an asset: %w", err)
	}
	return httpx.JSON(w, http.StatusOK, m.ownerView(ctx, row.MediaAsset, row.ListingFrozenAt))
}

// optional is a property of a PATCH body: absent, null, or a value.
type optional[T any] struct {
	// Set is true when the property was sent, null included.
	Set bool
	// Value is nil for null.
	Value *T
	// Malformed is true when the property was sent with a value of another type.
	Malformed bool
}

func (o *optional[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	if string(data) == "null" {
		return nil
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		// Reported as a problem with this field, with the others, by the handler.
		o.Malformed = true
		return nil
	}
	o.Value = &value
	return nil
}

// assetPatch is the contract's MediaAssetPatch.
type assetPatch struct {
	AltText   optional[string] `json:"alt_text"`
	Caption   optional[string] `json:"caption"`
	SortOrder optional[int]    `json:"sort_order"`
	Category  optional[string] `json:"category"`
	// RedactionBoxes are the regions the owner asks staff to hide.
	RedactionBoxes optional[[]boxInput] `json:"redaction_boxes"`
}

// updateAsset changes the description, caption, order or category of an upload,
// or the regions its owner asks to have hidden.
func (m *Module) updateAsset(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	principal, ok := authn.PrincipalFrom(ctx)
	if !ok {
		return apperr.Unauthenticated()
	}
	id, err := httpx.PathUUID(r, "asset_id")
	if err != nil {
		return err
	}
	var patch assetPatch
	if err := httpx.DecodeJSON(w, r, &patch, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	if !patch.AltText.Set && !patch.Caption.Set && !patch.SortOrder.Set && !patch.Category.Set && !patch.RedactionBoxes.Set {
		return apperr.Validation(apperr.Field("body", "empty", "Send at least one property to change."))
	}

	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.LockAssetForCaller(ctx, store.LockAssetForCallerParams{ID: id, Caller: principal.UserID})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("upload")
		}
		if err != nil {
			return fmt.Errorf("media: reading an asset: %w", err)
		}
		if err := mayChange(row, principal); err != nil {
			return err
		}
		update, err := m.applyPatch(row.MediaAsset, patch)
		if err != nil {
			return err
		}
		if err := q.UpdateAssetDetails(ctx, update); pg.IsRestrictViolation(err) {
			return errMediaLocked
		} else if err != nil {
			return fmt.Errorf("media: updating an asset: %w", err)
		}
		if patch.RedactionBoxes.Set {
			return proposeRedaction(ctx, q, row.MediaAsset, patch.RedactionBoxes)
		}
		return nil
	})
	if err != nil {
		return err
	}
	row, err := store.New(m.deps.Pool).GetAssetForCaller(ctx, store.GetAssetForCallerParams{ID: id, Caller: principal.UserID})
	if err != nil {
		return fmt.Errorf("media: reading the updated asset: %w", err)
	}
	return httpx.JSON(w, http.StatusOK, m.ownerView(ctx, row.MediaAsset, row.ListingFrozenAt))
}

// proposeRedaction stores the regions the owner of a photograph asks to have
// hidden. It decides nothing: the photograph is then marked as needing redaction,
// which only a reviewer can settle, and no rendition changes until one has. What a
// reviewer has already hidden, or let through to the public, is out of the owner's
// reach.
func proposeRedaction(ctx context.Context, q *store.Queries, asset store.MediaAsset, sent optional[[]boxInput]) error {
	switch {
	case sent.Malformed || sent.Value == nil:
		return apperr.Validation(apperr.Field("redaction_boxes", "invalid_type", "Must be a list of boxes."))
	case asset.Visibility != visibilityPublic:
		return apperr.Validation(apperr.Field("redaction_boxes", "not_allowed", "Applies to photographs and public documents only."))
	case asset.RedactionStatus == RedactionRedacted || asset.Status == StatusPublished:
		return errRedactionReviewed
	case asset.Status == StatusRejected:
		return errMediaNotAvailable
	case asset.Status != StatusReady:
		return errMediaNotReady
	}
	boxes, problems := parseBoxes("redaction_boxes", *sent.Value)
	if len(problems) > 0 {
		return apperr.Validation(problems...)
	}
	status := RedactionRequired
	if len(boxes) == 0 {
		if asset.RedactionStatus != RedactionRequired {
			return nil // nothing was marked, and nothing is
		}
		status = RedactionNotReviewed
	}
	encoded, err := json.Marshal(boxes)
	if err != nil {
		return fmt.Errorf("media: encoding redaction boxes: %w", err)
	}
	err = q.ProposeRedaction(ctx, store.ProposeRedactionParams{ID: asset.ID, RedactionStatus: status, RedactionBoxes: encoded})
	if pg.IsRestrictViolation(err) {
		return errMediaLocked
	}
	if err != nil {
		return fmt.Errorf("media: storing the regions to hide: %w", err)
	}
	return nil
}

// mayChange decides whether the account that can see a locked asset may also
// change or withdraw it now. Seeing is decided by the query that found the row.
func mayChange(row store.LockAssetForCallerRow, principal authn.Principal) error {
	asset := row.MediaAsset
	switch {
	case asset.Status == StatusRemoved:
		return errAssetRemoved
	case asset.ListingID != nil && row.ListingFrozenAt != nil:
		return errMediaLocked
	case asset.ListingID == nil || row.OnSellerSide:
		// The uploader's own document or evidence, or a file of the caller's
		// listing.
		return nil
	case row.IsUploader && principal.Can(authz.ReviewListings) && principal.MFAVerified():
		// A reviewer's inspection report.
		return nil
	}
	// A reviewer who uploaded an inspection report and no longer reviews listings.
	return errForbidden
}

// applyPatch validates a patch against the asset it is for and returns the four
// properties as they are to be stored.
func (m *Module) applyPatch(asset store.MediaAsset, patch assetPatch) (store.UpdateAssetDetailsParams, error) {
	update := store.UpdateAssetDetailsParams{
		ID: asset.ID, AltText: asset.AltText, Caption: asset.Caption, SortOrder: asset.SortOrder, Category: asset.Category,
	}
	public := asset.Visibility == visibilityPublic
	var problems []apperr.FieldError

	text := func(field string, sent optional[string], target **string) {
		switch {
		case !sent.Set:
		case sent.Malformed:
			problems = append(problems, apperr.Field(field, "invalid_type", "Must be a string or null."))
		case sent.Value == nil:
			*target = nil
		default:
			value := strings.TrimSpace(*sent.Value)
			switch {
			case value == "" || utf8.RuneCountInString(value) > maxTextRunes:
				problems = append(problems, apperr.Field(field, "out_of_range", "Must be 1 to 300 characters, or null to clear it."))
			case strings.ContainsFunc(value, unicode.IsControl):
				problems = append(problems, apperr.Field(field, "invalid_characters", "Must be a single line of plain text."))
			case public && containsContactDetails(value):
				// The text is published with the photograph, where the parties
				// to a sale are not to exchange contact details.
				problems = append(problems, apperr.Field(field, "contact_details",
					"Must not contain a phone number, an email address or a web address."))
			default:
				*target = &value
			}
		}
	}
	text("alt_text", patch.AltText, &update.AltText)
	text("caption", patch.Caption, &update.Caption)

	switch sent := patch.SortOrder; {
	case !sent.Set:
	case sent.Malformed || sent.Value == nil:
		problems = append(problems, apperr.Field("sort_order", "invalid_type", "Must be a whole number."))
	case *sent.Value < 0 || *sent.Value > maxSortOrder:
		problems = append(problems, apperr.Field("sort_order", "out_of_range", "Must be between 0 and 999."))
	default:
		update.SortOrder = int32(*sent.Value)
	}

	switch sent := patch.Category; {
	case !sent.Set:
	case sent.Malformed || sent.Value == nil:
		problems = append(problems, apperr.Field("category", "invalid_type", "Must be a gallery category."))
	case !public:
		problems = append(problems, apperr.Field("category", "not_allowed", "Applies to photographs and public documents only."))
	case !slices.Contains(mediaCategories, *sent.Value):
		problems = append(problems, apperr.Field("category", "unknown_category", "Is not a gallery category."))
	default:
		if asset.Slot != nil {
			if slot, known := m.deps.Market.PhotoSlot(*asset.Slot); known && slot.Category != *sent.Value {
				problems = append(problems, apperr.Field("category", "category_mismatch",
					"This guided photograph belongs to the category "+slot.Category+"."))
				break
			}
		}
		update.Category = sent.Value
	}

	if len(problems) > 0 {
		return update, apperr.Validation(problems...)
	}
	return update, nil
}

var (
	emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+`)
	linkPattern  = regexp.MustCompile(`(?i)(https?://|www\.)\S+|\b[a-z0-9-]+\.(com|net|org|pk|io|co|info|biz)\b`)
	// Nine or more digits, however they are spaced or punctuated.
	phonePattern = regexp.MustCompile(`\+?\d(?:[\s().-]*\d){8,}`)
)

// containsContactDetails reports whether text carries an email address, a web
// address or something that reads as a phone number.
func containsContactDetails(text string) bool {
	return emailPattern.MatchString(text) || linkPattern.MatchString(text) || phonePattern.MatchString(text)
}

// deleteAsset withdraws an upload.
func (m *Module) deleteAsset(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	principal, ok := authn.PrincipalFrom(ctx)
	if !ok {
		return apperr.Unauthenticated()
	}
	id, err := httpx.PathUUID(r, "asset_id")
	if err != nil {
		return err
	}
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.LockAssetForCaller(ctx, store.LockAssetForCallerParams{ID: id, Caller: principal.UserID})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("upload")
		}
		if err != nil {
			return fmt.Errorf("media: reading an asset: %w", err)
		}
		asset := row.MediaAsset
		if asset.Status == StatusRemoved {
			return nil // already withdrawn: nothing changes
		}
		if err := mayChange(row, principal); err != nil {
			return err
		}
		if asset.Status == StatusPendingUpload {
			// No file ever arrived, so there is nothing to keep a record of.
			_, err := q.DeleteReservation(ctx, id)
			if pg.IsForeignKeyViolation(err) {
				return errMediaInUse
			}
			return err
		}
		inUse, err := q.AssetInUse(ctx, &id)
		if err != nil {
			return fmt.Errorf("media: checking what uses an asset: %w", err)
		}
		if inUse {
			return errMediaInUse
		}
		if err := m.markRemoved(ctx, tx, asset, reasonWithdrawn); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			ActorUserID: &principal.UserID,
			ActorKind:   audit.ActorUser,
			Action:      audit.ActionMediaRemoved,
			TargetType:  audit.TargetMediaAsset,
			TargetID:    id.String(),
			Metadata:    map[string]any{"purpose": asset.Purpose, "previous_status": asset.Status},
			RequestID:   httpx.RequestIDFrom(ctx),
			IP:          httpx.ClientIPFrom(ctx),
		})
	})
	if err != nil {
		return err
	}
	return httpx.OK(w)
}

// markRemoved marks an asset removed and, when it had public renditions, queues
// their deletion to follow the commit.
func (m *Module) markRemoved(ctx context.Context, tx pgx.Tx, asset store.MediaAsset, reason string) error {
	err := store.New(tx).RemoveAsset(ctx, store.RemoveAssetParams{ID: asset.ID, RemovedReason: &reason})
	if pg.IsRestrictViolation(err) {
		return errMediaLocked
	}
	if err != nil {
		return fmt.Errorf("media: removing an asset: %w", err)
	}
	return queueCleanup(ctx, tx, asset)
}

// queueCleanup enqueues the deletion of an asset's public renditions, if it names
// any. It is called in the transaction that takes the asset out of publication.
func queueCleanup(ctx context.Context, tx pgx.Tx, asset store.MediaAsset) error {
	if len(decodeDerivatives(asset.Derivatives)) == 0 {
		return nil
	}
	_, err := jobs.Enqueue(ctx, tx, JobCleanup, assetJob{AssetID: asset.ID})
	return err
}

// getAccess returns a short-lived signed link to the original of a file the
// caller is entitled to: its own, or the handover and transfer evidence of a
// settlement it is the other party to.
func (m *Module) getAccess(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	principal, ok := authn.PrincipalFrom(ctx)
	if !ok {
		return apperr.Unauthenticated()
	}
	id, err := httpx.PathUUID(r, "asset_id")
	if err != nil {
		return err
	}
	row, err := store.New(m.deps.Pool).GetAssetForAccess(ctx, store.GetAssetForAccessParams{ID: id, Caller: principal.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("upload")
	}
	if err != nil {
		return fmt.Errorf("media: reading an asset: %w", err)
	}
	asset := row.MediaAsset
	if !originalAvailable(asset) {
		return errMediaNotAvailable
	}
	relation := "uploader"
	if !row.IsUploader {
		relation = "settlement_counterparty"
	}
	// Recorded before the link exists: a link nobody can account for is never
	// handed out.
	err = audit.Record(ctx, m.deps.Pool, audit.Entry{
		ActorUserID: &principal.UserID,
		ActorKind:   audit.ActorUser,
		Action:      audit.ActionDocumentAccessed,
		TargetType:  audit.TargetMediaAsset,
		TargetID:    id.String(),
		Metadata:    accessMetadata(asset, relation),
		RequestID:   httpx.RequestIDFrom(ctx),
		IP:          httpx.ClientIPFrom(ctx),
	})
	if err != nil {
		return err
	}
	link, expiresAt, err := m.signOriginal(ctx, asset)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, Access{
		URL:         link,
		ExpiresAt:   expiresAt,
		ContentType: *asset.DetectedContentType,
		Filename:    asset.OriginalFilename,
	})
}

// originalAvailable reports whether there is a file that may be handed out: it
// arrived, it passed its scan (or, locally, no scanner looked), and it was
// neither refused, withdrawn nor deleted since.
func originalAvailable(asset store.MediaAsset) bool {
	scanned := asset.ScanStatus == ScanClean || asset.ScanStatus == ScanSkippedLocal
	usable := asset.Status == StatusProcessing || asset.Status == StatusReady || asset.Status == StatusPublished
	return scanned && usable && asset.OriginalKey != nil && asset.PurgedAt == nil &&
		acceptedType(asset.DetectedContentType) != nil &&
		// A file only leaves quarantine with a passed scan.
		strings.HasPrefix(*asset.OriginalKey, originalsPrefix)
}

// signOriginal signs a link to the original of an asset. It is shown in the
// browser only as one of the passive types an upload can be, and downloaded
// under its sanitised name otherwise.
func (m *Module) signOriginal(ctx context.Context, asset store.MediaAsset) (link string, expiresAt time.Time, err error) {
	link, err = m.signObject(ctx, *asset.OriginalKey, accessTTL, storage.SignOptions{
		Filename:    deref(asset.OriginalFilename),
		ContentType: *asset.DetectedContentType,
		Inline:      slices.Contains(documentTypes, *asset.DetectedContentType),
	})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("media: signing a link to an original: %w", err)
	}
	// The storage driver stamps the link by this process's clock.
	return link, time.Now().UTC().Add(accessTTL).Truncate(time.Second), nil
}

// accessMetadata describes an access for the audit log: what was opened and on
// what footing, never where it is stored or what it is called.
func accessMetadata(asset store.MediaAsset, basis string) map[string]any {
	metadata := map[string]any{"purpose": asset.Purpose, "basis": basis, "owner_user_id": asset.OwnerUserID.String()}
	if asset.ListingID != nil {
		metadata["listing_id"] = asset.ListingID.String()
	}
	if asset.SettlementID != nil {
		metadata["settlement_id"] = asset.SettlementID.String()
	}
	return metadata
}

// assetJob is the payload of the jobs that work on one asset.
type assetJob struct {
	AssetID uuid.UUID `json:"asset_id"`
}
