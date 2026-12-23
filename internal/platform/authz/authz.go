package authz

import (
	"slices"
)

// Staff roles, as stored in staff_roles.role.
const (
	RoleSupport        = "support"
	RoleReviewer       = "reviewer"
	RoleAuctionManager = "auction_manager"
	RoleFinance        = "finance"
	RoleCompliance     = "compliance"
	RoleAdmin          = "admin"
)

// Permission is one thing a member of staff may be allowed to do.
type Permission string

const (
	// Reviews before anything is published.
	ReviewSellers        Permission = "sellers.review"
	ReviewBidders        Permission = "bidders.review"
	ReviewListings       Permission = "listings.review"
	ReviewMedia          Permission = "media.review"
	ViewPrivateDocuments Permission = "documents.view_private"

	// Auctions. A lot that has opened for bidding is cancelled only through a
	// two-person approval.
	ManageAuctions          Permission = "auctions.manage"
	RequestLiveCancellation Permission = "auctions.request_live_cancellation"
	ApproveLiveCancellation Permission = "auctions.approve_live_cancellation"

	// Public interaction.
	ModerateQuestions Permission = "questions.moderate"
	HandleReports     Permission = "reports.handle"
	HandleSupport     Permission = "support.handle"

	// Integrity.
	ReviewSuspiciousBidding Permission = "bidding.review_suspicious"
	HandleDisputes          Permission = "disputes.handle"

	// Money. A payout destination changes only through a two-person approval.
	ManageSettlements              Permission = "settlements.manage"
	IssueRefunds                   Permission = "refunds.issue"
	ReleasePayouts                 Permission = "payouts.release"
	RequestPayoutDestinationChange Permission = "payout_destinations.request_change"
	ApprovePayoutDestinationChange Permission = "payout_destinations.approve_change"

	// People and records.
	ViewUsers    Permission = "users.view"
	SuspendUsers Permission = "users.suspend"
	ViewRecords  Permission = "records.view"
	ViewAuditLog Permission = "audit_log.view"
	ManageStaff  Permission = "staff.manage"
)

// allPermissions is every permission, in the order they are declared.
var allPermissions = []Permission{
	ReviewSellers, ReviewBidders, ReviewListings, ReviewMedia, ViewPrivateDocuments,
	ManageAuctions, RequestLiveCancellation, ApproveLiveCancellation,
	ModerateQuestions, HandleReports, HandleSupport,
	ReviewSuspiciousBidding, HandleDisputes,
	ManageSettlements, IssueRefunds, ReleasePayouts,
	RequestPayoutDestinationChange, ApprovePayoutDestinationChange,
	ViewUsers, SuspendUsers, ViewRecords, ViewAuditLog, ManageStaff,
}

// grants is the role table. A permission that is not listed for a role is denied.
var grants = map[string][]Permission{
	RoleSupport: {
		ViewRecords, ViewUsers, ModerateQuestions, HandleReports, HandleSupport,
	},
	RoleReviewer: {
		ReviewSellers, ReviewBidders, ReviewListings, ReviewMedia, ViewPrivateDocuments,
	},
	RoleAuctionManager: {
		ManageAuctions, RequestLiveCancellation,
	},
	RoleFinance: {
		ManageSettlements, IssueRefunds, ReleasePayouts, RequestPayoutDestinationChange,
	},
	RoleCompliance: {
		ReviewSuspiciousBidding, HandleDisputes, ViewUsers, SuspendUsers, ViewRecords,
		ApproveLiveCancellation, ApprovePayoutDestinationChange,
	},
	RoleAdmin: allPermissions,
}

// Can reports whether any of the roles grants the permission. Unknown roles grant
// nothing.
func Can(roles []string, permission Permission) bool {
	for _, role := range roles {
		if slices.Contains(grants[role], permission) {
			return true
		}
	}
	return false
}

// Permissions returns everything the roles grant together, in declaration order and
// without duplicates. The session endpoint uses it to tell the staff console what to
// show; the server still checks every action.
func Permissions(roles []string) []Permission {
	granted := make([]Permission, 0, len(allPermissions))
	for _, p := range allPermissions {
		if Can(roles, p) {
			granted = append(granted, p)
		}
	}
	return granted
}

// Roles returns every staff role.
func Roles() []string {
	return []string{RoleSupport, RoleReviewer, RoleAuctionManager, RoleFinance, RoleCompliance, RoleAdmin}
}

// IsRole reports whether name is a staff role.
func IsRole(name string) bool {
	_, ok := grants[name]
	return ok
}
