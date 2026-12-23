package audit

// Action names are "<subject>.<past participle>" in lower snake case. These cover
// the events every domain is expected to record; a domain may add its own names
// in the same style. Names ending in an access verb (see RequiresReason) denote
// read-only records.
const (
	// Bid decisions. The actor is the bidder; rejections decided under the
	// auction lock are recorded as well as acceptances.
	ActionBidAccepted = "bid.accepted"
	ActionBidRejected = "bid.rejected"

	// Auction lifecycle.
	ActionAuctionCreated   = "auction.created"
	ActionAuctionPublished = "auction.published"
	ActionAuctionStarted   = "auction.started"
	ActionAuctionClosed    = "auction.closed"
	ActionAuctionCancelled = "auction.cancelled"

	// Reviews of listings, sellers, bidders and media.
	ActionListingSubmitted        = "listing.submitted"
	ActionListingApproved         = "listing.approved"
	ActionListingChangesRequested = "listing.changes_requested"
	ActionListingRejected         = "listing.rejected"
	ActionListingVerified         = "listing.verification_recorded"
	ActionSellerVerified          = "seller.verified"
	ActionSellerRejected          = "seller.rejected"
	ActionSellerSuspended         = "seller.suspended"
	ActionBidderApproved          = "bidder.approved"
	ActionBidderRejected          = "bidder.rejected"
	ActionBidderSuspended         = "bidder.suspended"
	ActionMediaPublished          = "media.published"
	ActionMediaRejected           = "media.rejected"
	ActionMediaRedacted           = "media.redacted"
	ActionMediaRemoved            = "media.removed"

	// Access to private documents and records. Read-only: no reason required.
	ActionDocumentAccessed = "document.accessed"
	ActionRecordViewed     = "record.viewed"
	ActionAuditLogExported = "audit_log.exported"

	// Payments and settlements.
	ActionSettlementOpened    = "settlement.opened"
	ActionSettlementCompleted = "settlement.completed"
	ActionSettlementCancelled = "settlement.cancelled"
	ActionPaymentOrderCreated = "payment.order_created"
	ActionPaymentSucceeded    = "payment.succeeded"
	ActionPaymentFailed       = "payment.failed"
	ActionPaymentRefunded     = "payment.refunded"
	ActionPaymentMismatch     = "payment.mismatch"

	// Payouts of seller proceeds and the destinations they are sent to.
	ActionPayoutHeld                 = "payout.held"
	ActionPayoutReleased             = "payout.released"
	ActionPayoutDestinationRequested = "payout_destination.requested"
	ActionPayoutDestinationActivated = "payout_destination.activated"
	ActionPayoutDestinationRejected  = "payout_destination.rejected"

	// Two-person approvals.
	ActionApprovalRequested = "approval.requested"
	ActionApprovalApproved  = "approval.approved"
	ActionApprovalRejected  = "approval.rejected"
	ActionApprovalWithdrawn = "approval.withdrawn"
	ActionApprovalExpired   = "approval.expired"

	// Review cases.
	ActionCaseOpened    = "case.opened"
	ActionCaseAssigned  = "case.assigned"
	ActionCaseResolved  = "case.resolved"
	ActionCaseDismissed = "case.dismissed"

	// Account standing and staff roles.
	ActionUserSuspended    = "user.suspended"
	ActionUserReinstated   = "user.reinstated"
	ActionUserClosed       = "user.closed"
	ActionStaffRoleGranted = "staff.role_granted"
	ActionStaffRoleRevoked = "staff.role_revoked"
)

// Target types name the kind of record an entry is about. The target id is that
// record's primary key as text.
const (
	TargetAuction           = "auction"
	TargetBid               = "bid"
	TargetListing           = "listing"
	TargetMediaAsset        = "media_asset"
	TargetUser              = "user"
	TargetSellerProfile     = "seller_profile"
	TargetBidderProfile     = "bidder_profile"
	TargetSettlement        = "settlement"
	TargetPaymentOrder      = "payment_order"
	TargetPayoutDestination = "payout_destination"
	TargetApproval          = "dual_approval"
	TargetCase              = "case"
)
