package media

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/media/store"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// The two changes a listing's own life makes to its uploads. The vehicles domain
// asks for them inside the listing's transaction (vehicles.ListingMedia).
//
// A copy made for a relisting shares the stored original of the upload it was
// copied from. A stored original is therefore deleted only when no other upload
// refers to it (see purgeFile). Renditions are never shared: they are named after
// the asset they were made for.

// WithdrawForDeletedDraft releases every upload of a draft that is about to be
// deleted. The rows are kept, marked removed and detached from the listing; the
// files follow on the retention schedule.
func (m *Module) WithdrawForDeletedDraft(ctx context.Context, tx pgx.Tx, listingID uuid.UUID, reason string) error {
	if err := store.New(tx).DetachListingAssets(ctx, store.DetachListingAssetsParams{Reason: reason, ListingID: listingID}); err != nil {
		return fmt.Errorf("media: withdrawing the uploads of listing %s: %w", listingID, err)
	}
	return nil
}

// CopyForRelisting copies the usable uploads of an ended listing to its new draft
// and returns the new id of every upload copied. Each copy is rendered again by a
// job after the caller commits, and awaits a redaction review of its own.
func (m *Module) CopyForRelisting(ctx context.Context, tx pgx.Tx, fromListingID, toListingID uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	q := store.New(tx)
	sources, err := q.ListCopyableAssets(ctx, fromListingID)
	if err != nil {
		return nil, fmt.Errorf("media: reading the uploads of listing %s: %w", fromListingID, err)
	}
	copies := make(map[uuid.UUID]uuid.UUID, len(sources))
	for _, source := range sources {
		copied, err := q.CopyAssetToListing(ctx, store.CopyAssetToListingParams{ToListingID: toListingID, AssetID: source})
		if err != nil {
			return nil, fmt.Errorf("media: copying upload %s to listing %s: %w", source, toListingID, err)
		}
		if _, err := jobs.Enqueue(ctx, tx, JobProcess, assetJob{AssetID: copied}); err != nil {
			return nil, err
		}
		copies[source] = copied
	}
	return copies, nil
}
