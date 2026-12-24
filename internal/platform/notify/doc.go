// Package notify is how any domain asks for a user to be notified.
//
// A domain does not write notifications, emails or SMS itself. Inside the
// transaction that changes state it enqueues a [Notice]; the notifications domain
// owns the "notification.dispatch" job and turns each notice into an in-app
// notification and, subject to the user's preferences, an email.
//
//	err := notify.Enqueue(ctx, tx, notify.Notice{
//		UserID:    previousLeader,
//		Type:      notify.Outbid,
//		DedupeKey: fmt.Sprintf("%s:%d", auctionID, auctionVersion),
//		Link:      "/lots/" + slug,
//		Data: map[string]any{
//			"auction_id":        auctionID,
//			"lot_title":         "2022 Honda Civic RS",
//			"current_bid_minor": int64(847500000),
//			"currency":          "PKR",
//		},
//	})
//
// # The catalogue
//
// Every notification has a type from the catalogue in this package, and every
// type has a data contract: the keys its Data must and may carry ([Spec]). Enqueue
// rejects an unknown type and a notice that lacks a required key, so a producer
// finds out in its own tests rather than when a template renders blank.
//
// Data carries identifiers and the few facts that were true at the moment of the
// event (an amount, a deadline). The renderer reads everything else from the
// database. Amounts are integer minor units under a key ending in _minor, with the
// ISO 4217 code under "currency"; times are RFC 3339 strings; identifiers are
// UUID strings. Data must never contain confidential values: a key that
// audit.SensitiveKey recognises (a reserve value, a full VIN, an IBAN, a
// credential ...) is refused.
//
// Types marked Mandatory concern account security, money the user owes and its
// deadlines, changes to where proceeds are paid, and disputes. A user cannot
// switch those off.
//
// # Idempotency
//
// DedupeKey names the occurrence, for example the auction and its version. The
// same user, type and key enqueue only one job however often the producer runs,
// which makes it safe to call from retried jobs and webhooks. Use a fresh UUID
// for an event that has no natural key.
package notify
