package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	minSigningKeyLength = 32

	dirMode  = 0o750
	fileMode = 0o640
)

// FSConfig configures the file-system driver.
type FSConfig struct {
	// Root is the directory that holds the private/ and public/ trees. It is
	// created when missing.
	Root string
	// BaseURL is the address at which a browser reaches Handler, for example
	// "http://localhost:8080/v1/files" or, behind a proxy, "/api/v1/files".
	BaseURL string
	// SigningKey authenticates signed URLs. It must be at least 32 random bytes
	// and the same in every process that serves or issues them.
	SigningKey []byte
	// Now replaces the clock in tests.
	Now func() time.Time
}

// FS stores objects as files beneath a root directory:
//
//	<root>/private/<key>     private objects
//	<root>/public/<key>      public objects
//
// Beside every object lies a hidden sidecar file with its content type. Each
// tree is opened as an os.Root, so no key and no symbolic link can make the
// driver touch a file outside it. Writes go to a temporary file that is renamed
// into place, so a reader sees the old object or the new one, never a part.
//
// Signed URLs are HMAC-signed links to Handler, which must be mounted where
// FSConfig.BaseURL says.
//
// The driver suits local development and single-node deployments. Processes
// that share the directory see each other's objects, but only writers within
// one process are kept from interleaving on the same key.
type FS struct {
	roots   map[Bucket]*os.Root
	baseURL string
	key     []byte
	now     func() time.Time

	// An object is two files, its data and its sidecar. These locks, picked by
	// key, keep the renames and removals of one object from interleaving with
	// another writer's, so data and content type always belong together. They
	// are held only for those few system calls, never while content is copied.
	commit [64]sync.Mutex
}

// NewFS opens (creating it if necessary) the storage directory.
func NewFS(cfg FSConfig) (*FS, error) {
	if cfg.Root == "" {
		return nil, errors.New("storage: the fs driver needs a root directory")
	}
	if len(cfg.SigningKey) < minSigningKeyLength {
		return nil, fmt.Errorf("storage: the signing key must be at least %d bytes", minSigningKeyLength)
	}
	base, err := url.Parse(cfg.BaseURL)
	if err != nil || cfg.BaseURL == "" || base.RawQuery != "" || base.Fragment != "" ||
		(base.Host == "" && !strings.HasPrefix(base.Path, "/")) {
		return nil, fmt.Errorf("storage: the fs base URL %q must be an absolute URL or a rooted path", cfg.BaseURL)
	}

	s := &FS{
		roots:   make(map[Bucket]*os.Root, 2),
		baseURL: strings.TrimRight(cfg.BaseURL, "/"),
		key:     append([]byte(nil), cfg.SigningKey...),
		now:     cfg.Now,
	}
	if s.now == nil {
		s.now = time.Now
	}
	for _, bucket := range []Bucket{Private, Public} {
		dir := filepath.Join(cfg.Root, string(bucket))
		if err := os.MkdirAll(dir, dirMode); err != nil {
			_ = s.Close()
			return nil, fmt.Errorf("storage: preparing %s: %w", dir, err)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			_ = s.Close()
			return nil, fmt.Errorf("storage: opening %s: %w", dir, err)
		}
		s.roots[bucket] = root
	}
	return s, nil
}

