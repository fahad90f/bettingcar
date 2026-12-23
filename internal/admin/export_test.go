package admin

import (
	"context"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

// What the external test package reaches of this package's internals.

// WatchHealth runs the periodic health watch once.
func (m *Module) WatchHealth(ctx context.Context) error { return m.watchHealth(ctx) }

// SearchScope reports which record types a search reaches for a session whose
// permissions are given by can, and which case types among them.
func SearchScope(can func(authz.Permission) bool, requested []string) (types, caseTypes []string) {
	scope := scopeFor(can, requested)
	return scope.types(), scope.caseTypes
}

// QueryKind is how a search query is classified, which is all the audit log is
// told about it.
func QueryKind(q string, keyring *secrets.Keyring) string {
	return classifyQuery(q, keyring, "+92").kind
}

// RecordNumber reads q as a lot or case number; ok is false for anything else.
func RecordNumber(q string) (number int32, ok bool) {
	if n := recordNumber(q); n != nil {
		return *n, true
	}
	return 0, false
}

// PhoneCandidates lists the stored forms a typed phone number may stand for.
func PhoneCandidates(q string, keyring *secrets.Keyring) []string {
	return classifyQuery(q, keyring, "+92").phones
}
