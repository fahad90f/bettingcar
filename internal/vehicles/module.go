// Package vehicles is the vehicles domain: sellers and the vehicles they submit.
//
// It owns seller profiles, seller teams, payout destinations, listings and their
// evidence (condition findings, service records, disclosures, inspections),
// listing reviews and verification labels. Routes:
//
//	/v1/seller/...                 seller profile, team, payout destination, listings
//	/v1/admin/seller-profiles      seller verification
//	/v1/admin/listings             listing review, verifications, inspections
//	/v1/admin/payout-destinations  the first seat of a payout destination approval
//
// # What is confidential, and who is given it
//
//   - Chassis and registration numbers are normalised, encrypted with the keyring
//     and bound to their row; a keyed blind index finds a second listing of the same
//     vehicle without the plaintext. Everyone sees them masked. Only staff who
//     review listings are given the full numbers.
//   - The reserve goes to the seller and to staff who manage auctions; the pickup
//     address to the seller and to staff who review listings. A staff view names
//     what it withheld.
//   - National identity numbers and IBANs are encrypted on arrival and never
//     returned: a response shows their last four characters.
//
// None of these values is written to a log line, an audit entry, a notification
// or a job payload.
//
// # Two people
//
// A payout destination becomes active only through a two-person approval. This
// domain owns the action dualcontrol.ActionChangePayoutDestination and returns its
// executor from ApprovalExecutors; the approval itself is decided in the admin
// domain.
//
// # Files
//
//	module.go         the Module: construction, routes, jobs
//	session.go        the caller of a request, staff guards, audit helpers
//	input.go          optional JSON properties and field validation
//	profile.go        the seller profile
//	team.go           the seller's team
//	payout.go         payout destinations, both sides, and the executor
//	listing_write.go  drafts: create, autosave, delete, the evidence replacements
//	listing_flow.go   preview, estimate, submit, resubmit, withdraw, relist
//	listing_read.go   the seller's reads: list, detail, media
//	listing_view.go   the listing documents and what they are built from
//	completeness.go   what a listing still needs
//	contact.go        contact details in public text
//	crypto.go, iban.go
//	media.go          views of media assets, and the seam to the media domain
//	admin_listings.go the staff side of listings
//	admin_sellers.go  the staff side of seller profiles
//	queries/          SQL for sqlc; `sqlc generate -f internal/vehicles/sqlc.yaml`
//	store/            generated query code (do not edit)
//
// Reading another domain's tables in a query is fine. Writing them is not: call
// the owner through an interface, or enqueue a job.
package vehicles

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
)

// Job kinds and periodic tasks.
const (
	// JobPublishListingMedia is handled by the media domain: it publishes the
	// reviewed photographs of a listing that has just been approved.
	JobPublishListingMedia = "media.publish_listing"

	taskSyncRejectedDestinations  = "vehicles.payout_destinations.sync_rejected"
	syncRejectedDestinationsEvery = time.Minute
)

// Limits of one account.
const (
	// maxDrafts is how many drafts an account may hold at once.
	maxDrafts = 20
	// maxTeamMembers is how many accounts a seller may link.
	maxTeamMembers = 25
	// freshAuthWindow is how recently the seller must have proved who they are to
	// ask for a change of bank account.
	freshAuthWindow = 10 * time.Minute
	// defaultPageSize and maxPageSize are the contract's Page parameters.
	defaultPageSize = 24
	maxPageSize     = 60
)

// Rate limits of this domain's forms, per account, on top of the process-wide
// limit per address.
var (
	// limitSellerWrites covers saving: an autosave fires every few seconds while
	// a seller types, and a runaway client must not write without end.
	limitSellerWrites = ratelimit.Policy{Name: "seller_writes", Limit: 240, Window: time.Minute}
	// limitSellerSubmissions covers the forms that hand something to staff.
	limitSellerSubmissions = ratelimit.Policy{Name: "seller_submissions", Limit: 30, Window: 10 * time.Minute}
	// limitTeamLookup covers adding a team member, whose answer shows whether an
	// email address has an account.
	limitTeamLookup = ratelimit.Policy{Name: "seller_team_lookup", Limit: 20, Window: time.Hour}
	// limitPayoutRequests covers asking for a change of bank account.
	limitPayoutRequests = ratelimit.Policy{Name: "payout_destination_requests", Limit: 6, Window: time.Hour}
)

