package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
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
)

const (
	minReasonRunes = 10
	maxReasonRunes = 1000
	maxBoxes       = 20
	// maxAccessReasonRunes bounds the optional reason of a staff access.
	maxAccessReasonRunes = 500
	// boxTolerance forgives the rounding of a box drawn to the very edge.
	boxTolerance = 1e-9
)

// getAdminAsset returns an asset as staff see it.
func (m *Module) getAdminAsset(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathUUID(r, "asset_id")
	if err != nil {
		return err
	}
	view, err := m.adminAsset(r.Context(), id)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

func (m *Module) adminAsset(ctx context.Context, id uuid.UUID) (AdminAsset, error) {
	row, err := store.New(m.deps.Pool).GetAssetForStaff(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminAsset{}, apperr.NotFound("media asset")
	}
	if err != nil {
		return AdminAsset{}, fmt.Errorf("media: reading an asset: %w", err)
	}
	return m.staffView(ctx, row), nil
}

// boxInput is a Box as it arrives: a member that was left out is told apart from
// a zero.
type boxInput struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
	W *float64 `json:"w"`
	H *float64 `json:"h"`
}

// redactionInput is the contract's AdminMediaRedactionInput.
type redactionInput struct {
	Status string     `json:"status"`
	Boxes  []boxInput `json:"boxes"`
	Reason string     `json:"reason"`
}

// validate returns the boxes and the trimmed reason, or every problem at once.
func (in redactionInput) validate() ([]Box, string, error) {
	var problems []apperr.FieldError
	reason, problem := staffReason(in.Reason)
	if problem != nil {
		problems = append(problems, *problem)
	}
	if !slices.Contains([]string{RedactionNotRequired, RedactionRequired, RedactionRedacted}, in.Status) {
		problems = append(problems, apperr.Field("status", "unknown_status", "Must be not_required, required or redacted."))
	}

	boxes, misplaced := parseBoxes("boxes", in.Boxes)
	problems = append(problems, misplaced...)
	switch {
	case in.Status == RedactionNotRequired && len(in.Boxes) > 0:
		problems = append(problems, apperr.Field("boxes", "not_allowed", "Nothing is hidden when no redaction is required."))
	case in.Status == RedactionRedacted && len(in.Boxes) == 0:
		problems = append(problems, apperr.Field("boxes", "required", "Mark at least one region to hide."))
	}
	if len(problems) > 0 {
		return nil, "", apperr.Validation(problems...)
	}
	return boxes, reason, nil
}

// parseBoxes validates boxes sent under the property field and returns those that
// can be drawn, with one problem for each that cannot.
func parseBoxes(field string, sent []boxInput) ([]Box, []apperr.FieldError) {
	var problems []apperr.FieldError
	boxes := make([]Box, 0, len(sent))
	if len(sent) > maxBoxes {
		problems = append(problems, apperr.Field(field, "too_many", "At most 20 boxes."))
	}
	for i, b := range sent {
		item := fmt.Sprintf("%s.%d", field, i)
		if b.X == nil || b.Y == nil || b.W == nil || b.H == nil {
			problems = append(problems, apperr.Field(item, "required", "A box needs x, y, w and h."))
			continue
		}
		box := Box{X: *b.X, Y: *b.Y, W: *b.W, H: *b.H}
		inside := box.X >= 0 && box.Y >= 0 && box.W > 0 && box.H > 0 &&
			box.X+box.W <= 1+boxTolerance && box.Y+box.H <= 1+boxTolerance
		if !inside {
			problems = append(problems, apperr.Field(item, "out_of_range",
				"A box is given in fractions of the picture, has a size and lies inside the picture."))
			continue
		}
		boxes = append(boxes, box)
	}
	return boxes, problems
}

// staffReason applies the contract's AdminReason: 10 to 1000 characters once the
// surrounding space is gone.
func staffReason(raw string) (string, *apperr.FieldError) {
	reason := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(reason); n < minReasonRunes || n > maxReasonRunes {
		problem := apperr.Field("reason", "out_of_range", "Give a reason of 10 to 1000 characters.")
		return "", &problem
	}
	return reason, nil
}

