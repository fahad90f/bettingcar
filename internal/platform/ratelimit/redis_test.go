package ratelimit

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// stubRedis stands in for the Redis client so the failure handling can be tested
// without a server. Every script call returns err, or reply when err is nil.
type stubRedis struct {
	mu    sync.Mutex
	err   error
	reply []any
	calls int
}

func (s *stubRedis) set(err error, reply ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err, s.reply = err, reply
}

func (s *stubRedis) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *stubRedis) run(ctx context.Context) *redis.Cmd {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	cmd := redis.NewCmd(ctx)
	if s.err != nil {
		cmd.SetErr(s.err)
	} else {
		cmd.SetVal(s.reply)
	}
	return cmd
}

func (s *stubRedis) Eval(ctx context.Context, _ string, _ []string, _ ...any) *redis.Cmd {
	return s.run(ctx)
}
func (s *stubRedis) EvalSha(ctx context.Context, _ string, _ []string, _ ...any) *redis.Cmd {
	return s.run(ctx)
}
func (s *stubRedis) EvalRO(ctx context.Context, _ string, _ []string, _ ...any) *redis.Cmd {
	return s.run(ctx)
}
func (s *stubRedis) EvalShaRO(ctx context.Context, _ string, _ []string, _ ...any) *redis.Cmd {
	return s.run(ctx)
}
func (s *stubRedis) ScriptExists(ctx context.Context, _ ...string) *redis.BoolSliceCmd {
	return redis.NewBoolSliceCmd(ctx)
}
func (s *stubRedis) ScriptLoad(ctx context.Context, _ string) *redis.StringCmd {
	return redis.NewStringCmd(ctx)
}

// logBuffer collects log output from concurrent requests.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) count(substr string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Count(b.buf.String(), substr)
}

func newStubbedRedis(t *testing.T) (*Redis, *stubRedis, *fakeClock, *logBuffer) {
	t.Helper()
	stub := &stubRedis{}
	clock := newFakeClock()
	logs := &logBuffer{}
	limiter := NewRedis(stub, NewMemory(MemoryOptions{Now: clock.Now}), slog.New(slog.NewTextHandler(logs, nil)))
	limiter.now = clock.Now
	return limiter, stub, clock, logs
}

func TestRedisDecisionIsReturned(t *testing.T) {
	limiter, stub, _, _ := newStubbedRedis(t)

	stub.set(nil, int64(1), int64(4), int64(0))
	if d := allow(t, limiter, fivePerTenSeconds, "k"); d != (Decision{Allowed: true, Remaining: 4}) {
		t.Errorf("allowed reply: %+v", d)
	}
	stub.set(nil, int64(0), int64(0), int64(1_500_000))
	if d := allow(t, limiter, fivePerTenSeconds, "k"); d != (Decision{RetryAfter: 1500 * time.Millisecond}) {
		t.Errorf("refused reply: %+v", d)
	}
}

func TestRedisOutageFallsBackToMemoryAndRecovers(t *testing.T) {
	limiter, stub, clock, logs := newStubbedRedis(t)
	const unavailable = "Redis is unavailable"
	const restored = "Redis is reachable again"

	stub.set(errors.New("dial tcp 10.0.0.5:6379: connect: connection refused"))

	// The outage does not fail requests, and the limit still holds.
	for i := range 5 {
		if d := allow(t, limiter, fivePerTenSeconds, "k"); !d.Allowed {
			t.Fatalf("request %d during the outage was refused: %+v", i+1, d)
		}
	}
	if d := allow(t, limiter, fivePerTenSeconds, "k"); d.Allowed || d.RetryAfter != 2*time.Second {
		t.Errorf("sixth request during the outage: %+v, want the in-memory limit to refuse it", d)
	}
	if got := stub.callCount(); got != 1 {
		t.Errorf("Redis was tried %d times, want once before the pause", got)
	}
	if got := logs.count(unavailable); got != 1 {
		t.Errorf("outage logged %d times, want once", got)
	}

	// After the pause Redis is tried again; it is still down and nothing new is logged.
	clock.Advance(retryRedisAfter)
	allow(t, limiter, fivePerTenSeconds, "other")
	if got := stub.callCount(); got != 2 {
		t.Errorf("Redis was tried %d times, want a second attempt after the pause", got)
	}
	if got := logs.count(unavailable); got != 1 {
		t.Errorf("outage logged %d times, want it logged once per outage", got)
	}

	// Redis comes back.
	stub.set(nil, int64(1), int64(4), int64(0))
	clock.Advance(retryRedisAfter)
	if d := allow(t, limiter, fivePerTenSeconds, "k"); !d.Allowed || d.Remaining != 4 {
		t.Errorf("after recovery: %+v, want the decision from Redis", d)
	}
	allow(t, limiter, fivePerTenSeconds, "k")
	if got := logs.count(restored); got != 1 {
		t.Errorf("recovery logged %d times, want once", got)
	}
	if got := stub.callCount(); got != 4 {
		t.Errorf("Redis was called %d times, want every request to use it again", got)
	}
}

