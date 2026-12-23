// Package config embeds the market configuration and legal documents so the API,
// the workers and the tests all read exactly the files that are checked in.
package config

import "embed"

// Files holds market.json and everything under legal/.
//
//go:embed market.json legal
var Files embed.FS
