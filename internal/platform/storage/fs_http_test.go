package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// fileServer mounts the driver's handler the way the API does and returns a
// function that turns a URL from the driver into one for the test server.
func fileServer(t *testing.T, store *FS) (rebase func(string) string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("/v1/files/", http.StripPrefix("/v1/files", store.Handler()))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return func(u string) string { return strings.Replace(u, "http://files.test", srv.URL, 1) }
}

type fetched struct {
	status int
	header http.Header
	body   string
}

func fetch(t *testing.T, method, target string, headers ...string) fetched {
	t.Helper()
	req, err := http.NewRequest(method, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	// Redirects are part of what is being tested, so they are not followed.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return fetched{status: resp.StatusCode, header: resp.Header, body: string(body)}
}

func signed(t *testing.T, store *FS, key string, ttl time.Duration, opts SignOptions) string {
	t.Helper()
	u, err := store.SignedURL(context.Background(), key, ttl, opts)
	if err != nil {
		t.Fatalf("SignedURL(%s): %v", key, err)
	}
	return u
}

func TestSignedURLServesAPrivateObject(t *testing.T) {
	store, _, _ := newTestFS(t)
	rebase := fileServer(t, store)
	const key = "documents/7d9f/original"
	put(t, store, Private, key, "%PDF-1.7 registration book", "application/pdf")

	link := signed(t, store, key, 2*time.Minute, SignOptions{Filename: "registration book.pdf"})
	if !strings.HasPrefix(link, "http://files.test/v1/files/private/"+key+"?") {
		t.Fatalf("signed URL = %s", link)
	}
	got := fetch(t, http.MethodGet, rebase(link))
	if got.status != http.StatusOK || got.body != "%PDF-1.7 registration book" {
		t.Fatalf("status %d, body %q", got.status, got.body)
	}
	for header, want := range map[string]string{
		"Content-Type":           "application/pdf",
		"Content-Disposition":    `attachment; filename="registration book.pdf"`,
		"X-Content-Type-Options": "nosniff",
		"Cache-Control":          "private, no-store",
		"Content-Length":         "26",
	} {
		if got.header.Get(header) != want {
			t.Errorf("%s = %q, want %q", header, got.header.Get(header), want)
		}
	}

	head := fetch(t, http.MethodHead, rebase(link))
	if head.status != http.StatusOK || head.body != "" || head.header.Get("Content-Length") != "26" {
		t.Errorf("HEAD: status %d, body %q, length %s", head.status, head.body, head.header.Get("Content-Length"))
	}
	part := fetch(t, http.MethodGet, rebase(link), "Range", "bytes=0-7")
	if part.status != http.StatusPartialContent || part.body != "%PDF-1.7" {
		t.Errorf("range request: status %d, body %q", part.status, part.body)
	}
	if post := fetch(t, http.MethodPost, rebase(link)); post.status != http.StatusMethodNotAllowed || post.header.Get("Allow") != "GET, HEAD" {
		t.Errorf("POST: status %d, Allow %q", post.status, post.header.Get("Allow"))
	}
}

func TestSignedURLFixesThePresentation(t *testing.T) {
	store, _, _ := newTestFS(t)
	rebase := fileServer(t, store)
	const key = "documents/7d9f/original"
	put(t, store, Private, key, "<script>alert(1)</script>", "text/html")

	cases := map[string]struct {
		opts            SignOptions
		wantType        string
		wantDisposition string
	}{
		"stored type, downloaded": {SignOptions{}, "text/html", "attachment"},
		"inline image":            {SignOptions{ContentType: "image/jpeg", Inline: true, Filename: "front.jpg"}, "image/jpeg", "inline; filename=front.jpg"},
		"inline pdf":              {SignOptions{ContentType: "application/pdf", Inline: true}, "application/pdf", "inline"},
		// Active content is never rendered, however the link was requested.
		"inline html is downloaded":  {SignOptions{ContentType: "text/html", Inline: true}, "text/html", "attachment"},
		"inline without a type":      {SignOptions{Inline: true}, "text/html", "attachment"},
		"path in the filename":       {SignOptions{Filename: "../../etc/passwd"}, "text/html", "attachment; filename=passwd"},
		"non-ascii filename":         {SignOptions{Filename: "Régistration.pdf"}, "text/html", "attachment; filename*=utf-8''R%C3%A9gistration.pdf"},
		"filename with line breaks":  {SignOptions{Filename: "a\r\nX-Injected: 1"}, "text/html", `attachment; filename="aX-Injected: 1"`},
		"override keeps its charset": {SignOptions{ContentType: "text/plain; charset=utf-8", Inline: true}, "text/plain; charset=utf-8", "inline"},
	}
	for name, c := range cases {
		got := fetch(t, http.MethodGet, rebase(signed(t, store, key, time.Minute, c.opts)))
		if got.status != http.StatusOK {
			t.Errorf("%s: status %d", name, got.status)
			continue
		}
		if got.header.Get("Content-Type") != c.wantType || got.header.Get("Content-Disposition") != c.wantDisposition {
			t.Errorf("%s: type %q disposition %q, want %q and %q", name,
				got.header.Get("Content-Type"), got.header.Get("Content-Disposition"), c.wantType, c.wantDisposition)
		}
		if got.header.Get("X-Injected") != "" || got.header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: headers %v", name, got.header)
		}
	}

	if _, err := store.SignedURL(context.Background(), key, time.Minute, SignOptions{ContentType: "nonsense"}); !errors.Is(err, ErrInvalidContentType) {
		t.Errorf("invalid content type: err = %v, want ErrInvalidContentType", err)
	}
	for _, ttl := range []time.Duration{0, -time.Minute, MaxSignedURLTTL + time.Second} {
		if _, err := store.SignedURL(context.Background(), key, ttl, SignOptions{}); !errors.Is(err, ErrInvalidTTL) {
			t.Errorf("ttl %s: err = %v, want ErrInvalidTTL", ttl, err)
		}
	}
}

