package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
)

const (
	testPrivateBucket = "alder-private"
	testPublicBucket  = "alder-public"
)

// newTestS3 runs the driver against an in-process S3 server.
func newTestS3(t *testing.T) (store *S3, backend *s3mem.Backend, endpoint string) {
	t.Helper()
	backend = s3mem.New()
	srv := httptest.NewServer(gofakes3.New(backend).Server())
	t.Cleanup(srv.Close)

	// The endpoint is given as the configuration has it: host:port, plus a flag.
	// PathStyle is left off, so the test also covers the client choosing path
	// addressing by itself for a self-hosted service.
	store, err := NewS3(S3Config{
		Endpoint:      strings.TrimPrefix(srv.URL, "http://"),
		UseTLS:        false,
		AccessKey:     "test-access-key",
		SecretKey:     "test-secret-key",
		PrivateBucket: testPrivateBucket,
		PublicBucket:  testPublicBucket,
		PublicBaseURL: srv.URL + "/" + testPublicBucket + "/",
	})
	if err != nil {
		t.Fatalf("NewS3: %v", err)
	}
	if err := store.EnsureBuckets(context.Background()); err != nil {
		t.Fatalf("EnsureBuckets: %v", err)
	}
	return store, backend, srv.URL
}

func stored(t *testing.T, backend *s3mem.Backend, bucket, key string) bool {
	t.Helper()
	obj, err := backend.HeadObject(bucket, key)
	if err != nil {
		if gofakes3.HasErrorCode(err, gofakes3.ErrNoSuchKey) {
			return false
		}
		t.Fatalf("inspecting the backend: %v", err)
	}
	return obj != nil
}

func TestS3StoresAndReturnsObjects(t *testing.T) {
	store, backend, _ := newTestS3(t)
	ctx := context.Background()
	const key = "media/3f0e9c1a/original"

	put(t, store, Private, key, "registration book scan", "application/pdf")
	if !stored(t, backend, testPrivateBucket, key) || stored(t, backend, testPublicBucket, key) {
		t.Fatal("the object is not in the private bucket alone")
	}
	content, info := read(t, store, Private, key)
	if content != "registration book scan" {
		t.Fatalf("content = %q", content)
	}
	if info.Key != key || info.Size != 22 || info.ContentType != "application/pdf" || info.ModTime.IsZero() {
		t.Fatalf("info = %+v", info)
	}
	if stat, err := store.Stat(ctx, Private, key); err != nil || stat.Size != 22 || stat.ContentType != "application/pdf" || stat.Key != key {
		t.Fatalf("Stat = %+v, %v", stat, err)
	}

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
}

func TestS3KeepsTheBucketsApart(t *testing.T) {
	store, backend, _ := newTestS3(t)
	ctx := context.Background()
	const key = "media/a/w800.webp"

	put(t, store, Private, key, "the original", "image/jpeg")
	if _, _, err := store.Get(ctx, Public, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a private object is visible in the public bucket: %v", err)
	}
	put(t, store, Public, key, "the rendition", "image/webp")
	if !stored(t, backend, testPublicBucket, key) {
		t.Fatal("the public object is not in the public bucket")
	}
	if err := store.Delete(ctx, Public, key); err != nil {
		t.Fatal(err)
	}
	if content, _ := read(t, store, Private, key); content != "the original" {
		t.Fatal("deleting the public object removed the private one")
	}
	if err := store.Put(ctx, "tmp", key, strings.NewReader("x"), 1, ""); !errors.Is(err, ErrInvalidBucket) {
		t.Errorf("unknown bucket: err = %v, want ErrInvalidBucket", err)
	}
}

