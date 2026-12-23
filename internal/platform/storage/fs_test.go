package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"
)

var testSigningKey = []byte("0123456789abcdef0123456789abcdef")

// testClock is a clock tests can move.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newTestFS(t *testing.T) (store *FS, root string, clock *testClock) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "storage")
	clock = &testClock{now: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)}
	store, err := NewFS(FSConfig{Root: root, BaseURL: "http://files.test/v1/files", SigningKey: testSigningKey, Now: clock.Now})
	if err != nil {
		t.Fatalf("NewFS: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, root, clock
}

func put(t *testing.T, store Blob, bucket Bucket, key, content, contentType string) {
	t.Helper()
	if err := store.Put(context.Background(), bucket, key, strings.NewReader(content), int64(len(content)), contentType); err != nil {
		t.Fatalf("Put(%s, %s): %v", bucket, key, err)
	}
}

func read(t *testing.T, store Blob, bucket Bucket, key string) (string, ObjectInfo) {
	t.Helper()
	r, info, err := store.Get(context.Background(), bucket, key)
	if err != nil {
		t.Fatalf("Get(%s, %s): %v", bucket, key, err)
	}
	defer func() { _ = r.Close() }()
	content, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("reading %s: %v", key, err)
	}
	return string(content), info
}

// tree lists every file below dir, relative to it.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	return files
}

func TestFSStoresAndReturnsObjects(t *testing.T) {
	store, root, _ := newTestFS(t)
	ctx := context.Background()
	const key = "media/3f0e9c1a/original"

	put(t, store, Private, key, "registration book scan", "application/pdf")
	content, info := read(t, store, Private, key)
	if content != "registration book scan" {
		t.Fatalf("content = %q", content)
	}
	if info.Key != key || info.Size != 22 || info.ContentType != "application/pdf" || time.Since(info.ModTime) > time.Minute {
		t.Fatalf("info = %+v", info)
	}
	if stat, err := store.Stat(ctx, Private, key); err != nil || stat != info {
		t.Fatalf("Stat = %+v, %v; want %+v", stat, err, info)
	}
	// On disk: the object and its sidecar, inside the private tree, and nothing
	// left over from writing them.
	if got := tree(t, root); !slices.Equal(got, []string{"private/media/3f0e9c1a/.original.meta", "private/media/3f0e9c1a/original"}) {
		t.Fatalf("files on disk: %v", got)
	}

	// Replacing an object replaces its content and its type together.
	put(t, store, Private, key, "a clearer scan", "image/png")
	if content, info := read(t, store, Private, key); content != "a clearer scan" || info.ContentType != "image/png" {
		t.Fatalf("after replacing: %q, %+v", content, info)
	}

	if err := store.Delete(ctx, Private, key); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, _, err := store.Get(ctx, Private, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after Delete: %v, want ErrNotFound", err)
	}
	if _, err := store.Stat(ctx, Private, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Stat after Delete: %v, want ErrNotFound", err)
	}
	if err := store.Delete(ctx, Private, key); err != nil {
		t.Fatalf("deleting a missing object: %v", err)
	}
	if got := tree(t, root); len(got) != 0 {
		t.Fatalf("files left after Delete: %v", got)
	}
}

func TestFSKeepsTheBucketsApart(t *testing.T) {
	store, _, _ := newTestFS(t)
	ctx := context.Background()
	const key = "media/a/w800.webp"

	put(t, store, Private, key, "the original", "image/jpeg")
	if _, _, err := store.Get(ctx, Public, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a private object is visible in the public bucket: %v", err)
	}
	put(t, store, Public, key, "the rendition", "image/webp")
	if content, _ := read(t, store, Private, key); content != "the original" {
		t.Fatalf("private object = %q", content)
	}
	if err := store.Delete(ctx, Public, key); err != nil {
		t.Fatal(err)
	}
	if content, _ := read(t, store, Private, key); content != "the original" {
		t.Fatal("deleting the public object removed the private one")
	}
	for _, bucket := range []Bucket{"", "PRIVATE", "tmp", "../private"} {
		if err := store.Put(ctx, bucket, key, strings.NewReader("x"), 1, ""); !errors.Is(err, ErrInvalidBucket) {
			t.Errorf("bucket %q: err = %v, want ErrInvalidBucket", bucket, err)
		}
	}
}

