// Package authz maps staff roles to the capabilities they grant.
//
// A member of staff holds one or more roles (rows in staff_roles). Handlers never
// test for a role: they ask whether the session's roles grant a [Permission], and
// the single table in this package answers. Anything the table does not grant is
// denied.
//
//	support          read records and users, moderate questions, handle reports and support requests
//	reviewer         review sellers, bidders, listings and media; view private documents
//	auction_manager  manage auctions; request cancellation of a live lot
//	finance          manage settlements, refunds and payouts; request payout destination changes
//	compliance       review suspicious bidding, handle disputes, suspend users, give second approvals
//	admin            everything, including staff roles and the audit log
//
// Two-person actions are split on purpose: the role that requests a live
// cancellation or a payout destination change is not the role that approves it, and
// even an admin, who holds both permissions, cannot fill both seats of one approval
// (package dualcontrol and the database enforce that).
//
// Members of the public have no roles and therefore no permissions. Authentication,
// MFA and the staff session rules live in package authn.
package authz
