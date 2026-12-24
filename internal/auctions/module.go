package auctions

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/auctions/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
)

// Rate limits of this domain's forms, per signed-in account. They are separate
// from ratelimit.SupportForm, which the report form shares with the support form
// per client address: a buyer who asks about several lots in an evening must not
// use up the allowance of the seller who answers them, nor the other way round.
var (
	// A question is read by a person before it is published.
	askQuestionLimit = ratelimit.Policy{Name: "auctions_question", Limit: 10, Window: time.Hour}
	// A viewing request reaches the seller directly.
	viewingRequestLimit = ratelimit.Policy{Name: "auctions_viewing_request", Limit: 10, Window: time.Hour}
	// Answers and replies by the seller of a lot.
	sellerReplyLimit = ratelimit.Policy{Name: "auctions_seller_reply", Limit: 60, Window: time.Hour}
	// Changes to the watchlist and to saved searches.
	buyerToolsLimit = ratelimit.Policy{Name: "auctions_buyer_tools", Limit: 120, Window: time.Minute}
	// Moderation decisions, per member of staff.
	moderationLimit = ratelimit.Policy{Name: "auctions_moderation", Limit: 240, Window: time.Minute}
	// Fee estimates, per account or, for a visitor, per client address. They have
	// their own allowance so that a calculator on a page can never use up the bid
	// quotes of the person looking at it (ratelimit.Quote).
	estimateLimit = ratelimit.Policy{Name: "auctions_fee_estimate", Limit: 60, Window: time.Minute}
)

// cachePublic is the Cache-Control of the four reads that carry no price and are
// the same for every caller. See the package comment.
const cachePublic = "public, max-age=300"

// Module is the auctions domain.
type Module struct {
	deps platform.Deps
	lots *lotview.Reader
}

var _ platform.Module = (*Module)(nil)

// New builds the domain from the platform dependencies.
func New(deps platform.Deps) *Module {
	return &Module{deps: deps, lots: lotview.New(deps)}
}

// Register adds the domain's routes. The router already authenticates the session
// and checks the CSRF token of every state-changing request (internal/app).
func (m *Module) Register(r *httpx.Router) {
	limit := func(policy ratelimit.Policy, key httpx.KeyFunc) httpx.Middleware {
		return httpx.RateLimit(m.deps.Limiter, policy, key)
	}

	// Reference data without prices. Each handler marks its own success cacheable;
	// see the package comment.
	r.Handle("GET /v1/meta", m.getMeta)
	r.Handle("GET /v1/terms", m.listTerms)
	r.Handle("GET /v1/terms/{kind}", m.getCurrentTerms)
	r.Handle("GET /v1/terms/{kind}/versions", m.listTermsVersions)
	r.Handle("GET /v1/terms/{kind}/versions/{version}", m.getTermsVersion)
	r.Handle("GET /v1/sitemap/lots", m.listSitemapLots)
	r.Handle("GET /v1/photo-credits", m.listPhotoCredits)

	// Everything else is priced, live or private.
	fresh := r.Group(httpx.NoStore)
	fresh.Handle("GET /v1/home", m.getHome)
	fresh.Handle("GET /v1/auctions", m.listAuctions)
	fresh.Handle("GET /v1/auctions/facets", m.getAuctionFacets)
	fresh.Handle("GET /v1/lots/{lot_number}", m.getLot)
	fresh.Handle("GET /v1/fees/schedule", m.getCurrentFeeSchedule)
	fresh.Handle("POST /v1/fees/buyer-estimate", m.estimateBuyerCosts,
		httpx.RequireJSON, limit(estimateLimit, httpx.KeyByUser))
	fresh.Handle("POST /v1/fees/seller-estimate", m.estimateSellerProceeds,
		httpx.RequireJSON, limit(estimateLimit, httpx.KeyByUser))
	fresh.Handle("GET /v1/auctions/{auction_id}/questions", m.listAuctionQuestions)
	fresh.Handle("POST /v1/auctions/{auction_id}/reports", m.reportAuction,
		httpx.RequireJSON, limit(ratelimit.SupportForm, httpx.KeyByIP))

	// The caller's own records.
	member := fresh.Group(authn.RequireUser)
	member.Handle("GET /v1/me/watchlist", m.listWatchlist)
	member.Handle("PUT /v1/me/watchlist/{auction_id}", m.watchAuction, limit(buyerToolsLimit, httpx.KeyByUser))
	member.Handle("DELETE /v1/me/watchlist/{auction_id}", m.unwatchAuction, limit(buyerToolsLimit, httpx.KeyByUser))
	member.Handle("GET /v1/me/saved-searches", m.listSavedSearches)
	member.Handle("POST /v1/me/saved-searches", m.createSavedSearch,
		httpx.RequireJSON, limit(buyerToolsLimit, httpx.KeyByUser))
	member.Handle("PATCH /v1/me/saved-searches/{id}", m.updateSavedSearch,
		httpx.RequireJSON, limit(buyerToolsLimit, httpx.KeyByUser))
	member.Handle("DELETE /v1/me/saved-searches/{id}", m.deleteSavedSearch, limit(buyerToolsLimit, httpx.KeyByUser))
	member.Handle("GET /v1/me/viewing-requests", m.listMyViewingRequests)

	// Taking part needs an address we can reach.
	verified := fresh.Group(authn.RequireVerifiedEmail)
	verified.Handle("POST /v1/auctions/{auction_id}/questions", m.askAuctionQuestion,
		httpx.RequireJSON, limit(askQuestionLimit, httpx.KeyByUser))
	verified.Handle("POST /v1/auctions/{auction_id}/viewing-requests", m.createViewingRequest,
		httpx.RequireJSON, limit(viewingRequestLimit, httpx.KeyByUser))

	// The seller's side. Whose listing it is, is decided by each query.
	member.Handle("GET /v1/seller/listings/{id}/questions", m.listListingQuestions)
	member.Handle("POST /v1/seller/questions/{id}/answer", m.answerQuestion,
		httpx.RequireJSON, limit(sellerReplyLimit, httpx.KeyByUser))
	member.Handle("GET /v1/seller/listings/{id}/viewing-requests", m.listListingViewingRequests)
	member.Handle("POST /v1/seller/viewing-requests/{id}/respond", m.respondToViewingRequest,
		httpx.RequireJSON, limit(sellerReplyLimit, httpx.KeyByUser))

	// Moderation.
	staff := fresh.Group(authn.RequireStaff(authz.ModerateQuestions))
	staff.Handle("GET /v1/admin/questions", m.listAdminQuestions)
	staff.Handle("POST /v1/admin/questions/{id}/moderate", m.moderateAdminQuestion,
		httpx.RequireJSON, limit(moderationLimit, httpx.KeyByUser))
}

