// Package ratelimit bounds how often a caller may do something.
//
// A [Policy] is a token bucket: Limit requests may arrive at once, and the bucket
// refills evenly at Limit per Window. A [Limiter] applies a policy to a key (an IP
// address, a user id, an email address) and answers with a [Decision] that says
// whether the request may proceed, how many more would be allowed right now and,
// when refused, how long to wait.
//
// Two limiters implement the interface:
//
//   - [Memory] keeps its buckets in the process. It is exact for a single API
//     process and bounded in size: idle buckets expire and, at capacity, the least
//     recently used bucket is dropped.
//   - [Redis] shares buckets between API processes with one atomic script. When
//     Redis cannot be reached it logs the fact once, serves from a Memory limiter
//     instead and tries Redis again after a short pause, so a cache outage neither
//     fails requests nor removes the limits.
//
// [Open] chooses between them from REDIS_URL. The named policies in this package
// are the defaults used across the API; httpx.RateLimit applies one as middleware,
// and handlers that key on request content (the email address in a sign-in) call
// the limiter directly.
//
// Limits protect the service; they never decide an auction. Whether a bid is
// accepted is decided only in PostgreSQL.
//
// [ConnLimiter] is a separate, in-process cap on concurrent long-lived connections
// such as event streams.
package ratelimit
