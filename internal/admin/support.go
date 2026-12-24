package admin

import (
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/admin/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// Sizes of the support form, from the contract's SupportRequestInput. The message
// bounds are also a CHECK on support_requests.
const (
	maxSupportName    = 120
	minSupportEmail   = 3
	maxSupportEmail   = 254
	minSupportMessage = 10
	maxSupportMessage = 4000
	// supportSummaryLength is how much of the message the case queue shows.
	supportSummaryLength = 160
)

// supportTopics are the topics of the form and how each reads in a case title.
var supportTopics = map[string]string{
	"buying":   "buying",
	"selling":  "selling",
	"payments": "payments",
	"account":  "an account",
	"dispute":  "a dispute",
	"privacy":  "privacy",
	"other":    "something else",
}

// supportReceipt is the contract's SupportRequestReceipt.
type supportReceipt struct {
	ID         uuid.UUID `json:"id"`
	CaseNumber int       `json:"case_number"`
	CreatedAt  time.Time `json:"created_at"`
	// Acknowledgement says what became of the acknowledgement email, so that the
	// page never promises one that was not sent.
	Acknowledgement string `json:"acknowledgement"`
}

// createSupportRequest is the public contact form. It stores the message, opens a
// support case for it and queues an acknowledgement, all in one transaction, and
// answers with the case number. A session is not needed; when there is one the
// request and the case are linked to the account.
func (m *Module) createSupportRequest(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name    *string `json:"name"`
		Email   *string `json:"email"`
		Topic   *string `json:"topic"`
		Message *string `json:"message"`
	}
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	name, email, topic, message, err := checkSupportRequest(in.Name, in.Email, in.Topic, in.Message)
	if err != nil {
		return err
	}

	ctx := r.Context()
	var userID *uuid.UUID
	if p, ok := authn.PrincipalFrom(ctx); ok {
		userID = &p.UserID
	}

	var receipt supportReceipt
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.queries.WithTx(tx)
		created, err := q.CreateSupportRequest(ctx, store.CreateSupportRequestParams{
			UserID: userID, Name: name, Email: email, Topic: topic, Message: message,
		})
		if err != nil {
			return fmt.Errorf("admin: storing a support request: %w", err)
		}
		// The title names the topic and nobody: it is what a search result shows.
		opened, _, err := m.deps.Cases.Open(ctx, tx, casework.OpenInput{
			Type:           casework.TypeSupportRequest,
			Title:          "Support request about " + supportTopics[topic],
			Summary:        clip(strings.Join(strings.Fields(message), " "), supportSummaryLength),
			Details:        map[string]any{"support_request_id": created.ID.String(), "topic": topic},
			SubjectUserID:  userID,
			OpenedByUserID: userID,
			OpenedByKind:   casework.ActorUser,
			DedupeKey:      "support_request:" + created.ID.String(),
		})
		if err != nil {
			return err
		}
		if err := q.LinkSupportRequestCase(ctx, store.LinkSupportRequestCaseParams{ID: created.ID, CaseID: &opened.ID}); err != nil {
			return fmt.Errorf("admin: linking support request %s to its case: %w", created.ID, err)
		}
		delivery, err := m.queueEmail(ctx, tx, m.supportReceivedEmail(email, userID, created.ID, opened.Number))
		if err != nil {
			return err
		}
		// The entry says that a case was opened and from where, not by whom in
		// words: the name, the address and the message stay in the request itself.
		if err := audit.Record(ctx, tx, audit.Entry{
			ActorUserID: userID,
			ActorKind:   audit.ActorUser,
			Action:      audit.ActionCaseOpened,
			TargetType:  audit.TargetCase,
			TargetID:    opened.ID.String(),
			Metadata: map[string]any{
				"case_number":        opened.Number,
				"case_type":          string(opened.Type),
				"support_request_id": created.ID.String(),
				"topic":              topic,
				"acknowledgement":    delivery,
			},
			RequestID: httpx.RequestIDFrom(ctx),
			IP:        httpx.ClientIPFrom(ctx),
		}); err != nil {
			return err
		}
		receipt = supportReceipt{
			ID: created.ID, CaseNumber: opened.Number, CreatedAt: created.CreatedAt, Acknowledgement: delivery,
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, receipt)
}

// checkSupportRequest validates the form and returns its fields, the name and the
// message with surrounding space removed. The upper bounds are those of the
// contract and count what was sent; the lower bounds count what is left after
// trimming, so that padding cannot stand in for content. Every problem is reported
// at once, each against its field.
func checkSupportRequest(nameIn, emailIn, topicIn, messageIn *string) (name, email, topic, message string, err error) {
	var problems []apperr.FieldError

	name = strings.TrimSpace(deref(nameIn))
	switch {
	case name == "":
		problems = append(problems, apperr.Field("name", "required", "Tell us your name."))
	case utf8.RuneCountInString(deref(nameIn)) > maxSupportName:
		problems = append(problems, apperr.Field("name", "too_long", "Keep your name to 120 characters."))
	case strings.ContainsFunc(name, unicode.IsControl):
		problems = append(problems, apperr.Field("name", "invalid_value", "Write your name on one line."))
	}

	// The address is taken exactly as sent: it is where the reply goes.
	email = deref(emailIn)
	switch n := len(email); {
	case strings.TrimSpace(email) == "":
		problems = append(problems, apperr.Field("email", "required", "Give an email address we can reply to."))
	case n < minSupportEmail || n > maxSupportEmail || !sendableAddress(email):
		problems = append(problems, apperr.Field("email", "invalid_email", "Give a valid email address, without spaces around it."))
	}

	topic = deref(topicIn)
	if _, known := supportTopics[topic]; !known {
		code, text := "invalid_value", "Choose one of the listed topics."
		if topicIn == nil {
			code, text = "required", "Choose a topic."
		}
		problems = append(problems, apperr.Field("topic", code, text))
	}

	message = strings.TrimSpace(deref(messageIn))
	switch n := utf8.RuneCountInString(message); {
	case n == 0:
		problems = append(problems, apperr.Field("message", "required", "Write your message."))
	case n < minSupportMessage:
		problems = append(problems, apperr.Field("message", "too_short", "Write at least 10 characters."))
	case utf8.RuneCountInString(deref(messageIn)) > maxSupportMessage:
		problems = append(problems, apperr.Field("message", "too_long", "Keep your message to 4000 characters."))
	case strings.ContainsRune(message, 0):
		problems = append(problems, apperr.Field("message", "invalid_value", "The message contains a character that cannot be stored."))
	}
	return name, email, topic, message, validation(problems)
}
