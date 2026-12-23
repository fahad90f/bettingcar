package notifications

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/notifications/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// maxPreferences is the contract's limit on one save. The catalogue is half that.
const maxPreferences = 64

// preference is the contract's NotificationPreference.
type preference struct {
	Type        string `json:"type"`
	Group       string `json:"group"`
	Label       string `json:"label"`
	Description string `json:"description"`
	InApp       bool   `json:"in_app"`
	Email       bool   `json:"email"`
	Locked      bool   `json:"locked"`
}

// preferences is the contract's NotificationPreferences.
type preferences struct {
	Preferences []preference `json:"preferences"`
}

// preferencesInput is the contract's NotificationPreferencesInput. The members are
// pointers so that one left out is told apart from false: a switch nobody sent
// must not be read as "off".
type preferencesInput struct {
	Preferences []struct {
		Type  *string `json:"type"`
		InApp *bool   `json:"in_app"`
		Email *bool   `json:"email"`
	} `json:"preferences"`
}

// getPreferences serves GET /v1/me/notification-preferences.
func (m *Module) getPreferences(w http.ResponseWriter, r *http.Request) error {
	userID, err := caller(r)
	if err != nil {
		return err
	}
	current, err := loadPreferences(r.Context(), store.New(m.deps.Pool), userID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, current)
}

// savePreferences serves PUT /v1/me/notification-preferences.
func (m *Module) savePreferences(w http.ResponseWriter, r *http.Request) error {
	userID, err := caller(r)
	if err != nil {
		return err
	}
	var input preferencesInput
	if err := httpx.DecodeJSON(w, r, &input, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	changes, err := validatePreferences(input)
	if err != nil {
		return err
	}

	var saved preferences
	err = pg.InTx(r.Context(), m.deps.Pool, func(tx pgx.Tx) error {
		queries := store.New(tx)
		for _, change := range changes {
			if err := queries.UpsertNotificationPreference(r.Context(), store.UpsertNotificationPreferenceParams{
				UserID: userID, Type: change.Type, InApp: change.InApp, Email: change.Email,
			}); err != nil {
				return err
			}
		}
		saved, err = loadPreferences(r.Context(), queries, userID)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, saved)
}

// validatePreferences checks a save as a whole and returns the rows to write.
// Every problem is reported, each against the entry it concerns, and nothing is
// saved unless the whole request is acceptable.
func validatePreferences(input preferencesInput) ([]store.UpsertNotificationPreferenceParams, error) {
	if len(input.Preferences) == 0 {
		return nil, apperr.Validation(apperr.Field("preferences", "required", "Name at least one type of notification."))
	}
	if len(input.Preferences) > maxPreferences {
		return nil, apperr.Validation(apperr.Field("preferences", "too_many",
			fmt.Sprintf("Send at most %d entries.", maxPreferences)))
	}

	var (
		problems []apperr.FieldError
		changes  []store.UpsertNotificationPreferenceParams
		seen     = make(map[notify.Type]bool, len(input.Preferences))
	)
	for i, entry := range input.Preferences {
		at := func(member string) string { return fmt.Sprintf("preferences.%d.%s", i, member) }
		if entry.InApp == nil {
			problems = append(problems, apperr.Field(at("in_app"), "required", "Say whether this type is delivered in the app."))
		}
		if entry.Email == nil {
			problems = append(problems, apperr.Field(at("email"), "required", "Say whether this type is delivered by email."))
		}
		if entry.Type == nil {
			problems = append(problems, apperr.Field(at("type"), "required", "Name the type of notification."))
			continue
		}
		t := notify.Type(*entry.Type)
		switch {
		case !t.Valid():
			problems = append(problems, apperr.Field(at("type"), "invalid", "This is not a type of notification."))
			continue
		case seen[t]:
			problems = append(problems, apperr.Field(at("type"), "duplicate", "Each type may appear once."))
			continue
		}
		seen[t] = true
		if entry.InApp == nil || entry.Email == nil {
			continue
		}
		if t.Mandatory() {
			// A locked type is always delivered on both channels. Confirming that
			// is accepted and changes nothing.
			const locked = "This notification is always sent and cannot be switched off."
			if !*entry.InApp {
				problems = append(problems, apperr.Field(at("in_app"), "locked", locked))
			}
			if !*entry.Email {
				problems = append(problems, apperr.Field(at("email"), "locked", locked))
			}
			continue
		}
		changes = append(changes, store.UpsertNotificationPreferenceParams{Type: string(t), InApp: *entry.InApp, Email: *entry.Email})
	}
	if len(problems) > 0 {
		return nil, apperr.Validation(problems...)
	}
	return changes, nil
}

// loadPreferences returns one entry for every type of the catalogue, in catalogue
// order. A type the person never changed is delivered on both channels, and a
// locked type is whatever a stored row says.
func loadPreferences(ctx context.Context, queries *store.Queries, userID uuid.UUID) (preferences, error) {
	rows, err := queries.ListNotificationPreferences(ctx, userID)
	if err != nil {
		return preferences{}, err
	}
	saved := make(map[string]store.ListNotificationPreferencesRow, len(rows))
	for _, row := range rows {
		saved[row.Type] = row
	}

	catalogue := notify.Catalogue()
	out := preferences{Preferences: make([]preference, 0, len(catalogue))}
	for _, spec := range catalogue {
		info, described := types[spec.Type]
		if !described {
			// A type the platform added before this package worded it is still
			// delivered, so it is still shown, with the catalogue's own words.
			info = typeInfo{Group: groupAccount, Label: strings.ReplaceAll(string(spec.Type), "_", " "), Description: spec.Summary}
		}
		entry := preference{
			Type: string(spec.Type), Group: info.Group, Label: info.Label, Description: info.Description,
			InApp: true, Email: true, Locked: spec.Mandatory,
		}
		if row, ok := saved[entry.Type]; ok && !spec.Mandatory {
			entry.InApp, entry.Email = row.InApp, row.Email
		}
		out.Preferences = append(out.Preferences, entry)
	}
	return out, nil
}
