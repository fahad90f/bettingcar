// Package casework keeps the review cases staff work through (reports, suspicious
// bidding, disputes, settlement exceptions, default reviews and support requests)
// and the timeline of each case, over the cases and case_events tables.
//
// Any domain opens a case when something needs a person:
//
//	c, created, err := cases.Open(ctx, tx, casework.OpenInput{
//		Type:         casework.TypeSuspiciousBidding,
//		Title:        "Two accounts trade the lead on Lot 024",
//		AuctionID:    &auctionID,
//		Priority:     casework.PriorityHigh,
//		OpenedByKind: casework.ActorSystem,
//		DedupeKey:    "suspicious_bidding:" + auctionID.String() + ":alternating",
//	})
//
// Staff then assign it, move it between the open states, add notes and messages,
// and finally resolve or dismiss it. Everything that happens to a case is appended
// to its timeline, which the database keeps append-only.
//
// # Resolving
//
// A resolution needs a reason and often has consequences that belong to another
// domain: releasing a settlement from its dispute hold, closing bidding flags.
// The owning domain registers a resolver for its case type, and Resolve runs it
// in the same transaction, before marking the case, so the case and its
// consequences commit together or not at all. Disputes, default reviews,
// settlement exceptions and suspicious-bidding cases cannot be resolved until
// their resolver is registered; reports and support requests need none.
//
// # Transactions
//
// Open and AddEvent are single statements and accept a pool or a transaction.
// Assign, SetStatus and Resolve read, check and write, so they take a pgx.Tx.
// The typed errors (ErrNotFound, ErrClosed, ErrReasonRequired, ErrNoResolver,
// ErrNotStaff, ErrInvalid) are returned without raising an error in the
// database, so the caller's transaction stays usable.
//
// Who may see or change a case is authorisation and is decided by the caller.
// Events carry a VisibleToParties flag; everything else on a case is for staff.
package casework