// errNoRows is what a :one query returns when nothing matches.
var errNoRows = pgx.ErrNoRows

// notFound answers 404 for a record that does not exist or is not the caller's
// to see. The two are deliberately the same answer.
func notFound(what string) error { return apperr.NotFound(what) }

// Module is the vehicles domain.
type Module struct {
	deps platform.Deps
	// lots builds every public shape this domain returns: the preview, the lot
	// card of a published listing and published images.
	lots *lotview.Reader
	// media is the seam to the media domain for the two changes a listing's own
	// life makes to its uploads.
	media ListingMedia
	// slotOrder is the guided photo slots in capture order.
	slotOrder []string
}

var (
	_ platform.Module            = (*Module)(nil)
	_ platform.ApprovalExecutors = (*Module)(nil)
)

// New builds the domain from the platform dependencies.
func New(deps platform.Deps) *Module {
	m := &Module{deps: deps, lots: lotview.New(deps), media: sqlListingMedia{}, slotOrder: []string{}}
	if deps.Market != nil {
		for _, slot := range deps.Market.PhotoSlots {
			m.slotOrder = append(m.slotOrder, slot.Code)
		}
	}
	return m
}

// Register adds the domain's routes.
func (m *Module) Register(r *httpx.Router) {
	limiter := m.deps.Limiter
	perUser := httpx.RateLimit(limiter, ratelimit.APIDefault, httpx.KeyByUser)
	writes := httpx.RateLimit(limiter, limitSellerWrites, httpx.KeyByUser)
	submissions := httpx.RateLimit(limiter, limitSellerSubmissions, httpx.KeyByUser)

	// Everything here is private: nothing may be cached, and nothing works
	// without a session.
	seller := r.Group(httpx.NoStore, authn.RequireUser, perUser)
	save := seller.Group(httpx.RequireJSON, writes)

	seller.Handle("GET /v1/seller/profile", m.getSellerProfile)
	save.Handle("PUT /v1/seller/profile", m.saveSellerProfile)
	seller.Handle("POST /v1/seller/profile/submit", m.submitSellerProfile, authn.RequireVerifiedContact, submissions)

	seller.Handle("GET /v1/seller/team", m.listSellerTeam)
	seller.Handle("POST /v1/seller/team", m.addSellerTeamMember,
		authn.RequireVerifiedEmail, httpx.RequireJSON, httpx.RateLimit(limiter, limitTeamLookup, httpx.KeyByUser))
	seller.Handle("DELETE /v1/seller/team", m.removeSellerTeamMember, writes)

	seller.Handle("GET /v1/seller/payout-destination", m.getPayoutDestination)
	seller.Handle("POST /v1/seller/payout-destination", m.requestPayoutDestination,
		authn.RequireVerifiedEmail, authn.RequireFreshAuth(freshAuthWindow), httpx.RequireJSON,
		httpx.RateLimit(limiter, limitPayoutRequests, httpx.KeyByUser))

	seller.Handle("GET /v1/seller/listings", m.listSellerListings)
	seller.Handle("POST /v1/seller/listings", m.createSellerListing, submissions)
	seller.Handle("GET /v1/seller/listings/{id}", m.getSellerListing)
	save.Handle("PATCH /v1/seller/listings/{id}", m.updateSellerListing)
	seller.Handle("DELETE /v1/seller/listings/{id}", m.deleteSellerListing, writes)
	save.Handle("PUT /v1/seller/listings/{id}/findings", m.replaceListingFindings)
	save.Handle("PUT /v1/seller/listings/{id}/service-records", m.replaceListingServiceRecords)
	save.Handle("PUT /v1/seller/listings/{id}/disclosures", m.replaceListingDisclosures)
	seller.Handle("GET /v1/seller/listings/{id}/media", m.getListingMedia)
	save.Handle("POST /v1/seller/listings/{id}/proceeds-estimate", m.estimateListingProceeds)
	seller.Handle("GET /v1/seller/listings/{id}/preview", m.previewListing)
	seller.Handle("POST /v1/seller/listings/{id}/submit", m.submitListing,
		authn.RequireVerifiedContact, httpx.RequireJSON, submissions)
	seller.Handle("POST /v1/seller/listings/{id}/resubmit", m.resubmitListing,
		authn.RequireVerifiedContact, httpx.RequireJSON, submissions)
	seller.Handle("POST /v1/seller/listings/{id}/withdraw", m.withdrawListing, submissions)
	seller.Handle("POST /v1/seller/listings/{id}/relist", m.relistListing, submissions)

	// Staff. Each route names the permission the contract names; a session
	// without it is answered 403 forbidden, as an account that is not staff is.
	staff := r.Group(httpx.NoStore, perUser)
	reviewSellers := authn.RequireStaff(authz.ReviewSellers)
	reviewListings := authn.RequireStaff(authz.ReviewListings)
	readListings := requireStaffAny(authz.ReviewListings, authz.ManageAuctions, authz.ViewRecords)

	staff.Handle("GET /v1/admin/seller-profiles", m.listAdminSellerProfiles, reviewSellers)
	staff.Handle("GET /v1/admin/seller-profiles/{user_id}", m.getAdminSellerProfile, reviewSellers)
	staff.Handle("POST /v1/admin/seller-profiles/{user_id}/decision", m.decideAdminSellerProfile, reviewSellers, httpx.RequireJSON)

	staff.Handle("GET /v1/admin/listings", m.listAdminListings, readListings)
	staff.Handle("GET /v1/admin/listings/{id}", m.getAdminListing, readListings)
	staff.Handle("POST /v1/admin/listings/{id}/review", m.reviewAdminListing, reviewListings, httpx.RequireJSON)
	staff.Handle("PUT /v1/admin/listings/{id}/verifications", m.setAdminListingVerifications, reviewListings, httpx.RequireJSON)
	staff.Handle("POST /v1/admin/listings/{id}/inspections", m.createAdminListingInspection, reviewListings, httpx.RequireJSON)
	staff.Handle("PUT /v1/admin/listings/{id}/findings", m.setAdminListingFindings, reviewListings, httpx.RequireJSON)

	staff.Handle("GET /v1/admin/payout-destinations", m.listAdminPayoutDestinations,
		requireStaffAny(authz.RequestPayoutDestinationChange, authz.ApprovePayoutDestinationChange))
	staff.Handle("POST /v1/admin/payout-destinations/{id}/request-approval", m.requestAdminPayoutDestinationApproval,
		authn.RequireStaff(authz.RequestPayoutDestinationChange), httpx.RequireJSON)
}

// RegisterJobs adds the domain's job handlers and periodic tasks.
func (m *Module) RegisterJobs(reg *jobs.Registry) {
	// A rejected approval closes the destination it was for. The read paths bring
	// the status in line as they go; this task does it for a seller who is not
	// looking, so that the notification is not left waiting for them to look.
	reg.Periodic(taskSyncRejectedDestinations, syncRejectedDestinationsEvery, func(ctx context.Context) error {
		return m.syncRejectedDestinations(ctx, nil)
	})
}

// Background returns the loops the worker process runs for this domain. It has
// none: nothing here happens on a clock except the periodic task above.
func (m *Module) Background() []func(ctx context.Context) error {
	return nil
}

// ApprovalExecutors returns the two-person actions this domain carries out;
// internal/app registers them with dualcontrol.
func (m *Module) ApprovalExecutors() map[dualcontrol.Action]dualcontrol.Executor {
	return map[dualcontrol.Action]dualcontrol.Executor{
		dualcontrol.ActionChangePayoutDestination: m.activatePayoutDestination,
	}
}
