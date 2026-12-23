package auctions

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/auctions/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

const (
	// maxSavedSearches is how many saved searches one account can hold. Each one
	// is tested against every newly published lot.
	maxSavedSearches = 25
	maxSearchName    = 80
)

// savedSearch is the contract's SavedSearch.
type savedSearch struct {
	ID             uuid.UUID   `json:"id"`
	Name           string      `json:"name"`
	Filters        filtersView `json:"filters"`
	NotifyInApp    bool        `json:"notify_in_app"`
	NotifyEmail    bool        `json:"notify_email"`
	LastNotifiedAt *time.Time  `json:"last_notified_at"`
	CreatedAt      time.Time   `json:"created_at"`
}

func savedSearchOf(row store.ListSavedSearchesRow) (savedSearch, error) {
	f, err := decodeFilters(row.Params)
	if err != nil {
		return savedSearch{}, fmt.Errorf("saved search %s: %w", row.ID, err)
	}
	return savedSearch{
		ID: row.ID, Name: row.Name, Filters: f.view(), NotifyInApp: row.NotifyInApp, NotifyEmail: row.NotifyEmail,
		LastNotifiedAt: utc(row.LastNotifiedAt), CreatedAt: row.CreatedAt.UTC(),
	}, nil
}

// listSavedSearches serves GET /v1/me/saved-searches: the caller's own, newest
// first.
func (m *Module) listSavedSearches(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := m.queries()
	rows, err := q.ListSavedSearches(ctx, store.ListSavedSearchesParams{UserID: p.UserID, PageLimit: page.Limit(), PageOffset: page.Offset()})
	if err != nil {
		return fmt.Errorf("auctions: listing saved searches: %w", err)
	}
	total, err := q.CountSavedSearches(ctx, p.UserID)
	if err != nil {
		return fmt.Errorf("auctions: counting saved searches: %w", err)
	}
	items := make([]savedSearch, 0, len(rows))
	for _, row := range rows {
		item, err := savedSearchOf(row)
		if err != nil {
			return err
		}
		items = append(items, item)
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// savedSearchInput is the contract's SavedSearchInput and, with every property
// optional, its SavedSearchPatch.
type savedSearchInput struct {
	Name        *string      `json:"name"`
	Filters     *filterInput `json:"filters"`
	NotifyInApp *bool        `json:"notify_in_app"`
	NotifyEmail *bool        `json:"notify_email"`
}

// searchName validates the name of a saved search.
func searchName(name string) (string, []apperr.FieldError) {
	trimmed := strings.TrimSpace(name)
	switch {
	case trimmed == "":
		return "", []apperr.FieldError{apperr.Field("name", "required", "Give the search a name.")}
	case utf8.RuneCountInString(name) > maxSearchName:
		return "", []apperr.FieldError{apperr.Field("name", "too_long", "Must be at most 80 characters.")}
	case !printable(trimmed):
		return "", []apperr.FieldError{apperr.Field("name", "invalid_characters", "Must be plain text.")}
	}
	return trimmed, nil
}

// createSavedSearch serves POST /v1/me/saved-searches. What is stored is the
// filters as the server validated and normalised them, never the request as sent.
func (m *Module) createSavedSearch(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	var in savedSearchInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var (
		problems []apperr.FieldError
		name     string
		f        filters
	)
	if in.Name == nil {
		problems = append(problems, apperr.Field("name", "required", "Is required."))
	} else {
		var invalid []apperr.FieldError
		name, invalid = searchName(*in.Name)
		problems = append(problems, invalid...)
	}
	if in.Filters == nil {
		problems = append(problems, apperr.Field("filters", "required", "Is required."))
	} else {
		var invalid []apperr.FieldError
		f, invalid = normaliseStoredFilters(*in.Filters, m.currency())
		problems = append(problems, invalid...)
	}
	if in.NotifyInApp == nil {
		problems = append(problems, apperr.Field("notify_in_app", "required", "Is required."))
	}
	if in.NotifyEmail == nil {
		problems = append(problems, apperr.Field("notify_email", "required", "Is required."))
	}
	if len(problems) > 0 {
		return apperr.Validation(problems...)
	}
	params, err := encodeFilters(f)
	if err != nil {
		return fmt.Errorf("auctions: encoding the filters of a saved search: %w", err)
	}

	ctx := r.Context()
	var created store.InsertSavedSearchRow
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		// Two requests of one account wait for each other here, so the count below
		// is the count the insert is decided on.
		if err := q.LockSavedSearchesOf(ctx, p.UserID); err != nil {
			return fmt.Errorf("auctions: locking saved searches: %w", err)
		}
		held, err := q.CountSavedSearches(ctx, p.UserID)
		if err != nil {
			return fmt.Errorf("auctions: counting saved searches: %w", err)
		}
		if held >= maxSavedSearches {
			return errSavedSearchLimit.WithExtra("limit", maxSavedSearches)
		}
		created, err = q.InsertSavedSearch(ctx, store.InsertSavedSearchParams{
			UserID: p.UserID, Name: name, Params: params, NotifyInApp: *in.NotifyInApp, NotifyEmail: *in.NotifyEmail,
		})
		if err != nil {
			return fmt.Errorf("auctions: storing a saved search: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	item, err := savedSearchOf(store.ListSavedSearchesRow(created))
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, item)
}

// normaliseStoredFilters validates the filters of a saved search, which arrive as
// the contract's CatalogueFiltersInput. Unlike a query string, a body states what
// it means: a blank query is a mistake, not a filter left out.
func normaliseStoredFilters(in filterInput, currency string) (filters, []apperr.FieldError) {
	var problems []apperr.FieldError
	if in.Q != nil && strings.TrimSpace(*in.Q) == "" {
		problems = append(problems, apperr.Field("filters.q", "required", "Must not be blank."))
	}
	f, invalid := normaliseFilters(in, currency, "filters.")
	return f, append(problems, invalid...)
}

// updateSavedSearch serves PATCH /v1/me/saved-searches/{id}. Only the properties
// sent are changed; filters, when sent, replace the stored filters as a whole.
func (m *Module) updateSavedSearch(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in savedSearchInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	if in.Name == nil && in.Filters == nil && in.NotifyInApp == nil && in.NotifyEmail == nil {
		return apperr.Validation(apperr.Field("", "required", "Send at least one property to change."))
	}
	var (
		problems []apperr.FieldError
		name     *string
		params   []byte
	)
	if in.Name != nil {
		trimmed, invalid := searchName(*in.Name)
		problems, name = append(problems, invalid...), &trimmed
	}
	if in.Filters != nil {
		f, invalid := normaliseStoredFilters(*in.Filters, m.currency())
		problems = append(problems, invalid...)
		if params, err = encodeFilters(f); err != nil {
			return fmt.Errorf("auctions: encoding the filters of a saved search: %w", err)
		}
	}
	if len(problems) > 0 {
		return apperr.Validation(problems...)
	}

	ctx := r.Context()
	var updated store.UpdateSavedSearchRow
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		// The row is found only for its owner: anyone else's search does not exist.
		current, err := q.GetSavedSearchForUpdate(ctx, store.GetSavedSearchForUpdateParams{ID: id, UserID: p.UserID})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return apperr.NotFound("saved search")
		case err != nil:
			return fmt.Errorf("auctions: reading saved search %s: %w", id, err)
		}
		change := store.UpdateSavedSearchParams{
			ID: id, UserID: p.UserID,
			Name: current.Name, Params: current.Params, NotifyInApp: current.NotifyInApp, NotifyEmail: current.NotifyEmail,
		}
		if name != nil {
			change.Name = *name
		}
		if params != nil {
			change.Params = params
		}
		if in.NotifyInApp != nil {
			change.NotifyInApp = *in.NotifyInApp
		}
		if in.NotifyEmail != nil {
			change.NotifyEmail = *in.NotifyEmail
		}
		if updated, err = q.UpdateSavedSearch(ctx, change); err != nil {
			return fmt.Errorf("auctions: updating saved search %s: %w", id, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	item, err := savedSearchOf(store.ListSavedSearchesRow(updated))
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, item)
}

// deleteSavedSearch serves DELETE /v1/me/saved-searches/{id}.
func (m *Module) deleteSavedSearch(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	deleted, err := m.queries().DeleteSavedSearch(r.Context(), store.DeleteSavedSearchParams{ID: id, UserID: p.UserID})
	if err != nil {
		return fmt.Errorf("auctions: deleting saved search %s: %w", id, err)
	}
	if deleted == 0 {
		return apperr.NotFound("saved search")
	}
	return httpx.OK(w)
}
