package lotview_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// world is the application on a database of the test's own, with a Reader built
// from the application's dependencies the way a domain builds its own.
type world struct {
	*testkit.Harness
	reader *lotview.Reader
	ctx    context.Context

	// reviewer is the member of staff who signs the fixtures' verifications.
	reviewer *testkit.User
}

func newWorld(t *testing.T) *world {
	t.Helper()
	h := testkit.NewApp(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return &world{Harness: h, reader: lotview.New(h.Deps), ctx: ctx}
}

// exec runs one statement of test set-up. The schema's constraints and triggers
// apply: a fixture the database refuses fails the test with its message.
func (w *world) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := w.Pool.Exec(w.ctx, sql, args...); err != nil {
		t.Fatalf("set-up: %v\n%s", err, sql)
	}
}

// Amounts in minor units (paisa).
func rupees(n int64) int64 { return n * 100 }

// ---------------------------------------------------------------------------
// Media and evidence. The kit has no fixtures for these, so they are written
// here with plain SQL, before the listing is frozen by publication.
// ---------------------------------------------------------------------------

// image describes a media asset to insert.
type image struct {
	Category  string // empty for a private document
	Slot      string
	Status    string // published when empty
	Purpose   string // listing_photo when empty
	SortOrder int
	Alt       string
	Caption   string
	Widths    []int // renditions, widest first; 1600 and 640 when nil
	Credit    bool
	// Illustrative marks a drawing.
	Illustrative bool
}

// asset is what the test knows about an inserted media asset.
type asset struct {
	ID uuid.UUID
	// OriginalKey and Filename are private and must never be published.
	OriginalKey string
	Filename    string
	// Keys are the keys of the renditions, widest first.
	Keys []string
}

func (w *world) addImage(t *testing.T, listing testkit.Listing, img image) asset {
	t.Helper()
	if img.Status == "" {
		img.Status = "published"
	}
	if img.Purpose == "" {
		img.Purpose = "listing_photo"
	}
	if img.Widths == nil {
		img.Widths = []int{1600, 640}
	}
	a := asset{ID: uuid.New()}
	a.OriginalKey = fmt.Sprintf("originals/%s/ORIGINALKEY-%s.jpg", listing.ID, a.ID)
	a.Filename = fmt.Sprintf("FILENAME-%s-%s.jpg", listing.RegistrationNo, a.ID)

	type rendition struct {
		W      int    `json:"w"`
		H      int    `json:"h"`
		Key    string `json:"key"`
		Bytes  int    `json:"bytes"`
		Format string `json:"format"`
	}
	renditions := []rendition{}
	for _, width := range img.Widths {
		key := fmt.Sprintf("listings/%s/%s/%d.jpg", listing.ID, a.ID, width)
		a.Keys = append(a.Keys, key)
		renditions = append(renditions, rendition{W: width, H: width * 3 / 4, Key: key, Bytes: width * 90, Format: "jpeg"})
	}
	derivatives, err := json.Marshal(renditions)
	if err != nil {
		t.Fatal(err)
	}

	visibility := "public_after_review"
	if img.Purpose != "listing_photo" && img.Purpose != "listing_document_public" {
		visibility = "private"
	}
	redaction := "not_reviewed"
	if img.Status == "published" || img.Status == "removed" {
		redaction = "redacted"
	}
	w.exec(t, `
		INSERT INTO media_assets (
		  id, owner_user_id, listing_id, purpose, visibility, category, slot, status,
		  original_key, original_filename, declared_content_type, detected_content_type, byte_size,
		  width, height, scan_status, scan_engine, scanned_at, metadata_stripped, redaction_status,
		  derivatives, placeholder_color, alt_text, caption, sort_order, is_illustrative,
		  credit_author, credit_license, credit_source_url, published_at)
		VALUES (
		  $1, $2, $3, $4, $5, nullif($6, ''), nullif($7, ''), $8,
		  $9, $10, 'image/jpeg', 'image/jpeg', 2400000,
		  4000, 3000, 'clean', 'fixture', now(), true, $11,
		  $12, '#5B6064', nullif($13, ''), nullif($14, ''), $15, $17,
		  CASE WHEN $16 THEN 'Fixture Photographer' END, CASE WHEN $16 THEN 'CC BY-SA 4.0' END,
		  CASE WHEN $16 THEN 'https://commons.example.org/wiki/File:Fixture.jpg' END,
		  CASE WHEN $8 = 'published' THEN now() END)`,
		a.ID, listing.SellerID, listing.ID, img.Purpose, visibility, img.Category, img.Slot, img.Status,
		a.OriginalKey, a.Filename, redaction,
		derivatives, img.Alt, img.Caption, img.SortOrder, img.Credit, img.Illustrative)
	return a
}

