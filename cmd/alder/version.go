package main

import (
	"context"
	"runtime"
	"runtime/debug"
)

// version is set by the build: -ldflags "-X main.version=<version>" (see the
// Makefile). Without it the version control revision recorded by the Go toolchain
// is used.
var version string

func runVersion(_ context.Context, c *cli, args []string) error {
	if err := noArguments("version", args); err != nil {
		return err
	}
	printf(c.stdout, "alder %s (%s, %s/%s)\n", buildVersion(), runtime.Version(), runtime.GOOS, runtime.GOARCH)
	return nil
}

// buildVersion identifies the build.
func buildVersion() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	revision, modified := "", false
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	if revision == "" {
		return "dev"
	}
	if len(revision) > 12 {
		revision = revision[:12]
	}
	if modified {
		revision += "-modified"
	}
	return revision
}
