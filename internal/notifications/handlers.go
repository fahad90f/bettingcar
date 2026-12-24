package notifications

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/notifications/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
)

// Page sizes of the inbox, as the contract's Page and PageSize parameters declare
// them.
const (
	defaultPageSize = 24
	maxPageSize     = 60
)

// notificationList is the contract's NotificationList.
type notificationList struct {
	Items       []notification `json:"items"`
	Page        httpx.PageInfo `json:"page"`
	UnreadCount int64          `json:"unread_count"`
}

// caller returns the account behind the request. Every route of this domain is
// registered behind authn.RequireUser, and every query takes this id and no other:
// there is no parameter through which a client could name somebody else.
func caller(r *http.Request) (uuid.UUID, error) {
	principal, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		return uuid.Nil, apperr.Unauthenticated()
	}
	return principal.UserID, nil
}

// listNotifications serves GET /v1/me/notifications.
func (m *Module) listNotifications(w http.ResponseWriter, r *http.Request) error {
	userID, err := caller(r)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}
	unreadOnly, err := queryBool(r, "unread")
	if err != nil {
		return err
	}

	ctx, queries := r.Context(), store.New(m.deps.Pool)
	rows, err := queries.ListNotifications(ctx, store.ListNotificationsParams{
		UserID: userID, UnreadOnly: unreadOnly, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return err
	}
	unread, err := queries.CountUnreadNotifications(ctx, userID)
	if err != nil {
		return err
	}
	// The unread filter's total is the unread count, already read.
	total := unread
	if !unreadOnly {
		if total, err = queries.CountNotifications(ctx, store.CountNotificationsParams{UserID: userID}); err != nil {
			return err
		}
	}

	items := make([]notification, 0, len(rows))
	for _, row := range rows {
		items = append(items, notification{
			ID: row.ID, Type: row.Type, Title: row.Title, Body: row.Body,
			LinkPath: sitePath(row.LinkPath), ReadAt: row.ReadAt, CreatedAt: row.CreatedAt,
		})
	}
	return httpx.JSON(w, http.StatusOK, notificationList{Items: items, Page: page.Info(total), UnreadCount: unread})
}

// markRead serves POST /v1/me/notifications/{id}/read.
func (m *Module) markRead(w http.ResponseWriter, r *http.Request) error {
	userID, err := caller(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	_, err = store.New(m.deps.Pool).MarkNotificationRead(r.Context(), store.MarkNotificationReadParams{ID: id, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		// Unknown and somebody else's look the same from outside.
		return apperr.NotFound("notification")
	}
	if err != nil {
		return err
	}
	return httpx.OK(w)
}

// markAllRead serves POST /v1/me/notifications/read-all.
func (m *Module) markAllRead(w http.ResponseWriter, r *http.Request) error {
	userID, err := caller(r)
	if err != nil {
		return err
	}
	if _, err := store.New(m.deps.Pool).MarkAllNotificationsRead(r.Context(), userID); err != nil {
		return err
	}
	return httpx.OK(w)
}

// queryBool reads an optional boolean query parameter. Anything but the two
// values the contract's boolean allows is a validation error, not a guess.
func queryBool(r *http.Request, name string) (bool, error) {
	switch httpx.QueryString(r, name) {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	}
	return false, apperr.Validation(apperr.Field(name, "invalid", "Use true or false."))
}

// sitePath passes on a stored link only when it is a path, as the contract's
// link_path requires. Links are validated when a notice is enqueued; this keeps a
// row written by anything else from sending a reader off the site.
func sitePath(link *string) *string {
	if link == nil || len(*link) < 1 || (*link)[0] != '/' || (len(*link) > 1 && ((*link)[1] == '/' || (*link)[1] == '\\')) {
		return nil
	}
	return link
}