// evidence is everything attached to a listing by furnish.
type evidence struct {
	Cover     asset // front_three_quarter
	LeftSide  asset
	Extra     asset // an exterior photograph outside the guided slots
	Dashboard asset
	Engine    asset
	Fault     asset // the close-up of finding 1
	Document  asset // a public document
	// The three below must never be published.
	AwaitingReview asset // processed, not yet published
	TakenDown      asset // removed after a privacy request
	Private        asset // the ownership document

	// Published is the number of published images, Awaiting the number still
	// waiting for review.
	Published int
	Awaiting  int

	InspectorName    string
	VerificationNote string
	Reviewer         testkit.User
}

// furnish gives a listing a gallery, a Condition index, inspections, disclosures,
// service records and verification labels. The listing must not be frozen yet.
func (w *world) furnish(t *testing.T, listing testkit.Listing) evidence {
	t.Helper()
	if w.reviewer == nil {
		reviewer := w.Staff(t, authz.RoleReviewer)
		w.reviewer = &reviewer
	}
	e := evidence{
		InspectorName:    "INSPECTORNAME Javed Person",
		VerificationNote: "VERIFICATIONNOTE seen at the counter",
		Reviewer:         *w.reviewer,
	}
	// Inserted out of display order on purpose: the order must come from the
	// slots and sort_order, not from the order of insertion.
	e.Extra = w.addImage(t, listing, image{Category: "exterior", SortOrder: 0, Alt: "Alloy wheel, front left"})
	e.LeftSide = w.addImage(t, listing, image{Category: "exterior", Slot: "left_side", Alt: "Left side of the car, full length"})
	e.Cover = w.addImage(t, listing, image{Category: "exterior", Slot: "front_three_quarter", Credit: true})
	e.Dashboard = w.addImage(t, listing, image{Category: "interior", Slot: "dashboard", Illustrative: true})
	e.Engine = w.addImage(t, listing, image{Category: "mechanical", Slot: "engine_bay"})
	e.Fault = w.addImage(t, listing, image{Category: "faults", Alt: "Close-up of a paint scratch on the left rear door",
		Caption: "About 12 cm, through the clear coat, not to metal."})
	e.Document = w.addImage(t, listing, image{Category: "documents", Purpose: "listing_document_public", Widths: []int{1200}})
	e.AwaitingReview = w.addImage(t, listing, image{Category: "faults", Status: "ready", Alt: "AWAITINGREVIEW close-up"})
	e.TakenDown = w.addImage(t, listing, image{Category: "exterior", Slot: "rear", Status: "removed", Alt: "TAKENDOWN rear view"})
	e.Private = w.addImage(t, listing, image{Purpose: "ownership_document", Status: "ready"})
	e.Published, e.Awaiting = 7, 1

	w.exec(t, `
		INSERT INTO condition_findings (listing_id, seq, area, finding, severity, description, source,
		                                closeup_asset_id, context_asset_id, marker_x, marker_y)
		VALUES ($1, 1, 'Left rear door', 'Paint scratch', 'minor', 'About 12 cm, through the clear coat.',
		        'independent_inspection', $2, $3, 0.62, 0.55),
		       ($1, 2, 'Boot', 'Tool kit incomplete', 'info', NULL, 'seller_statement', NULL, NULL, NULL, NULL),
		       ($1, 3, 'Front bumper', 'Stone chips', 'minor', NULL, 'seller_statement', $4, NULL, NULL, NULL),
		       ($1, 4, 'Rear bumper', 'Scuff', 'minor', NULL, 'seller_statement', NULL, $5, 0.4, 0.7),
		       ($1, 5, 'Glovebox', 'Service book missing', 'info', NULL, 'seller_statement', $6, NULL, NULL, NULL)`,
		listing.ID, e.Fault.ID, e.LeftSide.ID, e.AwaitingReview.ID, e.TakenDown.ID, e.Private.ID)

	// The seller's own report is newer; the independent one is still the one shown.
	w.exec(t, `
		INSERT INTO inspections (listing_id, source, inspector_org, inspector_name, inspected_on, summary,
		                         overall_grade, checklist, report_asset_id)
		VALUES ($1, 'seller_provided', 'Seller Garage', $2, current_date - 1, 'Seller report.', NULL, '[]', NULL),
		       ($1, 'independent', 'Lahore Vehicle Inspection Services (demo)', $2, current_date - 9,
		        'Sound mechanically. One refinished panel.', '8.4 / 10',
		        '[{"section": "Body", "item": "Paint depth, rear bumper", "result": "advisory",
		           "note": "Reading consistent with a refinished panel.", "internal": "PRIVATECHECKLISTKEY"},
		          {"section": "Engine", "item": "Oil leaks", "result": "pass", "note": null},
		          {"section": "Engine", "item": "Compression", "result": "skipped", "note": null}]', $3),
		       ($1, 'independent', 'An earlier inspector', $2, current_date - 400, 'Older report.', NULL, '[]', NULL)`,
		listing.ID, e.InspectorName, e.Private.ID)

	w.exec(t, `
		INSERT INTO disclosures (listing_id, kind, occurred_on, description, source)
		VALUES ($1, 'repaint', NULL, 'Rear bumper, right corner, refinished after a parking scrape.', 'seller_statement'),
		       ($1, 'modification', DATE '2023-06-01', 'Aftermarket head unit fitted.', 'seller_statement'),
		       ($1, 'accident', DATE '2024-03-18', 'Minor rear contact, bumper replaced.', 'document_seen')`,
		listing.ID)
	w.exec(t, `
		INSERT INTO service_records (listing_id, serviced_on, odometer_km, provider, summary, source, evidence_asset_id)
		VALUES ($1, DATE '2025-03-02', 24100, 'Authorised dealer, Lahore', 'Scheduled service.', 'seller_statement', NULL),
		       ($1, DATE '2026-09-14', 36900, 'Authorised dealer, Lahore', 'Oil, oil filter and cabin filter.', 'document_seen', $2),
		       ($1, NULL, NULL, NULL, 'Tyres replaced, date not recorded.', 'seller_statement', NULL)`,
		listing.ID, e.Private.ID)
	// Inserted in the reverse of the order the market configuration lists them.
	w.exec(t, `
		INSERT INTO listing_verifications (listing_id, code, verified_by, verified_at, note)
		VALUES ($1, 'independent_inspection', $2, now() - interval '2 days', $3),
		       ($1, 'seller_identity_checked', $2, now() - interval '1 day', $3)`,
		listing.ID, e.Reviewer.ID, e.VerificationNote)
	return e
}

