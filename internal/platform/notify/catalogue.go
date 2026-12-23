package notify

import "slices"

// Type identifies a kind of notification. The values are stored in
// notifications.type and notification_preferences.type.
type Type string

// The notification types. Each constant is the CamelCase form of its value. Who
// receives a type, when, and what its Data carries is recorded in the catalogue:
// see Lookup and Catalogue.
const (
	// Bidding, for buyers.
	Outbid                Type = "outbid"
	ClosingSoon           Type = "closing_soon"
	AuctionWon            Type = "auction_won"
	AuctionLost           Type = "auction_lost"
	WatchlistStarting     Type = "watchlist_starting"
	SavedSearchMatch      Type = "saved_search_match"
	QuestionAnswered      Type = "question_answered"
	ViewingRequestUpdated Type = "viewing_request_updated"

	// Selling, for sellers.
	AuctionSoldSeller        Type = "auction_sold_seller"
	AuctionUnsoldSeller      Type = "auction_unsold_seller"
	ListingSubmitted         Type = "listing_submitted"
	ListingChangesRequested  Type = "listing_changes_requested"
	ListingApproved          Type = "listing_approved"
	ListingRejected          Type = "listing_rejected"
	ListingScheduled         Type = "listing_scheduled"
	QuestionReceived         Type = "question_received"
	ViewingRequestReceived   Type = "viewing_request_received"
	PayoutReleased           Type = "payout_released"
	PayoutDestinationDecided Type = "payout_destination_decided"

	// Both sides of a lot or a sale.
	AuctionCancelled Type = "auction_cancelled"
	PaymentDue       Type = "payment_due"
	PaymentReceived  Type = "payment_received"
	PaymentFailed    Type = "payment_failed"
	PaymentOverdue   Type = "payment_overdue"
	HandoverUpdate   Type = "handover_update"
	DisputeOpened    Type = "dispute_opened"
	DisputeResolved  Type = "dispute_resolved"

	// The account itself.
	BidderApproved  Type = "bidder_approved"
	BidderRejected  Type = "bidder_rejected"
	SellerVerified  Type = "seller_verified"
	SellerRejected  Type = "seller_rejected"
	AccountSecurity Type = "account_security"
)

// Field is one key of a notification's Data.
type Field struct {
	Name     string
	Required bool
	// Description says what the value is and the form it takes.
	Description string
}

// Spec is the contract of one notification type.
type Spec struct {
	Type Type
	// Summary says who receives the notification and when.
	Summary string
	// Mandatory types are always delivered: the user cannot switch them off in
	// their notification preferences.
	Mandatory bool
	// Fields lists the Data keys producers must (Required) and may supply.
	// Producers may add further keys; renderers must not depend on them.
	Fields []Field
}

// Catalogue returns the contract of every notification type, in a stable order.
func Catalogue() []Spec {
	specs := slices.Clone(catalogue)
	for i := range specs {
		specs[i].Fields = slices.Clone(specs[i].Fields)
	}
	return specs
}

// Lookup returns the contract of t.
func Lookup(t Type) (Spec, bool) {
	i, known := index[t]
	if !known {
		return Spec{}, false
	}
	spec := catalogue[i]
	spec.Fields = slices.Clone(spec.Fields)
	return spec, true
}

// Valid reports whether t is in the catalogue.
func (t Type) Valid() bool {
	_, known := index[t]
	return known
}

// Mandatory reports whether users are barred from switching t off. It is false
// for a type that is not in the catalogue.
func (t Type) Mandatory() bool {
	i, known := index[t]
	return known && catalogue[i].Mandatory
}

var index = func() map[Type]int {
	m := make(map[Type]int, len(catalogue))
	for i, spec := range catalogue {
		if _, duplicate := m[spec.Type]; duplicate {
			panic("notify: catalogue lists " + string(spec.Type) + " twice")
		}
		m[spec.Type] = i
	}
	return m
}()

func required(name, description string) Field {
	return Field{Name: name, Required: true, Description: description}
}

func optional(name, description string) Field {
	return Field{Name: name, Description: description}
}

// Fields shared by many types.
var (
	auctionID    = required("auction_id", "UUID of the auction")
	auctionIDOpt = optional("auction_id", "UUID of the auction")
	listingID    = required("listing_id", "UUID of the listing")
	settlementID = required("settlement_id", "UUID of the settlement")
	lotNumber    = optional("lot_number", "lot number, an integer")
	lotTitle     = optional("lot_title", `vehicle name as shown on the lot, e.g. "2022 Honda Civic RS"`)
	vehicleTitle = optional("vehicle_title", `vehicle name of a listing that may not have a lot yet`)
	currency     = optional("currency", "ISO 4217 code of every _minor amount in the notice")
	reason       = optional("reason", "the reason given to the user, in plain words")
)

