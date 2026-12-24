// Package audit writes and reads the append-only audit_log table.
//
// Privileged actions, bid decisions and financial transitions are recorded in
// the same transaction as the change they describe, so the log and the data
// cannot disagree:
//
//	err := audit.Record(ctx, tx, audit.Entry{
//		ActorUserID: &staffID,
//		ActorKind:   audit.ActorStaff,
//		ActorRoles:  []string{"reviewer"},
//		Action:      audit.ActionListingRejected,
//		TargetType:  audit.TargetListing,
//		TargetID:    listingID.String(),
//		Reason:      reason,
//		Metadata:    map[string]any{"revision": 2},
//		RequestID:   requestID,
//		IP:          clientIP,
//	})
//
// # Reasons
//
// A staff entry must carry a reason. The only exception is an action that changed
// nothing and merely records access; such actions are recognised by their final
// word: accessed, viewed, downloaded, exported, searched or listed (for example
// "document.accessed"). [RequiresReason] exposes the rule so that handlers can
// reject a missing reason as a validation error before doing any work.
//
// # Redaction
//
// Metadata always passes through [Redact] before it is stored. Values under keys
// that name confidential data are replaced by "[redacted]": reserve values, VIN,
// chassis and registration numbers, IBANs and bank account numbers, national
// identity numbers, passwords, tokens, secrets, cookies, one-time and recovery
// codes, and document contents. Display suffixes (keys ending in last4 or last6)
// are kept, as are a few keys that only describe the state of a reserve. Very long
// strings are dropped whatever their key. Record what changed and why, not the
// confidential value itself.
//
// The table refuses UPDATE, DELETE and TRUNCATE for every role, so this package
// offers no way to change an entry.
package audit
