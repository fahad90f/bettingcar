package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	redisKeyPrefix = "alder:ratelimit:"

	// retryRedisAfter is how long the limiter serves from memory after Redis
	// fails before it tries Redis again. Without the pause every request during an
	// outage would wait for a connection attempt first.
	retryRedisAfter = 5 * time.Second
)

// gcraScript is Policy.take running inside Redis, so that every API process sees one
// bucket. It uses the Redis clock, which removes clock differences between
// processes, and works in whole microseconds, which a Lua number holds exactly.
// Reading the clock and then writing needs Redis 5 or later.
//
//	KEYS[1]  bucket key
//	ARGV[1]  refill interval of one token, in microseconds
//	ARGV[2]  full bucket (limit × interval), in microseconds
//
// It returns {allowed, remaining, retry_after_microseconds}.
var gcraScript = redis.NewScript(`
local time = redis.call('TIME')
local now = time[1] * 1000000 + time[2]
local interval = tonumber(ARGV[1])
local burst = tonumber(ARGV[2])

local tat = tonumber(redis.call('GET', KEYS[1]))
if not tat or tat < now then
  tat = now
end
local next_tat = tat + interval
local allow_at = next_tat - burst
if allow_at > now then
  return {0, 0, allow_at - now}
end
redis.call('SET', KEYS[1], string.format('%d', next_tat), 'PX', math.ceil((next_tat - now) / 1000))
return {1, math.floor((burst - (next_tat - now)) / interval), 0}
`)

// Redis is a Limiter whose buckets live in Redis and are shared by every process
// that uses the same server.
type Redis struct {
	client   redis.Scripter
	fallback Limiter
	logger   *slog.Logger
	now      func() time.Time

	mu         sync.Mutex
	retryAt    time.Time // zero while Redis is believed healthy
	lastFailed bool
}

// NewRedis returns a limiter backed by client. While Redis is unavailable requests
// are decided by fallback (normally a Memory limiter) and the outage is logged to
// logger once, with another line when Redis answers again.
//
// The client should have short timeouts: a rate limit check runs on the request
// path. Open configures one.
func NewRedis(client redis.Scripter, fallback Limiter, logger *slog.Logger) *Redis {
	return &Redis{client: client, fallback: fallback, logger: logger, now: time.Now}
}

// Allow implements Limiter.
func (r *Redis) Allow(ctx context.Context, policy Policy, key string) (Decision, error) {
	if err := policy.validate(); err != nil {
		return Decision{}, err
	}
	if !r.shouldTryRedis() {
		return r.fallback.Allow(ctx, policy, key)
	}
	decision, err := r.allow(ctx, policy, key)
	if err == nil {
		r.recordSuccess()
		return decision, nil
	}
	if ctx.Err() != nil {
		// The caller gave up; that says nothing about Redis.
		return Decision{}, ctx.Err()
	}
	r.recordFailure(err)
	return r.fallback.Allow(ctx, policy, key)
}

func (r *Redis) allow(ctx context.Context, policy Policy, key string) (Decision, error) {
	interval := max(policy.interval().Microseconds(), 1)
	burst := interval * int64(policy.Limit)

	reply, err := gcraScript.Run(ctx, r.client, []string{redisKey(policy, key)}, interval, burst).Int64Slice()
	if err != nil {
		return Decision{}, err
	}
	if len(reply) != 3 {
		return Decision{}, fmt.Errorf("ratelimit: unexpected script reply %v", reply)
	}
	return Decision{
		Allowed:    reply[0] == 1,
		Remaining:  int(reply[1]),
		RetryAfter: time.Duration(reply[2]) * time.Microsecond,
	}, nil
}

// redisKey hashes the caller's key: keys are often email or IP addresses, which
// should not be readable in the cache, and may be arbitrarily long.
func redisKey(policy Policy, key string) string {
	sum := sha256.Sum256([]byte(key))
	return redisKeyPrefix + policy.Name + ":" + hex.EncodeToString(sum[:16])
}

func (r *Redis) shouldTryRedis() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.now().Before(r.retryAt)
}

func (r *Redis) recordSuccess() {
	r.mu.Lock()
	recovered := r.lastFailed
	r.lastFailed = false
	r.retryAt = time.Time{}
	r.mu.Unlock()
	if recovered {
		r.logger.Info("rate limiter: Redis is reachable again, shared limits restored")
	}
}

func (r *Redis) recordFailure(err error) {
	r.mu.Lock()
	first := !r.lastFailed
	r.lastFailed = true
	r.retryAt = r.now().Add(retryRedisAfter)
	r.mu.Unlock()
	if first {
		r.logger.Warn("rate limiter: Redis is unavailable, limiting per process from memory until it returns",
			"error", err.Error())
	}
}

// Open returns the limiter for the configuration: a Memory limiter when redisURL is
// empty, otherwise a Redis limiter that falls back to memory. The returned function
// releases the Redis connections and must be called on shutdown.
//
// Open does not require Redis to be reachable: an outage at start-up is handled like
// an outage later on.
func Open(redisURL string, logger *slog.Logger) (Limiter, func() error, error) {
	memory := NewMemory(MemoryOptions{})
	if redisURL == "" {
		return memory, func() error { return nil }, nil
	}
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		// The URL may contain a password, and so may the parse error.
		return nil, nil, errors.New("ratelimit: REDIS_URL is not a valid Redis URL")
	}
	applyRequestPathTimeouts(opts)
	client := redis.NewClient(opts)
	return NewRedis(client, memory, logger), client.Close, nil
}

// applyRequestPathTimeouts replaces go-redis's defaults, which are sized for
// background work, unless the URL set its own.
func applyRequestPathTimeouts(opts *redis.Options) {
	if opts.DialTimeout == 0 {
		opts.DialTimeout = time.Second
	}
	if opts.ReadTimeout == 0 {
		opts.ReadTimeout = 300 * time.Millisecond
	}
	if opts.WriteTimeout == 0 {
		opts.WriteTimeout = 300 * time.Millisecond
	}
	if opts.PoolTimeout == 0 {
		opts.PoolTimeout = time.Second
	}
	if opts.MaxRetries == 0 {
		opts.MaxRetries = 1
	}
	opts.ContextTimeoutEnabled = true
}
