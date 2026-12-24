package lotview_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func TestCardOfEveryKindOfAuction(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	all := w.scenes(t)

	for _, s := range publicScenes(all) {
		t.Run(s.Name, func(t *testing.T) {
			card, err := w.reader.Card(w.ctx, w.Pool, s.Auction.ID, lotview.CardOptions{})
			if err != nil {
				t.Fatalf("Card: %v", err)
			}
			conform(t, "LotCard", card)
			conform(t, "DisplayPrice", card.DisplayPrice)
			a := s.Auction

			if card.AuctionID != a.ID || card.LotNumber != a.LotNumber || card.Slug != a.Slug {
				t.Errorf("identity = %s lot %d %q, want %s lot %d %q", card.AuctionID, card.LotNumber, card.Slug, a.ID, a.LotNumber, a.Slug)
			}
			if card.Title != "2022 Honda Civic RS" || card.Year != 2022 || card.Make != "Honda" || card.Model != "Civic" ||
				card.Trim == nil || *card.Trim != "RS" {
				t.Errorf("vehicle = %q (%d %s %s %v)", card.Title, card.Year, card.Make, card.Model, card.Trim)
			}
			if card.City != "Lahore" || card.MileageKM != 38400 || card.Transmission != "cvt" || card.FuelType != "petrol" || card.BodyType != "sedan" {
				t.Errorf("facts = %s, %d km, %s, %s, %s", card.City, card.MileageKM, card.Transmission, card.FuelType, card.BodyType)
			}
			if card.Cover == nil || card.Cover.ID != s.Evidence.Cover.ID {
				t.Errorf("cover = %+v, want the front three-quarter photograph %s", card.Cover, s.Evidence.Cover.ID)
			}
			if card.Phase != s.Phase || card.ReserveStatus != s.Reserve || card.BidCount != len(s.Bids) || card.Extended != s.Extended {
				t.Errorf("phase %q, reserve %q, %d bids, extended %v; want %q, %q, %d, %v",
					card.Phase, card.ReserveStatus, card.BidCount, card.Extended, s.Phase, s.Reserve, len(s.Bids), s.Extended)
			}
			if !card.StartsAt.Equal(a.StartsAt) || !card.EndsAt.Equal(a.EndsAt) || card.StartsAt.Location() != time.UTC {
				t.Errorf("window = %s to %s, want %s to %s in UTC", card.StartsAt, card.EndsAt, a.StartsAt, a.EndsAt)
			}

			// The one price, and what it is.
			if card.DisplayPrice.Kind != s.Price {
				t.Errorf("display_price.kind = %q, want %q", card.DisplayPrice.Kind, s.Price)
			}
			switch {
			case s.PriceMinor == nil:
				if card.DisplayPrice.Amount != nil {
					t.Errorf("display_price.amount = %v, want null", card.DisplayPrice.Amount)
				}
			case card.DisplayPrice.Amount == nil || *card.DisplayPrice.Amount != money.FromMinor(*s.PriceMinor, "PKR"):
				t.Errorf("display_price.amount = %v, want %v", card.DisplayPrice.Amount, money.FromMinor(*s.PriceMinor, "PKR"))
			}

			if (card.Result == nil) != (s.Result == nil) || (s.Result != nil && *card.Result != *s.Result) {
				t.Errorf("result = %v, want %v", card.Result, s.Result)
			}
			if (card.ClosedAt == nil) != (s.Result == nil) {
				t.Errorf("closed_at = %v with result %v: one is set exactly when the other is", card.ClosedAt, s.Result)
			}
			if card.Watching != nil {
				t.Errorf("watching = %v for a visitor, want null", *card.Watching)
			}
			if card.IsDemo {
				t.Error("is_demo is true for a lot nobody marked as a demonstration")
			}

			// The card and the lot page lead with the same image, and the card
			// agrees with the state on everything they both say.
			detail, err := w.reader.DetailByLotNumber(w.ctx, w.Pool, a.LotNumber)
			if err != nil {
				t.Fatalf("DetailByLotNumber: %v", err)
			}
			if string(encode(t, card.Cover)) != string(encode(t, detail.Media.Cover)) {
				t.Errorf("the card's cover is not the page's cover:\n%s\n%s", encode(t, card.Cover), encode(t, detail.Media.Cover))
			}
			state := detail.State
			if card.Phase != state.Phase || card.BidCount != state.BidCount || card.ReserveStatus != state.ReserveStatus ||
				card.Extended != state.Extended || !card.EndsAt.Equal(state.EndsAt) {
				t.Errorf("the card (%q, %d bids, %q) disagrees with the state (%q, %d bids, %q)",
					card.Phase, card.BidCount, card.ReserveStatus, state.Phase, state.BidCount, state.ReserveStatus)
			}
		})
	}

	t.Run("a draft has no card", func(t *testing.T) {
		if _, err := w.reader.Card(w.ctx, w.Pool, all[sceneDraft].Auction.ID, lotview.CardOptions{}); !errors.Is(err, lotview.ErrNotFound) {
			t.Errorf("Card of a draft: %v, want ErrNotFound", err)
		}
	})
}

