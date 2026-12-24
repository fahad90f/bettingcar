package httpx

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// JSON writes v as the response body with the given status. The value is encoded
// before anything is sent, so an encoding failure is returned as an error (and
// becomes a 500) instead of producing a truncated success response.
func JSON(w http.ResponseWriter, status int, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("httpx: encoding the response: %w", err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
	return nil
}

// NoContent answers 204 with no body.
func NoContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// OK answers 200 with {"ok": true}, the contract's Ok schema, for actions that
// have nothing else to return.
func OK(w http.ResponseWriter) error {
	return JSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{OK: true})
}

// List is the envelope of every paginated collection in the API.
type List[T any] struct {
	Items []T      `json:"items"`
	Page  PageInfo `json:"page"`
}

// NewList builds the envelope. An empty page is encoded as "items": [], never null.
func NewList[T any](items []T, page PageInfo) List[T] {
	if items == nil {
		items = []T{}
	}
	return List[T]{Items: items, Page: page}
}