func TestSignedURLExpires(t *testing.T) {
	store, _, clock := newTestFS(t)
	rebase := fileServer(t, store)
	put(t, store, Private, "doc", "secret", "text/plain")
	link := rebase(signed(t, store, "doc", 5*time.Minute, SignOptions{}))

	clock.Advance(5*time.Minute - time.Second)
	if got := fetch(t, http.MethodGet, link); got.status != http.StatusOK {
		t.Fatalf("one second before expiry: status %d", got.status)
	}
	clock.Advance(time.Second)
	got := fetch(t, http.MethodGet, link)
	if got.status != http.StatusForbidden || strings.Contains(got.body, "secret") {
		t.Fatalf("at expiry: status %d, body %q", got.status, got.body)
	}
	if got.header.Get("Cache-Control") != "no-store" {
		t.Errorf("refusal Cache-Control = %q", got.header.Get("Cache-Control"))
	}
	clock.Advance(24 * time.Hour)
	if got := fetch(t, http.MethodGet, link); got.status != http.StatusForbidden {
		t.Fatalf("long after expiry: status %d", got.status)
	}
}

func TestSignedURLCannotBeAltered(t *testing.T) {
	store, root, clock := newTestFS(t)
	rebase := fileServer(t, store)
	put(t, store, Private, "docs/mine", "my document", "application/pdf")
	put(t, store, Private, "docs/theirs", "someone else's document", "application/pdf")

	original := signed(t, store, "docs/mine", time.Minute, SignOptions{Filename: "mine.pdf", ContentType: "application/pdf"})
	if got := fetch(t, http.MethodGet, rebase(original)); got.status != http.StatusOK {
		t.Fatalf("the unaltered link: status %d", got.status)
	}
	parsed, err := url.Parse(original)
	if err != nil {
		t.Fatal(err)
	}

	// A second store with another key signs links the first must not accept.
	other, err := NewFS(FSConfig{
		Root: root, BaseURL: "http://files.test/v1/files",
		SigningKey: []byte("another-key-another-key-another-key"), Now: clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close() }()

	alter := func(change func(u *url.URL, q url.Values)) string {
		u := *parsed
		q := u.Query()
		change(&u, q)
		u.RawQuery = q.Encode()
		return u.String()
	}
	altered := map[string]string{
		"another object":        alter(func(u *url.URL, _ url.Values) { u.Path = strings.Replace(u.Path, "mine", "theirs", 1) }),
		"later expiry":          alter(func(_ *url.URL, q url.Values) { q.Set("expires", "99999999999") }),
		"another filename":      alter(func(_ *url.URL, q url.Values) { q.Set("filename", "invoice.pdf") }),
		"another content type":  alter(func(_ *url.URL, q url.Values) { q.Set("type", "text/html") }),
		"content type removed":  alter(func(_ *url.URL, q url.Values) { q.Del("type") }),
		"inline added":          alter(func(_ *url.URL, q url.Values) { q.Set("inline", "1") }),
		"signature removed":     alter(func(_ *url.URL, q url.Values) { q.Del("signature") }),
		"signature truncated":   alter(func(_ *url.URL, q url.Values) { q.Set("signature", q.Get("signature")[:20]) }),
		"signature not base64":  alter(func(_ *url.URL, q url.Values) { q.Set("signature", "!!!") }),
		"signature bit flipped": alter(func(_ *url.URL, q url.Values) { q.Set("signature", flipFirst(q.Get("signature"))) }),
		"expiry not a number":   alter(func(_ *url.URL, q url.Values) { q.Set("expires", "soon") }),
		"no query at all":       alter(func(u *url.URL, q url.Values) { clear(q) }),
		"signed with another key": func() string {
			u, err := other.SignedURL(context.Background(), "docs/mine", time.Minute, SignOptions{})
			if err != nil {
				t.Fatal(err)
			}
			return u
		}(),
	}
	var refusal string
	for name, link := range altered {
		got := fetch(t, http.MethodGet, rebase(link))
		if got.status != http.StatusForbidden || strings.Contains(got.body, "document") {
			t.Errorf("%s: status %d, body %q; want a refusal", name, got.status, got.body)
			continue
		}
		// Every refusal looks the same, so a forger cannot tell what was wrong.
		if refusal == "" {
			refusal = got.body
		}
		if got.body != refusal || got.header.Get("Content-Disposition") != "" {
			t.Errorf("%s: the refusal differs: %q", name, got.body)
		}
	}

	// Parameters the signature does not cover are ignored, not trusted.
	extra := alter(func(_ *url.URL, q url.Values) { q.Set("utm_source", "email") })
	if got := fetch(t, http.MethodGet, rebase(extra)); got.status != http.StatusOK {
		t.Errorf("an unrelated extra parameter broke the link: status %d", got.status)
	}
}

func flipFirst(s string) string {
	if s[0] == 'A' {
		return "B" + s[1:]
	}
	return "A" + s[1:]
}

func TestSignedURLForAMissingObject(t *testing.T) {
	store, _, _ := newTestFS(t)
	rebase := fileServer(t, store)
	// Signing does not look at the object; fetching finds nothing.
	link := signed(t, store, "docs/never-uploaded", time.Minute, SignOptions{})
	if got := fetch(t, http.MethodGet, rebase(link)); got.status != http.StatusNotFound {
		t.Fatalf("status %d, want 404", got.status)
	}
}

func TestPublicObjectsAreServedToAnyoneAndCached(t *testing.T) {
	store, _, _ := newTestFS(t)
	rebase := fileServer(t, store)
	const key = "renditions/3f0e/w1600.webp"
	put(t, store, Public, key, "RIFF....WEBP", "image/webp")

	address := store.PublicURL(key)
	if address != "http://files.test/v1/files/public/"+key {
		t.Fatalf("PublicURL = %s", address)
	}
	got := fetch(t, http.MethodGet, rebase(address))
	if got.status != http.StatusOK || got.body != "RIFF....WEBP" {
		t.Fatalf("status %d, body %q", got.status, got.body)
	}
	for header, want := range map[string]string{
		"Content-Type":           "image/webp",
		"Cache-Control":          "public, max-age=31536000, immutable",
		"X-Content-Type-Options": "nosniff",
		"Content-Disposition":    "",
	} {
		if got.header.Get(header) != want {
			t.Errorf("%s = %q, want %q", header, got.header.Get(header), want)
		}
	}
	// A browser revalidating gets a 304 instead of the bytes again.
	revalidated := fetch(t, http.MethodGet, rebase(address), "If-Modified-Since", got.header.Get("Last-Modified"))
	if revalidated.status != http.StatusNotModified {
		t.Errorf("conditional request: status %d", revalidated.status)
	}
	// A missing rendition must not be cached as if it were permanent.
	missing := fetch(t, http.MethodGet, rebase(store.PublicURL("renditions/none.webp")))
	if missing.status != http.StatusNotFound || strings.Contains(missing.header.Get("Cache-Control"), "immutable") {
		t.Errorf("missing object: status %d, Cache-Control %q", missing.status, missing.header.Get("Cache-Control"))
	}
}

func TestPrivateObjectsAreNotReachableThroughPublicURLs(t *testing.T) {
	store, _, _ := newTestFS(t)
	rebase := fileServer(t, store)
	const key = "documents/7d9f/original"
	put(t, store, Private, key, "national identity card", "image/jpeg")

	// PublicURL addresses the public bucket, where this key holds nothing.
	if got := fetch(t, http.MethodGet, rebase(store.PublicURL(key))); got.status != http.StatusNotFound {
		t.Fatalf("PublicURL of a private key: status %d, body %q", got.status, got.body)
	}
	base := rebase("http://files.test/v1/files")
	for name, path := range map[string]string{
		"private path without a signature": "/private/" + key,
		"climbing out of public":           "/public/../private/" + key,
		"encoded climb":                    "/public/%2e%2e/private/" + key,
		"encoded slash climb":              "/public/..%2fprivate%2f" + key,
		"double slash":                     "/public//" + key,
		"unknown bucket":                   "/other/" + key,
		"no bucket":                        "/" + key,
		"root":                             "/",
	} {
		got := fetch(t, http.MethodGet, base+path)
		if got.status == http.StatusOK || strings.Contains(got.body, "identity") {
			t.Errorf("%s: status %d, body %q", name, got.status, got.body)
		}
	}

	// The handler defends itself even when nothing in front of it cleans paths.
	for _, path := range []string{"/public/../private/" + key, "/private/../private/" + key, "/public/./" + key} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://files.test/", nil)
		req.URL.Path = path
		store.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "identity") {
			t.Errorf("direct request for %s: status %d, body %q", path, rec.Code, rec.Body.String())
		}
	}
}
