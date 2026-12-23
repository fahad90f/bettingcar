package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"strings"
	"time"
	"unicode"
)

// Bucket is one of the two logical buckets.
type Bucket string

const (
	// Private objects are readable only by the server and through signed URLs.
	Private Bucket = "private"
	// Public objects are readable by anyone who has their URL.
	Public Bucket = "public"
)

const (
	// MaxSignedURLTTL is the longest lifetime SignedURL grants. Signed URLs are
	// bearer credentials: hand them out at the moment of use and keep them short.
	MaxSignedURLTTL = time.Hour

	// DefaultContentType is stored and served for objects of unknown type.
	// Browsers download it rather than display it.
	DefaultContentType = "application/octet-stream"

	maxKeyLength     = 1024
	maxSegmentLength = 200

	// Public objects are immutable: a rendition gets a new key when it changes.
	publicCacheControl  = "public, max-age=31536000, immutable"
	privateCacheControl = "private, no-store"
)

var (
	// ErrNotFound is returned when the object does not exist.
	ErrNotFound = errors.New("storage: object not found")
	// ErrInvalidKey is returned for a key that breaks the rules of ValidateKey.
	ErrInvalidKey = errors.New("storage: invalid object key")
	// ErrInvalidBucket is returned for a bucket other than Private and Public.
	ErrInvalidBucket = errors.New("storage: unknown bucket")
	// ErrInvalidContentType is returned for a content type that is not a valid
	// media type.
	ErrInvalidContentType = errors.New("storage: invalid content type")
	// ErrInvalidTTL is returned by SignedURL for a lifetime that is not positive
	// or exceeds MaxSignedURLTTL.
	ErrInvalidTTL = errors.New("storage: signed URL lifetime out of range")
	// ErrSizeMismatch is returned by Put when the reader did not yield exactly
	// the announced number of bytes. Nothing is stored.
	ErrSizeMismatch = errors.New("storage: content does not match the announced size")
)

// ObjectInfo describes a stored object.
type ObjectInfo struct {
	Key         string
	Size        int64
	ContentType string
	ModTime     time.Time
}

// SignOptions fixes how a signed URL presents the object. The options are part
// of what is signed: whoever holds the URL cannot change them.
type SignOptions struct {
	// Filename is the name a browser saves the download under. Path components
	// are dropped. Optional.
	Filename string
	// ContentType overrides the stored content type in the response. Optional.
	ContentType string
	// Inline asks for the object to be displayed in the browser instead of
	// downloaded. It is honoured only when ContentType is given and names a type
	// that browsers render passively: JPEG, PNG, WebP, GIF or AVIF images, PDF,
	// or plain text. Otherwise the object is sent as an attachment.
	Inline bool
}

// Blob stores and serves objects. Implementations are safe for concurrent use.
type Blob interface {
	// Put stores the content of r under key, replacing any existing object. size
	// is the exact length of the content, or -1 when it is not known in advance.
	// An empty contentType is stored as DefaultContentType.
	Put(ctx context.Context, bucket Bucket, key string, r io.Reader, size int64, contentType string) error
	// Get opens an object for reading. The caller must close the reader. It
	// returns ErrNotFound when the object does not exist.
	Get(ctx context.Context, bucket Bucket, key string) (io.ReadCloser, ObjectInfo, error)
	// Stat describes an object without reading it, or returns ErrNotFound.
	Stat(ctx context.Context, bucket Bucket, key string) (ObjectInfo, error)
	// Delete removes an object. Deleting one that does not exist is not an error.
	Delete(ctx context.Context, bucket Bucket, key string) error
	// SignedURL returns a URL that lets its holder read the private object key
	// until ttl has passed (at most MaxSignedURLTTL). Authorise the request
	// before calling it: the URL itself is the permission. It does not check
	// that the object exists.
	SignedURL(ctx context.Context, key string, ttl time.Duration, opts SignOptions) (string, error)
	// PublicURL returns the address of the public object key. It addresses the
	// public bucket only, and returns "" for an invalid key.
	PublicURL(key string) string
}

