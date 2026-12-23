// Package db embeds the reviewed SQL migrations so every binary and every test
// applies exactly the schema that is checked in.
package db

import "embed"

// Migrations holds the goose migration files under migrations/.
//
//go:embed migrations/*.sql
var Migrations embed.FS