func TestCardsKeepTheOrderOfTheIDs(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	all := w.scenes(t)
	public := publicScenes(all)

	// The caller's order is whatever its search decided; here, by lot number
	// descending with a draft, an unknown id and a repeat thrown in.
	want := ids(public)
	slices.Reverse(want)
	asked := slices.Clone(want)
	asked = slices.Insert(asked, 3, all[sceneDraft].Auction.ID, uuid.New())
	asked, want = append(asked, want[0]), append(want, want[0])

	cards, err := w.reader.Cards(w.ctx, w.Pool, asked, lotview.CardOptions{})
	if err != nil {
		t.Fatalf("Cards: %v", err)
	}
	var got []uuid.UUID
	for _, card := range cards {
		got = append(got, card.AuctionID)
	}
	if !slices.Equal(got, want) {
		t.Errorf("Cards returned %v\nwant %v: the order asked for, without the draft and the unknown id", got, want)
	}

	refs, err := w.reader.Refs(w.ctx, w.Pool, asked)
	if err != nil {
		t.Fatalf("Refs: %v", err)
	}
	got = got[:0]
	for _, ref := range refs {
		got = append(got, ref.AuctionID)
	}
	if !slices.Equal(got, want) {
		t.Errorf("Refs returned %v\nwant %v", got, want)
	}

	for name, list := range map[string]any{"Cards": mustCards(t, w, nil), "Refs": mustRefs(t, w, nil),
		"Cards of a draft": mustCards(t, w, []uuid.UUID{all[sceneDraft].Auction.ID})} {
		if encoded := string(encode(t, list)); encoded != "[]" {
			t.Errorf("%s with nothing to show encodes as %s, want []", name, encoded)
		}
	}
}

func mustCards(t *testing.T, w *world, ids []uuid.UUID) []lotview.LotCard {
	t.Helper()
	cards, err := w.reader.Cards(w.ctx, w.Pool, ids, lotview.CardOptions{})
	if err != nil {
		t.Fatalf("Cards: %v", err)
	}
	return cards
}

func mustRefs(t *testing.T, w *world, ids []uuid.UUID) []lotview.LotRef {
	t.Helper()
	refs, err := w.reader.Refs(w.ctx, w.Pool, ids)
	if err != nil {
		t.Fatalf("Refs: %v", err)
	}
	return refs
}

func TestRefs(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	all := w.scenes(t)

	for _, s := range publicScenes(all) {
		ref, err := w.reader.Ref(w.ctx, w.Pool, s.Auction.ID)
		if err != nil {
			t.Fatalf("%s: Ref: %v", s.Name, err)
		}
		conform(t, "LotRef", ref)
		want := lotview.LotRef{AuctionID: s.Auction.ID, LotNumber: s.Auction.LotNumber, Slug: s.Auction.Slug, Title: "2022 Honda Civic RS"}
		if ref != want {
			t.Errorf("%s: Ref = %+v, want %+v", s.Name, ref, want)
		}
	}
	for name, id := range map[string]uuid.UUID{"a draft": all[sceneDraft].Auction.ID, "an unknown auction": uuid.New()} {
		if _, err := w.reader.Ref(w.ctx, w.Pool, id); !errors.Is(err, lotview.ErrNotFound) {
			t.Errorf("Ref of %s: %v, want ErrNotFound", name, err)
		}
	}
}