// ---------------------------------------------------------------------------
// Auctions in every state the public can see, and one it cannot.
// ---------------------------------------------------------------------------

// scene is one auction with what the tests expect of it.
type scene struct {
	Name     string
	Listing  testkit.Listing
	Auction  testkit.Auction // reloaded after the last change
	Evidence evidence
	Bids     []testkit.Bid
	Bidders  []testkit.User

	Public bool
	Status lotview.PublicAuctionStatus
	Phase  lotview.AuctionPhase
	// Reserve and Result are what the public state must say.
	Reserve lotview.ReserveStatus
	Result  *lotview.AuctionResult
	Price   lotview.DisplayPriceKind
	// PriceMinor is the amount behind Price; nil for "no bids".
	PriceMinor *int64
	Extended   bool
	// ExtensionSeconds is the auction's own extension rule when it is not the
	// market's.
	ExtensionSeconds int
}

func resultPtr(r lotview.AuctionResult) *lotview.AuctionResult { return &r }
func minorPtr(v int64) *int64                                  { return &v }

// Scene names.
const (
	sceneScheduled      = "scheduled"
	sceneLive           = "live"
	sceneLiveNoBids     = "live without bids"
	sceneExtended       = "extended"
	sceneConfirming     = "confirming"
	sceneSold           = "sold"
	sceneReserveNotMet  = "unsold, reserve not met"
	sceneNoBids         = "unsold, no bids"
	sceneCancelled      = "cancelled before the start"
	sceneCancelledLive  = "cancelled while live"
	sceneDraft          = "draft"
	hiddenReserve       = 913_377_700 // PKR 9,133,777.00
	hiddenReserveMajor  = "9133777"
	hiddenReserveMinor  = "913377700"
	openingMinor        = 800_000_000 // the kit's default opening, PKR 8,000,000
	fixtureCancelReason = "CANCELREASON withdrawn by the seller"
)

