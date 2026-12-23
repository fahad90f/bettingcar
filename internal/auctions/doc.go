// Package auctions is the auctions domain: the public catalogue and the tools buyers
// use around it.
//
// A visitor finds a car, reads its condition and works out what a bid would cost
// without an account. A member watches lots, saves searches, asks the seller a
// question, asks to view the vehicle and reports a problem. The seller answers,
// and staff decide what is published. The bidding engine (quotes, bids, the live
// state and its event stream) is the bidding domain's.
//
// # What may be said about a lot
//
// Every public lot shape (LotCard, LotDetail, LotRef) is built by internal/lotview
// and by nothing here. This package decides which lots, and in what order: its
// catalogue queries read the views public_auctions and public_listings and return
// ids and counts, which lotview then turns into cards. The reserve filter and the
// reserve facet use the view's reserve_status; the reserve value is not a column of
// the view and never reaches this package.
//
// A draft is not in the views, so it is in no response. A cancelled lot appears in
// the results view (unless an outcome filter is set), on its own lot page, in the
// photo credits and on the watchlist of those who watched it. It is left out of
// the home page and of the sitemap.
//
// The person who asked a question or requested a viewing is shown to the public
// and to the seller under their per-auction alias ("Bidder 3"), or as "Bidder" or
// "Member" when they have none. Only moderators see the account, in
// /v1/admin/questions.
//
// # Caching
//
// A response that carries a price, a deadline, an auction's state or anything that
// belongs to one account is sent with "Cache-Control: no-store", so that a cached
// copy can never be mistaken for the price a bid is placed against. A bid is in any
// case priced and accepted by the server alone, from a quote bound to the auction's
// version (see the bidding domain); the header keeps the page honest, not the
// ledger.
//
//	no-store                              why
//	GET  /v1/home                         prices, deadlines, watching
//	GET  /v1/auctions                     prices, deadlines, watching
//	GET  /v1/auctions/facets              the price range moves with every bid
//	GET  /v1/lots/{lot_number}            the auction's state
//	GET  /v1/auctions/{id}/questions      moderated content that changes at any time
//	GET  /v1/fees/schedule                rates and amounts
//	POST /v1/fees/buyer-estimate          amounts
//	POST /v1/fees/seller-estimate         amounts
//	everything under /v1/me, /v1/seller and /v1/admin, and every other POST
//
// Four reads carry no price and are the same for every caller. They are sent with
// "Cache-Control: public, max-age=300" on success, and a shared cache or the web
// application may keep them for those five minutes:
//
//	GET /v1/meta                          changes only with a deployment
//	GET /v1/terms and below               published text is immutable; a new version
//	                                      changes which one is current
//	GET /v1/sitemap/lots                  addresses and the phase, no price
//	GET /v1/photo-credits                 attributions
//
// An error response is never marked cacheable.
//
// # Fees
//
// The fee schedule and both estimates come from the published fee_schedules row
// (market.CurrentFeeSchedule, or the schedule frozen on an auction) and from
// internal/fees, the calculator that also prices bid quotes and settlement
// statements. Nothing here multiplies a price by a rate. An amount to estimate is
// validated as a bid would be: greater than zero and a whole multiple of the bid
// unit.
//
// # Moderation
//
// A question is stored pending and is public only once a member of staff with
// questions.moderate publishes it; so is the seller's answer. Each decision writes
// the audit log in the same transaction, with the reason given. Text that carries a
// phone number, an email address or a web address is refused before it is stored
// (docs/ARCHITECTURE.md, section 10): see contact.go for what is recognised.
//
// # Jobs
//
//	auction.published                 enqueued by bidding; matches saved searches against
//	                                  the new lot and enqueues one saved_search_match
//	                                  notice per matching search
//	auctions.closing_soon             one per watched lot, enqueued by the periodic task
//	                                  below when the deadline is within the hour; sends
//	                                  closing_soon to the lot's watchers
//	auctions.starting_soon            the same for watchlist_starting, a quarter of an
//	                                  hour before bidding opens
//	auctions.watchlist_reminders      periodic, every minute: finds those lots
//
// Notices go through notify.Enqueue, whose dedupe key makes each of them
// once-only however often a job runs.
//
// # Files
//
//	module.go        the Module: construction, routes, jobs
//	filters.go       catalogue filters: parsing, validation, the stored form
//	catalogue.go     search and facets
//	home.go          the home page selection
//	lots.go          the lot page, the sitemap, the photo credits
//	reference.go     meta, legal terms, the fee schedule and the estimates
//	questions.go     questions, answers and their moderation
//	viewings.go      viewing requests
//	reports.go       reports about a lot
//	watchlist.go     the watchlist
//	savedsearch.go   saved searches
//	alerts.go        the job handlers and the periodic task
//	contact.go       recognising contact details in text
//	queries/         SQL for sqlc; `sqlc generate -f internal/auctions/sqlc.yaml`
//	store/           generated query code (do not edit)
package auctions