func TestFSRefusesKeysThatWouldEscape(t *testing.T) {
	store, root, _ := newTestFS(t)
	ctx := context.Background()
	// Something worth protecting right beside the storage root.
	outside := filepath.Join(filepath.Dir(root), "secret")
	if err := os.WriteFile(outside, []byte("do not touch"), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, key := range invalidKeys {
		for _, bucket := range []Bucket{Private, Public} {
			if err := store.Put(ctx, bucket, key, strings.NewReader("pwned"), 5, ""); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("%s: Put(%q) = %v, want ErrInvalidKey", name, key, err)
			}
			if _, _, err := store.Get(ctx, bucket, key); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("%s: Get(%q) = %v, want ErrInvalidKey", name, key, err)
			}
			if _, err := store.Stat(ctx, bucket, key); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("%s: Stat(%q) = %v, want ErrInvalidKey", name, key, err)
			}
			if err := store.Delete(ctx, bucket, key); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("%s: Delete(%q) = %v, want ErrInvalidKey", name, key, err)
			}
		}
		if _, err := store.SignedURL(ctx, key, time.Minute, SignOptions{}); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("%s: SignedURL(%q) = %v, want ErrInvalidKey", name, key, err)
		}
		if got := store.PublicURL(key); got != "" {
			t.Errorf("%s: PublicURL(%q) = %q, want none", name, key, got)
		}
	}

	if got, err := os.ReadFile(outside); err != nil || string(got) != "do not touch" {
		t.Fatalf("the file outside the root was changed: %q, %v", got, err)
	}
	if got := tree(t, filepath.Dir(root)); !slices.Equal(got, []string{"secret"}) {
		t.Fatalf("files were created: %v", got)
	}
}

// Even a symbolic link planted inside the tree cannot lead the driver out.
func TestFSDoesNotFollowLinksOutOfItsRoot(t *testing.T) {
	store, root, _ := newTestFS(t)
	ctx := context.Background()
	outside := filepath.Join(filepath.Dir(root), "outside")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "passwd"), []byte("root:x:0:0"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "private", "link")); err != nil {
		t.Skipf("cannot create symbolic links here: %v", err)
	}

	if r, _, err := store.Get(ctx, Private, "link/passwd"); err == nil {
		_ = r.Close()
		t.Fatal("Get followed a link out of the storage root")
	}
	if _, err := store.Stat(ctx, Private, "link/passwd"); err == nil {
		t.Fatal("Stat followed a link out of the storage root")
	}
	if err := store.Put(ctx, Private, "link/planted", strings.NewReader("x"), 1, ""); err == nil {
		t.Fatal("Put followed a link out of the storage root")
	}
	if err := store.Delete(ctx, Private, "link/passwd"); err == nil {
		// Delete reports nothing for a missing object, so check the file itself.
		if _, statErr := os.Stat(filepath.Join(outside, "passwd")); statErr != nil {
			t.Fatal("Delete removed a file outside the storage root")
		}
	}
	if got := tree(t, outside); !slices.Equal(got, []string{"passwd"}) {
		t.Fatalf("files outside the root: %v", got)
	}
}

