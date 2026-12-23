package events

import (
	"context"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/jobs/scratchdb"
)

func TestMain(m *testing.M) { scratchdb.Main(m) }

// listenerProbe records what a running PGListener reports.
type listenerProbe struct {
	mu         sync.Mutex
	payloads   []string
	subscribed atomic.Int32
	stopped    chan error
}

func startListener(t *testing.T, l *PGListener) *listenerProbe {
	t.Helper()
	if l.Logger == nil {
		l.Logger = slog.New(slog.DiscardHandler) // reconnect tests would flood the output
	}
	p := &listenerProbe{stopped: make(chan error, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		p.stopped <- l.Run(ctx,
			func(payload string) {
				p.mu.Lock()
				defer p.mu.Unlock()
				p.payloads = append(p.payloads, payload)
			},
			func() { p.subscribed.Add(1) })
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-p.stopped:
			if err != nil {
				t.Errorf("Run returned %v after cancellation, want nil", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("Run did not return after cancellation")
		}
	})
	return p
}

func (p *listenerProbe) received() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.payloads...)
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func withAppName(url, name string) string {
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	return url + sep + "application_name=" + name
}

func TestPGListenerDeliversNotifications(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	// The mixed-case name with a dash only works if the channel is quoted.
	const channel = "Auction-Events"
	p := startListener(t, &PGListener{ConnString: db.URL, Channel: channel})

	eventually(t, "the first subscription", func() bool { return p.subscribed.Load() == 1 })
	for _, payload := range []string{"a:1", "a:2", ""} {
		if _, err := db.Pool.Exec(ctx, `SELECT pg_notify($1, $2)`, channel, payload); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Pool.Exec(ctx, `SELECT pg_notify('another_channel', 'ignored')`); err != nil {
		t.Fatal(err)
	}
	eventually(t, "three notifications", func() bool { return len(p.received()) == 3 })
	if got := strings.Join(p.received(), "|"); got != "a:1|a:2|" {
		t.Fatalf("payloads = %q", got)
	}
}

func TestPGListenerReconnectsAndSignalsResync(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	p := startListener(t, &PGListener{
		ConnString: withAppName(db.URL, "listener_under_test"),
		Channel:    "auction_events",
		MinBackoff: 10 * time.Millisecond,
		MaxBackoff: 50 * time.Millisecond,
	})
	notify := func(payload string) {
		t.Helper()
		if _, err := db.Pool.Exec(ctx, `SELECT pg_notify('auction_events', $1)`, payload); err != nil {
			t.Fatal(err)
		}
	}

	eventually(t, "the first subscription", func() bool { return p.subscribed.Load() == 1 })
	notify("before")
	eventually(t, "the first notification", func() bool { return len(p.received()) == 1 })

	var killed int
	err := db.Pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE pg_terminate_backend(pid))
		FROM pg_stat_activity
		WHERE datname = current_database() AND application_name = 'listener_under_test'`).Scan(&killed)
	if err != nil || killed != 1 {
		t.Fatalf("terminating the listener backend: killed %d, err %v", killed, err)
	}

	eventually(t, "the resubscription", func() bool { return p.subscribed.Load() == 2 })
	notify("after")
	eventually(t, "a notification on the new connection", func() bool { return len(p.received()) == 2 })
	if got := strings.Join(p.received(), "|"); got != "before|after" {
		t.Fatalf("payloads = %q", got)
	}
}

func TestPGListenerKeepsAQuietConnection(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	cfg, err := pgx.ParseConfig(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	// ConnConfig takes precedence over an unusable ConnString.
	p := startListener(t, &PGListener{
		ConnString:   "postgres://nobody@127.0.0.1:1/none",
		ConnConfig:   cfg,
		Channel:      "quiet",
		PingInterval: 20 * time.Millisecond,
	})

	eventually(t, "the first subscription", func() bool { return p.subscribed.Load() == 1 })
	time.Sleep(200 * time.Millisecond) // several health checks pass in silence
	if _, err := db.Pool.Exec(ctx, `SELECT pg_notify('quiet', 'still here')`); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a notification after the quiet period", func() bool { return len(p.received()) == 1 })
	if n := p.subscribed.Load(); n != 1 {
		t.Fatalf("the idle connection was replaced %d times", n-1)
	}
}

func TestPGListenerRetriesUntilCancelled(t *testing.T) {
	// A port nothing listens on: every attempt fails at once.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	p := startListener(t, &PGListener{
		ConnString: "postgres://alder@" + addr + "/none?sslmode=disable",
		Channel:    "c",
		MinBackoff: 5 * time.Millisecond,
		MaxBackoff: 10 * time.Millisecond,
	})
	time.Sleep(100 * time.Millisecond)
	select {
	case err := <-p.stopped:
		t.Fatalf("Run gave up on an unreachable server: %v", err)
	default:
	}
	if p.subscribed.Load() != 0 {
		t.Fatal("onReconnect fired without a connection")
	}
	// Cleanup cancels the context and requires Run to return nil promptly.
}

func TestPGListenerRejectsUnusableSettings(t *testing.T) {
	ctx := context.Background()
	noop := func(string) {}
	cases := map[string]struct {
		listener PGListener
		onNotify func(string)
	}{
		"no channel":           {PGListener{ConnString: "postgres://localhost/db"}, noop},
		"no connection string": {PGListener{Channel: "c"}, noop},
		"bad connection string": {
			PGListener{ConnString: "postgres://localhost:notaport/db", Channel: "c"}, noop},
		"no callback": {PGListener{ConnString: "postgres://localhost/db", Channel: "c"}, nil},
	}
	for name, tc := range cases {
		if err := tc.listener.Run(ctx, tc.onNotify, nil); err == nil {
			t.Errorf("%s: Run returned nil", name)
		}
	}
}
