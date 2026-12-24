package bidding_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

const adminAuctionsPath = "/v1/admin/auctions"

func adminPath(id uuid.UUID, suffix string) string {
	return adminAuctionsPath + "/" + id.String() + suffix
}

// staffClient signs a new member of staff in, second factor included.
func staffClient(t testing.TB, h *testkit.Harness, roles ...string) (*testkit.Client, testkit.User) {
	t.Helper()
	staff := h.Staff(t, roles...)
	return h.SignIn(t, staff), staff
}

// staffWithoutSecondFactor returns a session of an account that holds staff roles
// but has not verified a second factor in it: the roles were granted after the
// account signed in.
func staffWithoutSecondFactor(t testing.TB, h *testkit.Harness, roles ...string) *testkit.Client {
	t.Helper()
	user := h.VerifiedUser(t)
	client := h.SignIn(t, user)
	if _, err := h.Pool.Exec(testCtx, `INSERT INTO staff_roles (user_id, role) SELECT $1, unnest($2::text[])`, user.ID, roles); err != nil {
		t.Fatal(err)
	}
	return client
}

// makeStale puts the last fresh verification of an account's sessions out of
// reach of every "recently verified" rule.
func makeStale(t testing.TB, h *testkit.Harness, user testkit.User) {
	t.Helper()
	tag, err := h.Pool.Exec(testCtx, `
		UPDATE sessions
		SET created_at = created_at - interval '3 hours',
		    mfa_verified_at = mfa_verified_at - interval '3 hours',
		    reauthenticated_at = reauthenticated_at - interval '3 hours'
		WHERE user_id = $1`, user.ID)
	if err != nil || tag.RowsAffected() == 0 {
		t.Fatalf("ageing the sessions of %s: %v (%d rows)", user.Email, err, tag.RowsAffected())
	}
}

// publishedPhotos gives a listing one published photograph in every slot the
// market requires, as the media domain leaves an approved listing.
func publishedPhotos(t testing.TB, h *testkit.Harness, listing testkit.Listing) map[string]uuid.UUID {
	t.Helper()
	photos := make(map[string]uuid.UUID)
	for i, slot := range h.Market.RequiredPhotoSlots() {
		id := uuid.New()
		_, err := h.Pool.Exec(testCtx, `
			INSERT INTO media_assets (id, owner_user_id, listing_id, purpose, visibility, category, slot, status,
			                          scan_status, metadata_stripped, redaction_status, sort_order, published_at)
			VALUES ($1, $2, $3, 'listing_photo', 'public_after_review', $4, $5, 'published',
			        'clean', true, 'not_required', $6, now())`,
			id, listing.SellerID, listing.ID, slot.Category, slot.Code, i)
		if err != nil {
			t.Fatalf("photograph for %s: %v", slot.Code, err)
		}
		photos[slot.Code] = id
	}
	return photos
}

// publishableListing is an approved listing with everything publication asks for.
func publishableListing(t testing.TB, h *testkit.Harness, opts testkit.ListingOptions) (testkit.Listing, testkit.User) {
	t.Helper()
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, opts)
	publishedPhotos(t, h, listing)
	return listing, seller
}

// draftBody is a valid request to draft an auction for the listing.
func draftBody(listing uuid.UUID, startsIn, length time.Duration) map[string]any {
	starts := time.Now().Add(startsIn).UTC().Truncate(time.Second)
	return map[string]any{
		"listing_id":  listing.String(),
		"opening_bid": amount(openingMinor),
		"increment":   amount(incrementMinor),
		"reserve":     nil,
		"starts_at":   starts.Format(time.RFC3339),
		"ends_at":     starts.Add(length).Format(time.RFC3339),
		"reason":      "Scheduling the approved listing for this week.",
	}
}