// scenes builds one auction of every kind on the test's database.
func (w *world) scenes(t *testing.T) map[string]*scene {
	t.Helper()
	seller := w.VerifiedSeller(t)
	first, second := w.ApprovedBidder(t), w.ApprovedBidder(t)
	out := map[string]*scene{}

	listing := func() (testkit.Listing, evidence) {
		l := w.Listing(t, seller, testkit.ListingOptions{})
		return l, w.furnish(t, l)
	}
	// bid places the next bid of a scene at the given amount, alternating bidders.
	bid := func(s *scene, amount int64, at time.Time) {
		bidder := []testkit.User{first, second}[len(s.Bids)%2]
		if len(s.Bids) < 2 {
			w.AcceptTerms(t, bidder, s.Auction)
			s.Bidders = append(s.Bidders, bidder)
		}
		if at.IsZero() {
			s.Bids = append(s.Bids, w.PlaceBidSQL(t, s.Auction, bidder, amount))
		} else {
			s.Bids = append(s.Bids, w.PlaceBidSQLAt(t, s.Auction, bidder, amount, at))
		}
	}
	add := func(s *scene) *scene {
		s.Auction = w.LoadAuction(t, s.Auction.ID)
		out[s.Name] = s
		return s
	}
	ended := testkit.AuctionOptions{StartsIn: -2 * time.Hour, EndsIn: -time.Minute}

	// Upcoming: published, bidding opens in two hours.
	l, e := listing()
	add(&scene{Name: sceneScheduled, Listing: l, Evidence: e, Public: true,
		Auction: w.PublishedAuction(t, l, testkit.AuctionOptions{StartsIn: 2 * time.Hour, EndsIn: 26 * time.Hour}),
		Status:  lotview.StatusScheduled, Phase: lotview.PhaseUpcoming, Reserve: lotview.ReserveNone,
		Price: lotview.PriceOpeningBid, PriceMinor: minorPtr(openingMinor)})

	// Live with three bids and a reserve that has not been reached.
	l, e = listing()
	s := &scene{Name: sceneLive, Listing: l, Evidence: e, Public: true,
		Auction: w.PublishedAuction(t, l, testkit.AuctionOptions{Reserve: hiddenReserve}),
		Status:  lotview.StatusLive, Phase: lotview.PhaseLive, Reserve: lotview.ReserveNotMet,
		Price: lotview.PriceCurrentBid, PriceMinor: minorPtr(rupees(8_050_000))}
	bid(s, rupees(8_000_000), time.Time{})
	bid(s, rupees(8_025_000), time.Time{})
	bid(s, rupees(8_050_000), time.Time{})
	add(s)

	// Live, nobody has bid yet.
	l, e = listing()
	add(&scene{Name: sceneLiveNoBids, Listing: l, Evidence: e, Public: true,
		Auction: w.PublishedAuction(t, l, testkit.AuctionOptions{}),
		Status:  lotview.StatusLive, Phase: lotview.PhaseLive, Reserve: lotview.ReserveNone,
		Price: lotview.PriceOpeningBid, PriceMinor: minorPtr(openingMinor)})

	// Extended: a bid inside the extension window moved the deadline. The window
	// is half an hour here, so that a slow machine cannot run the lot out of
	// time while the test is still looking at it.
	l, e = listing()
	s = &scene{Name: sceneExtended, Listing: l, Evidence: e, Public: true, Extended: true, ExtensionSeconds: 1800,
		Auction: w.PublishedAuction(t, l, testkit.AuctionOptions{StartsIn: -time.Hour, EndsIn: 20 * time.Minute,
			ExtensionWindowSeconds: 1800, ExtensionSeconds: 1800}),
		Status: lotview.StatusLive, Phase: lotview.PhaseLive, Reserve: lotview.ReserveNone,
		Price: lotview.PriceCurrentBid, PriceMinor: minorPtr(rupees(8_000_000))}
	bid(s, rupees(8_000_000), time.Time{})
	add(s)

	// Confirming: the deadline has passed and the close is not committed.
	l, e = listing()
	s = &scene{Name: sceneConfirming, Listing: l, Evidence: e, Public: true,
		Auction: w.PublishedAuction(t, l, ended),
		Status:  lotview.StatusLive, Phase: lotview.PhaseConfirming, Reserve: lotview.ReserveNone,
		Price: lotview.PriceCurrentBid, PriceMinor: minorPtr(rupees(8_000_000))}
	bid(s, rupees(8_000_000), s.Auction.StartsAt.Add(30*time.Minute))
	add(s)

	// Sold: the reserve was reached.
	l, e = listing()
	closedOptions := ended
	closedOptions.Reserve = hiddenReserve
	s = &scene{Name: sceneSold, Listing: l, Evidence: e, Public: true,
		Auction: w.PublishedAuction(t, l, closedOptions),
		Status:  lotview.StatusClosed, Phase: lotview.PhaseClosed, Reserve: lotview.ReserveMet,
		Result: resultPtr(lotview.ResultSold), Price: lotview.PriceSoldFor, PriceMinor: minorPtr(rupees(9_200_000))}
	bid(s, rupees(8_000_000), s.Auction.StartsAt.Add(20*time.Minute))
	bid(s, rupees(9_200_000), s.Auction.StartsAt.Add(40*time.Minute))
	w.CloseAuctionSQL(t, s.Auction)
	add(s)

	// Unsold: bids were received, the reserve was not reached.
	l, e = listing()
	s = &scene{Name: sceneReserveNotMet, Listing: l, Evidence: e, Public: true,
		Auction: w.PublishedAuction(t, l, closedOptions),
		Status:  lotview.StatusClosed, Phase: lotview.PhaseClosed, Reserve: lotview.ReserveNotMet,
		Result: resultPtr(lotview.ResultUnsoldReserveNotMet), Price: lotview.PriceFinalOffer, PriceMinor: minorPtr(rupees(8_025_000))}
	bid(s, rupees(8_000_000), s.Auction.StartsAt.Add(20*time.Minute))
	bid(s, rupees(8_025_000), s.Auction.StartsAt.Add(40*time.Minute))
	w.CloseAuctionSQL(t, s.Auction)
	add(s)

	// Unsold: nobody bid.
	l, e = listing()
	s = &scene{Name: sceneNoBids, Listing: l, Evidence: e, Public: true,
		Auction: w.PublishedAuction(t, l, ended),
		Status:  lotview.StatusClosed, Phase: lotview.PhaseClosed, Reserve: lotview.ReserveNone,
		Result: resultPtr(lotview.ResultUnsoldNoBids), Price: lotview.PriceNoBids}
	w.CloseAuctionSQL(t, s.Auction)
	add(s)

	// Cancelled before bidding opened.
	l, e = listing()
	s = &scene{Name: sceneCancelled, Listing: l, Evidence: e, Public: true,
		Auction: w.PublishedAuction(t, l, testkit.AuctionOptions{StartsIn: 3 * time.Hour, EndsIn: 27 * time.Hour}),
		Status:  lotview.StatusCancelled, Phase: lotview.PhaseCancelled, Reserve: lotview.ReserveNone,
		Result: resultPtr(lotview.ResultCancelled), Price: lotview.PriceNoBids}
	w.cancelScheduled(t, s.Auction)
	add(s)

	// Cancelled while live, after two bids, by a two-person approval. The outcome
	// row records no final amount, which the schema permits for a cancellation.
	l, e = listing()
	s = &scene{Name: sceneCancelledLive, Listing: l, Evidence: e, Public: true,
		Auction: w.PublishedAuction(t, l, testkit.AuctionOptions{}),
		Status:  lotview.StatusCancelled, Phase: lotview.PhaseCancelled, Reserve: lotview.ReserveNone,
		Result: resultPtr(lotview.ResultCancelled), Price: lotview.PriceFinalOffer, PriceMinor: minorPtr(rupees(8_025_000))}
	bid(s, rupees(8_000_000), time.Time{})
	bid(s, rupees(8_025_000), time.Time{})
	w.cancelLive(t, s.Auction)
	add(s)

	// A draft: staff have prepared it and nothing about it is public.
	l, e = listing()
	add(&scene{Name: sceneDraft, Listing: l, Evidence: e, Public: false,
		Auction: w.DraftAuction(t, l, testkit.AuctionOptions{})})

	return out
}

