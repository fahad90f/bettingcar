package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/fahad90f/bettingcar/internal/app"
	"github.com/fahad90f/bettingcar/internal/platform"
)

const (
	// readHeaderTimeout bounds how long a client may take to send a request header.
	readHeaderTimeout = 10 * time.Second
	// writeTimeout bounds one request from its header to the end of its response.
	// It has to cover the slowest legitimate request, a 25 MiB upload over a poor
	// mobile connection. Event streams lift it for themselves (events.NewStream).
	//
	// There is deliberately no ReadTimeout: net/http treats an expired read
	// deadline on an open connection as the client leaving, which would end every
	// event stream after that long. Request bodies are bounded in size instead
	// (app.MaxRequestBody), and in production the edge proxy buffers them.
	writeTimeout = 5 * time.Minute
	// idleTimeout closes keep-alive connections nobody uses.
	idleTimeout = 2 * time.Minute
	// shutdownTimeout is how long requests in flight get to finish after a signal.
	// It stays below the 30 seconds orchestrators usually allow before they kill.
	shutdownTimeout = 25 * time.Second
)

// runAPI serves the HTTP API until the process is told to stop.
func runAPI(ctx context.Context, c *cli, args []string) error {
	if err := noArguments("api", args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	logger := newLogger(cfg, c.stderr)
	application, err := app.New(ctx, cfg, platform.WithLogger(logger), platform.WithApplicationName("alder-api"))
	if err != nil {
		return err
	}
	defer closeApp(application, logger)

	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listening on HTTP_ADDR %q: %w", cfg.HTTPAddr, err)
	}
	server := &http.Server{
		Handler:           application.Handler(),
		ReadHeaderTimeout: readHeaderTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	server.RegisterOnShutdown(application.EndStreams)

	parts := []part{
		{"the HTTP server", func(ctx context.Context) error { return serve(ctx, server, listener) }},
		{"the live feeds", application.RunLiveFeeds},
	}
	if cfg.RunWorkersInAPI {
		parts = append(parts, part{"the workers", application.RunWorkers})
	}
	logger.Info("api started", "addr", listener.Addr().String(), "version", buildVersion(), "config", cfg)
	err = runTogether(ctx, parts)
	logger.Info("api stopped")
	return err
}

// runWorker runs the job runner and the background loops until told to stop.
func runWorker(ctx context.Context, c *cli, args []string) error {
	if err := noArguments("worker", args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	logger := newLogger(cfg, c.stderr)
	application, err := app.New(ctx, cfg, platform.WithLogger(logger), platform.WithApplicationName("alder-worker"))
	if err != nil {
		return err
	}
	defer closeApp(application, logger)

	logger.Info("worker started", "version", buildVersion(), "config", cfg)
	err = application.RunWorkers(ctx)
	logger.Info("worker stopped")
	return err
}

// serve serves until ctx is cancelled and then shuts down gracefully: the listener
// closes, event streams are ended and requests in flight are given
// shutdownTimeout to finish.
func serve(ctx context.Context, server *http.Server, listener net.Listener) error {
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()

	select {
	case err := <-failed:
		// Serve only returns before Shutdown when it cannot accept connections.
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		_ = server.Close()
		return fmt.Errorf("requests were still running %s after shutdown began: %w", shutdownTimeout, err)
	}
	return nil
}

// part is one of the things a process runs side by side.
type part struct {
	name string
	run  func(ctx context.Context) error
}

// runTogether runs the parts until ctx is cancelled and all have returned. If one
// fails, the others are stopped and its error is returned.
func runTogether(ctx context.Context, parts []part) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	results := make(chan error, len(parts))
	for _, p := range parts {
		go func() {
			if err := p.run(ctx); err != nil {
				results <- fmt.Errorf("%s: %w", p.name, err)
				return
			}
			results <- nil
		}()
	}
	var failures []error
	for range parts {
		if err := <-results; err != nil {
			failures = append(failures, err)
			cancel()
		}
	}
	return errors.Join(failures...)
}

func closeApp(application *app.App, logger *slog.Logger) {
	if err := application.Close(); err != nil {
		logger.Error("shutting down left something open", "error", err.Error())
	}
}
