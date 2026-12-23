package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

const (
	defaultRegion = "us-east-1"

	// unknownSizePartSize is the multipart part size for uploads of unknown
	// length. Left to itself the client sizes parts for a 5 TiB object and
	// buffers about half a gibibyte per upload.
	unknownSizePartSize = 16 << 20
)

// S3Config configures the S3 driver.
type S3Config struct {
	// Endpoint is the service address as host[:port], for example
	// "s3.eu-central-1.amazonaws.com" or "127.0.0.1:9000"; UseTLS then chooses
	// between https and http. A full URL ("http://127.0.0.1:9000") is accepted
	// too, in which case its scheme decides and UseTLS is ignored.
	Endpoint string
	UseTLS   bool
	// PresignEndpoint is the address at which browsers reach the same service,
	// when that differs from Endpoint (the API may talk to storage over an
	// internal address). Signed URLs are issued for it. It takes the same forms
	// as Endpoint. Optional.
	PresignEndpoint string
	// Region defaults to us-east-1, which is what most S3-compatible services
	// expect.
	Region    string
	AccessKey string
	SecretKey string
	// PrivateBucket and PublicBucket are the two buckets. They must differ: the
	// separation between confidential and public objects is the bucket.
	PrivateBucket string
	PublicBucket  string
	// PublicBaseURL is the public address of the public bucket (the
	// MEDIA_PUBLIC_BASE_URL setting): a CDN in front of it, or the bucket's own
	// URL. PublicURL appends the key to it.
	PublicBaseURL string
	// PathStyle addresses buckets as a path segment instead of a host name.
	// MinIO and most self-hosted services need it.
	PathStyle bool
}

// S3 stores objects in two buckets of an S3-compatible service. Private objects
// are handed out through presigned GET URLs; public objects are addressed
// through PublicBaseURL and stored with immutable cache headers.
//
// The driver never changes bucket policies. Making the public bucket readable
// (or putting a CDN in front of it) and keeping the private bucket closed are
// part of provisioning.
type S3 struct {
	client        *minio.Client
	presigner     *minio.Client
	buckets       map[Bucket]string
	publicBaseURL string
}

// NewS3 validates cfg and returns the driver. It does not contact the service.
func NewS3(cfg S3Config) (*S3, error) {
	switch {
	case cfg.PrivateBucket == "" || cfg.PublicBucket == "":
		return nil, errors.New("storage: the s3 driver needs a private and a public bucket")
	case cfg.PrivateBucket == cfg.PublicBucket:
		return nil, errors.New("storage: the private and public buckets must be different buckets")
	case cfg.AccessKey == "" || cfg.SecretKey == "":
		return nil, errors.New("storage: the s3 driver needs an access key and a secret key")
	}
	base, err := url.Parse(cfg.PublicBaseURL)
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") ||
		base.RawQuery != "" || base.Fragment != "" {
		return nil, fmt.Errorf("storage: the public base URL %q must be an absolute http(s) URL", cfg.PublicBaseURL)
	}
	client, err := newS3Client(cfg, cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	presigner := client
	if cfg.PresignEndpoint != "" && cfg.PresignEndpoint != cfg.Endpoint {
		if presigner, err = newS3Client(cfg, cfg.PresignEndpoint); err != nil {
			return nil, err
		}
	}
	return &S3{
		client:        client,
		presigner:     presigner,
		buckets:       map[Bucket]string{Private: cfg.PrivateBucket, Public: cfg.PublicBucket},
		publicBaseURL: strings.TrimRight(cfg.PublicBaseURL, "/"),
	}, nil
}

func newS3Client(cfg S3Config, endpoint string) (*minio.Client, error) {
	host, secure, err := parseEndpoint(endpoint, cfg.UseTLS)
	if err != nil {
		return nil, err
	}
	region := cfg.Region
	if region == "" {
		region = defaultRegion
	}
	lookup := minio.BucketLookupAuto
	if cfg.PathStyle {
		lookup = minio.BucketLookupPath
	}
	client, err := minio.New(host, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: secure,
		// A fixed region also keeps presigning offline: the client would
		// otherwise ask the service where the bucket lives.
		Region:       region,
		BucketLookup: lookup,
	})
	if err != nil {
		return nil, fmt.Errorf("storage: configuring the s3 client: %w", err)
	}
	return client, nil
}

// parseEndpoint reads "host[:port]", secured as useTLS says, or a URL whose
// scheme says so itself.
func parseEndpoint(endpoint string, useTLS bool) (host string, secure bool, err error) {
	raw := endpoint
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
		if useTLS {
			raw = "https://" + endpoint
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", false, fmt.Errorf("storage: the s3 endpoint %q must be host[:port] or http(s)://host[:port]", endpoint)
	}
	return u.Host, u.Scheme == "https", nil
}

// EnsureBuckets creates whichever of the two buckets is missing. It is meant
// for local development and tests; it sets no access policy.
func (s *S3) EnsureBuckets(ctx context.Context) error {
	for _, name := range s.buckets {
		exists, err := s.client.BucketExists(ctx, name)
		if err != nil {
			return fmt.Errorf("storage: checking bucket %s: %w", name, err)
		}
		if exists {
			continue
		}
		if err := s.client.MakeBucket(ctx, name, minio.MakeBucketOptions{}); err != nil {
			return fmt.Errorf("storage: creating bucket %s: %w", name, err)
		}
	}
	return nil
}