// publicScenes returns the scenes the public can see, in a stable order.
func publicScenes(all map[string]*scene) []*scene {
	names := []string{sceneScheduled, sceneLive, sceneLiveNoBids, sceneExtended, sceneConfirming,
		sceneSold, sceneReserveNotMet, sceneNoBids, sceneCancelled, sceneCancelledLive}
	out := make([]*scene, 0, len(names))
	for _, name := range names {
		out = append(out, all[name])
	}
	return out
}

func ids(scenes []*scene) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(scenes))
	for _, s := range scenes {
		out = append(out, s.Auction.ID)
	}
	return out
}

// cancelScheduled cancels a published auction that has not opened, which one
// member of staff may do alone.
func (w *world) cancelScheduled(t *testing.T, auction testkit.Auction) {
	t.Helper()
	err := pg.InTx(w.ctx, w.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(w.ctx, `
			INSERT INTO auction_outcomes (auction_id, result, decided_by) VALUES ($1, 'cancelled', 'staff')`,
			auction.ID); err != nil {
			return err
		}
		_, err := tx.Exec(w.ctx, `
			UPDATE auctions SET status = 'cancelled', cancelled_at = clock_timestamp(), cancel_reason = $2,
			                    version = version + 1
			WHERE id = $1`, auction.ID, fixtureCancelReason)
		return err
	})
	if err != nil {
		t.Fatalf("cancelling the scheduled auction: %v", err)
	}
}