// RegisterJobs adds the domain's job handlers and periodic tasks.
func (m *Module) RegisterJobs(reg *jobs.Registry) {
	reg.Register(JobAuctionPublished, m.matchSavedSearches)
	reg.Register(jobClosingSoon, m.notifyClosingSoon)
	reg.Register(jobStartingSoon, m.notifyStartingSoon)
	reg.Periodic("auctions.watchlist_reminders", time.Minute, m.scheduleWatchlistReminders)
}

// Background returns the loops the worker process runs for this domain. It has
// none: its recurring work is a periodic task, which runs on one worker at a time.
func (m *Module) Background() []func(ctx context.Context) error {
	return nil
}

// queries returns the generated queries on the pool.
func (m *Module) queries() *store.Queries { return store.New(m.deps.Pool) }

// currency is the market's currency, in which fees are estimated and price filters
// are read.
func (m *Module) currency() string { return m.deps.Market.Market.Currency }

// caller returns the signed-in account of a route behind authn.RequireUser.
func caller(r *http.Request) (authn.Principal, error) {
	p, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		return authn.Principal{}, apperr.Unauthenticated()
	}
	return p, nil
}

// watcher is the session's account for the "watching" flag of cards, or nil for a
// visitor. It is never taken from the request itself.
func watcher(r *http.Request) *uuid.UUID {
	if p, ok := authn.PrincipalFrom(r.Context()); ok {
		return &p.UserID
	}
	return nil
}

// cacheable marks a successful response as the same for everyone and free of
// prices. It is called only once the response is certain to be a success.
func cacheable(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", cachePublic)
}

// pageOf reads the page parameters of a collection with the contract's defaults.
func pageOf(r *http.Request) (httpx.Page, error) {
	return httpx.ParsePage(r, defaultPageSize, maxPageSize)
}

const (
	defaultPageSize = 24
	maxPageSize     = 60
)

// publicAlias is how the person behind a question or a viewing request appears to
// the public and to the seller: by their alias in the auction when they have bid
// on it, as "Bidder" when they are an approved bidder who has not, and as "Member"
// otherwise. It never names them.
func publicAlias(aliasNo *int32, approvedBidder bool) string {
	switch {
	case aliasNo != nil:
		return lotview.Alias(int(*aliasNo))
	case approvedBidder:
		return "Bidder"
	default:
		return "Member"
	}
}

// open reports whether an auction is still ahead of, or inside, its bidding
// window: the phases in which questions and viewing requests are accepted.
func open(phase string) bool {
	return phase == string(lotview.PhaseUpcoming) || phase == string(lotview.PhaseLive)
}