// A visitor's cards say nothing about watching; a signed-in caller's say yes or no
// for that caller and nobody else.
func TestCardsSayWhetherTheCallerIsWatching(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	all := w.scenes(t)
	public := publicScenes(all)
	watcher, other := w.VerifiedUser(t), w.VerifiedUser(t)
	watched := map[uuid.UUID]bool{all[sceneLive].Auction.ID: true, all[sceneSold].Auction.ID: true}
	for id := range watched {
		w.exec(t, `INSERT INTO watchlist (user_id, auction_id) VALUES ($1, $2)`, watcher.ID, id)
	}
	// Somebody else's watchlist must not show through.
	w.exec(t, `INSERT INTO watchlist (user_id, auction_id) VALUES ($1, $2)`, other.ID, all[sceneScheduled].Auction.ID)

	visitor := mustCards(t, w, ids(public))
	for _, card := range visitor {
		if card.Watching != nil {
			t.Errorf("visitor: lot %d has watching = %v, want null", card.LotNumber, *card.Watching)
		}
	}

	signedIn, err := w.reader.Cards(w.ctx, w.Pool, ids(public), lotview.CardOptions{WatcherID: &watcher.ID})
	if err != nil {
		t.Fatalf("Cards: %v", err)
	}
	if len(signedIn) != len(public) {
		t.Fatalf("Cards returned %d cards for the watcher, want %d", len(signedIn), len(public))
	}
	for i, card := range signedIn {
		conform(t, "LotCard", card)
		if card.Watching == nil || *card.Watching != watched[card.AuctionID] {
			t.Errorf("watcher: lot %d has watching = %v, want %v", card.LotNumber, card.Watching, watched[card.AuctionID])
		}
		// Apart from that flag the card is the visitor's card.
		card.Watching = nil
		if string(encode(t, card)) != string(encode(t, visitor[i])) {
			t.Errorf("lot %d: the watcher's card differs from the visitor's in more than the flag", card.LotNumber)
		}
	}

	stranger := w.VerifiedUser(t)
	theirs, err := w.reader.Cards(w.ctx, w.Pool, ids(public), lotview.CardOptions{WatcherID: &stranger.ID})
	if err != nil {
		t.Fatalf("Cards: %v", err)
	}
	for _, card := range theirs {
		if card.Watching == nil || *card.Watching {
			t.Errorf("an account that watches nothing: lot %d has watching = %v, want false", card.LotNumber, card.Watching)
		}
	}
}

func TestCoverFallsBackToTheFirstExteriorImage(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)

	// The cover slot was photographed but is still waiting for review; of the
	// published exterior images the guided slot comes before the extra one,
	// whatever their sort_order says.
	listing := w.Listing(t, seller, testkit.ListingOptions{})
	w.addImage(t, listing, image{Category: "interior", Slot: "dashboard"})
	w.addImage(t, listing, image{Category: "exterior", SortOrder: 0, Alt: "An extra exterior photograph"})
	rear := w.addImage(t, listing, image{Category: "exterior", Slot: "rear_three_quarter", SortOrder: 5})
	w.addImage(t, listing, image{Category: "exterior", Slot: "front_three_quarter", Status: "ready"})
	w.addImage(t, listing, image{Category: "exterior", Slot: "front", Status: "removed"})
	withFallback := w.PublishedAuction(t, listing, testkit.AuctionOptions{})

	// Published images, none of them of the outside of the car.
	listing = w.Listing(t, seller, testkit.ListingOptions{})
	w.addImage(t, listing, image{Category: "interior", Slot: "dashboard"})
	w.addImage(t, listing, image{Category: "faults"})
	noExterior := w.PublishedAuction(t, listing, testkit.AuctionOptions{})

	// No images at all.
	bare := w.PublishedAuction(t, w.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{})

	// A published cover slot without a usable rendition cannot be shown, so the
	// next exterior image leads.
	listing = w.Listing(t, seller, testkit.ListingOptions{})
	w.addImage(t, listing, image{Category: "exterior", Slot: "front_three_quarter", Widths: []int{}})
	side := w.addImage(t, listing, image{Category: "exterior", Slot: "left_side"})
	unusableCover := w.PublishedAuction(t, listing, testkit.AuctionOptions{})

	// A lot shown in drawings leads with the side of the car: the drawing stored
	// under the cover slot is a sheet of two views, not a three-quarter view.
	listing = w.Listing(t, seller, testkit.ListingOptions{})
	w.addImage(t, listing, image{Category: "exterior", Slot: "front_three_quarter", Illustrative: true})
	w.addImage(t, listing, image{Category: "exterior", Slot: "rear_three_quarter", Illustrative: true})
	drawing := w.addImage(t, listing, image{Category: "exterior", Slot: "left_side", Illustrative: true})
	drawn := w.PublishedAuction(t, listing, testkit.AuctionOptions{})

	cards := mustCards(t, w, []uuid.UUID{withFallback.ID, noExterior.ID, bare.ID, unusableCover.ID, drawn.ID})
	if len(cards) != 5 {
		t.Fatalf("Cards returned %d cards, want 5", len(cards))
	}
	if cards[0].Cover == nil || cards[0].Cover.ID != rear.ID {
		t.Errorf("without a published cover slot the cover is %+v, want the first exterior image %s", cards[0].Cover, rear.ID)
	}
	if cards[1].Cover != nil {
		t.Errorf("without an exterior image the cover is %+v, want null", cards[1].Cover)
	}
	if cards[2].Cover != nil {
		t.Errorf("without images the cover is %+v, want null", cards[2].Cover)
	}
	if cards[3].Cover == nil || cards[3].Cover.ID != side.ID {
		t.Errorf("with an unusable cover slot the cover is %+v, want the next exterior image %s", cards[3].Cover, side.ID)
	}
	if cards[4].Cover == nil || cards[4].Cover.ID != drawing.ID {
		t.Errorf("the cover of a lot shown in drawings is %+v, want the side of the car %s", cards[4].Cover, drawing.ID)
	}
	for i, auction := range []testkit.Auction{withFallback, noExterior, bare, unusableCover, drawn} {
		conform(t, "LotCard", cards[i])
		detail, err := w.reader.DetailByLotNumber(w.ctx, w.Pool, auction.LotNumber)
		if err != nil {
			t.Fatalf("DetailByLotNumber: %v", err)
		}
		conform(t, "LotDetail", detail)
		if string(encode(t, cards[i].Cover)) != string(encode(t, detail.Media.Cover)) {
			t.Errorf("lot %d: the card's cover %s is not the page's cover %s", auction.LotNumber, encode(t, cards[i].Cover), encode(t, detail.Media.Cover))
		}
	}
}