func TestS3ValidatesKeysBeforeTalkingToTheService(t *testing.T) {
	store, _, _ := newTestS3(t)
	ctx := context.Background()
	for name, key := range invalidKeys {
		if err := store.Put(ctx, Private, key, strings.NewReader("x"), 1, ""); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("%s: Put(%q) = %v, want ErrInvalidKey", name, key, err)
		}
		if _, _, err := store.Get(ctx, Public, key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("%s: Get(%q) = %v, want ErrInvalidKey", name, key, err)
		}
		if _, err := store.Stat(ctx, Private, key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("%s: Stat(%q) = %v, want ErrInvalidKey", name, key, err)
		}
		if err := store.Delete(ctx, Private, key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("%s: Delete(%q) = %v, want ErrInvalidKey", name, key, err)
		}
		if _, err := store.SignedURL(ctx, key, time.Minute, SignOptions{}); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("%s: SignedURL(%q) = %v, want ErrInvalidKey", name, key, err)
		}
		if got := store.PublicURL(key); got != "" {
			t.Errorf("%s: PublicURL(%q) = %q, want none", name, key, got)
		}
	}
	if err := store.Put(ctx, Private, "a", strings.NewReader("x"), 1, "nonsense"); !errors.Is(err, ErrInvalidContentType) {
		t.Errorf("invalid content type: err = %v, want ErrInvalidContentType", err)
	}
}

