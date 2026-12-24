// Package lotview turns database rows into public lot data. It is the only code that
// does: every domain that answers with an auction's state, a lot reference, a
// catalogue card, a lot page, a public bid or a published image calls it, so that
// what may be said about a lot is decided in one place (docs/ARCHITECTURE.md,
// section 10, "Public projection").
//
// # Why one place
//
// The listings, auctions, bids and media_assets tables hold what must never leave
// the server next to what is published: the reserve beside the opening bid, the
// bidder's account beside the alias, the full chassis number beside its last six
// characters, the pickup address beside the pickup city, the original photograph
// beside its redacted renditions. A domain that selected from those tables for a
// response would have to get the column list right every time. This package gets
// it right once:
//
//   - Auctions, bids and vehicles are read from the views public_auctions,
//     public_bids and public_listings, which do not have the confidential columns.
//   - Images come from media_assets rows with status 'published' only, and only
//     their public columns are selected. The schema allows that status only after
//     scanning, re-encoding without metadata and a redaction review.
//   - The evidence tables (findings, inspections, disclosures, service records,
//     verifications) are read by explicit column lists that leave out the
//     inspector's name, the staff who verified, their notes and every private file.
//   - The Go types have exactly the properties of the contract's closed schemas, so
//     there is no field a private value could travel in.
//
// The tests hold the package to this: every result is validated against
// api/openapi.yaml, and a leak test plants unmistakable values in every
// confidential column and looks for them in the JSON of every method.
//
// # Using it
//
// Build one Reader per domain from the platform dependencies and keep it:
//
//	type Module struct {
//		deps platform.Deps
//		lots *lotview.Reader
//	}
//
//	func New(deps platform.Deps) *Module {
//		return &Module{deps: deps, lots: lotview.New(deps)}
//	}
//
// A Reader holds no connection. Every method takes a pg.DBTX, so it reads from the
// pool or inside the caller's transaction, where it sees what the transaction has
// already changed:
//
//	// A public read.
//	state, err := m.lots.State(ctx, m.deps.Pool, auctionID)
//
//	// Inside the bid transaction, after the auction row was updated: the state
//	// this bid produced, for the response and for the auction_events row.
//	state, err := m.lots.State(ctx, tx, auctionID)
//
// What each method returns:
//
//	State, States         AuctionState
//	Bids                  []PublicBid, newest first, and the total
//	Ref, Refs             LotRef
//	Card, Cards           LotCard
//	DetailByLotNumber     LotDetail
//	PreviewByListing      SellerListingPreview
//	ImageFromAsset        MediaImage of one published media row
//	GroupMedia            LotMedia from images
//	FeeSummary, TermsRef  FeeScheduleSummary, TermsDocumentRef
//	CreditFrom            MediaCredit
//	Alias, Title, Slug, CanonicalPath
//
// The list methods (States, Refs, Cards) return their items in the order of the
// ids they were given and leave out every id that is not a public auction. The
// caller decides which lots and in what order (a search, a watchlist, a seller's
// lots); this package decides what each of them may say. Match results to your own
// rows by AuctionID, not by position.
//
// The package does no authorisation, sets no HTTP header and caches nothing. A
// response that carries a price or a deadline is still the handler's to mark
// no-store.
//
// # Errors
//
// ErrNotFound means there is no such public lot, auction or listing. A draft
// auction is not public: asked for by id or by lot number it is not found, like one
// that never existed. The error returned is also the contract's 404 for package
// httpx, so a handler may return it unchanged:
//
//	detail, err := m.lots.DetailByLotNumber(ctx, m.deps.Pool, lotNumber)
//	if err != nil {
//		return err // 404 not_found for an unknown lot or a draft
//	}
//
// An *IncompleteError (errors.Is(err, ErrIncomplete)) names the required public
// facts a listing lacks. PreviewByListing returns it for a draft that cannot be
// shown yet; the vehicles domain answers that with listing_incomplete. For a
// published lot it means the data is at fault and is an internal error. Cards
// leaves such a lot out and logs it, so that one faulty row cannot take a
// catalogue page down. Any other error is a failure to read.
//
// # Auction state
//
// Nothing about an auction's standing is decided in Go. The next minimum bid, the
// reserve status, the phase and the result are columns of public_auctions and are
// passed on as they are, because only the view may look at the reserve. What this
// package adds:
//
//   - server_time is clock_timestamp(), read once per call, so the states of one
//     call share it.
//   - phase is evaluated by the view with now(), the start of the statement, or of
//     the transaction when there is one. Inside a transaction that has waited for a
//     lock it can therefore trail server_time: "upcoming" or "live" a moment after
//     the start or the deadline has passed. It never runs ahead. The contract tells
//     clients to advance those two phases themselves from starts_at and ends_at.
//   - leader_alias and the alias of a bid are Alias(alias_no): "Bidder 3". The
//     alias belongs to one bidder within one auction.
//   - last_bid is the bid whose seq equals bid_count.
//   - closed_at is the close or, for a cancelled auction, the cancellation.
//   - final_amount accompanies a result: the outcome's recorded amount, or the
//     highest accepted bid when the outcome row has none. The schema ties the
//     recorded amount of a closed auction to the bid ledger and leaves it free for
//     a cancelled one; the contract promises the highest offer for both.
//
// # Cards
//
// display_price follows the recorded result and nothing else. Without a result it
// is the current bid, or the opening bid while there is none. With one it is
// sold_for for a sale, final_offer when bids were received and the lot did not
// sell (reserve not met, or cancelled), and no_bids with a null amount otherwise.
// A lot whose deadline has passed but whose close is not committed still shows its
// current bid: whether that bid bought the car depends on the reserve, which only
// the closing transaction reads.
//
// watching is null unless CardOptions.WatcherID is set, and then it is that
// account's answer. Pass the session's user id.
//
// # The lot page and the seller's preview
//
// DetailByLotNumber builds the whole page of a published lot. A cancelled lot
// stays readable. terms and buyer_terms are the fee schedule and buyer terms
// frozen on the auction, not the current ones.
//
// PreviewByListing builds the same page for the seller of a listing. It does not
// check whose listing it is: establish that in your own query first. Before the
// listing's auction is published, the five properties only an auction supplies
// (auction_id, lot_number, slug, state, canonical_path) are null, questions_count
// is zero and the terms are those in force now. Once it is published the preview
// is the public lot, read through the same code as DetailByLotNumber;
// SellerListingPreview.Detail returns it as one.
//
// The preview never shows more than the published page would. It reads the
// listings table through the exact column list of public_listings: the two
// generated row types are converted into each other, so adding a column to the
// preview's query alone does not compile. Its gallery holds published images only.
// images_awaiting_review counts the listing's processed images (status 'ready')
// that staff have not published; they are not in the gallery. A caller that wants
// to show the seller those images as well builds them from its own private
// previews and regroups with GroupMedia; that is a private shape and not this
// package's to produce.
//
// # Images
//
// ImageFromAsset is the one way a media row becomes a MediaImage. It refuses
// anything that is not published. The Asset it takes has no field for the
// original's key or file name, so neither can be published by mistake. Sources are
// the stored renditions through Blob.PublicURL, which addresses the public bucket
// only; they are given in one format, ascending by width, as the contract
// requires (the column stores them widest first), and width and height are the
// largest rendition's. When the column holds several formats the format of the
// widest rendition is served.
//
// alt is always present: the uploader's text, else the label of the guided slot
// ("Front three-quarter"), else a description of the category. The file name is
// never used.
//
// A gallery has five categories in a fixed order (exterior, interior, mechanical,
// documents, faults); empty ones are left out. Within a category the guided slots
// come first, in the order of the market configuration, then the other images by
// sort_order. The cover is the published photograph of the slot CoverSlot; for a lot
// shown in drawings the drawing of DrawingCoverSlot, because no drawing is a
// three-quarter view; failing both, the first exterior image, or null. Cards and lot
// pages apply the same rule, and the cover comes first in its category.
//
// # Condition
//
// Findings are numbered by seq and say where they come from (the seller's
// statement, or an independent inspection; staff record the latter). A finding
// shows its close-up and its wider context only when those are published images of
// the same listing. evidence_status is "photographed" exactly when there is a
// close-up to show and "not_provided" otherwise, and a marker is given only with
// the context image it sits on.
//
// The inspection shown is the latest independent one or, when there is none, the
// latest report the seller supplied; source tells them apart. The inspector's
// organisation is published, the inspector's name never. Checklist lines are
// reduced to the four members the contract names.
//
// Verification labels are the checks recorded for the listing joined with their
// definitions in config/market.json, in that file's order. A label means only what
// its definition says, so a code without a definition is not shown.
//
// # Names and addresses
//
// Title builds the vehicle name, "2022 Honda Civic RS", leaving out what is
// missing. Slug builds "024-2022-honda-civic-rs" in lower-case ASCII; the bidding
// domain calls it once when it creates an auction and stores the result in
// auctions.slug, which publication freezes. That stored value is what every method
// here returns, which is what makes a lot's address stable. CanonicalPath is the
// page's one address and always starts with the lot's own number, because the web
// route finds the lot by it.
//
// # Unknown facts
//
// A fact nobody established is null, and the interface prints "Unknown". A blank
// string in an optional column counts as unknown. Nothing here substitutes a
// default: a missing declaration about accidents or liens is not "none declared",
// and a seller without a profile is not assumed to be an individual. A required
// fact that is missing is an IncompleteError.
//
// # Changing it
//
// The contract comes first. To publish something new: add the property to the
// schema in api/src and bundle it, add the field to the type in types.go, select
// the column in queries/ (from a public view where the row is an auction, a bid or
// a listing) and run
//
//	sqlc generate -f internal/lotview/sqlc.yaml
//
// then extend the tests. A field without a schema property fails the conformance
// tests, and a confidential column fails the leak test once its planted value
// appears. If a new column of listings is to be public it must be added to the
// view public_listings in a migration first; the preview cannot select it before.
//
// Files:
//
//	types.go      the contract's schemas as Go types
//	lotview.go    the Reader and the errors
//	state.go      State, States, Bids
//	cards.go      Ref, Refs, Card, Cards
//	detail.go     DetailByLotNumber, PreviewByListing
//	media.go      ImageFromAsset, GroupMedia, the cover rule
//	condition.go  findings, inspection, records, verification labels
//	terms.go      FeeSummary, TermsRef
//	naming.go     Alias, Title, Slug, CanonicalPath
//	queries/      SQL for sqlc
//	store/        generated query code (do not edit)
package lotview
