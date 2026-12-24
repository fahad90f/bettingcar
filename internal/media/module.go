// Package media is the media domain: uploaded photographs and documents.
//
// It owns media_assets and the whole life of an upload:
//
//	pending_upload   reserved by POST /v1/uploads; no file yet
//	quarantined      the file arrived in private storage and is waiting to be checked
//	processing       scanned; an image for the public is being re-encoded
//	ready            usable: a private document can be opened, a photograph awaits review
//	published        reviewed renditions copied to the public bucket
//	rejected         refused by the pipeline or by staff, with a reason for the uploader
//	removed          withdrawn by its owner or taken down by staff
//
// Nothing an uploader sends is ever served to the public as it arrived. The
// request that receives a file only stores it and checks what can be checked
// without decoding: the type by its signature, the size, the dimensions its
// header claims and that its structure is complete. Everything else happens in the
// worker: the malware scan, and for an image meant for the public the decoding,
// the turn to upright, the redaction boxes and the encoding of new files that have
// no place for the original's metadata. Those renditions stay in private storage
// until staff have reviewed the picture and its listing is approved.
//
// Routes:
//
//	POST   /v1/uploads                           reserve an upload
//	PUT    /v1/uploads/{asset_id}/content        send its file
//	GET    /v1/media/{asset_id}                  the caller's upload and its state
//	PATCH  /v1/media/{asset_id}                  description, caption, order, category
//	DELETE /v1/media/{asset_id}                  withdraw it
//	GET    /v1/media/{asset_id}/access           signed link to a private original
//	GET    /v1/admin/media/{asset_id}            the asset as staff see it
//	POST   /v1/admin/media/{asset_id}/redaction  the redaction review
//	POST   /v1/admin/media/{asset_id}/reject     reject, or take a published image down
//	GET    /v1/admin/media/{asset_id}/access     signed link for staff, audited
//
// Jobs: media.process (scan and render one asset), media.publish_listing
// (enqueued by vehicles when a listing is approved), media.cleanup (delete the
// public renditions of an asset that is no longer published) and the periodic
// media.housekeeping.
//
// For other domains: [Module.PublishListing] is the publication step as a
// function, [Module.OwnerViews] and [Module.StaffViews] build the contract's
// MediaAsset and AdminMediaAsset for their read models, and
// [Module.ImportTrusted] and [Module.ImportTrustedDocument] take the images and
// the private documents of the demo seed through the same pipeline.
//
// Files:
//
//	module.go        the Module: construction, routes, jobs
//	purposes.go      what follows from the purpose of an upload; the refusals
//	inspect.go       type, dimensions and completeness of a file, without decoding
//	exif.go          the EXIF orientation of a JPEG
//	render.go        decoding, orientation, scaling, redaction, encoding
//	scanner.go       the Scanner interface and its three drivers
//	keys.go          where objects live in the two buckets
//	upload.go        reserving an upload and receiving its file
//	assets.go        the owner's operations
//	admin.go         the staff operations
//	views.go         the response shapes
//	pipeline.go      the worker: scan, render, publish, clean up
//	housekeeping.go  the periodic sweep
//	trusted.go       the demo import
//	queries/         SQL for sqlc; `sqlc generate -f internal/media/sqlc.yaml`
//	store/           generated query code (do not edit)
package media

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
)

const (
	// maxConcurrentRenders is how many images one process decodes at a time. A
	// decoded photograph takes a few hundred megabytes at the pixel ceiling, so
	// this, not the worker's job concurrency, bounds the memory of the pipeline.
	maxConcurrentRenders = 2

	// lockTimeout bounds the release of an asset lock when the work under it has
	// already been cancelled.
	lockTimeout = 5 * time.Second
)

// Module is the media domain.
type Module struct {
	deps    platform.Deps
	lots    *lotview.Reader
	scanner Scanner
	// renders is a counting semaphore of maxConcurrentRenders places.
	renders chan struct{}
}

var _ platform.Module = (*Module)(nil)

// New builds the domain from the platform dependencies. A scanner that cannot be
// built from the configuration is replaced by one that fails every scan: uploads
// then wait in quarantine, which is the safe way to be wrong.
func New(deps platform.Deps) *Module {
	scanner, err := NewScanner(deps.Config)
	if err != nil {
		if deps.Logger != nil {
			deps.Logger.Error("media: no malware scanner is available; uploads will stay in quarantine", "error", err.Error())
		}
		scanner = unavailableScanner{reason: err}
	}
	return &Module{
		deps:    deps,
		lots:    lotview.New(deps),
		scanner: scanner,
		renders: make(chan struct{}, maxConcurrentRenders),
	}
}