func TestS3SignedURLIsAPresignedGetOfThePrivateBucket(t *testing.T) {
	store, _, endpoint := newTestS3(t)
	ctx := context.Background()
	const key = "documents/7d9f/original"
	put(t, store, Private, key, "%PDF-1.7 registration book", "application/octet-stream")

	link, err := store.SignedURL(ctx, key, 2*time.Minute, SignOptions{
		Filename: "registration book.pdf", ContentType: "application/pdf", Inline: true,
	})
	if err != nil {
		t.Fatalf("SignedURL: %v", err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(link, endpoint+"/"+testPrivateBucket+"/"+key+"?") {
		t.Fatalf("signed URL = %s", link)
	}
	q := u.Query()
	if q.Get("X-Amz-Signature") == "" || q.Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" || q.Get("X-Amz-Expires") != "120" {
		t.Fatalf("not a two-minute SigV4 presigned URL: %v", q)
	}
	if !strings.Contains(q.Get("X-Amz-Credential"), "test-access-key/") || strings.Contains(link, "test-secret-key") {
		t.Fatalf("credential handling: %v", q)
	}

	// Anyone holding the link can fetch the object, presented as signed.
	resp, err := http.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "%PDF-1.7 registration book" {
		t.Fatalf("status %d, body %q", resp.StatusCode, body)
	}
	for header, want := range map[string]string{
		"Content-Type":        "application/pdf",
		"Content-Disposition": `inline; filename="registration book.pdf"`,
		"Cache-Control":       "private, no-store",
	} {
		if resp.Header.Get(header) != want {
			t.Errorf("%s = %q, want %q", header, resp.Header.Get(header), want)
		}
	}

	// The same presentation rules as the fs driver.
	download, err := store.SignedURL(ctx, key, time.Minute, SignOptions{ContentType: "text/html", Inline: true})
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := url.Parse(download); u.Query().Get("response-content-disposition") != "attachment" ||
		u.Query().Get("response-content-type") != "text/html" {
		t.Errorf("active content would be displayed inline: %s", download)
	}
	plain, err := store.SignedURL(ctx, key, 300*time.Millisecond, SignOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := url.Parse(plain); u.Query().Get("X-Amz-Expires") != "1" || u.Query().Has("response-content-type") {
		t.Errorf("a sub-second lifetime should round up to one second, without a type override: %s", plain)
	}

	for _, ttl := range []time.Duration{0, -time.Minute, MaxSignedURLTTL + time.Second} {
		if _, err := store.SignedURL(ctx, key, ttl, SignOptions{}); !errors.Is(err, ErrInvalidTTL) {
			t.Errorf("ttl %s: err = %v, want ErrInvalidTTL", ttl, err)
		}
	}
	if _, err := store.SignedURL(ctx, key, time.Minute, SignOptions{ContentType: "nonsense"}); !errors.Is(err, ErrInvalidContentType) {
		t.Errorf("invalid content type: err = %v, want ErrInvalidContentType", err)
	}
}

func TestS3PublicURLAddressesThePublicBucketOnly(t *testing.T) {
	store, _, endpoint := newTestS3(t)
	const public, private = "renditions/3f0e/w1600.webp", "documents/7d9f/original"
	put(t, store, Public, public, "RIFF....WEBP", "image/webp")
	put(t, store, Private, private, "national identity card", "image/jpeg")

	address := store.PublicURL(public)
	if address != endpoint+"/"+testPublicBucket+"/"+public {
		t.Fatalf("PublicURL = %s", address)
	}
	resp, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "RIFF....WEBP" {
		t.Fatalf("public object: status %d, body %q", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("public object Cache-Control = %q", got)
	}
	if got := resp.Header.Get("Content-Type"); got != "image/webp" {
		t.Errorf("public object Content-Type = %q", got)
	}

	// The private key, asked for through the public address, finds nothing.
	leaked := store.PublicURL(private)
	if strings.Contains(leaked, testPrivateBucket) {
		t.Fatalf("PublicURL points into the private bucket: %s", leaked)
	}
	resp, err = http.Get(leaked)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || strings.Contains(string(body), "identity") {
		t.Fatalf("a private object is reachable through PublicURL: status %d, body %q", resp.StatusCode, body)
	}
}

func TestS3EnforcesTheAnnouncedSize(t *testing.T) {
	store, backend, _ := newTestS3(t)
	ctx := context.Background()
	// The same content as a seekable source (a file, a buffer) and as a plain
	// stream (a request body), which the driver has to check differently.
	sources := map[string]func(content string) io.Reader{
		"seekable": func(content string) io.Reader { return strings.NewReader(content) },
		"stream":   func(content string) io.Reader { return io.MultiReader(strings.NewReader(content)) },
	}
	for name, source := range sources {
		short, long, exact := "short-"+name, "long-"+name, "exact-"+name
		if err := store.Put(ctx, Private, short, source("short"), 50, ""); !errors.Is(err, ErrSizeMismatch) {
			t.Errorf("%s shorter than announced: err = %v, want ErrSizeMismatch", name, err)
		}
		if err := store.Put(ctx, Private, long, source("much longer than announced"), 4, ""); !errors.Is(err, ErrSizeMismatch) {
			t.Errorf("%s longer than announced: err = %v, want ErrSizeMismatch", name, err)
		}
		for _, key := range []string{short, long} {
			if stored(t, backend, testPrivateBucket, key) {
				t.Errorf("a mis-sized upload left object %q behind", key)
			}
		}
		if err := store.Put(ctx, Private, exact, source("exactly right"), 13, ""); err != nil {
			t.Errorf("%s of exactly the announced size: %v", name, err)
		}
		if content, _ := read(t, store, Private, exact); content != "exactly right" {
			t.Errorf("%s: stored %q", name, content)
		}
	}
}

func TestS3UnknownSizeAndEmptyObjects(t *testing.T) {
	store, _, _ := newTestS3(t)
	ctx := context.Background()
	large := bytes.Repeat([]byte("0123456789abcdef"), 1<<16) // 1 MiB

	// A reader whose length the client cannot discover, as a streamed re-encode.
	if err := store.Put(ctx, Public, "renditions/a.webp", io.MultiReader(bytes.NewReader(large)), -1, "image/webp"); err != nil {
		t.Fatalf("Put with unknown size: %v", err)
	}
	r, info, err := store.Get(ctx, Public, "renditions/a.webp")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(r)
	_ = r.Close()
	if !bytes.Equal(got, large) || info.Size != int64(len(large)) || info.ContentType != "image/webp" {
		t.Fatalf("stored %d bytes (info %+v), want %d", len(got), info, len(large))
	}

	put(t, store, Private, "empty", "", "text/plain")
	if content, info := read(t, store, Private, "empty"); content != "" || info.Size != 0 {
		t.Fatalf("empty object: %q, %+v", content, info)
	}
}

func TestS3SignsForTheAddressBrowsersUse(t *testing.T) {
	// The service is only reachable on an internal address; signing must still
	// work, offline, for the address visitors will use.
	store, err := NewS3(S3Config{
		Endpoint:        "storage.internal:9000",
		PresignEndpoint: "https://files.alder.example",
		AccessKey:       "test-access-key",
		SecretKey:       "test-secret-key",
		PrivateBucket:   testPrivateBucket,
		PublicBucket:    testPublicBucket,
		PublicBaseURL:   "https://media.alder.example",
		PathStyle:       true,
	})
	if err != nil {
		t.Fatalf("NewS3: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	link, err := store.SignedURL(ctx, "documents/a", time.Minute, SignOptions{})
	if err != nil {
		t.Fatalf("SignedURL: %v", err)
	}
	if !strings.HasPrefix(link, "https://files.alder.example/"+testPrivateBucket+"/documents/a?") {
		t.Fatalf("signed URL = %s", link)
	}
	if got := store.PublicURL("renditions/a.webp"); got != "https://media.alder.example/renditions/a.webp" {
		t.Fatalf("PublicURL = %s", got)
	}
}

func TestEnsureBucketsIsIdempotent(t *testing.T) {
	store, backend, _ := newTestS3(t)
	if err := store.EnsureBuckets(context.Background()); err != nil {
		t.Fatalf("second EnsureBuckets: %v", err)
	}
	for _, name := range []string{testPrivateBucket, testPublicBucket} {
		if exists, err := backend.BucketExists(name); err != nil || !exists {
			t.Errorf("bucket %s: exists=%v err=%v", name, exists, err)
		}
	}
}

func TestNewS3ValidatesItsConfiguration(t *testing.T) {
	valid := S3Config{
		Endpoint: "https://s3.example.com", AccessKey: "k", SecretKey: "s",
		PrivateBucket: testPrivateBucket, PublicBucket: testPublicBucket, PublicBaseURL: "https://media.alder.example",
	}
	if _, err := NewS3(valid); err != nil {
		t.Fatalf("a valid configuration was rejected: %v", err)
	}
	for name, change := range map[string]func(c *S3Config){
		// One bucket for both would make every private object public.
		"same bucket twice":        func(c *S3Config) { c.PublicBucket = c.PrivateBucket },
		"no private bucket":        func(c *S3Config) { c.PrivateBucket = "" },
		"no public bucket":         func(c *S3Config) { c.PublicBucket = "" },
		"no access key":            func(c *S3Config) { c.AccessKey = "" },
		"no secret key":            func(c *S3Config) { c.SecretKey = "" },
		"endpoint with a path":     func(c *S3Config) { c.Endpoint = "https://s3.example.com/bucket" },
		"endpoint with a login":    func(c *S3Config) { c.Endpoint = "https://key:secret@s3.example.com" },
		"endpoint of another kind": func(c *S3Config) { c.Endpoint = "ftp://s3.example.com" },
		"no endpoint":              func(c *S3Config) { c.Endpoint = "" },
		"bad presign endpoint":     func(c *S3Config) { c.PresignEndpoint = "files.alder.example/private" },
		"no public base URL":       func(c *S3Config) { c.PublicBaseURL = "" },
		"relative public base URL": func(c *S3Config) { c.PublicBaseURL = "/media" },
	} {
		cfg := valid
		change(&cfg)
		if _, err := NewS3(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestParseEndpoint(t *testing.T) {
	for _, c := range []struct {
		endpoint   string
		useTLS     bool
		wantHost   string
		wantSecure bool
	}{
		{"s3.eu-central-1.amazonaws.com", true, "s3.eu-central-1.amazonaws.com", true},
		{"127.0.0.1:9000", false, "127.0.0.1:9000", false},
		{"minio:9000", true, "minio:9000", true},
		// A scheme speaks for itself, whatever the flag says.
		{"http://127.0.0.1:9000", true, "127.0.0.1:9000", false},
		{"https://s3.example.com/", false, "s3.example.com", true},
	} {
		host, secure, err := parseEndpoint(c.endpoint, c.useTLS)
		if err != nil || host != c.wantHost || secure != c.wantSecure {
			t.Errorf("parseEndpoint(%q, %v) = %q, %v, %v; want %q, %v",
				c.endpoint, c.useTLS, host, secure, err, c.wantHost, c.wantSecure)
		}
	}
}

// Both drivers satisfy the interface domains depend on.
var (
	_ Blob = (*FS)(nil)
	_ Blob = (*S3)(nil)
)
