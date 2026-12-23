package notifications

import (
	"github.com/fahad90f/bettingcar/internal/platform/notify"
)

// Groups of the preferences page, as the contract's NotificationGroup lists them.
const (
	groupBidding = "bidding"
	groupSelling = "selling"
	groupSales   = "sales"
	groupAccount = "account"
)

// The two sides of a sale, as a dispute's opened_by names them.
const (
	roleBuyer  = "buyer"
	roleSeller = "seller"
)

// typeInfo is everything this domain knows about one notification type beyond the
// data contract in package notify: how the preferences page presents it, who is
// expected to enqueue it, which data keys its texts read, whether it is also sent
// as a text message, and its wording.
type typeInfo struct {
	Group       string
	Label       string
	Description string
	// Producer is the domain that enqueues the type.
	Producer string
	// Uses lists the data keys the texts read. A key that is not listed is
	// invisible to the wording (see facts), and every key listed is one the
	// catalogue declares for the type.
	Uses []string
	// SMS is true for a type that is also sent as a text message. Neither the
	// catalogue nor the API contract names such a type, so it is false throughout:
	// notifications travel in the app and by email only. The dispatch and the
	// wording for a text message exist and are tested, so switching a type on is
	// this one field.
	SMS     bool
	compose func(facts) wording
}