func TestFSWritesAtomically(t *testing.T) {
	store, root, _ := newTestFS(t)
	ctx := context.Background()
	const key = "media/a/original"
	put(t, store, Private, key, "version one", "image/jpeg")
	before := tree(t, root)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	failures := map[string]struct {
		ctx  context.Context
		r    io.Reader
		size int64
		want error
	}{
		"reader fails half-way":  {ctx, io.MultiReader(strings.NewReader("version"), iotest.ErrReader(io.ErrUnexpectedEOF)), -1, io.ErrUnexpectedEOF},
		"shorter than announced": {ctx, strings.NewReader("short"), 50, ErrSizeMismatch},
		"longer than announced":  {ctx, strings.NewReader("much longer than announced"), 4, ErrSizeMismatch},
		"cancelled":              {cancelled, strings.NewReader("version two"), 11, context.Canceled},
	}
	for name, f := range failures {
		err := store.Put(f.ctx, Private, key, f.r, f.size, "text/plain")
		if !errors.Is(err, f.want) {
			t.Errorf("%s: err = %v, want %v", name, err, f.want)
		}
		// The failed write left neither a partial object nor a temporary file,
		// and the object that was there is intact, type included.
		if got := tree(t, root); !slices.Equal(got, before) {
			t.Errorf("%s: files on disk changed: %v", name, got)
		}
		if content, info := read(t, store, Private, key); content != "version one" || info.ContentType != "image/jpeg" {
			t.Errorf("%s: the existing object was damaged: %q, %+v", name, content, info)
		}
	}

	// A failed first write leaves no object at all.
	if err := store.Put(ctx, Private, "media/b/original", strings.NewReader("x"), 2, ""); !errors.Is(err, ErrSizeMismatch) {
		t.Fatalf("err = %v, want ErrSizeMismatch", err)
	}
	if _, err := store.Stat(ctx, Private, "media/b/original"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a failed write left an object behind: %v", err)
	}
}

func TestFSConcurrentWritersNeverMixContent(t *testing.T) {
	store, root, _ := newTestFS(t)
	const key, writers = "media/a/original", 8
	versions := make([]string, writers)
	for i := range versions {
		versions[i] = strings.Repeat(string(rune('a'+i)), 256<<10)
	}

	// Every version has a content type of its own, named after its content.
	typeOf := func(version string) string { return "application/x-version-" + version[:1] }

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for _, version := range versions {
		wg.Go(func() {
			err := store.Put(context.Background(), Private, key, strings.NewReader(version), int64(len(version)), typeOf(version))
			if err != nil {
				t.Errorf("Put: %v", err)
			}
		})
	}
	// Readers running alongside see whole versions only.
	var readers sync.WaitGroup
	for range 4 {
		readers.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				r, _, err := store.Get(context.Background(), Private, key)
				if errors.Is(err, ErrNotFound) {
					continue
				}
				if err != nil {
					t.Errorf("Get: %v", err)
					return
				}
				content, err := io.ReadAll(r)
				_ = r.Close()
				if err != nil || !slices.Contains(versions, string(content)) {
					t.Errorf("a reader saw a torn object (%d bytes, err %v)", len(content), err)
					return
				}
			}
		})
	}
	wg.Wait()
	close(stop)
	readers.Wait()

	content, info := read(t, store, Private, key)
	if !slices.Contains(versions, content) {
		t.Fatalf("the final object is a mixture (%d bytes)", len(content))
	}
	if info.ContentType != typeOf(content) {
		t.Fatalf("the final object has the content of one writer and the type of another: %s holding %q...",
			info.ContentType, content[:1])
	}
	if got := tree(t, root); len(got) != 2 {
		t.Fatalf("temporary files were left behind: %v", got)
	}
}

func TestFSContentTypes(t *testing.T) {
	store, _, _ := newTestFS(t)
	ctx := context.Background()

	put(t, store, Private, "a", "x", "")
	if _, info := read(t, store, Private, "a"); info.ContentType != DefaultContentType {
		t.Errorf("default content type = %q", info.ContentType)
	}
	put(t, store, Private, "b", "x", "IMAGE/JPEG")
	if _, info := read(t, store, Private, "b"); info.ContentType != "image/jpeg" {
		t.Errorf("content type = %q, want the canonical form", info.ContentType)
	}
	for _, bad := range []string{"not a type", "text/html\r\nX-Injected: 1"} {
		if err := store.Put(ctx, Private, "c", strings.NewReader("x"), 1, bad); !errors.Is(err, ErrInvalidContentType) {
			t.Errorf("content type %q: err = %v, want ErrInvalidContentType", bad, err)
		}
	}
	if _, err := store.Stat(ctx, Private, "c"); !errors.Is(err, ErrNotFound) {
		t.Error("an object with an invalid content type was stored")
	}
}

