package main

import (
	"context"
	"errors"
	"fmt"
)

// errSeedNotImplemented is what `alder seed` reports until the demo seed exists
// (it will live in internal/seed). The command fails rather than claim a database
// was seeded.
var errSeedNotImplemented = errors.New("the demo seed is not implemented yet; nothing was written to the database")

// runSeed loads the demo data. Demo data must never reach a deployed database, so
// the command refuses to run unless the process is a local one in demo mode.
func runSeed(_ context.Context, _ *cli, args []string) error {
	if err := noArguments("seed", args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if !cfg.IsLocal() || !cfg.DemoMode {
		return &configError{err: fmt.Errorf("the demo seed only runs with APP_ENV=local and DEMO_MODE=true "+
			"(found APP_ENV=%s, DEMO_MODE=%t)", cfg.Env, cfg.DemoMode)}
	}
	return errSeedNotImplemented
}