func (s *S3) Put(ctx context.Context, bucket Bucket, key string, r io.Reader, size int64, contentType string) error {
	name, err := s.bucket(bucket, key)
	if err != nil {
		return err
	}
	if contentType, err = cleanContentType(contentType); err != nil {
		return err
	}
	opts := minio.PutObjectOptions{ContentType: contentType}
	if bucket == Public {
		opts.CacheControl = publicCacheControl
	}
	if size < 0 {
		opts.PartSize = unknownSizePartSize
		if _, err := s.client.PutObject(ctx, name, key, r, -1, opts); err != nil {
			return fmt.Errorf("storage: storing %s: %w", key, err)
		}
		return nil
	}

	// The client sends exactly the announced number of bytes and never looks
	// further, so the announcement has to be checked here.
	if seeker, ok := r.(io.Seeker); ok {
		// A seekable source can be measured up front, and stays seekable for
		// the client, which then can retry a failed request.
		if remaining, err := remainingBytes(seeker); err != nil {
			return fmt.Errorf("storage: storing %s: %w", key, err)
		} else if remaining != size {
			return ErrSizeMismatch
		}
		if _, err := s.client.PutObject(ctx, name, key, r, size, opts); err != nil {
			return fmt.Errorf("storage: storing %s: %w", key, err)
		}
		return nil
	}

	// A plain stream is handed over capped at the announced size, watched for an
	// early end, and probed afterwards for content that should not be there.
	counted := &countingReader{r: r, expected: size}
	if _, err := s.client.PutObject(ctx, name, key, io.LimitReader(counted, size), size, opts); err != nil {
		if counted.endedEarly {
			return ErrSizeMismatch
		}
		return fmt.Errorf("storage: storing %s: %w", key, err)
	}
	var extra [1]byte
	if n, _ := io.ReadFull(r, extra[:]); n > 0 {
		// More content followed: what was stored is a truncated copy.
		_ = s.client.RemoveObject(context.WithoutCancel(ctx), name, key, minio.RemoveObjectOptions{})
		return ErrSizeMismatch
	}
	return nil
}

func remainingBytes(s io.Seeker) (int64, error) {
	current, err := s.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err
	}
	end, err := s.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if _, err := s.Seek(current, io.SeekStart); err != nil {
		return 0, err
	}
	return end - current, nil
}

// countingReader notices a source that ends before the announced size.
type countingReader struct {
	r          io.Reader
	expected   int64
	read       int64
	endedEarly bool
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += int64(n)
	if err == io.EOF && c.read < c.expected {
		c.endedEarly = true
	}
	return n, err
}

func (s *S3) Get(ctx context.Context, bucket Bucket, key string) (io.ReadCloser, ObjectInfo, error) {
	name, err := s.bucket(bucket, key)
	if err != nil {
		return nil, ObjectInfo{}, err
	}
	object, err := s.client.GetObject(ctx, name, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, ObjectInfo{}, s3Error(key, err)
	}
	// GetObject is lazy; Stat makes the request and reveals a missing object.
	stat, err := object.Stat()
	if err != nil {
		_ = object.Close()
		return nil, ObjectInfo{}, s3Error(key, err)
	}
	return object, s3Info(key, stat), nil
}

func (s *S3) Stat(ctx context.Context, bucket Bucket, key string) (ObjectInfo, error) {
	name, err := s.bucket(bucket, key)
	if err != nil {
		return ObjectInfo{}, err
	}
	stat, err := s.client.StatObject(ctx, name, key, minio.StatObjectOptions{})
	if err != nil {
		return ObjectInfo{}, s3Error(key, err)
	}
	return s3Info(key, stat), nil
}

func (s *S3) Delete(ctx context.Context, bucket Bucket, key string) error {
	name, err := s.bucket(bucket, key)
	if err != nil {
		return err
	}
	err = s.client.RemoveObject(ctx, name, key, minio.RemoveObjectOptions{})
	if err != nil && !errors.Is(s3Error(key, err), ErrNotFound) {
		return fmt.Errorf("storage: deleting %s: %w", key, err)
	}
	return nil
}

func (s *S3) SignedURL(ctx context.Context, key string, ttl time.Duration, opts SignOptions) (string, error) {
	if err := ValidateKey(key); err != nil {
		return "", err
	}
	if err := validateTTL(ttl); err != nil {
		return "", err
	}
	shown, err := present(opts)
	if err != nil {
		return "", err
	}
	// These parameters are part of the signature; the service applies them as
	// response headers.
	params := url.Values{
		"response-content-disposition": {shown.disposition},
		"response-cache-control":       {privateCacheControl},
	}
	if shown.contentType != "" {
		params.Set("response-content-type", shown.contentType)
	}
	// S3 expresses lifetimes in whole seconds, at least one.
	ttl = max(ttl.Round(time.Second), time.Second)
	signed, err := s.presigner.PresignedGetObject(ctx, s.buckets[Private], key, ttl, params)
	if err != nil {
		return "", fmt.Errorf("storage: signing a URL for %s: %w", key, err)
	}
	return signed.String(), nil
}

func (s *S3) PublicURL(key string) string {
	if ValidateKey(key) != nil {
		return ""
	}
	return s.publicBaseURL + "/" + key
}

// bucket validates the address of an object and returns its real bucket name.
func (s *S3) bucket(bucket Bucket, key string) (string, error) {
	if err := validateBucket(bucket); err != nil {
		return "", err
	}
	if err := ValidateKey(key); err != nil {
		return "", err
	}
	return s.buckets[bucket], nil
}

func s3Info(key string, stat minio.ObjectInfo) ObjectInfo {
	contentType := stat.ContentType
	if contentType == "" {
		contentType = DefaultContentType
	}
	return ObjectInfo{Key: key, Size: stat.Size, ContentType: contentType, ModTime: stat.LastModified}
}

func s3Error(key string, err error) error {
	var response minio.ErrorResponse
	if errors.As(err, &response) && response.Code == minio.NoSuchKey {
		return ErrNotFound
	}
	return fmt.Errorf("storage: reading %s: %w", key, err)
}
