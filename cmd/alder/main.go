// Command alder is the Alder Motor Auctions server: one binary for the API, the
// workers and the operational tasks around them.
//
//	alder api                 serve the HTTP API
//	alder worker              run the job runner and the background loops
//	alder migrate up          apply every pending migration
//	alder migrate status      list the migrations and whether each is applied
//	alder migrate down [N]    roll back the newest N migrations (default 1)
//	alder bootstrap           publish the fee schedules and legal documents
//	alder seed [-reset]       load the demo data (local demo mode only); -reset
//	                          recreates the local database first
//	alder version             print the build version
//
// The configuration comes from the environment and, for local use, from a .env
// file in the working directory; .env.example documents every variable.
//
// The exit status says what kind of failure occurred: 0 success, 1 the command
// failed, 2 the command line is wrong, 3 the configuration is missing, invalid or
// refused.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

// Exit statuses.
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
	exitConfig  = 3
)

// cli is where a command writes: results to stdout, logs and errors to stderr.
type cli struct {
	stdout io.Writer
	stderr io.Writer
}

type command struct {
	name    string
	usage   string
	summary string
	run     func(ctx context.Context, c *cli, args []string) error
}

func commands() []command {
	return []command{
		{"api", "api", "serve the HTTP API (and the workers when RUN_WORKERS_IN_API=true)", runAPI},
		{"worker", "worker", "run the job runner and the background loops", runWorker},
		{"migrate", "migrate up | status | down [-force] [N|all]", "apply, list or roll back schema migrations", runMigrate},
		{"bootstrap", "bootstrap", "publish the fee schedules and legal documents of config/market.json", runBootstrap},
		{"seed", "seed [-reset]", "load the demo data (APP_ENV=local with DEMO_MODE=true only)", runSeed},
		{"version", "version", "print the build version", runVersion},
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// The first signal starts a graceful shutdown; a second one ends the process at
	// once, because signals are handled the default way again from then on.
	go func() {
		<-ctx.Done()
		stop()
	}()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// run executes one command line and returns the exit status.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return exitUsage
	}
	name, rest := args[0], args[1:]
	if name == "help" || name == "-h" || name == "-help" || name == "--help" {
		printUsage(stdout)
		return exitOK
	}
	for _, cmd := range commands() {
		if cmd.name == name {
			return report(stderr, name, cmd.run(ctx, &cli{stdout: stdout, stderr: stderr}, rest))
		}
	}
	printf(stderr, "alder: unknown command %q\n\n", name)
	printUsage(stderr)
	return exitUsage
}

// printf writes command output. It goes to a terminal or a log collector, and
// when that cannot be written to there is nowhere left to report it.
func printf(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

func printUsage(w io.Writer) {
	printf(w, "Usage: alder <command>\n\nCommands:\n")
	for _, cmd := range commands() {
		printf(w, "  %-44s %s\n", cmd.usage, cmd.summary)
	}
	printf(w, "\nConfiguration is read from the environment and, when APP_ENV is unset or local,\n"+
		"from .env in the working directory. See .env.example for every variable.\n"+
		"\nExit status: 0 success, 1 the command failed, 2 wrong usage, 3 invalid configuration.\n")
}

// usageError is a mistake on the command line.
type usageError struct{ message string }

func (e *usageError) Error() string { return e.message }

func usagef(format string, args ...any) error {
	return &usageError{message: fmt.Sprintf(format, args...)}
}

// configError marks a failure as one the operator fixes in the configuration.
type configError struct{ err error }

func (e *configError) Error() string { return e.err.Error() }
func (e *configError) Unwrap() error { return e.err }

// report prints the outcome of a command and chooses the exit status.
func report(stderr io.Writer, name string, err error) int {
	if err == nil {
		return exitOK
	}
	printf(stderr, "alder %s: %v\n", name, err)
	switch {
	case isUsageError(err):
		printf(stderr, "Run `alder help` for the commands.\n")
		return exitUsage
	case isConfigError(err):
		printf(stderr, "\nThis is a configuration problem. The configuration is the environment and, for "+
			"local use, the .env file; .env.example documents every variable.\n")
		return exitConfig
	}
	return exitFailure
}

func isUsageError(err error) bool {
	_, ok := errors.AsType[*usageError](err)
	return ok
}

// isConfigError recognises the failures an operator fixes by changing the
// configuration: an unreadable .env file, a configuration that does not validate,
// and a production process pointed at a demo database.
func isConfigError(err error) bool {
	if _, ok := errors.AsType[*configError](err); ok {
		return true
	}
	if _, ok := errors.AsType[*config.ValidationError](err); ok {
		return true
	}
	return errors.Is(err, config.ErrDemoDatabase)
}

// noArguments rejects arguments to a command that takes none.
func noArguments(name string, args []string) error {
	if len(args) > 0 {
		return usagef("%s takes no arguments (got %q)", name, args[0])
	}
	return nil
}