// types describes every type of the catalogue. The package documentation carries
// the same table for the other domains; a test keeps the two identical.
var types = map[notify.Type]typeInfo{
	notify.Outbid: {
		Group: groupBidding, Label: "Outbid",
		Description: "When another bidder beats your leading bid.",
		Producer:    "bidding",
		Uses:        []string{"auction_id", "lot_number", "lot_title", "current_bid_minor", "currency", "ends_at"},
		compose:     outbid,
	},
	notify.ClosingSoon: {
		Group: groupBidding, Label: "Closing soon",
		Description: "Shortly before the deadline of a lot you watch or have bid on.",
		Producer:    "bidding",
		Uses:        []string{"auction_id", "ends_at", "lot_number", "lot_title", "current_bid_minor", "currency"},
		compose:     closingSoon,
	},
	notify.AuctionWon: {
		Group: groupBidding, Label: "Auction won",
		Description: "When a lot closes with your bid as the winner. It starts the payment window.",
		Producer:    "bidding",
		Uses: []string{"auction_id", "settlement_id", "lot_number", "lot_title", "amount_minor", "total_minor",
			"currency", "payment_due_at"},
		compose: auctionWon,
	},
	notify.AuctionLost: {
		Group: groupBidding, Label: "Auction lost",
		Description: "When a lot you bid on closes and your bid did not win.",
		Producer:    "bidding",
		Uses:        []string{"auction_id", "lot_number", "lot_title", "final_amount_minor", "currency"},
		compose:     auctionLost,
	},
	notify.AuctionSoldSeller: {
		Group: groupSelling, Label: "Lot sold",
		Description: "When your lot closes with a sale.",
		Producer:    "bidding",
		Uses:        []string{"auction_id", "settlement_id", "lot_number", "lot_title", "amount_minor", "currency"},
		compose:     auctionSoldSeller,
	},
	notify.AuctionUnsoldSeller: {
		Group: groupSelling, Label: "Lot not sold",
		Description: "When your lot closes without a sale.",
		Producer:    "bidding",
		Uses:        []string{"auction_id", "result", "lot_number", "lot_title", "highest_bid_minor", "currency"},
		compose:     auctionUnsoldSeller,
	},
	notify.AuctionCancelled: {
		Group: groupSales, Label: "Auction cancelled",
		Description: "When a lot you are selling, bidding on or watching is cancelled.",
		Producer:    "bidding",
		Uses:        []string{"auction_id", "lot_number", "lot_title", "reason"},
		compose:     auctionCancelled,
	},
	notify.PaymentDue: {
		Group: groupSales, Label: "Payment due",
		Description: "A reminder before the payment deadline of a lot you won.",
		Producer:    "settlement",
		Uses:        []string{"settlement_id", "payment_due_at", "auction_id", "lot_number", "lot_title", "total_minor", "currency"},
		compose:     paymentDue,
	},
	notify.PaymentReceived: {
		Group: groupSales, Label: "Payment received",
		Description: "When the buyer's payment for a sale is confirmed.",
		Producer:    "settlement",
		Uses:        []string{"settlement_id", "auction_id", "lot_title", "amount_minor", "currency", "paid_at"},
		compose:     paymentReceived,
	},
	notify.PaymentFailed: {
		Group: groupSales, Label: "Payment failed",
		Description: "When a payment attempt fails and the amount is still owed.",
		Producer:    "settlement",
		Uses: []string{"settlement_id", "auction_id", "lot_title", "total_minor", "currency", "payment_due_at",
			"failure_reason"},
		compose: paymentFailed,
	},
	notify.PaymentOverdue: {
		Group: groupSales, Label: "Payment overdue",
		Description: "When the payment deadline of a lot you won passes unpaid.",
		Producer:    "settlement",
		Uses:        []string{"settlement_id", "payment_due_at", "auction_id", "lot_title", "total_minor", "currency"},
		compose:     paymentOverdue,
	},
	notify.HandoverUpdate: {
		Group: groupSales, Label: "Handover updates",
		Description: "When a step of the handover needs you or has moved on.",
		Producer:    "settlement",
		// The note of the other party is never repeated: it may hold an address or
		// a phone number, which the sale's own page shows once the rules allow.
		Uses:    []string{"settlement_id", "step", "status", "due_at", "lot_title"},
		compose: handoverUpdate,
	},
	notify.ListingSubmitted: {
		Group: groupSelling, Label: "Listing received",
		Description: "When we receive a listing you submitted for review.",
		Producer:    "vehicles",
		Uses:        []string{"listing_id", "vehicle_title"},
		compose:     listingSubmitted,
	},
	notify.ListingChangesRequested: {
		Group: groupSelling, Label: "Changes requested",
		Description: "When a reviewer asks for changes to your listing.",
		Producer:    "vehicles",
		Uses:        []string{"listing_id", "vehicle_title", "reason", "items_count"},
		compose:     listingChangesRequested,
	},
	notify.ListingApproved: {
		Group: groupSelling, Label: "Listing approved",
		Description: "When your listing passes review.",
		Producer:    "vehicles",
		Uses:        []string{"listing_id", "vehicle_title"},
		compose:     listingApproved,
	},
	notify.ListingRejected: {
		Group: groupSelling, Label: "Listing not accepted",
		Description: "When your listing is not accepted for auction.",
		Producer:    "vehicles",
		Uses:        []string{"listing_id", "vehicle_title", "reason"},
		compose:     listingRejected,
	},
	notify.ListingScheduled: {
		Group: groupSelling, Label: "Auction scheduled",
		Description: "When your lot is published with its auction times.",
		Producer:    "bidding",
		Uses:        []string{"listing_id", "auction_id", "starts_at", "ends_at", "lot_number", "lot_title"},
		compose:     listingScheduled,
	},
	notify.QuestionReceived: {
		Group: groupSelling, Label: "Question received",
		Description: "When a buyer's question about your lot is waiting for your answer.",
		Producer:    "auctions",
		Uses:        []string{"auction_id", "lot_number", "lot_title"},
		compose:     questionReceived,
	},
	notify.QuestionAnswered: {
		Group: groupBidding, Label: "Question answered",
		Description: "When the seller answers a question you asked.",
		Producer:    "auctions",
		Uses:        []string{"auction_id", "lot_number", "lot_title"},
		compose:     questionAnswered,
	},
	notify.ViewingRequestReceived: {
		Group: groupSelling, Label: "Viewing request received",
		Description: "When a buyer asks to view your vehicle.",
		Producer:    "auctions",
		Uses:        []string{"auction_id", "lot_title", "preferred_window"},
		compose:     viewingRequestReceived,
	},
	notify.ViewingRequestUpdated: {
		Group: groupBidding, Label: "Viewing request answered",
		Description: "When the seller confirms, declines or cancels a viewing you asked for.",
		Producer:    "auctions",
		// The seller's note is never repeated, for the same reason as a handover note.
		Uses:    []string{"auction_id", "status", "lot_title"},
		compose: viewingRequestUpdated,
	},
	notify.BidderApproved: {
		Group: groupAccount, Label: "Bidder application approved",
		Description: "When your application to bid is approved.",
		Producer:    "identity",
		Uses:        []string{"bid_limit_minor", "currency"},
		compose:     bidderApproved,
	},
	notify.BidderRejected: {
		Group: groupAccount, Label: "Bidder application not approved",
		Description: "When your application to bid is not approved.",
		Producer:    "identity",
		Uses:        []string{"reason"},
		compose:     bidderRejected,
	},
	notify.SellerVerified: {
		Group: groupAccount, Label: "Seller profile verified",
		Description: "When your seller profile is verified.",
		Producer:    "vehicles",
		compose:     sellerVerified,
	},
	notify.SellerRejected: {
		Group: groupAccount, Label: "Seller profile not verified",
		Description: "When your seller profile is not verified.",
		Producer:    "vehicles",
		Uses:        []string{"reason"},
		compose:     sellerRejected,
	},
	notify.WatchlistStarting: {
		Group: groupBidding, Label: "Watched lot opening",
		Description: "Shortly before bidding opens on a lot you watch.",
		Producer:    "auctions",
		Uses:        []string{"auction_id", "starts_at", "lot_number", "lot_title"},
		compose:     watchlistStarting,
	},
	notify.SavedSearchMatch: {
		Group: groupBidding, Label: "Saved search matches",
		Description: "When new lots match one of your saved searches.",
		Producer:    "auctions",
		Uses:        []string{"saved_search_id", "search_name", "auction_id", "lot_title", "match_count"},
		compose:     savedSearchMatch,
	},
	notify.DisputeOpened: {
		Group: groupSales, Label: "Dispute opened",
		Description: "When a dispute is opened on a sale you are part of.",
		Producer:    "settlement",
		Uses:        []string{"settlement_id", "case_number", "lot_title", "opened_by"},
		compose:     disputeOpened,
	},
	notify.DisputeResolved: {
		Group: groupSales, Label: "Dispute decided",
		Description: "When a dispute on a sale you are part of is decided.",
		Producer:    "settlement",
		Uses:        []string{"settlement_id", "case_number", "lot_title", "outcome"},
		compose:     disputeResolved,
	},
	notify.PayoutReleased: {
		Group: groupSelling, Label: "Proceeds released",
		Description: "When the proceeds of a sale are paid out to you.",
		Producer:    "settlement",
		// No bank detail is repeated: not the account's last characters and not
		// the transfer reference.
		Uses:    []string{"settlement_id", "amount_minor", "currency"},
		compose: payoutReleased,
	},
	notify.PayoutDestinationDecided: {
		Group: groupSelling, Label: "Payout destination decided",
		Description: "When a new payout destination you asked for is activated or rejected.",
		Producer:    "vehicles",
		Uses:        []string{"decision", "reason"},
		compose:     payoutDestinationDecided,
	},
	notify.AccountSecurity: {
		Group: groupAccount, Label: "Account security",
		Description: "When your password, your sign-in methods or your sessions change, and on a new sign-in.",
		Producer:    "identity",
		Uses:        []string{"event", "occurred_at", "ip", "device"},
		compose:     accountSecurity,
	},
}

// channelNames lists the channels a type travels on, for the table.
func (t typeInfo) channelNames() []string {
	names := []string{"in-app", "email"}
	if t.SMS {
		names = append(names, "sms")
	}
	return names
}