func TestFSUnknownSizeAndEmptyObjects(t *testing.T) {
	store, _, _ := newTestFS(t)
	ctx := context.Background()
	large := bytes.Repeat([]byte("0123456789abcdef"), 1<<16) // 1 MiB

	if err := store.Put(ctx, Public, "renditions/a.webp", bytes.NewReader(large), -1, "image/webp"); err != nil {
		t.Fatalf("Put with unknown size: %v", err)
	}
	r, info, err := store.Get(ctx, Public, "renditions/a.webp")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(r)
	_ = r.Close()
	if !bytes.Equal(got, large) || info.Size != int64(len(large)) {
		t.Fatalf("stored %d bytes (info %d), want %d", len(got), info.Size, len(large))
	}

	put(t, store, Private, "empty", "", "text/plain")
	if content, info := read(t, store, Private, "empty"); content != "" || info.Size != 0 {
		t.Fatalf("empty object: %q, %+v", content, info)
	}
}

func TestFSADirectoryIsNotAnObject(t *testing.T) {
	store, _, _ := newTestFS(t)
	ctx := context.Background()
	put(t, store, Private, "media/a/original", "x", "")

	if _, _, err := store.Get(ctx, Private, "media/a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get of a directory: %v, want ErrNotFound", err)
	}
	if _, err := store.Stat(ctx, Private, "media"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Stat of a directory: %v, want ErrNotFound", err)
	}
	if err := store.Delete(ctx, Private, "media/a"); err != nil {
		t.Errorf("Delete of a directory: %v", err)
	}
	if _, err := store.Stat(ctx, Private, "media/a/original"); err != nil {
		t.Errorf("deleting a directory key removed the objects beneath it: %v", err)
	}
	// Nothing can exist beneath a key that is itself an object.
	if _, _, err := store.Get(ctx, Private, "media/a/original/deeper"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get beneath an object: %v, want ErrNotFound", err)
	}
}

func TestNewFSValidatesItsConfiguration(t *testing.T) {
	valid := FSConfig{Root: t.TempDir(), BaseURL: "/api/v1/files", SigningKey: testSigningKey}
	store, err := NewFS(valid)
	if err != nil {
		t.Fatalf("a valid configuration was rejected: %v", err)
	}
	if got := store.PublicURL("a/b.webp"); got != "/api/v1/files/public/a/b.webp" {
		t.Errorf("PublicURL with a path base = %q", got)
	}
	_ = store.Close()

	for name, change := range map[string]func(c *FSConfig){
		"no root":             func(c *FSConfig) { c.Root = "" },
		"short signing key":   func(c *FSConfig) { c.SigningKey = []byte("too short") },
		"no signing key":      func(c *FSConfig) { c.SigningKey = nil },
		"no base URL":         func(c *FSConfig) { c.BaseURL = "" },
		"relative base URL":   func(c *FSConfig) { c.BaseURL = "files" },
		"base URL with query": func(c *FSConfig) { c.BaseURL = "http://files.test/f?x=1" },
		"root is a file": func(c *FSConfig) {
			file := filepath.Join(t.TempDir(), "file")
			if err := os.WriteFile(file, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			c.Root = file
		},
	} {
		cfg := valid
		change(&cfg)
		if store, err := NewFS(cfg); err == nil {
			_ = store.Close()
			t.Errorf("%s: accepted", name)
		}
	}
}
