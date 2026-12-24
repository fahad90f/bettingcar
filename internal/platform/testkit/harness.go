package testkit

import (
	"context"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fahad90f/bettingcar/internal/app"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
)

// Harness is the whole application running on a test database. The fixtures of
// its DB and the request helpers of an anonymous visitor's Client are promoted to
// it, so a test reads h.ApprovedBidder(t) and h.GET(t, "/v1/home").
type Harness struct {
	*DB
	// Client is a visitor without a session. SignIn and NewClient make others.
	*Client

	// App is the application under test; Deps are its dependencies, for tests
	// that look behind the API (the mail outbox, storage, the job registry).
	App  *app.App
	Deps platform.Deps
	// Config is the configuration the application was built with.
	Config config.Config
	// Server serves App.Handler over real HTTP on a loopback port.
	Server *httptest.Server

	contract *contract
	outside  []string
	clients  atomic.Uint32
}

// Option adjusts NewApp.
type Option func(*harnessOptions)

type harnessOptions struct {
	realLimits bool
	adjust     []func(*config.Config)
	outside    []string
}

// WithRealRateLimits applies the rate limit policies as they are in production
// (in process memory). Without it every limit is raised a thousandfold, so that a
// test never trips one by accident.
func WithRealRateLimits() Option {
	return func(o *harnessOptions) { o.realLimits = true }
}

// WithConfig changes the test configuration before the application is built. The
// result must still pass config.Validate.
func WithConfig(adjust func(cfg *config.Config)) Option {
	return func(o *harnessOptions) { o.adjust = append(o.adjust, adjust) }
}

// OutsideContract marks paths that are deliberately not part of the API contract,
// so that requests to them are not checked against it. A path ending in "/" marks
// everything beneath it; any other marks exactly that path. Paths that are not
// marked are checked, always. The file-system storage driver's file server
// (platform.FilesPath) is marked from the start.
func OutsideContract(paths ...string) Option {
	return func(o *harnessOptions) { o.outside = append(o.outside, paths...) }
}

// NewApp builds the full application on a fresh database and serves it. The
// configuration is config.ForTest with file-system storage in a temporary
// directory, captured mail and SMS, the payment sandbox and an in-memory rate
// limiter with generous limits. Everything is shut down and the database dropped
// when t ends.
func NewApp(t testing.TB, opts ...Option) *Harness {
	t.Helper()
	o := harnessOptions{outside: []string{platform.FilesPath + "/"}}
	for _, opt := range opts {
		opt(&o)
	}
	apiContract, err := loadContract()
	if err != nil {
		t.Fatalf("testkit: %v", err)
	}
	db := createDatabase(t)

	cfg := config.ForTest()
	cfg.DatabaseURL = db.URL
	cfg.StorageFSRoot = t.TempDir()
	// Stored files get absolute addresses on the API itself, which the clients of
	// this harness can fetch.
	cfg.MediaPublicBaseURL = cfg.APIPublicURL + platform.FilesPath
	for _, adjust := range o.adjust {
		adjust(&cfg)
	}
	cfg.DatabaseURL = pooledURL(cfg.DatabaseURL)

	platformOptions := []platform.Option{
		platform.WithLogger(newTestLogger(t)),
		platform.WithApplicationName("alder-test"),
	}
	if !o.realLimits {
		platformOptions = append(platformOptions, platform.WithLimiter(generousLimiter{ratelimit.NewMemory(ratelimit.MemoryOptions{})}))
	}
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()
	application, err := app.New(ctx, cfg, platformOptions...)
	if err != nil {
		t.Fatalf("testkit: building the application: %v", err)
	}
	db.Pool = application.Deps().Pool

	h := &Harness{
		DB:       db,
		App:      application,
		Deps:     application.Deps(),
		Config:   cfg,
		Server:   httptest.NewServer(application.Handler()),
		contract: apiContract,
		outside:  o.outside,
	}
	h.Client = h.NewClient()

	// An API process runs the live feeds beside its HTTP server; so does the
	// harness.
	feedsCtx, stopFeeds := context.WithCancel(context.Background())
	feeds := make(chan error, 1)
	go func() { feeds <- application.RunLiveFeeds(feedsCtx) }()

	t.Cleanup(func() {
		application.EndStreams()
		h.Server.CloseClientConnections()
		h.Server.Close()
		stopFeeds()
		if err := <-feeds; err != nil {
			t.Errorf("testkit: the live feeds failed: %v", err)
		}
		if err := application.Close(); err != nil {
			t.Errorf("testkit: closing the application: %v", err)
		}
	})
	return h
}

// NewClient returns a client with no session and its own cookie jar and address:
// another visitor.
func (h *Harness) NewClient() *Client {
	n := h.clients.Add(1)
	// One address per client from the range reserved for benchmarking
	// (198.18.0.0/15), so that limits keyed by address see separate visitors.
	ip := netip.AddrFrom4([4]byte{198, 18, byte(n >> 8), byte(n)})
	return newClient(h, ip)
}

// SignIn returns a client signed in as user, with a session made by the
// application's own session store. A staff account's session has passed a second
// factor, as every staff route requires; a member's has not.
func (h *Harness) SignIn(t testing.TB, user User) *Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), fixtureTimeout)
	defer cancel()

	var staff bool
	if err := h.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_roles WHERE user_id = $1)`, user.ID).Scan(&staff); err != nil {
		t.Fatalf("testkit: SignIn: %v", err)
	}
	client := h.NewClient()
	params := authn.CreateParams{UserID: user.ID, Method: authn.MethodPassword, IP: client.IP, UserAgent: userAgent}
	if staff {
		params.MFAMethod = authn.MFATOTP
	}
	token, session, err := h.Deps.Auth.Sessions.Create(ctx, h.Pool, params)
	if err != nil {
		t.Fatalf("testkit: SignIn: %v", err)
	}
	// The cookie is written by the application's own cookie settings, so the
	// client holds exactly what a browser would after signing in.
	issued := httptest.NewRecorder()
	h.Deps.Auth.Cookies.Set(issued, token, session.AbsoluteExpiresAt)
	client.http.Jar.SetCookies(client.base, issued.Result().Cookies())
	client.csrfToken, client.csrfFor = session.CSRFToken, token
	return client
}

// outsideContract reports whether a path was marked with OutsideContract.
func (h *Harness) outsideContract(path string) bool {
	for _, marked := range h.outside {
		if path == marked || (strings.HasSuffix(marked, "/") && strings.HasPrefix(path, marked)) {
			return true
		}
	}
	return false
}

// generousLimiter raises every policy's limit a thousandfold. Requests still pass
// through a real limiter; they just never reach a limit.
type generousLimiter struct {
	limiter ratelimit.Limiter
}

func (g generousLimiter) Allow(ctx context.Context, policy ratelimit.Policy, key string) (ratelimit.Decision, error) {
	policy.Limit *= 1000
	return g.limiter.Allow(ctx, policy, key)
}
