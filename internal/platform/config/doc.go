// Package config reads the process configuration from the environment and decides
// whether the process is allowed to start with it.
//
//	cfg, err := config.Load()
//	if err != nil { ... }                      // the .env file could not be read
//	if err := cfg.Validate(); err != nil { ... } // every problem, in one error
//
// Load never stops at the first bad value: a value that cannot be parsed is recorded
// and reported by Validate together with the rule violations, so an operator fixes a
// deployment in one pass. An empty variable is treated as unset, because .env files
// copied from .env.example contain many empty assignments.
//
// A .env file in the working directory is read only when APP_ENV is unset or "local"
// in the process environment, and never overrides a variable that is already set.
// It may select the local or test environment only.
//
// Validate carries the production safety rules from the architecture document:
// staging and production refuse demo mode, the payment sandbox, capture mail and SMS
// drivers, a scanner other than ClamAV, filesystem storage, signed file links over
// plain HTTP, insecure cookies, a non-HTTPS web origin, in-process workers, a weak
// password hash cost and the published test keys. Live payments are refused in every
// environment until a provider is integrated and reviewed.
// [Config.CheckDatabase] completes the set by refusing a database that the demo seed
// has marked.
//
// Tests start from [ForTest], which returns a valid configuration with fixed keys.
package config
