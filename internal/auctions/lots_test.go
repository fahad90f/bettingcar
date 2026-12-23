package auctions_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func TestGetLot(t *testing.T) {
	t.Parallel()
	s := newStock(t)

	path := func(l lot) string { return fmt.Sprintf("/v1/lots/%d", l.Auction.LotNumber) }
	for _, l := range slices.Concat(s.live(), s.upcoming(), s.results()) {
		response := s.GET(t, path(l)).RequireStatus(t, http.StatusOK)
		requireNoStore(t, path(l), response)
		detail := object(t, response)
		if detail["auction_id"] != l.Auction.ID.String() || number(t, detail["lot_number"]) != l.Auction.LotNumber ||
			detail["slug"] != l.Auction.Slug || detail["canonical_path"] != "/lots/"+l.Auction.Slug {
			t.Errorf("lot %d: id %v, number %v, slug %v, path %v", l.Auction.LotNumber,
				detail["auction_id"], detail["lot_number"], detail["slug"], detail["canonical_path"])
		}
		vehicle := detail["vehicle"].(map[string]any)
		if vehicle["make"] != l.Listing.Make || vehicle["model"] != l.Listing.Model || number(t, vehicle["year"]) != l.Listing.ModelYear {
			t.Errorf("lot %d describes a %v %v %v", l.Auction.LotNumber, vehicle["year"], vehicle["make"], vehicle["model"])
		}
		// The vehicle page carries what a visitor needs to assess the car.
		for _, part := range []string{"history", "seller", "media", "condition", "verification_labels", "viewing", "state", "terms", "buyer_terms"} {
			if _, present := detail[part]; !present {
				t.Errorf("lot %d has no %s", l.Auction.LotNumber, part)
			}
		}
	}

	// A cancelled lot stays readable and says that it was cancelled.
	state := object(t, s.GET(t, path(s.cancelled)))["state"].(map[string]any)
	if state["phase"] != "cancelled" || state["result"] != "cancelled" {
		t.Errorf("the cancelled lot is %v with result %v", state["phase"], state["result"])
	}
	// The lot page reports the same reserve status as the catalogue, and nothing more.
	state = object(t, s.GET(t, path(s.fortuner)))["state"].(map[string]any)
	if state["reserve_status"] != "reserve_met" {
		t.Errorf("the Fortuner's reserve status is %v", state["reserve_status"])
	}

	// A draft is not found, like a number no lot has.
	requireProblem(t, s.GET(t, path(s.draft)), http.StatusNotFound, "not_found")
	requireProblem(t, s.GET(t, "/v1/lots/999999"), http.StatusNotFound, "not_found")
	// Staff see no more of a draft here than anyone else: this is the public page.
	requireProblem(t, s.SignIn(t, s.Staff(t, "admin")).GET(t, path(s.draft)), http.StatusNotFound, "not_found")

	for _, bad := range []string{"0", "-1", "abc", "1.5", "99999999999999999999"} {
		requireInvalid(t, s.GET(t, "/v1/lots/"+bad), "lot_number")
	}
}

