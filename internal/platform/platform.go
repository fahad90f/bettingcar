// Package platform assembles the shared infrastructure under internal/platform into
// the one value every domain is built from.
//
// [New] turns a validated configuration into [Deps]: the connection pool, the market
// configuration, the keyring, object storage, the mail outbox, the job registry, the
// event hub, the rate limiter, the session authenticator and the two workflow
// services. internal/app calls it once per process, hands the result to each domain's
// New, and closes it on shutdown; tests build it the same way through
// internal/platform/testkit.
//
// Deps holds only long-lived handles. What a domain does per request or per
// transaction is a package-level function that takes the transaction as an argument,
// and is not repeated here:
//
//	pg.InTx(ctx, deps.Pool, func(tx pgx.Tx) error { ... })
//	jobs.Enqueue(ctx, tx, kind, payload)      // a job that commits with the change
//	notify.Enqueue(ctx, tx, notify.Notice{})  // a notification, same guarantee
//	audit.Record(ctx, tx, audit.Entry{})      // the audit entry for a privileged action
package platform

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/events"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
)

const (
	// FilesPath is where the API serves the objects of the file-system storage
	// driver (Deps.LocalFiles). It exists only when STORAGE_DRIVER=fs.
	FilesPath = "/v1/files"

	// WebProxyPrefix is the path under which the web application proxies the API on
	// its own origin (the first server in the API contract).
	WebProxyPrefix = "/api"

	// MaxStreamsPerClient caps the event streams one client may hold open at once
	// (Deps.Streams). A browser keeps one per open lot plus one for notifications;
	// the cap leaves room for a household behind one address without letting a
	// single client exhaust the server's connections.
	MaxStreamsPerClient = 30
)

// Deps is everything a domain needs from the platform. It is a set of handles and
// is passed by value; every copy refers to the same pool, registry and services.
type Deps struct {
	// Config is the validated process configuration.
	Config config.Config
	// Logger is the process logger. Inside a request prefer httpx.LoggerFrom, which
	// adds the request id.
	Logger *slog.Logger
	// Pool is the PostgreSQL connection pool.
	Pool *pgxpool.Pool
	// Market is config/market.json: brand, locale, currency, bidding rules, photo
	// slots and the definitions behind fee schedules and legal documents. At run
	// time fees and terms are read from their frozen rows (market.CurrentFeeSchedule,
	// market.CurrentTerms), not from here.
	Market *market.Config
	// Keyring encrypts confidential fields, computes blind indexes and signs URL
	// values.
	Keyring *secrets.Keyring

	// Blob is object storage: private originals and public renditions.
	Blob storage.Blob
	// LocalFiles serves stored objects when the file-system driver is in use, and is
	// nil otherwise. internal/app mounts it at FilesPath; domains use Blob.SignedURL
	// and Blob.PublicURL and never need it.
	LocalFiles http.Handler

	// Mail stores outgoing email and SMS in the caller's transaction and delivers
	// them from the worker. Email and SMS are the drivers behind it.
	Mail  *mail.Outbox
	Email mail.Sender
	SMS   mail.SMSSender

	// Jobs collects job handlers and periodic tasks. Each domain adds its own in
	// Module.RegisterJobs; enqueueing is jobs.Enqueue on the caller's transaction.
	Jobs *jobs.Registry
	// Events fans committed changes out to the event streams of this process.
	Events *events.Hub
	// Limiter applies the rate limit policies of package ratelimit.
	Limiter ratelimit.Limiter
	// Streams caps concurrent event streams per client across every domain.
	Streams *ratelimit.ConnLimiter

	// Auth reads the session cookie into the request principal. Auth.Sessions is
	// the session store and Auth.Cookies the cookie settings, for the handlers that
	// sign users in and out.
	Auth *authn.Authenticator
	// Approvals runs two-person approvals. The domain that owns an action registers
	// its executor.
	Approvals *dualcontrol.Service
	// Cases keeps review cases. The domain that owns a case type registers its
	// resolver.
	Cases *casework.Service

	// resources are released by Close. The pointer is shared by every copy.
	resources *resources
}

// Option adjusts New.
type Option func(*options)

type options struct {
	logger          *slog.Logger
	limiter         ratelimit.Limiter
	applicationName string
}

// WithLogger sets the process logger (default slog.Default()).
func WithLogger(logger *slog.Logger) Option {
	return func(o *options) { o.logger = logger }
}

// WithLimiter replaces the rate limiter that New would otherwise open from the
// configuration (Redis when REDIS_URL is set, in-process memory otherwise). Tests
// use it to lift or tighten limits.
func WithLimiter(limiter ratelimit.Limiter) Option {
	return func(o *options) { o.limiter = limiter }
}

// WithApplicationName sets the name the process's connections carry in
// pg_stat_activity, so that the API and the worker can be told apart.
func WithApplicationName(name string) Option {
	return func(o *options) { o.applicationName = name }
}

// New builds the dependencies from cfg. It refuses a configuration that Validate
// rejects, and a staging or production process pointed at a database the demo seed
// has marked, so nothing can be built around either. The caller must Close the
// result.
func New(ctx context.Context, cfg config.Config, opts ...Option) (Deps, error) {
	o := options{logger: slog.Default(), applicationName: "alder"}
	for _, opt := range opts {
		opt(&o)
	}
	if err := cfg.Validate(); err != nil {
		return Deps{}, err
	}

	deps := Deps{
		Config:    cfg,
		Logger:    o.logger,
		Jobs:      jobs.NewRegistry(),
		Events:    events.NewHub(0),
		Streams:   ratelimit.NewConnLimiter(MaxStreamsPerClient),
		Approvals: dualcontrol.New(),
		Cases:     casework.New(),
		resources: &resources{},
	}
	if err := deps.open(ctx, o); err != nil {
		return Deps{}, errors.Join(err, deps.Close())
	}
	return deps, nil
}