// A listing is complete when it is submitted, and frozen when it is published. If
// a published row lacks a required fact all the same, a list leaves that lot out
// instead of failing for every lot on the page, and nothing is invented for it.
func TestPublishedLotWithoutARequiredFact(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	sound := w.PublishedAuction(t, w.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{})
	listing := w.Listing(t, seller, testkit.ListingOptions{})
	w.exec(t, `UPDATE listings SET make = NULL, accident_history = NULL WHERE id = $1`, listing.ID)
	faulty := w.PublishedAuction(t, listing, testkit.AuctionOptions{})

	cards := mustCards(t, w, []uuid.UUID{faulty.ID, sound.ID})
	if len(cards) != 1 || cards[0].AuctionID != sound.ID {
		t.Errorf("Cards returned %d cards; want the sound lot alone", len(cards))
	}
	if _, err := w.reader.Card(w.ctx, w.Pool, faulty.ID, lotview.CardOptions{}); !errors.Is(err, lotview.ErrNotFound) {
		t.Errorf("Card of the faulty lot: %v, want ErrNotFound", err)
	}

	// The lot can still be named, by what is known of it.
	ref, err := w.reader.Ref(w.ctx, w.Pool, faulty.ID)
	if err != nil {
		t.Fatalf("Ref: %v", err)
	}
	conform(t, "LotRef", ref)
	if ref.Title != "2022 Civic RS" {
		t.Errorf("title = %q, want the known parts, %q", ref.Title, "2022 Civic RS")
	}
	// Its state does not depend on the listing.
	if _, err := w.reader.State(w.ctx, w.Pool, faulty.ID); err != nil {
		t.Errorf("State: %v", err)
	}

	_, err = w.reader.DetailByLotNumber(w.ctx, w.Pool, faulty.LotNumber)
	var incomplete *lotview.IncompleteError
	if !errors.As(err, &incomplete) || !errors.Is(err, lotview.ErrIncomplete) || errors.Is(err, lotview.ErrNotFound) {
		t.Fatalf("DetailByLotNumber: %v, want an IncompleteError that is not a 404", err)
	}
	if want := []string{"vehicle.make", "history.accident_history"}; !slices.Equal(incomplete.Missing, want) || incomplete.ListingID != listing.ID {
		t.Errorf("missing = %v of listing %s, want %v of %s", incomplete.Missing, incomplete.ListingID, want, listing.ID)
	}
}