func TestRedisMalformedReplyCountsAsFailure(t *testing.T) {
	limiter, stub, _, logs := newStubbedRedis(t)
	stub.set(nil, int64(1))
	if d := allow(t, limiter, fivePerTenSeconds, "k"); !d.Allowed || d.Remaining != 4 {
		t.Errorf("decision = %+v, want the in-memory answer", d)
	}
	if logs.count("Redis is unavailable") != 1 {
		t.Error("a malformed reply should be reported like an outage")
	}
}

func TestRedisCancelledRequestIsNotAnOutage(t *testing.T) {
	limiter, stub, _, logs := newStubbedRedis(t)
	stub.set(context.Canceled)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := limiter.Allow(ctx, fivePerTenSeconds, "k"); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
	if logs.count("Redis is unavailable") != 0 {
		t.Error("a cancelled request was logged as a Redis outage")
	}
	// Redis is still considered healthy: the next request goes to it.
	stub.set(nil, int64(1), int64(4), int64(0))
	allow(t, limiter, fivePerTenSeconds, "k")
	if got := stub.callCount(); got != 2 {
		t.Errorf("Redis was called %d times, want the request after the cancelled one to use it", got)
	}
}

func TestRedisRejectsInvalidPolicies(t *testing.T) {
	limiter, stub, _, _ := newStubbedRedis(t)
	if _, err := limiter.Allow(context.Background(), Policy{Name: "x"}, "k"); !errors.Is(err, ErrInvalidPolicy) {
		t.Errorf("error = %v, want ErrInvalidPolicy", err)
	}
	if stub.callCount() != 0 {
		t.Error("an invalid policy reached Redis")
	}
}

func TestRedisKeysHideTheCallersKey(t *testing.T) {
	key := redisKey(AuthAccount, "ayesha.buyer@demo.alder.example")
	if strings.Contains(key, "ayesha") || strings.Contains(key, "@") {
		t.Errorf("key %q exposes the address", key)
	}
	if !strings.HasPrefix(key, "alder:ratelimit:auth_account:") {
		t.Errorf("key %q lacks the policy prefix", key)
	}
	if key != redisKey(AuthAccount, "ayesha.buyer@demo.alder.example") {
		t.Error("the key is not deterministic")
	}
	if key == redisKey(AuthIP, "ayesha.buyer@demo.alder.example") || key == redisKey(AuthAccount, "bilal.buyer@demo.alder.example") {
		t.Error("different policies or callers share a key")
	}
	if long := redisKey(AuthIP, strings.Repeat("x", 10_000)); len(long) > 80 {
		t.Errorf("a long caller key produced a %d byte Redis key", len(long))
	}
}

func TestOpen(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)

	limiter, closeFn, err := Open("", logger)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := limiter.(*Memory); !ok {
		t.Errorf("Open(\"\") returned %T, want the in-process limiter", limiter)
	}
	if err := closeFn(); err != nil {
		t.Errorf("close: %v", err)
	}

	_, _, err = Open("redis://:hunter2@cache:notaport/0", logger)
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("invalid URL: error = %v, want an error that does not echo the password", err)
	}

	limiter, closeFn, err = Open("redis://127.0.0.1:1/0", logger)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := limiter.(*Redis); !ok {
		t.Errorf("Open with a URL returned %T, want the Redis limiter", limiter)
	}
	if err := closeFn(); err != nil {
		t.Errorf("close: %v", err)
	}
}

