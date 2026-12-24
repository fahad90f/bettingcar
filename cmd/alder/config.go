package main

import (
	"io"
	"log/slog"
	"slices"
	"strings"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

// loadConfig reads the configuration without judging it. The commands that start
// the application have it validated in full by app.New; the commands that only
// need the database check their own variables with requireVariables.
func loadConfig() (config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return config.Config{}, &configError{err: err}
	}
	return cfg, nil
}

// requireVariables fails when the configuration has a problem with one of the
// named variables. A migration job needs DATABASE_URL to be right; it should not
// be stopped by a missing encryption key it never uses.
func requireVariables(cfg config.Config, names ...string) error {
	invalid, ok := cfg.Validate().(*config.ValidationError)
	if !ok {
		return nil
	}
	relevant := slices.DeleteFunc(slices.Clone(invalid.Problems), func(problem string) bool {
		name, _, _ := strings.Cut(problem, " ")
		return !slices.Contains(names, name)
	})
	if len(relevant) == 0 {
		return nil
	}
	return &config.ValidationError{Problems: relevant}
}

// newLogger returns the process logger: JSON lines on stderr at the configured
// level. It also becomes slog's default, which library code falls back on.
func newLogger(cfg config.Config, stderr io.Writer) *slog.Logger {
	logger := slog.New(slog.NewJSONHandler(stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)
	return logger
}
