package admin

import (
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
)

const (
	actionAuditLogViewed = "audit_log.viewed"
	// The audit entry of a reading is about the log itself.
	targetAuditLog   = "audit_log"
	targetIDAuditLog = "entries"

	maxTargetTypeLength = 40
	maxTargetIDLength   = 64
	maxActionLength     = 80
)

// The forms of the filters, from the contract.
var (
	targetTypePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	actionPattern     = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)
)

// auditEntry is the contract's AdminAuditEntry.
type auditEntry struct {
	ID         int64           `json:"id"`
	OccurredAt time.Time       `json:"occurred_at"`
	Actor      *userRef        `json:"actor"`
	ActorKind  string          `json:"actor_kind"`
	ActorRoles []string        `json:"actor_roles"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Reason     *string         `json:"reason"`
	Metadata   json.RawMessage `json:"metadata"`
	RequestID  *string         `json:"request_id"`
	IP         *string         `json:"ip"`
}

// auditLogPage is AdminAuditLogPage: paged by entry id, so that a page stays exact
// while entries are being appended.
type auditLogPage struct {
	Items      []auditEntry `json:"items"`
	NextBefore *int64       `json:"next_before"`
}

// listAuditLog is the whole of the audit log's interface: it reads. The entries'
// metadata was redacted by package audit when each was written, and nothing here,
// or anywhere else, can change or remove an entry.
func (m *Module) listAuditLog(w http.ResponseWriter, r *http.Request) error {
	p, err := staff(r)
	if err != nil {
		return err
	}
	filter, err := auditFilter(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	entries, err := audit.List(ctx, m.deps.Pool, filter)
	if err != nil {
		return err
	}

	page := auditLogPage{Items: make([]auditEntry, len(entries))}
	if limit := effectiveLimit(filter.Limit); len(entries) == limit {
		// A full page says nothing about what lies beyond it.
		older := filter
		older.Before, older.Limit = entries[len(entries)-1].ID, 1
		beyond, err := audit.List(ctx, m.deps.Pool, older)
		if err != nil {
			return err
		}
		if len(beyond) > 0 {
			page.NextBefore = &entries[len(entries)-1].ID
		}
	}

	var want wanted
	for _, entry := range entries {
		want.user(entry.ActorUserID)
	}
	found, err := loadRefs(ctx, m.queries, want)
	if err != nil {
		return err
	}
	for i, entry := range entries {
		item := auditEntry{
			ID:         entry.ID,
			OccurredAt: entry.OccurredAt,
			Actor:      found.user(entry.ActorUserID),
			ActorKind:  string(entry.ActorKind),
			ActorRoles: entry.ActorRoles,
			Action:     entry.Action,
			TargetType: entry.TargetType,
			TargetID:   entry.TargetID,
			Reason:     textOrNull(entry.Reason),
			Metadata:   jsonObject(entry.Metadata),
			RequestID:  textOrNull(entry.RequestID),
		}
		if item.ActorRoles == nil {
			item.ActorRoles = []string{}
		}
		if entry.IP.IsValid() {
			ip := entry.IP.String()
			item.IP = &ip
		}
		page.Items[i] = item
	}

	// Reading the log is itself on the record, written after the page was read so
	// that a page never begins with the entry about itself.
	entry := staffEntry(ctx, p, actionAuditLogViewed, targetAuditLog, targetIDAuditLog)
	entry.Metadata = map[string]any{
		"filter_target_type": filter.TargetType,
		"filter_target_id":   filter.TargetID,
		"filter_actor":       idText(filter.ActorUserID),
		"filter_action":      filter.Action,
		"before":             filter.Before,
		"entries":            len(entries),
	}
	if err := audit.Record(ctx, m.deps.Pool, entry); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, page)
}

// auditFilter reads the filters of the audit log, each in the form the contract
// gives it.
func auditFilter(r *http.Request) (audit.Filter, error) {
	var (
		filter   audit.Filter
		problems []apperr.FieldError
	)
	if raw := httpx.QueryString(r, "target_type"); raw != "" {
		if len(raw) > maxTargetTypeLength || !targetTypePattern.MatchString(raw) {
			problems = append(problems, apperr.Field("target_type", "invalid_value", "Is not a kind of record."))
		} else {
			filter.TargetType = raw
		}
	}
	if raw := httpx.QueryString(r, "target_id"); raw != "" {
		switch {
		case len(raw) > maxTargetIDLength || !storable(raw):
			problems = append(problems, apperr.Field("target_id", "invalid_value", "Is not an identifier."))
		case httpx.QueryString(r, "target_type") == "":
			problems = append(problems, apperr.Field("target_id", "needs_target_type", "Say which kind of record with target_type."))
		default:
			filter.TargetID = raw
		}
	}
	if raw := httpx.QueryString(r, "actor"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || len(raw) != 36 {
			problems = append(problems, apperr.Field("actor", "invalid_uuid", "Must be a UUID."))
		} else {
			filter.ActorUserID = &id
		}
	}
	if raw := httpx.QueryString(r, "action"); raw != "" {
		if len(raw) > maxActionLength || !actionPattern.MatchString(raw) {
			problems = append(problems, apperr.Field("action", "invalid_value", "Is not an action name, such as auction.cancelled."))
		} else {
			filter.Action = raw
		}
	}
	if before, present, err := httpx.QueryInt[int64](r, "before"); err != nil || (present && before < 1) {
		problems = append(problems, apperr.Field("before", "out_of_range", "Must be the id of an entry."))
	} else if present {
		filter.Before = before
	}
	if limit, present, err := httpx.QueryInt[int](r, "limit"); err != nil || (present && (limit < 1 || limit > audit.MaxLimit)) {
		problems = append(problems, apperr.Field("limit", "out_of_range", "Must be between 1 and 200."))
	} else if present {
		filter.Limit = limit
	}
	return filter, validation(problems)
}

// effectiveLimit is the page size audit.List applies for a requested limit.
func effectiveLimit(limit int) int {
	if limit <= 0 {
		return audit.DefaultLimit
	}
	return min(limit, audit.MaxLimit)
}