// TestUnreachableServerFallsBack uses the real client against a closed port.
func TestUnreachableServerFallsBack(t *testing.T) {
	logs := &logBuffer{}
	limiter, closeFn, err := Open("redis://127.0.0.1:1/0", slog.New(slog.NewTextHandler(logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closeFn() }()

	strict := Policy{Name: "strict", Limit: 2, Window: time.Hour}
	got := [3]bool{
		allow(t, limiter, strict, "k").Allowed,
		allow(t, limiter, strict, "k").Allowed,
		allow(t, limiter, strict, "k").Allowed,
	}
	if got != [3]bool{true, true, false} {
		t.Errorf("decisions = %v, want the in-memory limit of two", got)
	}
	if logs.count("Redis is unavailable") != 1 {
		t.Errorf("want the outage logged once, log:\n%s", logs.buf.String())
	}
}

// The tests below need a real server and run only when REDIS_URL is set.

func realRedis(t *testing.T) (*redis.Client, func(name string, limit int, window time.Duration) Policy) {
	t.Helper()
	url := os.Getenv("REDIS_URL")
	if url == "" {
		t.Skip("REDIS_URL is not set")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatalf("REDIS_URL: %v", err)
	}
	client := redis.NewClient(opts)
	t.Cleanup(func() { _ = client.Close() })
	if err := client.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("REDIS_URL is set but the server does not answer: %v", err)
	}
	// A unique policy name per test keeps runs from seeing each other's buckets.
	run := strings.ToLower(rand.Text()[:8])
	return client, func(name string, limit int, window time.Duration) Policy {
		return Policy{Name: name + "_" + run, Limit: limit, Window: window}
	}
}

// failOnFallback makes a test fail if the Redis limiter did not use Redis.
type failOnFallback struct{ t *testing.T }

func (f failOnFallback) Allow(context.Context, Policy, string) (Decision, error) {
	f.t.Error("the limiter fell back to memory although Redis is available")
	return Decision{Allowed: true}, nil
}

func TestRedisScriptEnforcesThePolicy(t *testing.T) {
	client, policy := realRedis(t)
	limiter := NewRedis(client, failOnFallback{t}, slog.New(slog.DiscardHandler))
	p := policy("burst", 5, 2*time.Second) // one token every 400ms

	for want := 4; want >= 0; want-- {
		if d := allow(t, limiter, p, "k"); !d.Allowed || d.Remaining != want {
			t.Fatalf("request within the burst: %+v, want allowed with %d remaining", d, want)
		}
	}
	d := allow(t, limiter, p, "k")
	if d.Allowed || d.RetryAfter <= 0 || d.RetryAfter > 400*time.Millisecond {
		t.Fatalf("sixth request: %+v, want refused with a wait of at most one refill interval", d)
	}
	if !allow(t, limiter, p, "another key").Allowed {
		t.Error("another key was refused")
	}

	time.Sleep(d.RetryAfter + 20*time.Millisecond)
	if !allow(t, limiter, p, "k").Allowed {
		t.Error("refused after waiting RetryAfter")
	}
	if allow(t, limiter, p, "k").Allowed {
		t.Error("a second request was allowed although only one token had refilled")
	}
}

func TestRedisBucketsExpire(t *testing.T) {
	client, policy := realRedis(t)
	limiter := NewRedis(client, failOnFallback{t}, slog.New(slog.DiscardHandler))
	p := policy("ttl", 3, 3*time.Second)

	allow(t, limiter, p, "k")
	ttl, err := client.PTTL(context.Background(), redisKey(p, "k")).Result()
	if err != nil {
		t.Fatal(err)
	}
	// One token is owed, so the bucket is full again after one refill interval.
	if ttl <= 0 || ttl > time.Second {
		t.Errorf("bucket TTL = %v, want at most the one-second refill interval", ttl)
	}
}

func TestRedisScriptIsAtomic(t *testing.T) {
	client, policy := realRedis(t)
	p := policy("atomic", 50, time.Hour)

	// Two limiter values, as two API processes would have.
	limiters := []*Redis{
		NewRedis(client, failOnFallback{t}, slog.New(slog.DiscardHandler)),
		NewRedis(client, failOnFallback{t}, slog.New(slog.DiscardHandler)),
	}
	var allowed atomic.Int64
	var wg sync.WaitGroup
	for g := range 20 {
		wg.Go(func() {
			for range 20 {
				d, err := limiters[g%2].Allow(context.Background(), p, "shared")
				if err != nil {
					t.Error(err)
					return
				}
				if d.Allowed {
					allowed.Add(1)
				}
			}
		})
	}
	wg.Wait()
	if got := allowed.Load(); got != 50 {
		t.Errorf("%d of 400 concurrent requests allowed, want exactly the limit of 50", got)
	}
}

func TestOpenUsesRedisWhenAvailable(t *testing.T) {
	_, policy := realRedis(t)
	logs := &logBuffer{}
	limiter, closeFn, err := Open(os.Getenv("REDIS_URL"), slog.New(slog.NewTextHandler(logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closeFn() }()

	p := policy("open", 1, time.Hour)
	if !allow(t, limiter, p, "k").Allowed || allow(t, limiter, p, "k").Allowed {
		t.Error("limit of one not enforced through Open")
	}
	if logs.count("unavailable") != 0 {
		t.Errorf("Redis reported unavailable:\n%s", logs.buf.String())
	}
}
