// Package notifications is the notifications domain: telling people what happened.
//
// It owns notifications, notification preferences and the email and SMS records
// made from them. Routes, every one for the signed-in account alone:
//
//	GET  /v1/me/notifications                  the inbox, newest first, with the unread count
//	POST /v1/me/notifications/{id}/read        mark one read
//	POST /v1/me/notifications/read-all         mark all read
//	GET  /v1/me/notification-preferences       how each type is delivered
//	PUT  /v1/me/notification-preferences       change that
//	GET  /v1/me/events                         the private event stream
//
// # For the other domains
//
// Nobody writes a notification, an email about one or a stream event for one
// directly. A domain calls notify.Enqueue in the transaction that changes state:
//
//	err := notify.Enqueue(ctx, tx, notify.Notice{
//		UserID:    previousLeader,
//		Type:      notify.Outbid,
//		DedupeKey: fmt.Sprintf("%s:%d", auctionID, auctionVersion),
//		Data: map[string]any{
//			"auction_id":        auctionID,
//			"lot_number":        24,
//			"lot_title":         "2022 Honda Civic RS",
//			"current_bid_minor": int64(847500000),
//			"currency":          "PKR",
//			"ends_at":           endsAt,
//		},
//	})
//
// and this package does the rest after the commit. What each type is, who is
// expected to enqueue it, which data keys its texts read and where it is delivered:
//
//	type | enqueued by | data its texts use | channels
//	outbid | bidding | auction_id, lot_number, lot_title, current_bid_minor, currency, ends_at | in-app, email
//	closing_soon | bidding | auction_id, ends_at, lot_number, lot_title, current_bid_minor, currency | in-app, email
//	auction_won | bidding | auction_id, settlement_id, lot_number, lot_title, amount_minor, total_minor, currency, payment_due_at | in-app, email
//	auction_lost | bidding | auction_id, lot_number, lot_title, final_amount_minor, currency | in-app, email
//	auction_sold_seller | bidding | auction_id, settlement_id, lot_number, lot_title, amount_minor, currency | in-app, email
//	auction_unsold_seller | bidding | auction_id, result, lot_number, lot_title, highest_bid_minor, currency | in-app, email
//	auction_cancelled | bidding | auction_id, lot_number, lot_title, reason | in-app, email
//	payment_due | settlement | settlement_id, payment_due_at, auction_id, lot_number, lot_title, total_minor, currency | in-app, email
//	payment_received | settlement | settlement_id, auction_id, lot_title, amount_minor, currency, paid_at | in-app, email
//	payment_failed | settlement | settlement_id, auction_id, lot_title, total_minor, currency, payment_due_at, failure_reason | in-app, email
//	payment_overdue | settlement | settlement_id, payment_due_at, auction_id, lot_title, total_minor, currency | in-app, email
//	handover_update | settlement | settlement_id, step, status, due_at, lot_title | in-app, email
//	listing_submitted | vehicles | listing_id, vehicle_title | in-app, email
//	listing_changes_requested | vehicles | listing_id, vehicle_title, reason, items_count | in-app, email
//	listing_approved | vehicles | listing_id, vehicle_title | in-app, email
//	listing_rejected | vehicles | listing_id, vehicle_title, reason | in-app, email
//	listing_scheduled | bidding | listing_id, auction_id, starts_at, ends_at, lot_number, lot_title | in-app, email
//	question_received | auctions | auction_id, lot_number, lot_title | in-app, email
//	question_answered | auctions | auction_id, lot_number, lot_title | in-app, email
//	viewing_request_received | auctions | auction_id, lot_title, preferred_window | in-app, email
//	viewing_request_updated | auctions | auction_id, status, lot_title | in-app, email
//	bidder_approved | identity | bid_limit_minor, currency | in-app, email
//	bidder_rejected | identity | reason | in-app, email
//	seller_verified | vehicles | - | in-app, email
//	seller_rejected | vehicles | reason | in-app, email
//	watchlist_starting | auctions | auction_id, starts_at, lot_number, lot_title | in-app, email
//	saved_search_match | auctions | saved_search_id, search_name, auction_id, lot_title, match_count | in-app, email
//	dispute_opened | settlement | settlement_id, case_number, lot_title, opened_by | in-app, email
//	dispute_resolved | settlement | settlement_id, case_number, lot_title, outcome | in-app, email
//	payout_released | settlement | settlement_id, amount_minor, currency | in-app, email
//	payout_destination_decided | vehicles | decision, reason | in-app, email
//	account_security | identity | event, occurred_at, ip, device | in-app, email
//
// Reading the table:
//
//   - Only the keys the catalogue marks required must be there. Every text has a
//     plainer form for each optional key that is missing ("Lot 024" becomes "a
//     lot"), so a notice is never refused or lost over its wording.
//   - A type that carries auction_id or settlement_id gets the lot's number, name
//     and page from the public projection (internal/lotview) when the notice does
//     not say; what the notice says comes first.
//   - For a type that goes to both sides of a sale (payment_received,
//     handover_update, the two dispute types) the recipient's side is read from
//     the settlement, and the wording and the default link follow it.
//   - Notice.Link is where the notification leads. Without one, the type's own
//     default is used: the lot's page, the buyer's win, the seller's sale, the
//     listing. question_received and viewing_request_received have no better
//     default than the seller's home, so their producer should pass a link.
//   - Keys that are in the catalogue but not in the table are never shown: the
//     note of the other party to a sale or a viewing (it may hold an address or a
//     phone number), and every bank detail, including the last characters of an
//     account and a transfer reference. Free text that is shown (reason,
//     failure_reason, outcome, preferred_window, search_name, device, and the
//     names of lots and vehicles) is left out when it contains a phone number, an
//     email address, a link, a chassis number or a bank account number.
//   - No type is sent as a text message. Neither the catalogue nor the API
//     contract names one, so SMS stays with identity's verification codes. The
//     wording and the dispatch of a text message exist (typeInfo.SMS).
//
// # Dispatch
//
// The handler of notify.JobKind validates the notice against the catalogue, reads
// the recipient and their preferences, words the notification and then, in one
// transaction: stores the email in the outbox with its delivery job (deps.Mail),
// inserts the notification, and announces it on NOTIFY user_events. A mandatory
// type ignores the preferences. A saved search adds its own two switches to those
// of saved_search_match. An address that was never verified gets no email.
//
// A retried job sends nothing twice: the notification is unique per user and
// dedupe key, the email carries the same key, and the delivery jobs are keyed by
// the message.
//
// Whether an email arrived is recorded by the outbox, never assumed here. With no
// mail sender configured the notification is still stored in the app and its
// email ends as "failed" with the reason. The API contract shows no delivery
// state for a notification, so none is claimed anywhere; the periodic follow-up
// writes a final failure on the notification row (data.email.status) for the
// people who support the service.
//
// # The stream
//
// LiveFeeds listens on user_events and publishes each event on the hub topic
// "user:<user id>". The topic is built from the session's account and from
// nothing a client sends, which is the whole of the stream's authorisation. The
// bridge passes on only the two events of the architecture (notification,
// bid_standing), re-encoded in the contract's shape, so a stream cannot carry a
// member the contract does not list.
//
// Files:
//
//	module.go       the Module: construction, routes, jobs, loops
//	types.go        the table above as data, with labels for the preferences page
//	wording.go      what each type says
//	render.go       formatting, the rules for free text, the email and SMS layout
//	dispatch.go     the notification.dispatch job
//	handlers.go     the inbox
//	preferences.go  the preferences
//	stream.go       GET /v1/me/events
//	feed.go         the user_events bridge
//	periodic.go     the daily prune and the delivery follow-up
//	queries/        SQL for sqlc; `sqlc generate -f internal/notifications/sqlc.yaml`
//	store/          generated query code (do not edit)
package notifications