// with returns a copy of a request body with one member changed; a nil change
// function removes it.
func with(body map[string]any, name string, value any) map[string]any {
	changed := make(map[string]any, len(body))
	for k, v := range body {
		changed[k] = v
	}
	changed[name] = value
	return changed
}

func without(body map[string]any, name string) map[string]any {
	changed := with(body, name, nil)
	delete(changed, name)
	return changed
}

func because(reason string) map[string]any { return map[string]any{"reason": reason} }

// draftThroughAPI drafts an auction the way a manager does and returns its id.
func draftThroughAPI(t testing.TB, manager *testkit.Client, body map[string]any) uuid.UUID {
	t.Helper()
	created := manager.POST(t, adminAuctionsPath, body).RequireStatus(t, http.StatusCreated)
	return uuid.MustParse(field[string](t, created, "auction_id"))
}

// cancelLive takes a lot whose bidding has opened through its two-person
// cancellation over HTTP: a manager asks, a compliance officer approves.
func cancelLive(t testing.TB, h *testkit.Harness, auction uuid.UUID, reason string) *testkit.Response {
	t.Helper()
	manager, _ := staffClient(t, h, authz.RoleAuctionManager)
	compliance, _ := staffClient(t, h, authz.RoleCompliance)
	request := manager.POST(t, adminPath(auction, "/cancel"), because(reason)).RequireStatus(t, http.StatusAccepted)
	return approveRequest(t, compliance, field[string](t, request, "id"))
}

func approveRequest(t testing.TB, approver *testkit.Client, approval string) *testkit.Response {
	t.Helper()
	return approver.POST(t, "/v1/admin/approvals/"+approval+"/approve", because("The evidence has been read and supports it."))
}

// sqlState returns the SQLSTATE of a database error, or "" for anything else.
func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

const (
	sqlCheckViolation    = "23514"
	sqlRestrictViolation = "23001"
	sqlUniqueViolation   = "23505"
)

// auditEntries counts the audit entries of one action on one target.
func auditEntries(t testing.TB, h *testkit.Harness, action, target string) int64 {
	t.Helper()
	return count(t, h, `SELECT count(*) FROM audit_log WHERE action = $1 AND target_id = $2`, action, target)
}

// inSQL runs fn in a transaction of the application's own database user that is
// always rolled back, and returns what fn returned.
func inSQL(t testing.TB, h *testkit.Harness, fn func(ctx context.Context, tx pgx.Tx) error) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(testCtx, 20*time.Second)
	defer cancel()
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	return fn(ctx, tx)
}

// rawSession signs an account in and returns what a hand-written HTTP request
// needs to act as it: for requests the kit's client cannot make, such as one that
// is cut off half way.
type rawSession struct {
	cookies []*http.Cookie
	csrf    string
}

func newRawSession(t testing.TB, h *testkit.Harness, user testkit.User) rawSession {
	t.Helper()
	params := authn.CreateParams{UserID: user.ID, Method: authn.MethodPassword, UserAgent: "raw"}
	if len(user.Roles) > 0 {
		params.MFAMethod = authn.MFATOTP
	}
	token, session, err := h.Deps.Auth.Sessions.Create(testCtx, h.Pool, params)
	if err != nil {
		t.Fatal(err)
	}
	issued := &headerRecorder{header: make(http.Header)}
	h.Deps.Auth.Cookies.Set(issued, token, session.AbsoluteExpiresAt)
	return rawSession{cookies: (&http.Response{Header: issued.header}).Cookies(), csrf: session.CSRFToken}
}

func (s rawSession) sign(r *http.Request) {
	for _, cookie := range s.cookies {
		r.AddCookie(cookie)
	}
	r.Header.Set(authn.HeaderCSRFToken, s.csrf)
}

type headerRecorder struct{ header http.Header }

func (r *headerRecorder) Header() http.Header         { return r.header }
func (r *headerRecorder) Write(p []byte) (int, error) { return len(p), nil }
func (r *headerRecorder) WriteHeader(int)             {}