// reviewRedaction records the redaction review of a photograph and starts what
// follows from it: new renditions, an unpublication, or a publication.
func (m *Module) reviewRedaction(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	principal, ok := authn.PrincipalFrom(ctx)
	if !ok {
		return apperr.Unauthenticated()
	}
	id, err := httpx.PathUUID(r, "asset_id")
	if err != nil {
		return err
	}
	var input redactionInput
	if err := httpx.DecodeJSON(w, r, &input, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	boxes, reason, err := input.validate()
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(boxes)
	if err != nil {
		return fmt.Errorf("media: encoding redaction boxes: %w", err)
	}

	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.LockAsset(ctx, store.LockAssetParams{ID: id, Staff: principal.UserID})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("media asset")
		}
		if err != nil {
			return fmt.Errorf("media: reading an asset: %w", err)
		}
		if row.IsOwn {
			return errOwnRecord
		}
		asset := row.MediaAsset
		switch {
		case asset.Visibility != visibilityPublic:
			return errRedactionNotApplicable
		case asset.Status == StatusRejected || asset.Status == StatusRemoved:
			return errDecisionNotApplicable
		case asset.Status == StatusPendingUpload || asset.Status == StatusQuarantined || !asset.MetadataStripped:
			return errMediaNotReady
		case row.ListingFrozenAt != nil:
			return errMediaLocked
		}

		// The stored renditions carry boxes exactly when the review says
		// "redacted". Any change to or from that state needs new renditions.
		render := input.Status == RedactionRedacted || asset.RedactionStatus == RedactionRedacted
		status := asset.Status
		switch {
		case render:
			status = StatusProcessing
		case input.Status == RedactionRequired && asset.Status == StatusPublished:
			// Something still has to be hidden: the picture comes down.
			status = StatusReady
		}
		err = q.SetRedaction(ctx, store.SetRedactionParams{
			ID: id, RedactionStatus: input.Status, RedactionBoxes: encoded, ReviewedBy: &principal.UserID, Status: status,
		})
		if pg.IsRestrictViolation(err) {
			return errMediaLocked
		}
		if err != nil {
			return fmt.Errorf("media: recording a redaction review: %w", err)
		}
		if asset.Status == StatusPublished && status != StatusPublished {
			if err := queueCleanup(ctx, tx, asset); err != nil {
				return err
			}
		}
		switch {
		case render:
			_, err = jobs.Enqueue(ctx, tx, JobProcess, assetJob{AssetID: id})
		case status == StatusReady && input.Status == RedactionNotRequired && asset.ListingID != nil && deref(row.ListingStatus) == "approved":
			// The last thing an image of an approved listing was waiting for.
			_, err = jobs.Enqueue(ctx, tx, JobPublishListing, PublishListingJob{ListingID: *asset.ListingID})
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			ActorUserID: &principal.UserID,
			ActorKind:   audit.ActorStaff,
			ActorRoles:  principal.Roles,
			Action:      audit.ActionMediaRedacted,
			TargetType:  audit.TargetMediaAsset,
			TargetID:    id.String(),
			Reason:      reason,
			Metadata: map[string]any{
				"redaction_status":          input.Status,
				"previous_redaction_status": asset.RedactionStatus,
				"boxes":                     len(boxes),
				"status":                    status,
				"previous_status":           asset.Status,
			},
			RequestID: httpx.RequestIDFrom(ctx),
			IP:        httpx.ClientIPFrom(ctx),
		})
	})
	if err != nil {
		return err
	}
	view, err := m.adminAsset(ctx, id)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

// reasonInput is the contract's AdminReasonInput.
type reasonInput struct {
	Reason string `json:"reason"`
}

