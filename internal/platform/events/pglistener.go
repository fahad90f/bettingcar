package events

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
)

// Defaults for PGListener's optional settings.
const (
	DefaultMinBackoff   = 250 * time.Millisecond
	DefaultMaxBackoff   = 15 * time.Second
	DefaultPingInterval = 30 * time.Second
)

const (
	listenerConnectTimeout = 10 * time.Second
	listenerPingTimeout    = 5 * time.Second
	listenerCloseTimeout   = 2 * time.Second
)

// PGListener LISTENs on one PostgreSQL channel over a dedicated connection that
// is not taken from any pool.
//
// NOTIFY is not a durable queue: whatever is sent while no connection is
// listening is lost. The listener therefore reports every moment it starts
// listening, and the caller recovers anything it may have missed from tables.
type PGListener struct {
	// ConnString is a PostgreSQL URL or keyword/value connection string.
	ConnString string
	// ConnConfig, when set, is used instead of ConnString. It must come from
	// pgx.ParseConfig (for example pool.Config().ConnConfig).
	ConnConfig *pgx.ConnConfig
	// Channel is the notification channel name.
	Channel string

	// MinBackoff and MaxBackoff bound the delay between reconnection attempts.
	MinBackoff time.Duration
	MaxBackoff time.Duration
	// PingInterval is how long the connection may stay silent before it is
	// checked, so that a dead peer is noticed without waiting for TCP to give up.
	PingInterval time.Duration
	// Logger receives connection loss and recovery messages; slog.Default when nil.
	Logger *slog.Logger
}

// Run listens until ctx is cancelled and then returns nil. It returns an error
// immediately only for unusable settings; connection failures are retried with
// exponential backoff for as long as ctx lives.
//
// onNotify receives the payload of each notification. onReconnect, which may be
// nil, is called every time the LISTEN becomes active on a new connection: once
// after the first connect and again after every reconnect. Notifications sent
// before that call may have been missed, so it is the caller's cue to
// resynchronise. Both run on the listener's goroutine and must not block.
func (l *PGListener) Run(ctx context.Context, onNotify func(payload string), onReconnect func()) error {
	if l.Channel == "" {
		return errors.New("events: PGListener needs a channel")
	}
	if onNotify == nil {
		return errors.New("events: PGListener needs an onNotify callback")
	}
	cfg, err := l.connConfig()
	if err != nil {
		return err
	}
	logger := l.Logger
	if logger == nil {
		logger = slog.Default()
	}
	retry := newBackoff(valueOr(l.MinBackoff, DefaultMinBackoff), valueOr(l.MaxBackoff, DefaultMaxBackoff))

	for {
		err := l.listen(ctx, cfg, onNotify, func() {
			retry.reset()
			if onReconnect != nil {
				onReconnect()
			}
		})
		if ctx.Err() != nil {
			return nil
		}
		delay := retry.next()
		logger.Warn("postgres listener disconnected; reconnecting",
			"channel", l.Channel, "error", err, "retry_in", delay)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
	}
}

// listen runs one connection's lifetime and returns the error that ended it.
func (l *PGListener) listen(ctx context.Context, cfg *pgx.ConnConfig, onNotify func(string), subscribed func()) error {
	connectCtx, cancel := context.WithTimeout(ctx, listenerConnectTimeout)
	conn, err := pgx.ConnectConfig(connectCtx, cfg)
	cancel()
	if err != nil {
		return fmt.Errorf("connecting: %w", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), listenerCloseTimeout)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()

	if _, err := conn.Exec(ctx, "LISTEN "+pgx.Identifier{l.Channel}.Sanitize()); err != nil {
		return fmt.Errorf("subscribing: %w", err)
	}
	subscribed()

	pingEvery := valueOr(l.PingInterval, DefaultPingInterval)
	for {
		waitCtx, cancel := context.WithTimeout(ctx, pingEvery)
		n, err := conn.WaitForNotification(waitCtx)
		quiet := waitCtx.Err() != nil && ctx.Err() == nil
		cancel()

		// pgx may hand back a notification together with an error.
		if n != nil {
			onNotify(n.Payload)
		}
		switch {
		case err == nil:
		case ctx.Err() != nil:
			return ctx.Err()
		case quiet && !conn.IsClosed():
			// Nothing arrived for a while. A wait that timed out leaves the
			// connection usable, so prove it is still alive before waiting again.
			pingCtx, cancel := context.WithTimeout(ctx, listenerPingTimeout)
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				return fmt.Errorf("health check: %w", err)
			}
		default:
			return err
		}
	}
}

func (l *PGListener) connConfig() (*pgx.ConnConfig, error) {
	if l.ConnConfig != nil {
		return l.ConnConfig.Copy(), nil
	}
	if l.ConnString == "" {
		return nil, errors.New("events: PGListener needs a connection string")
	}
	cfg, err := pgx.ParseConfig(l.ConnString)
	if err != nil {
		return nil, fmt.Errorf("events: PGListener connection string: %w", err)
	}
	return cfg, nil
}

// backoff yields exponentially growing delays with jitter, so that many
// processes do not reconnect in step after a database restart.
type backoff struct {
	min, max time.Duration
	current  time.Duration
}

func newBackoff(minDelay, maxDelay time.Duration) *backoff {
	if maxDelay < minDelay {
		maxDelay = minDelay
	}
	return &backoff{min: minDelay, max: maxDelay, current: minDelay}
}

func (b *backoff) reset() { b.current = b.min }

func (b *backoff) next() time.Duration {
	d := b.current
	b.current = min(b.current*2, b.max)
	return d/2 + rand.N(d/2+1)
}

func valueOr(d, fallback time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return fallback
}
