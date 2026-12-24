package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// JobKind is the kind of the job Enqueue inserts. Its payload is a Notice as
// JSON; the notifications domain registers the handler and reads it with Decode.
const JobKind = "notification.dispatch"

const (
	maxDedupeKeyLength = 200
	maxLinkLength      = 512
)

var (
	// ErrInvalidNotice is returned for a notice that breaks its contract: no
	// recipient, no dedupe key, an unsafe link, a missing required data key or
	// confidential data.
	ErrInvalidNotice = errors.New("notify: invalid notice")
	// ErrUnknownType is returned for a type that is not in the catalogue.
	ErrUnknownType = errors.New("notify: unknown notification type")
)

// Notice asks for one user to be told about one occurrence.
type Notice struct {
	// UserID is the recipient.
	UserID uuid.UUID `json:"user_id"`
	// Type selects the wording and the data contract.
	Type Type `json:"type"`
	// DedupeKey names the occurrence within the type, for example
	// "<auction id>:<auction version>". Enqueueing the same user, type and key
	// again is a no-op.
	DedupeKey string `json:"dedupe_key"`
	// Link is the in-app path the notification opens, such as "/lots/024-...".
	// It must be a path on this site: absolute URLs are refused.
	Link string `json:"link,omitempty"`
	// Data follows the contract of Type; see Spec.
	Data map[string]any `json:"data,omitempty"`
}

// Key identifies the notice for its recipient. The notifications domain stores
// it in notifications.dedupe_key, which is unique per user.
func (n Notice) Key() string { return string(n.Type) + ":" + n.DedupeKey }

// Enqueue validates n and inserts its dispatch job using db, which should be the
// transaction of the change that causes the notification. A notice that was
// already enqueued (same user, type and dedupe key) is left alone.
func Enqueue(ctx context.Context, db jobs.DB, n Notice) error {
	if err := n.validate(); err != nil {
		return err
	}
	jobKey := "notify:" + n.UserID.String() + ":" + n.Key()
	if _, err := jobs.Enqueue(ctx, db, JobKind, n, jobs.DedupeKey(jobKey)); err != nil {
		return fmt.Errorf("notify: enqueueing %s: %w", n.Type, err)
	}
	return nil
}

// Decode reads a job payload written by Enqueue. Numbers in Data are kept as
// json.Number so that minor-unit amounts stay exact; read them with Int64.
func Decode(payload []byte) (Notice, error) {
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.UseNumber()
	var n Notice
	if err := dec.Decode(&n); err != nil {
		return Notice{}, fmt.Errorf("%w: %v", ErrInvalidNotice, err)
	}
	if err := n.validate(); err != nil {
		return Notice{}, err
	}
	return n, nil
}

// Text returns the text under key, or "" when it is absent or not text.
func (n Notice) Text(key string) string {
	s, _ := n.Data[key].(string)
	return s
}

// Int64 returns the integer under key: an amount in minor units, a lot number, a
// count. It reports false when the key is absent or does not hold an integer.
func (n Notice) Int64(key string) (int64, bool) {
	switch v := n.Data[key].(type) {
	case json.Number:
		i, err := v.Int64()
		return i, err == nil
	case int64:
		return v, true
	case int:
		return int64(v), true
	case int32:
		return int64(v), true
	}
	return 0, false
}

// Time returns the time under key, which is stored as an RFC 3339 string. It
// reports false when the key is absent or does not hold a time.
func (n Notice) Time(key string) (time.Time, bool) {
	switch v := n.Data[key].(type) {
	case time.Time:
		return v, true
	case string:
		t, err := time.Parse(time.RFC3339Nano, v)
		return t, err == nil
	}
	return time.Time{}, false
}

func (n Notice) validate() error {
	spec, known := Lookup(n.Type)
	if !known {
		return fmt.Errorf("%w: %q", ErrUnknownType, n.Type)
	}
	if n.UserID == uuid.Nil {
		return invalid(n.Type, "it has no recipient")
	}
	if n.DedupeKey == "" {
		return invalid(n.Type, "it has no dedupe key; name the occurrence, or use a new UUID if it has no natural key")
	}
	if len(n.DedupeKey) > maxDedupeKeyLength {
		return invalid(n.Type, "its dedupe key is longer than %d bytes", maxDedupeKeyLength)
	}
	if !sitePath(n.Link) {
		return invalid(n.Type, "its link must be a path on this site, starting with a single slash")
	}
	for _, field := range spec.Fields {
		if field.Required && missing(n.Data[field.Name]) {
			return invalid(n.Type, "required data key %q is missing", field.Name)
		}
	}
	if key, found := confidentialKey(n.Data); found {
		return invalid(n.Type, "data key %q names confidential data, which a notification must not carry", key)
	}
	return nil
}

func invalid(t Type, format string, args ...any) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidNotice, t, fmt.Sprintf(format, args...))
}

func missing(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case uuid.UUID:
		return x == uuid.Nil
	case time.Time:
		return x.IsZero()
	}
	return false
}

// sitePath reports whether link is empty or a same-site path. "//host" and
// "/\host" are how a browser can be sent to another site by something that looks
// like a path, and control characters have no place in a link at all.
func sitePath(link string) bool {
	if link == "" {
		return true
	}
	if len(link) > maxLinkLength || link[0] != '/' || strings.HasPrefix(link, "//") || strings.Contains(link, `\`) {
		return false
	}
	if strings.ContainsFunc(link, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return false
	}
	u, err := url.Parse(link)
	return err == nil && u.Scheme == "" && u.Host == "" && u.User == nil
}

// confidentialKey looks through data as it will be stored, at any depth.
func confidentialKey(data map[string]any) (string, bool) {
	raw, err := json.Marshal(data)
	if err != nil {
		return "", false // jobs.Enqueue reports the encoding error
	}
	var plain any
	if err := json.Unmarshal(raw, &plain); err != nil {
		return "", false
	}
	return findConfidential(plain)
}

func findConfidential(v any) (string, bool) {
	switch x := v.(type) {
	case map[string]any:
		for key, value := range x {
			if audit.SensitiveKey(key) {
				return key, true
			}
			if found, ok := findConfidential(value); ok {
				return found, true
			}
		}
	case []any:
		for _, item := range x {
			if found, ok := findConfidential(item); ok {
				return found, true
			}
		}
	}
	return "", false
}