// cancelLive cancels an auction that has opened, through the two-person approval
// the schema demands for it.
func (w *world) cancelLive(t *testing.T, auction testkit.Auction) {
	t.Helper()
	manager, compliance := w.Staff(t, authz.RoleAuctionManager), w.Staff(t, authz.RoleCompliance)
	approvals := dualcontrol.New()
	approvals.Register(dualcontrol.ActionCancelLiveAuction,
		func(ctx context.Context, tx pgx.Tx, approval dualcontrol.Approval) error {
			if _, err := tx.Exec(ctx, `
				INSERT INTO auction_outcomes (auction_id, result, decided_by) VALUES ($1, 'cancelled', 'staff')`,
				approval.TargetID); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `
				UPDATE auctions SET status = 'cancelled', cancelled_at = clock_timestamp(), cancel_reason = $2,
				                    cancel_approval_id = $3, version = version + 1
				WHERE id = $1`, approval.TargetID, fixtureCancelReason, approval.ID)
			return err
		})
	err := pg.InTx(w.ctx, w.Pool, func(tx pgx.Tx) error {
		request, err := approvals.Request(w.ctx, tx, dualcontrol.RequestInput{
			Action:      dualcontrol.ActionCancelLiveAuction,
			TargetID:    auction.ID,
			Reason:      fixtureCancelReason,
			RequestedBy: manager.ID,
		})
		if err != nil {
			return err
		}
		_, err = approvals.Approve(w.ctx, tx, request.ID, compliance.ID, "Fixture: the seller's request is on file.")
		return err
	})
	if err != nil {
		t.Fatalf("cancelling the live auction: %v", err)
	}
}

