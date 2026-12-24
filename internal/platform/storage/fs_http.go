package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Query parameters of a signed URL. Everything but the signature is covered by
// the signature.
const (
	paramExpires   = "expires"
	paramFilename  = "filename"
	paramType      = "type"
	paramInline    = "inline"
	paramSignature = "signature"
)

func (s *FS) SignedURL(_ context.Context, key string, ttl time.Duration, opts SignOptions) (string, error) {
	if err := ValidateKey(key); err != nil {
		return "", err
	}
	if err := validateTTL(ttl); err != nil {
		return "", err
	}
	p, err := present(opts)
	if err != nil {
		return "", err
	}
	// The URL carries the options as already validated, so the handler signs
	// and applies exactly what it reads.
	link := signedLink{
		key:         key,
		expires:     s.now().Add(ttl).Unix(),
		filename:    downloadName(opts.Filename),
		contentType: p.contentType,
		inline:      strings.HasPrefix(p.disposition, "inline"),
	}
	query := url.Values{
		paramExpires:   {strconv.FormatInt(link.expires, 10)},
		paramSignature: {base64.RawURLEncoding.EncodeToString(s.sign(link))},
	}
	if link.filename != "" {
		query.Set(paramFilename, link.filename)
	}
	if link.contentType != "" {
		query.Set(paramType, link.contentType)
	}
	if link.inline {
		query.Set(paramInline, "1")
	}
	return s.baseURL + "/" + string(Private) + "/" + key + "?" + query.Encode(), nil
}

// Handler serves stored objects. Mount it at the path of FSConfig.BaseURL with
// that prefix stripped, so that it sees /private/<key> and /public/<key>:
//
//	mux.Handle("GET /v1/files/", http.StripPrefix("/v1/files", files.Handler()))
//
// Public objects are served to anyone, with immutable cache headers. Private
// objects are served only for an unexpired URL from SignedURL, with the content
// type and Content-Disposition that URL fixes and without caching. Every
// response forbids content sniffing.
func (s *FS) Handler() http.Handler { return http.HandlerFunc(s.serve) }

func (s *FS) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	bucket := Bucket(name)
	if validateBucket(bucket) != nil || ValidateKey(key) != nil {
		http.NotFound(w, r)
		return
	}

	header := w.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	var shown presentation
	if bucket == Private {
		var ok bool
		if shown, ok = s.authorise(key, r.URL.Query()); !ok {
			// One answer for every failure: a forged, altered or expired link
			// should not learn which it was.
			header.Set("Cache-Control", "no-store")
			http.Error(w, "this link is invalid or has expired", http.StatusForbidden)
			return
		}
	}

	f, info, err := s.open(bucket, key)
	if errors.Is(err, ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "the file could not be read", http.StatusInternalServerError)
		return
	}
	defer func() { _ = f.Close() }()

	contentType := info.ContentType
	if bucket == Public {
		header.Set("Cache-Control", publicCacheControl)
	} else {
		header.Set("Cache-Control", privateCacheControl)
		header.Set("Content-Disposition", shown.disposition)
		if shown.contentType != "" {
			contentType = shown.contentType
		}
	}
	// Always explicit, so ServeContent never guesses a type from the bytes.
	header.Set("Content-Type", contentType)
	http.ServeContent(w, r, "", info.ModTime, f)
}

// signedLink is what a signed URL asserts.
type signedLink struct {
	key         string
	expires     int64
	filename    string
	contentType string
	inline      bool
}

// sign computes the HMAC-SHA256 of the link. Each field is written with its
// length, so no two different links produce the same input.
func (s *FS) sign(l signedLink) []byte {
	mac := hmac.New(sha256.New, s.key)
	for _, field := range []string{
		"alder-fs-v1", string(Private), l.key, strconv.FormatInt(l.expires, 10),
		l.filename, l.contentType, strconv.FormatBool(l.inline),
	} {
		mac.Write([]byte(strconv.Itoa(len(field)) + ":" + field + ","))
	}
	return mac.Sum(nil)
}

// authorise checks the signature and expiry of a request for a private object
// and returns how the object is to be presented.
func (s *FS) authorise(key string, query url.Values) (presentation, bool) {
	link := signedLink{
		key:         key,
		filename:    query.Get(paramFilename),
		contentType: query.Get(paramType),
		inline:      query.Get(paramInline) == "1",
	}
	expires, expiresErr := strconv.ParseInt(query.Get(paramExpires), 10, 64)
	link.expires = expires
	signature, signatureErr := base64.RawURLEncoding.DecodeString(query.Get(paramSignature))

	// Both checks always run, and the comparison takes the same time wherever
	// the signatures differ, so the response time says nothing about how close
	// a forgery came.
	genuine := hmac.Equal(signature, s.sign(link))
	current := s.now().Unix() < expires
	if expiresErr != nil || signatureErr != nil || !genuine || !current {
		return presentation{}, false
	}
	shown, err := present(SignOptions{Filename: link.filename, ContentType: link.contentType, Inline: link.inline})
	if err != nil {
		return presentation{}, false
	}
	return shown, true
}