func TestSitemap(t *testing.T) {
	t.Parallel()
	s := newStock(t)

	response := s.GET(t, "/v1/sitemap/lots").RequireStatus(t, http.StatusOK)
	if got := response.Header.Get("Cache-Control"); got != "public, max-age=300" {
		t.Errorf("Cache-Control = %q, want the sitemap to be cacheable", got)
	}
	// Every published lot that is not cancelled, in lot-number order. The draft
	// and the cancelled lot are not listed.
	listed := slices.Concat(s.live(), s.upcoming(), []lot{s.sold, s.reserveNotMet, s.noBids})
	if got, want := lotNumbers(t, response), sorted(numbers(listed...)); !slices.Equal(got, want) {
		t.Fatalf("the sitemap lists %v, want %v", got, want)
	}
	if got := total(t, response); got != len(listed) {
		t.Errorf("total = %d, want %d", got, len(listed))
	}
	byNumber := map[int]lot{}
	for _, l := range listed {
		byNumber[l.Auction.LotNumber] = l
	}
	phases := map[int]string{}
	for _, entry := range items(t, response) {
		l := byNumber[number(t, entry["lot_number"])]
		if entry["path"] != "/lots/"+l.Auction.Slug {
			t.Errorf("lot %d: path %v, want /lots/%s", l.Auction.LotNumber, entry["path"], l.Auction.Slug)
		}
		phases[l.Auction.LotNumber] = fmt.Sprint(entry["phase"])
		modified, err := time.Parse(time.RFC3339Nano, fmt.Sprint(entry["last_modified"]))
		if err != nil || modified.After(time.Now().Add(time.Minute)) || modified.Before(time.Now().Add(-3*time.Hour)) {
			t.Errorf("lot %d: last_modified %v", l.Auction.LotNumber, entry["last_modified"])
		}
		// No price and nothing about bids: the sitemap is cacheable.
		for field := range entry {
			if !slices.Contains([]string{"lot_number", "path", "phase", "last_modified"}, field) {
				t.Errorf("the sitemap entry carries %q", field)
			}
		}
	}
	for l, want := range map[*lot]string{&s.civic: "live", &s.confirming: "confirming", &s.oriel: "upcoming", &s.sold: "closed"} {
		if phases[l.Auction.LotNumber] != want {
			t.Errorf("lot %d is listed as %q, want %q", l.Auction.LotNumber, phases[l.Auction.LotNumber], want)
		}
	}

	// A bid changes the page, and the sitemap says so.
	before := scalar[time.Time](t, s.world, `SELECT clock_timestamp()`)
	s.AcceptTerms(t, s.bidders[0], s.alto.Auction)
	s.PlaceBidSQL(t, s.alto.Auction, s.bidders[0], rupees(2_000_000))
	for _, entry := range items(t, s.GET(t, "/v1/sitemap/lots")) {
		if number(t, entry["lot_number"]) != s.alto.Auction.LotNumber {
			continue
		}
		if modified, _ := time.Parse(time.RFC3339Nano, fmt.Sprint(entry["last_modified"])); modified.Before(before) {
			t.Errorf("after a bid the Alto was last modified at %v, before the bid", entry["last_modified"])
		}
	}

	// Pages are larger than catalogue pages, and bounded.
	paged := s.GET(t, "/v1/sitemap/lots"+query("page_size", "4", "page", "3")).RequireStatus(t, http.StatusOK)
	if got, want := lotNumbers(t, paged), sorted(numbers(listed...))[8:]; !slices.Equal(got, want) {
		t.Errorf("the third page of four lists %v, want %v", got, want)
	}
	s.GET(t, "/v1/sitemap/lots"+query("page_size", "5000")).RequireStatus(t, http.StatusOK)
	requireInvalid(t, s.GET(t, "/v1/sitemap/lots"+query("page_size", "5001")), "page_size")
	requireInvalid(t, s.GET(t, "/v1/sitemap/lots"+query("page", "0")), "page")
	if got := s.GET(t, "/v1/sitemap/lots"+query("page", "0")).Header.Get("Cache-Control"); strings.Contains(got, "public") {
		t.Errorf("a refusal is marked cacheable: %q", got)
	}
}

// image inserts a media asset of a listing that is not frozen yet.
type image struct {
	Status   string // published when empty
	Category string // exterior when empty
	Author   string
	License  string
	Source   string
	Drawing  bool
	Bare     bool // no rendition
}

