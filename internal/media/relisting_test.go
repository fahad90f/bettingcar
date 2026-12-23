package media_test

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/media"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// A relisted vehicle starts from the photographs of the listing that ended. The
// page of the past auction keeps its pictures whatever happens to the copies, and a
// stored file goes only with the last upload that refers to it.
func TestRelistedCopiesLeaveThePastListingAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := testkit.NewApp(t)
	owner := h.VerifiedSeller(t)
	seller := h.SignIn(t, owner)
	staff := h.SignIn(t, h.Staff(t, "reviewer"))

	past := h.Listing(t, owner, testkit.ListingOptions{Status: testkit.ListingDraft})
	photo := upload(t, seller, photoInput(past), photoJPEG(t))
	h.RunJobs(t)
	review(t, staff, photo, "not_required")
	approve(t, h, past)
	m := media.New(h.Deps)
	if n, err := m.PublishListing(ctx, past.ID); err != nil || n != 1 {
		t.Fatalf("publishing the first listing: %d images, %v", n, err)
	}
	public := objects(t, h, storage.Public)
	original := column[string](t, h, photo, "original_key")
	if len(public) == 0 || original == "" {
		t.Fatalf("the published photograph has public renditions %v and an original %q", public, original)
	}

	next := h.Listing(t, owner, testkit.ListingOptions{Status: testkit.ListingDraft})
	var copies map[uuid.UUID]uuid.UUID
	err := pg.InTx(ctx, h.Pool, func(tx pgx.Tx) (err error) {
		copies, err = m.CopyForRelisting(ctx, tx, past.ID, next.ID)
		return err
	})
	if err != nil || len(copies) != 1 {
		t.Fatalf("copied %v, %v", copies, err)
	}
	copied := copies[photo]
	h.RunJobs(t)

	// The copy has renditions of its own and is not public.
	if a := getAsset(t, seller, copied); a.Status != "ready" || a.RedactionStatus != "not_reviewed" || a.Preview == nil {
		t.Errorf("the copy after processing = %+v", a)
	}
	if d := derivatives(t, h, copied); len(d) != 0 {
		t.Errorf("the copy names public renditions: %v", d)
	}
	if now := objects(t, h, storage.Public); !slices.Equal(now, public) {
		t.Errorf("relisting changed the pictures of the past sale:\nbefore %v\nafter  %v", public, now)
	}

	// The seller drops the copy; after the retention period the sweep forgets it but
	// keeps the file the past listing still refers to.
	exec(t, h, `UPDATE media_assets SET status = 'removed', removed_reason = 'test' WHERE id = $1`, copied)
	expire(t, h, copied)
	if _, err := m.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if !column[bool](t, h, copied, "purged_at IS NOT NULL") {
		t.Error("the copy was not purged")
	}
	if !slices.Contains(objects(t, h, storage.Private), original) {
		t.Error("purging the copy deleted the original of the past listing")
	}
	if now := objects(t, h, storage.Public); !slices.Equal(now, public) {
		t.Errorf("purging the copy changed the public pictures: %v", now)
	}
}

// When both uploads are gone, the file is.
func TestTheLastUploadTakesTheFileWithIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := testkit.NewApp(t)
	owner := h.VerifiedSeller(t)
	seller := h.SignIn(t, owner)
	first := h.Listing(t, owner, testkit.ListingOptions{Status: testkit.ListingDraft})
	photo := upload(t, seller, photoInput(first), photoJPEG(t))
	h.RunJobs(t)
	m := media.New(h.Deps)
	second := h.Listing(t, owner, testkit.ListingOptions{Status: testkit.ListingDraft})
	var copies map[uuid.UUID]uuid.UUID
	if err := pg.InTx(ctx, h.Pool, func(tx pgx.Tx) (err error) {
		copies, err = m.CopyForRelisting(ctx, tx, first.ID, second.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.RunJobs(t)

	for _, listing := range []testkit.Listing{first, second} {
		if err := pg.InTx(ctx, h.Pool, func(tx pgx.Tx) error {
			return m.WithdrawForDeletedDraft(ctx, tx, listing.ID, "The draft was deleted.")
		}); err != nil {
			t.Fatal(err)
		}
	}
	expire(t, h, photo)
	expire(t, h, copies[photo])
	if _, err := m.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if left := objects(t, h, storage.Private); len(left) != 0 {
		t.Errorf("files left behind: %v", left)
	}
}

// expire makes an upload look as if it last changed a year ago.
func expire(t testing.TB, h *testkit.Harness, id uuid.UUID) {
	t.Helper()
	exec(t, h, `ALTER TABLE media_assets DISABLE TRIGGER media_assets_set_updated_at`)
	exec(t, h, `UPDATE media_assets SET updated_at = now() - interval '400 days' WHERE id = $1`, id)
	exec(t, h, `ALTER TABLE media_assets ENABLE TRIGGER media_assets_set_updated_at`)
}