// Register adds the domain's routes. Every response is private, so none may be
// cached.
func (m *Module) Register(r *httpx.Router) {
	limiter := m.deps.Limiter

	account := r.Group(httpx.NoStore, authn.RequireUser)
	account.Handle("GET /v1/media/{asset_id}", m.getAsset)
	account.Handle("PATCH /v1/media/{asset_id}", m.updateAsset, httpx.RequireJSON)
	account.Handle("DELETE /v1/media/{asset_id}", m.deleteAsset)
	account.Handle("GET /v1/media/{asset_id}/access", m.getAccess)

	// Uploading needs a verified email address. The two routes are limited
	// separately, by the same policy: a reservation is cheap, a file is not, and
	// a refused file may be sent again on the same reservation.
	uploads := r.Group(httpx.NoStore, authn.RequireVerifiedEmail)
	uploads.Handle("POST /v1/uploads", m.createUpload,
		httpx.RateLimit(limiter, ratelimit.Upload, httpx.KeyByUser), httpx.RequireJSON)
	uploads.Handle("PUT /v1/uploads/{asset_id}/content", m.uploadContent,
		httpx.RateLimit(limiter, ratelimit.Upload, keyByUploader))

	review := r.Group(httpx.NoStore, authn.RequireStaff(authz.ReviewMedia))
	review.Handle("GET /v1/admin/media/{asset_id}", m.getAdminAsset)
	review.Handle("POST /v1/admin/media/{asset_id}/redaction", m.reviewRedaction, httpx.RequireJSON)
	review.Handle("POST /v1/admin/media/{asset_id}/reject", m.rejectAsset, httpx.RequireJSON)
	// Which permission opens an original depends on what the asset is, so the
	// handler decides once it has read it.
	r.Group(httpx.NoStore, authn.RequireUser).Handle("GET /v1/admin/media/{asset_id}/access", m.getAdminAccess)
}

// keyByUploader buckets the sending of files per account, apart from the bucket
// reservations are counted in.
func keyByUploader(r *http.Request) string {
	if key := httpx.KeyByUser(r); key != "" {
		return "content:" + key
	}
	return ""
}

// RegisterJobs adds the domain's job handlers and its periodic sweep.
func (m *Module) RegisterJobs(reg *jobs.Registry) {
	reg.Register(JobProcess, func(ctx context.Context, job jobs.Job) error {
		var payload assetJob
		if err := job.Decode(&payload); err != nil {
			return err
		}
		return m.processAsset(ctx, payload.AssetID)
	})
	reg.Register(JobPublishListing, func(ctx context.Context, job jobs.Job) error {
		var payload PublishListingJob
		if err := job.Decode(&payload); err != nil {
			return err
		}
		_, err := m.PublishListing(ctx, payload.ListingID)
		return err
	})
	reg.Register(JobCleanup, func(ctx context.Context, job jobs.Job) error {
		var payload assetJob
		if err := job.Decode(&payload); err != nil {
			return err
		}
		return m.cleanupAsset(ctx, payload.AssetID)
	})
	reg.Periodic(TaskHousekeeping, housekeepingEvery, m.housekeep)
}

// Background returns the loops the worker process runs for this domain. There are
// none: everything the domain does in the background is a job.
func (m *Module) Background() []func(ctx context.Context) error {
	return nil
}

// withAssetLock runs fn while holding the asset's advisory lock, so that the
// steps that read and write an asset's stored renditions (rendering, publishing,
// deleting) never overlap for one asset, in this process or another.
//
// The lock belongs to a session, not to a transaction: storage is slow and must
// never be called with a transaction open. It costs one pooled connection for the
// duration, which is released, lock and all, if the process dies.
func (m *Module) withAssetLock(ctx context.Context, id uuid.UUID, fn func(ctx context.Context) error) error {
	conn, err := m.deps.Pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("media: acquiring a connection for the asset lock: %w", err)
	}
	defer conn.Release()

	name := "media.asset:" + id.String()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, name); err != nil {
		return fmt.Errorf("media: locking asset %s: %w", id, err)
	}
	defer func() {
		// The work may have ended because ctx did; the lock is released anyway.
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lockTimeout)
		defer cancel()
		if _, err := conn.Exec(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, name); err != nil {
			// A connection that may still hold the lock must not go back to the
			// pool: closing it is what releases the lock.
			_ = conn.Conn().Close(unlockCtx)
		}
	}()
	return fn(ctx)
}