func (w *world) addImage(t *testing.T, listing testkit.Listing, img image) {
	t.Helper()
	if img.Status == "" {
		img.Status = "published"
	}
	if img.Category == "" {
		img.Category = "exterior"
	}
	id := uuid.New()
	derivatives := []byte(`[]`)
	if !img.Bare {
		var err error
		derivatives, err = json.Marshal([]map[string]any{
			{"w": 1600, "h": 1200, "key": fmt.Sprintf("listings/%s/%s/1600.jpg", listing.ID, id), "bytes": 144000, "format": "jpeg"},
			{"w": 640, "h": 480, "key": fmt.Sprintf("listings/%s/%s/640.jpg", listing.ID, id), "bytes": 57600, "format": "jpeg"},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	redaction := "not_reviewed"
	if img.Status == "published" {
		redaction = "redacted"
	}
	w.exec(t, `
		INSERT INTO media_assets (
		  id, owner_user_id, listing_id, purpose, visibility, category, status,
		  original_key, original_filename, declared_content_type, detected_content_type, byte_size,
		  width, height, scan_status, scan_engine, scanned_at, metadata_stripped, redaction_status,
		  derivatives, is_illustrative, credit_author, credit_license, credit_source_url, published_at)
		VALUES (
		  $1, $2, $3, 'listing_photo', 'public_after_review', $4, $5,
		  $12, 'ORIGINALFILENAME.jpg', 'image/jpeg', 'image/jpeg', 2400000,
		  4000, 3000, 'clean', 'fixture', now(), true, $6,
		  $7, $8, nullif($9, ''), nullif($10, ''), nullif($11, ''),
		  CASE WHEN $5 = 'published' THEN now() END)`,
		id, listing.SellerID, listing.ID, img.Category, img.Status, redaction,
		derivatives, img.Drawing, img.Author, img.License, img.Source, "originals/"+id.String()+".jpg")
}

func TestPhotoCredits(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	const (
		studio  = "Alder demo illustration"
		licence = "Original illustration created for this repository"
	)
	// listing builds a listing with images and returns it before publication.
	listing := func(images ...image) testkit.Listing {
		l := w.Listing(t, seller, testkit.ListingOptions{})
		for _, img := range images {
			w.addImage(t, l, img)
		}
		return l
	}

	// Two credits on one lot, and images that must not be counted: the seller's
	// own photograph, one awaiting review, one taken down and one that cannot be
	// shown because it has no rendition.
	first := listing(
		image{Author: studio, License: licence, Drawing: true},
		image{Author: studio, License: licence, Drawing: true, Category: "interior"},
		image{Author: studio, License: licence, Drawing: true, Category: "faults"},
		image{Author: "Example Photographer", License: "CC BY-SA 4.0", Source: "https://commons.example.org/wiki/File:Example.jpg"},
		image{},
		image{Author: "AWAITING REVIEW", License: "CC0", Status: "ready"},
		image{Author: "TAKEN DOWN", License: "CC0", Status: "removed"},
		image{Author: "NO RENDITION", License: "CC0", Bare: true},
	)
	// A lot whose images are all the seller's own does not appear at all.
	own := listing(image{}, image{Category: "interior"})
	// A credit on a draft is not public.
	draft := listing(image{Author: "DRAFT ONLY", License: "CC0"})
	// A source that is not a web address is not published; the credit still is.
	second := listing(image{Author: "Second Studio", License: "CC BY 4.0", Source: "see the back of the print"})

	a := w.PublishedAuction(t, first, testkit.AuctionOptions{})
	w.PublishedAuction(t, own, testkit.AuctionOptions{})
	w.DraftAuction(t, draft, testkit.AuctionOptions{})
	b := w.PublishedAuction(t, second, testkit.AuctionOptions{StartsIn: time.Hour, EndsIn: 25 * time.Hour})
	// A cancelled lot keeps its page and its images, so it keeps its credits.
	w.cancelScheduled(t, b)

	response := w.GET(t, "/v1/photo-credits").RequireStatus(t, http.StatusOK)
	if got := response.Header.Get("Cache-Control"); got != "public, max-age=300" {
		t.Errorf("Cache-Control = %q, want the credits to be cacheable", got)
	}
	var got []string
	for _, entry := range items(t, response) {
		lot, credit := entry["lot"].(map[string]any), entry["credit"].(map[string]any)
		got = append(got, fmt.Sprintf("lot %d: %v / %v / %v x%d illustrative=%v",
			number(t, lot["lot_number"]), credit["author"], credit["license"], credit["source_url"],
			number(t, entry["image_count"]), entry["is_illustrative"]))
		if lot["auction_id"] == a.ID.String() && (lot["slug"] != a.Slug || lot["title"] != "2022 Honda Civic RS") {
			t.Errorf("the lot of a credit is %v", lot)
		}
	}
	// Newest lot first, then by credit.
	want := []string{
		fmt.Sprintf("lot %d: Second Studio / CC BY 4.0 / <nil> x1 illustrative=false", b.LotNumber),
		fmt.Sprintf("lot %d: %s / %s / <nil> x3 illustrative=true", a.LotNumber, studio, licence),
		fmt.Sprintf("lot %d: Example Photographer / CC BY-SA 4.0 / https://commons.example.org/wiki/File:Example.jpg x1 illustrative=false", a.LotNumber),
	}
	if !slices.Equal(got, want) {
		t.Errorf("photo credits:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if total(t, response) != len(want) {
		t.Errorf("total = %d, want %d", total(t, response), len(want))
	}
	for _, hidden := range []string{"AWAITING REVIEW", "TAKEN DOWN", "NO RENDITION", "DRAFT ONLY", "ORIGINALFILENAME", "originals/"} {
		if strings.Contains(string(response.Body), hidden) {
			t.Errorf("the credits mention %q", hidden)
		}
	}

	paged := w.GET(t, "/v1/photo-credits"+query("page_size", "2", "page", "2")).RequireStatus(t, http.StatusOK)
	if entries := items(t, paged); len(entries) != 1 || total(t, paged) != 3 {
		t.Errorf("the second page of two has %d entries of %d", len(entries), total(t, paged))
	}
	requireInvalid(t, w.GET(t, "/v1/photo-credits"+query("page_size", "61")), "page_size")
}