// Close releases the directory handles. The FS must not be used afterwards.
func (s *FS) Close() error {
	var first error
	for _, root := range s.roots {
		if err := root.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// sidecar is the metadata stored beside an object.
type sidecar struct {
	ContentType string `json:"content_type"`
}

func (s *FS) Put(ctx context.Context, bucket Bucket, key string, r io.Reader, size int64, contentType string) error {
	root, err := s.root(bucket, key)
	if err != nil {
		return err
	}
	if contentType, err = cleanContentType(contentType); err != nil {
		return err
	}
	meta, err := json.Marshal(sidecar{ContentType: contentType})
	if err != nil {
		return err
	}

	dir, _ := path.Split(key)
	if dir != "" {
		if err := root.MkdirAll(osPath(strings.TrimSuffix(dir, "/")), dirMode); err != nil {
			return fmt.Errorf("storage: storing %s: %w", key, err)
		}
	}
	// Temporary names start with a dot, which no key segment may, so they can
	// never collide with an object. They share the object's directory because a
	// rename is only atomic within one file system.
	tmpData := dir + ".tmp-" + randomName()
	tmpMeta := tmpData + ".meta"
	if err := writeFile(ctx, root, tmpData, r, size); err != nil {
		return fmt.Errorf("storage: storing %s: %w", key, err)
	}
	err = root.WriteFile(osPath(tmpMeta), meta, fileMode)
	if err == nil {
		lock := s.lock(bucket, key)
		lock.Lock()
		// Metadata first: the object then appears, complete with its content
		// type, in the single rename of its data.
		if err = root.Rename(osPath(tmpMeta), osPath(sidecarName(key))); err == nil {
			err = root.Rename(osPath(tmpData), osPath(key))
		}
		lock.Unlock()
	}
	if err != nil {
		_ = root.Remove(osPath(tmpData))
		_ = root.Remove(osPath(tmpMeta))
		return fmt.Errorf("storage: storing %s: %w", key, err)
	}
	return nil
}

func (s *FS) lock(bucket Bucket, key string) *sync.Mutex {
	h := fnv.New32a()
	h.Write([]byte(bucket))
	h.Write([]byte{'/'})
	h.Write([]byte(key))
	return &s.commit[h.Sum32()%uint32(len(s.commit))]
}

func (s *FS) Get(_ context.Context, bucket Bucket, key string) (io.ReadCloser, ObjectInfo, error) {
	f, info, err := s.open(bucket, key)
	if err != nil {
		return nil, ObjectInfo{}, err
	}
	return f, info, nil
}

func (s *FS) Stat(_ context.Context, bucket Bucket, key string) (ObjectInfo, error) {
	root, err := s.root(bucket, key)
	if err != nil {
		return ObjectInfo{}, err
	}
	stat, err := root.Stat(osPath(key))
	if err != nil {
		return ObjectInfo{}, objectError(key, err)
	}
	return describe(root, key, stat)
}

func (s *FS) Delete(_ context.Context, bucket Bucket, key string) error {
	root, err := s.root(bucket, key)
	if err != nil {
		return err
	}
	lock := s.lock(bucket, key)
	lock.Lock()
	defer lock.Unlock()
	switch stat, err := root.Stat(osPath(key)); {
	case missing(err):
		return nil
	case err != nil:
		return fmt.Errorf("storage: deleting %s: %w", key, err)
	case !stat.Mode().IsRegular():
		return nil // a directory of other objects is not an object
	}
	if err := root.Remove(osPath(key)); err != nil && !missing(err) {
		return fmt.Errorf("storage: deleting %s: %w", key, err)
	}
	_ = root.Remove(osPath(sidecarName(key)))
	return nil
}

func (s *FS) PublicURL(key string) string {
	if ValidateKey(key) != nil {
		return ""
	}
	return s.baseURL + "/" + string(Public) + "/" + key
}

// open returns the object's file, positioned at the start, and its description.
func (s *FS) open(bucket Bucket, key string) (*os.File, ObjectInfo, error) {
	root, err := s.root(bucket, key)
	if err != nil {
		return nil, ObjectInfo{}, err
	}
	f, err := root.Open(osPath(key))
	if err != nil {
		return nil, ObjectInfo{}, objectError(key, err)
	}
	stat, err := f.Stat()
	if err == nil {
		var info ObjectInfo
		if info, err = describe(root, key, stat); err == nil {
			return f, info, nil
		}
	}
	_ = f.Close()
	return nil, ObjectInfo{}, objectError(key, err)
}

// root validates the address of an object and returns its bucket's tree.
func (s *FS) root(bucket Bucket, key string) (*os.Root, error) {
	if err := validateBucket(bucket); err != nil {
		return nil, err
	}
	if err := ValidateKey(key); err != nil {
		return nil, err
	}
	return s.roots[bucket], nil
}

func describe(root *os.Root, key string, stat fs.FileInfo) (ObjectInfo, error) {
	if !stat.Mode().IsRegular() {
		// A directory that holds other objects is not itself an object.
		return ObjectInfo{}, ErrNotFound
	}
	info := ObjectInfo{Key: key, Size: stat.Size(), ContentType: DefaultContentType, ModTime: stat.ModTime()}
	var meta sidecar
	if raw, err := root.ReadFile(osPath(sidecarName(key))); err == nil && json.Unmarshal(raw, &meta) == nil {
		if contentType, err := cleanContentType(meta.ContentType); err == nil {
			info.ContentType = contentType
		}
	}
	return info, nil
}

// writeFile writes r to a new file and makes it durable. With a known size it
// insists on exactly that many bytes. Whatever goes wrong, no file is left.
func writeFile(ctx context.Context, root *os.Root, name string, r io.Reader, size int64) (err error) {
	f, err := root.OpenFile(osPath(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = root.Remove(osPath(name))
		}
	}()

	src := io.Reader(contextReader{ctx: ctx, r: r})
	if size >= 0 {
		src = io.LimitReader(src, size+1) // one byte more reveals an overlong body
	}
	written, err := io.Copy(f, src)
	if err != nil {
		return err
	}
	if size >= 0 && written != size {
		return ErrSizeMismatch
	}
	// Without this a crash shortly after the rename could leave an empty file
	// under the final name.
	return f.Sync()
}

// contextReader stops a long copy when its context ends.
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func sidecarName(key string) string {
	dir, name := path.Split(key)
	return dir + "." + name + ".meta"
}

func osPath(slashed string) string { return filepath.FromSlash(slashed) }

func missing(err error) bool {
	// ENOTDIR: a parent of the key is a file, so nothing can exist beneath it.
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

func objectError(key string, err error) error {
	if missing(err) || errors.Is(err, ErrNotFound) {
		return ErrNotFound
	}
	return fmt.Errorf("storage: reading %s: %w", key, err)
}

func randomName() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return hex.EncodeToString(b)
}