// rejectAsset refuses an asset or, when its listing is frozen, takes it down.
func (m *Module) rejectAsset(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	principal, ok := authn.PrincipalFrom(ctx)
	if !ok {
		return apperr.Unauthenticated()
	}
	id, err := httpx.PathUUID(r, "asset_id")
	if err != nil {
		return err
	}
	var input reasonInput
	if err := httpx.DecodeJSON(w, r, &input, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	reason, problem := staffReason(input.Reason)
	if problem != nil {
		return apperr.Validation(*problem)
	}

	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.LockAsset(ctx, store.LockAssetParams{ID: id, Staff: principal.UserID})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("media asset")
		}
		if err != nil {
			return fmt.Errorf("media: reading an asset: %w", err)
		}
		if row.IsOwn {
			return errOwnRecord
		}
		asset := row.MediaAsset
		if asset.Status == StatusRejected || asset.Status == StatusRemoved || asset.Status == StatusPendingUpload {
			return errDecisionNotApplicable
		}

		// Publication froze the listing's public media. What the schema still
		// allows there is the one thing a privacy complaint needs: a take-down.
		action, status := audit.ActionMediaRejected, StatusRejected
		if asset.Visibility == visibilityPublic && row.ListingFrozenAt != nil {
			action, status = audit.ActionMediaRemoved, StatusRemoved
			err = q.RemoveAsset(ctx, store.RemoveAssetParams{ID: id, RemovedReason: &reason})
		} else {
			err = q.RejectAsset(ctx, store.RejectAssetParams{ID: id, RejectReason: &reason})
		}
		if err != nil {
			return fmt.Errorf("media: rejecting an asset: %w", err)
		}
		if err := queueCleanup(ctx, tx, asset); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			ActorUserID: &principal.UserID,
			ActorKind:   audit.ActorStaff,
			ActorRoles:  principal.Roles,
			Action:      action,
			TargetType:  audit.TargetMediaAsset,
			TargetID:    id.String(),
			Reason:      reason,
			Metadata:    map[string]any{"purpose": asset.Purpose, "status": status, "previous_status": asset.Status},
			RequestID:   httpx.RequestIDFrom(ctx),
			IP:          httpx.ClientIPFrom(ctx),
		})
	})
	if err != nil {
		return err
	}
	view, err := m.adminAsset(ctx, id)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

// getAdminAccess returns a short-lived signed link to the original of an asset
// for a member of staff, and records that they asked.
//
// The permission depends on what the asset is, so nothing about the asset is
// revealed until the session has shown that it could open some asset at all: an
// account that is not staff is refused before the asset is looked up.
func (m *Module) getAdminAccess(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	principal, ok := authn.PrincipalFrom(ctx)
	if !ok {
		return apperr.Unauthenticated()
	}
	if !canOpenAny(principal) {
		return errForbidden
	}
	if !principal.MFAVerified() {
		return errMFARequired
	}
	id, err := httpx.PathUUID(r, "asset_id")
	if err != nil {
		return err
	}
	reason := httpx.QueryString(r, "reason")
	if utf8.RuneCountInString(reason) > maxAccessReasonRunes {
		return apperr.Validation(apperr.Field("reason", "too_long", "At most 500 characters."))
	}

	row, err := store.New(m.deps.Pool).GetAssetForStaff(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("media asset")
	}
	if err != nil {
		return fmt.Errorf("media: reading an asset: %w", err)
	}
	asset := row.MediaAsset
	permission, allowed := openingPermission(principal, asset.Purpose)
	if !allowed {
		return errForbidden
	}
	if !originalAvailable(asset) {
		return errMediaNotAvailable
	}

	metadata := accessMetadata(asset, "staff_permission")
	metadata["permission"] = string(permission)
	err = audit.Record(ctx, m.deps.Pool, audit.Entry{
		ActorUserID: &principal.UserID,
		ActorKind:   audit.ActorStaff,
		ActorRoles:  principal.Roles,
		Action:      audit.ActionDocumentAccessed,
		TargetType:  audit.TargetMediaAsset,
		TargetID:    id.String(),
		Reason:      reason,
		Metadata:    metadata,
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
	return httpx.JSON(w, http.StatusOK, AdminAccess{
		AssetID:     id,
		URL:         link,
		ExpiresAt:   expiresAt,
		ContentType: *asset.DetectedContentType,
		ByteSize:    max(derefInt64(asset.ByteSize), 0),
		Filename:    asset.OriginalFilename,
	})
}

// canOpenAny reports whether the principal holds a permission that opens the
// original of at least one kind of asset.
func canOpenAny(principal authn.Principal) bool {
	for _, rule := range purposes {
		if slices.ContainsFunc(rule.staff, principal.Can) {
			return true
		}
	}
	return false
}

// openingPermission returns the permission by which the principal may open the
// original of an asset of this purpose, if it holds one.
func openingPermission(principal authn.Principal, purpose string) (authz.Permission, bool) {
	for _, permission := range purposes[purpose].staff {
		if principal.Can(permission) {
			return permission, true
		}
	}
	return "", false
}

func derefInt64(n *int64) int64 {
	if n == nil {
		return 0
	}
	return *n
}