var catalogue = []Spec{
	{
		Type:    Outbid,
		Summary: "To a buyer whose leading bid has just been beaten.",
		Fields: []Field{
			auctionID, lotNumber, lotTitle,
			optional("current_bid_minor", "the bid that now leads, in minor units"), currency,
			optional("ends_at", "the deadline at the time of the bid, RFC 3339"),
		},
	},
	{
		Type:    ClosingSoon,
		Summary: "To buyers watching or bidding on a lot shortly before its deadline.",
		Fields: []Field{
			auctionID, required("ends_at", "the current deadline, RFC 3339"), lotNumber, lotTitle,
			optional("current_bid_minor", "the leading bid, in minor units"), currency,
		},
	},
	{
		Type:      AuctionWon,
		Summary:   "To the winning buyer when the lot closes as sold. It starts the payment window.",
		Mandatory: true,
		Fields: []Field{
			auctionID, optional("settlement_id", "UUID of the settlement opened for the sale"), lotNumber, lotTitle,
			optional("amount_minor", "the winning bid, in minor units"),
			optional("total_minor", "the total payable including buyer fees, in minor units"), currency,
			optional("payment_due_at", "the payment deadline, RFC 3339"),
		},
	},
	{
		Type:    AuctionLost,
		Summary: "To buyers who bid on a lot that closed without them winning.",
		Fields: []Field{
			auctionID, lotNumber, lotTitle,
			optional("final_amount_minor", "the highest bid, in minor units"), currency,
		},
	},
	{
		Type:    AuctionSoldSeller,
		Summary: "To the seller when their lot closes as sold.",
		Fields: []Field{
			auctionID, optional("settlement_id", "UUID of the settlement opened for the sale"), lotNumber, lotTitle,
			optional("amount_minor", "the winning bid, in minor units"), currency,
		},
	},
	{
		Type:    AuctionUnsoldSeller,
		Summary: "To the seller when their lot closes without a sale.",
		Fields: []Field{
			auctionID, required("result", `"unsold_no_bids" or "unsold_reserve_not_met"`), lotNumber, lotTitle,
			optional("highest_bid_minor", "the highest bid received, in minor units"), currency,
		},
	},
	{
		Type:    AuctionCancelled,
		Summary: "To the seller, bidders and watchers of a lot that was cancelled.",
		Fields:  []Field{auctionID, lotNumber, lotTitle, reason},
	},
	{
		Type:      PaymentDue,
		Summary:   "To the buyer as a reminder before the payment deadline.",
		Mandatory: true,
		Fields: []Field{
			settlementID, required("payment_due_at", "the payment deadline, RFC 3339"), auctionIDOpt, lotNumber, lotTitle,
			optional("total_minor", "the total payable, in minor units"), currency,
		},
	},
	{
		Type:    PaymentReceived,
		Summary: "To the buyer, and to the seller, when the buyer's payment is confirmed.",
		Fields: []Field{
			settlementID, auctionIDOpt, lotTitle,
			optional("amount_minor", "the amount received, in minor units"), currency,
			optional("paid_at", "when the payment was confirmed, RFC 3339"),
		},
	},
	{
		Type:      PaymentFailed,
		Summary:   "To the buyer when a payment attempt fails and the amount is still owed.",
		Mandatory: true,
		Fields: []Field{
			settlementID, auctionIDOpt, lotTitle,
			optional("total_minor", "the total still payable, in minor units"), currency,
			optional("payment_due_at", "the payment deadline, RFC 3339"),
			optional("failure_reason", "why the attempt failed, in words safe to show the buyer"),
		},
	},
	{
		Type:      PaymentOverdue,
		Summary:   "To the buyer when the payment deadline has passed unpaid.",
		Mandatory: true,
		Fields: []Field{
			settlementID, required("payment_due_at", "the deadline that was missed, RFC 3339"), auctionIDOpt, lotTitle,
			optional("total_minor", "the total payable, in minor units"), currency,
		},
	},
	{
		Type:    HandoverUpdate,
		Summary: "To the buyer or seller when a handover step needs them or has moved on.",
		Fields: []Field{
			settlementID, required("step", "handover step code, e.g. pickup_arranged"),
			optional("status", "the step's new status"), optional("due_at", "when the step is due, RFC 3339"), lotTitle,
			optional("note", "a note from the other party or staff"),
		},
	},
	{
		Type:    ListingSubmitted,
		Summary: "To the seller, confirming that a listing was received for review.",
		Fields:  []Field{listingID, vehicleTitle},
	},
	{
		Type:    ListingChangesRequested,
		Summary: "To the seller when a reviewer asks for changes to a listing.",
		Fields:  []Field{listingID, vehicleTitle, reason, optional("items_count", "number of itemised requests, an integer")},
	},
	{
		Type:    ListingApproved,
		Summary: "To the seller when a listing passes review.",
		Fields:  []Field{listingID, vehicleTitle},
	},
	{
		Type:    ListingRejected,
		Summary: "To the seller when a listing is rejected.",
		Fields:  []Field{listingID, vehicleTitle, reason},
	},
	{
		Type:    ListingScheduled,
		Summary: "To the seller when their lot is published with its auction times.",
		Fields: []Field{
			listingID, auctionID, required("starts_at", "when bidding opens, RFC 3339"),
			optional("ends_at", "the scheduled end, RFC 3339"), lotNumber, lotTitle,
		},
	},
	{
		Type:    QuestionReceived,
		Summary: "To the seller when a published question about their lot awaits an answer.",
		Fields:  []Field{auctionID, required("question_id", "UUID of the question"), lotNumber, lotTitle},
	},
	{
		Type:    QuestionAnswered,
		Summary: "To the buyer who asked, when the answer to their question is published.",
		Fields:  []Field{auctionID, required("question_id", "UUID of the question"), lotNumber, lotTitle},
	},
	{
		Type:    ViewingRequestReceived,
		Summary: "To the seller when a buyer asks to view the vehicle.",
		Fields: []Field{
			auctionID, required("viewing_request_id", "UUID of the viewing request"), lotTitle,
			optional("preferred_window", "the time window the buyer proposed"),
		},
	},
	{
		Type:    ViewingRequestUpdated,
		Summary: "To the buyer when the seller confirms, declines or cancels a viewing.",
		Fields: []Field{
			auctionID, required("viewing_request_id", "UUID of the viewing request"),
			required("status", `"confirmed", "declined" or "cancelled"`), lotTitle,
			optional("response_note", "the seller's note"),
		},
	},
	{
		Type:    BidderApproved,
		Summary: "To a user whose bidder application was approved.",
		Fields:  []Field{optional("bid_limit_minor", "a personal bid limit, in minor units, when one was set"), currency},
	},
	{
		Type:    BidderRejected,
		Summary: "To a user whose bidder application was rejected.",
		Fields:  []Field{reason},
	},
	{
		Type:    SellerVerified,
		Summary: "To a seller whose profile was verified.",
	},
	{
		Type:    SellerRejected,
		Summary: "To a seller whose profile was rejected.",
		Fields:  []Field{reason},
	},
	{
		Type:    WatchlistStarting,
		Summary: "To users watching a lot when its bidding is about to open.",
		Fields:  []Field{auctionID, required("starts_at", "when bidding opens, RFC 3339"), lotNumber, lotTitle},
	},
	{
		Type:    SavedSearchMatch,
		Summary: "To the owner of a saved search when new lots match it.",
		Fields: []Field{
			required("saved_search_id", "UUID of the saved search"), optional("search_name", "the name the user gave it"),
			auctionIDOpt, lotTitle, optional("match_count", "how many new lots matched, an integer"),
		},
	},
	{
		Type:      DisputeOpened,
		Summary:   "To both parties of a sale when a dispute is opened on it.",
		Mandatory: true,
		Fields: []Field{
			settlementID, required("case_id", "UUID of the dispute case"),
			optional("case_number", "the case number, an integer"), lotTitle,
			optional("opened_by", `"buyer", "seller" or "staff"`),
		},
	},
	{
		Type:      DisputeResolved,
		Summary:   "To both parties of a sale when its dispute is decided.",
		Mandatory: true,
		Fields: []Field{
			settlementID, required("case_id", "UUID of the dispute case"),
			optional("case_number", "the case number, an integer"), lotTitle,
			optional("outcome", "the decision, in words safe to show both parties"),
		},
	},
	{
		Type:    PayoutReleased,
		Summary: "To the seller when the proceeds of a sale are released.",
		Fields: []Field{
			settlementID, optional("amount_minor", "the net proceeds, in minor units"), currency,
			optional("iban_last4", "last four characters of the destination IBAN"),
			optional("payout_reference", "the transfer reference"),
		},
	},
	{
		Type:      PayoutDestinationDecided,
		Summary:   "To the seller when a new payout destination is activated or rejected.",
		Mandatory: true,
		Fields: []Field{
			required("payout_destination_id", "UUID of the payout destination"),
			required("decision", `"activated" or "rejected"`),
			optional("iban_last4", "last four characters of the IBAN"), optional("bank_name", "the bank's name"), reason,
		},
	},
	{
		Type:      AccountSecurity,
		Summary:   "To the account holder when something security-relevant happens to the account.",
		Mandatory: true,
		Fields: []Field{
			required("event", "what happened, e.g. password_changed, new_sign_in, mfa_disabled, passkey_added"),
			optional("occurred_at", "when it happened, RFC 3339"),
			optional("ip", "the address it came from"), optional("device", "a short description of the browser or device"),
		},
	},
}