// open fills in the dependencies that can fail to build. Whatever it has opened
// when it returns an error is released by the caller through Close.
func (d *Deps) open(ctx context.Context, o options) (err error) {
	cfg := d.Config
	if d.Market, err = market.Load(); err != nil {
		return err
	}
	if d.Keyring, err = secrets.NewKeyring(cfg); err != nil {
		return err
	}

	pool, err := pg.Connect(ctx, cfg.DatabaseURL, pg.WithApplicationName(o.applicationName))
	if err != nil {
		return err
	}
	d.Pool = pool
	d.resources.add(func() error { pool.Close(); return nil })
	if err = cfg.CheckDatabase(ctx, pool); err != nil {
		return err
	}
	d.Auth = authn.New(cfg, pool)

	if err = d.openStorage(); err != nil {
		return err
	}
	if err = d.openMail(); err != nil {
		return err
	}
	if d.Limiter = o.limiter; d.Limiter == nil {
		limiter, closeLimiter, err := ratelimit.Open(cfg.RedisURL, d.Logger)
		if err != nil {
			return err
		}
		d.Limiter = limiter
		d.resources.add(closeLimiter)
	}
	// Registered last so that it runs first: closing the hub ends the event streams,
	// which lets an HTTP server finish its graceful shutdown.
	hub := d.Events
	d.resources.add(func() error { hub.Close(); return nil })
	return nil
}

func (d *Deps) openStorage() error {
	cfg := d.Config
	switch cfg.StorageDriver {
	case config.StorageFS:
		files, err := storage.NewFS(storage.FSConfig{
			Root:       cfg.StorageFSRoot,
			BaseURL:    localFilesBaseURL(cfg),
			SigningKey: deriveKey(cfg.URLSigningKey, "storage.fs signed links"),
		})
		if err != nil {
			return err
		}
		d.resources.add(files.Close)
		d.Blob, d.LocalFiles = files, files.Handler()
	case config.StorageS3:
		bucket, err := storage.NewS3(storage.S3Config{
			Endpoint:        cfg.S3Endpoint,
			UseTLS:          cfg.S3UseTLS,
			PresignEndpoint: cfg.S3PresignEndpoint,
			Region:          cfg.S3Region,
			AccessKey:       cfg.S3AccessKeyID,
			SecretKey:       cfg.S3SecretAccessKey,
			PrivateBucket:   cfg.S3PrivateBucket,
			PublicBucket:    cfg.S3PublicBucket,
			PublicBaseURL:   cfg.MediaPublicBaseURL,
			PathStyle:       cfg.S3PathStyle,
		})
		if err != nil {
			return fmt.Errorf("platform: S3 storage (S3_* and MEDIA_PUBLIC_BASE_URL): %w", err)
		}
		d.Blob = bucket
	default:
		return fmt.Errorf("platform: unknown storage driver %q", cfg.StorageDriver)
	}
	return nil
}

func (d *Deps) openMail() (err error) {
	cfg := d.Config
	if d.Email, err = mail.NewSender(cfg.MailDriver, mail.SMTPConfig{
		Addr:     net.JoinHostPort(cfg.SMTPHost, strconv.Itoa(cfg.SMTPPort)),
		From:     cfg.MailFrom,
		Username: cfg.SMTPUsername,
		Password: cfg.SMTPPassword,
		StartTLS: cfg.SMTPStartTLS,
	}); err != nil {
		return err
	}
	if d.SMS, err = mail.NewSMSSender(cfg.SMSDriver); err != nil {
		return err
	}
	d.Mail = mail.NewOutbox(d.Email, d.SMS)
	return nil
}

// Close releases what New opened: it ends the event streams, then closes the rate
// limiter's and the storage driver's handles and finally the connection pool. Only
// the code that called New closes; it is safe to call more than once.
func (d Deps) Close() error {
	if d.resources == nil {
		return nil
	}
	return d.resources.release()
}

// localFilesBaseURL is the address at which browsers reach the file-system driver's
// handler. MEDIA_PUBLIC_BASE_URL names it when set (for example
// http://localhost:8080/v1/files); otherwise files are addressed by a path on the web
// origin, which reaches the API through the web application's proxy.
func localFilesBaseURL(cfg config.Config) string {
	if cfg.MediaPublicBaseURL != "" {
		return cfg.MediaPublicBaseURL
	}
	return WebProxyPrefix + FilesPath
}

// deriveKey returns a key for one purpose from a configured key, so that two uses of
// the same configured key can never authenticate each other's messages.
func deriveKey(key []byte, purpose string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("alder derived key: " + purpose))
	return mac.Sum(nil)
}

// resources is the list of things to release, shared by every copy of a Deps.
type resources struct {
	mu       sync.Mutex
	closers  []func() error
	released bool
}

func (r *resources) add(closer func() error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closers = append(r.closers, closer)
}

// release runs the closers once, newest first, and reports every failure.
func (r *resources) release() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.released {
		return nil
	}
	r.released = true
	var errs []error
	for i := len(r.closers) - 1; i >= 0; i-- {
		errs = append(errs, r.closers[i]())
	}
	return errors.Join(errs...)
}
