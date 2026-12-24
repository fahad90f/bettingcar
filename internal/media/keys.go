package media

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/storage"
)

// Where objects live. Three prefixes of the private bucket and one of the public:
//
//	private  quarantine/<asset>/<token>          a file as it arrived, not yet scanned
//	private  originals/<asset>/<token>           the same file once its scan has passed
//	private  renditions/<asset>/<width>.jpg      re-encoded renditions awaiting review
//	public   listings/<listing>/<asset>/<width>-<revision>.jpg
//	                                             published renditions
//
// The token is random, so the key of an original cannot be derived from anything
// a response contains. A file changes prefix when it leaves quarantine, which
// lets a bucket expire whatever is left under quarantine/ by rule.
//
// A public object is served with a year of immutable caching, so it is never
// overwritten: every publication writes under a new revision and deletes the
// renditions of the one before.
const (
	quarantinePrefix = "quarantine/"
	originalsPrefix  = "originals/"

	// storageCleanupTimeout bounds the removal of an object after the request or
	// job that wrote it has failed or been cancelled.
	storageCleanupTimeout = 15 * time.Second
)

func quarantineKey(asset uuid.UUID) string {
	return quarantinePrefix + asset.String() + "/" + randomHex(16)
}

// originalKey is where a quarantined file moves when its scan has passed. It is
// derived from the quarantine key, so a second attempt writes the same object.
func originalKey(quarantine string) string {
	return originalsPrefix + strings.TrimPrefix(quarantine, quarantinePrefix)
}

func renditionKey(asset uuid.UUID, width int) string {
	return fmt.Sprintf("renditions/%s/%d.jpg", asset, width)
}

func publicKey(listing, asset uuid.UUID, width int, revision string) string {
	return fmt.Sprintf("listings/%s/%s/%d-%s.jpg", listing, asset, width, revision)
}

func randomHex(n int) string {
	raw := make([]byte, n)
	rand.Read(raw) // never fails; see crypto/rand
	return hex.EncodeToString(raw)
}

// keylessError is a storage failure whose text does not name the object. A key is
// the location of a private file: it must not reach a log line, a job's
// last_error or a response, and the storage drivers put it in their errors.
type keylessError struct {
	text  string
	cause error
}

func (e *keylessError) Error() string { return e.text }

// Unwrap keeps errors.Is working for storage.ErrNotFound and the context errors.
func (e *keylessError) Unwrap() error { return e.cause }

// withoutKey returns err with the key removed from its text, or nil for nil.
func withoutKey(err error, key string) error {
	if err == nil {
		return nil
	}
	return &keylessError{text: strings.ReplaceAll(err.Error(), key, "[object]"), cause: err}
}

// The storage operations of this package. Each returns errors that do not name
// the object.

func (m *Module) putObject(ctx context.Context, bucket storage.Bucket, key string, r io.Reader, size int64, contentType string) error {
	return withoutKey(m.deps.Blob.Put(ctx, bucket, key, r, size, contentType), key)
}

func (m *Module) openObject(ctx context.Context, bucket storage.Bucket, key string) (io.ReadCloser, storage.ObjectInfo, error) {
	rc, info, err := m.deps.Blob.Get(ctx, bucket, key)
	return rc, info, withoutKey(err, key)
}

func (m *Module) deleteObject(ctx context.Context, bucket storage.Bucket, key string) error {
	return withoutKey(m.deps.Blob.Delete(ctx, bucket, key), key)
}

func (m *Module) signObject(ctx context.Context, key string, ttl time.Duration, opts storage.SignOptions) (string, error) {
	link, err := m.deps.Blob.SignedURL(ctx, key, ttl, opts)
	return link, withoutKey(err, key)
}

// readObject reads a whole object of at most limit bytes into memory.
func (m *Module) readObject(ctx context.Context, bucket storage.Bucket, key string, limit int64) ([]byte, error) {
	rc, info, err := m.openObject(ctx, bucket, key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	if info.Size > limit {
		return nil, fmt.Errorf("media: a stored object of %d bytes is larger than the %d expected", info.Size, limit)
	}
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, withoutKey(err, key)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("media: a stored object is larger than the %d bytes expected", limit)
	}
	return data, nil
}

// discard deletes an object that must not stay, on behalf of work that may
// already have been cancelled. It reports whether the object is gone.
func (m *Module) discard(ctx context.Context, bucket storage.Bucket, key string) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageCleanupTimeout)
	defer cancel()
	if err := m.deleteObject(ctx, bucket, key); err != nil {
		m.deps.Logger.Error("media: a stored object could not be deleted", "bucket", string(bucket), "error", err.Error())
		return false
	}
	return true
}