// ValidateKey checks that key is acceptable to every driver: at most 1024 bytes
// of slash-separated segments, each made of ASCII letters, digits, '.', '_' and
// '-', at most 200 bytes long and not starting with a dot. That excludes "..",
// empty segments, leading and trailing slashes, backslashes and control
// characters. It returns an error wrapping ErrInvalidKey.
func ValidateKey(key string) error {
	if key == "" || len(key) > maxKeyLength {
		return fmt.Errorf("%w: it must be 1 to %d bytes long", ErrInvalidKey, maxKeyLength)
	}
	for segment := range strings.SplitSeq(key, "/") {
		switch {
		case segment == "":
			return fmt.Errorf("%w: empty path segment", ErrInvalidKey)
		case len(segment) > maxSegmentLength:
			return fmt.Errorf("%w: a path segment is longer than %d bytes", ErrInvalidKey, maxSegmentLength)
		case segment[0] == '.':
			return fmt.Errorf("%w: a path segment starts with a dot", ErrInvalidKey)
		}
		for i := range len(segment) {
			if !keyByte(segment[i]) {
				return fmt.Errorf("%w: only letters, digits, '.', '_', '-' and '/' are allowed", ErrInvalidKey)
			}
		}
	}
	return nil
}

func keyByte(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '.' || c == '_' || c == '-'
}

func validateBucket(bucket Bucket) error {
	if bucket != Private && bucket != Public {
		return fmt.Errorf("%w: %q", ErrInvalidBucket, bucket)
	}
	return nil
}

// cleanContentType returns contentType in canonical form, DefaultContentType
// for none, or an error wrapping ErrInvalidContentType.
func cleanContentType(contentType string) (string, error) {
	if strings.TrimSpace(contentType) == "" {
		return DefaultContentType, nil
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return "", fmt.Errorf("%w: %q", ErrInvalidContentType, contentType)
	}
	// ParseMediaType accepts a bare token; a content type is type/subtype.
	major, minor, _ := strings.Cut(mediaType, "/")
	formatted := mime.FormatMediaType(mediaType, params)
	if major == "" || minor == "" || formatted == "" {
		return "", fmt.Errorf("%w: %q", ErrInvalidContentType, contentType)
	}
	return formatted, nil
}

func validateTTL(ttl time.Duration) error {
	if ttl <= 0 || ttl > MaxSignedURLTTL {
		return fmt.Errorf("%w: %s (allowed: up to %s)", ErrInvalidTTL, ttl, MaxSignedURLTTL)
	}
	return nil
}

// Media types a browser shows without running anything from them. SVG and HTML
// are deliberately absent: both can carry script.
var passiveTypes = map[string]bool{
	"image/jpeg":      true,
	"image/png":       true,
	"image/webp":      true,
	"image/gif":       true,
	"image/avif":      true,
	"application/pdf": true,
	"text/plain":      true,
}

// presentation is SignOptions after validation: what a download response says
// about the object.
type presentation struct {
	// contentType is the canonical override, or "" to use the stored type.
	contentType string
	// disposition is a complete Content-Disposition header value.
	disposition string
}

func present(opts SignOptions) (presentation, error) {
	var p presentation
	if strings.TrimSpace(opts.ContentType) != "" {
		contentType, err := cleanContentType(opts.ContentType)
		if err != nil {
			return presentation{}, err
		}
		p.contentType = contentType
	}
	kind := "attachment"
	if opts.Inline && p.contentType != "" {
		if mediaType, _, err := mime.ParseMediaType(p.contentType); err == nil && passiveTypes[mediaType] {
			kind = "inline"
		}
	}
	p.disposition = kind
	if name := downloadName(opts.Filename); name != "" {
		// FormatMediaType quotes the name and switches to the RFC 2231 form for
		// anything outside ASCII, so the name cannot break out of the header.
		if value := mime.FormatMediaType(kind, map[string]string{"filename": name}); value != "" {
			p.disposition = value
		}
	}
	return p, nil
}

// downloadName reduces a client-supplied filename to something safe to suggest:
// the last path component, without control characters.
func downloadName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "." || name == ".." {
		return ""
	}
	if len(name) > maxSegmentLength {
		name = strings.ToValidUTF8(name[:maxSegmentLength], "")
	}
	return name
}