// ---------------------------------------------------------------------------
// The contract.
// ---------------------------------------------------------------------------

var contract struct {
	once    sync.Once
	schemas openapi3.Schemas
	err     error
}

// contractSchema returns a schema of api/openapi.yaml, loaded the way the test
// kit loads it.
func contractSchema(t *testing.T, name string) *openapi3.Schema {
	t.Helper()
	contract.once.Do(func() {
		// The repository root is the directory that holds go.mod; `go test` runs
		// a package's tests in the package's own directory.
		dir, err := os.Getwd()
		if err != nil {
			contract.err = err
			return
		}
		for {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				contract.err = errors.New("no go.mod above the working directory")
				return
			}
			dir = parent
		}
		doc, err := openapi3.NewLoader().LoadFromFile(filepath.Join(dir, "api", "openapi.yaml"))
		if err != nil {
			contract.err = err
			return
		}
		contract.schemas = doc.Components.Schemas
	})
	if contract.err != nil {
		t.Fatalf("loading api/openapi.yaml: %v", contract.err)
	}
	ref := contract.schemas[name]
	if ref == nil || ref.Value == nil {
		t.Fatalf("api/openapi.yaml has no schema %q", name)
	}
	return ref.Value
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// The formats the kit checks beyond kin-openapi's own, passed per validation so
// that this package never writes to the validator's global registry while another
// test reads it.
var formatChecks = []openapi3.SchemaValidationOption{
	openapi3.MultiErrors(),
	openapi3.VisitAsResponse(),
	openapi3.WithStringFormatValidator("uuid", openapi3.NewCallbackValidator(func(value string) error {
		if !uuidPattern.MatchString(value) {
			return errors.New("is not a UUID")
		}
		return nil
	})),
	openapi3.WithStringFormatValidator("uri", openapi3.NewCallbackValidator(func(value string) error {
		if u, err := url.Parse(value); err != nil || u.Scheme == "" || u.Host == "" {
			return errors.New("is not an absolute URI")
		}
		return nil
	})),
}

// violations validates encoded JSON against a schema of the contract and returns
// the validator's complaint, or nil.
func violations(t *testing.T, schema string, encoded []byte) error {
	t.Helper()
	var document any
	if err := json.Unmarshal(encoded, &document); err != nil {
		t.Fatalf("%s: not JSON: %v", schema, err)
	}
	return contractSchema(t, schema).VisitJSON(document, formatChecks...)
}

// conform encodes value, fails the test unless it matches the named schema of the
// contract, and returns the JSON.
func conform(t *testing.T, schema string, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("%s: encoding: %v", schema, err)
	}
	if err := violations(t, schema, encoded); err != nil {
		t.Errorf("the value does not match the contract's %s:\n%v\n%s", schema, err, indented(encoded))
	}
	return encoded
}

func indented(encoded []byte) string {
	var out bytes.Buffer
	if err := json.Indent(&out, encoded, "", "  "); err != nil {
		return string(encoded)
	}
	return out.String()
}

// encode marshals a value the test expects to be encodable.
func encode(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

var anyUUID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// withoutUUIDs blanks the identifiers in a document, so that a search for a run of
// digits (an amount, a phone number) cannot be answered by a random id.
func withoutUUIDs(document []byte) string {
	return anyUUID.ReplaceAllString(string(document), "<id>")
}

// withoutUUIDsUnless is withoutUUIDs for a search that may itself be for an id or
// for a key that contains one: then the document is searched as it is.
func withoutUUIDsUnless(document []byte, needle string) string {
	if anyUUID.MatchString(needle) {
		return string(document)
	}
	return withoutUUIDs(document)
}
