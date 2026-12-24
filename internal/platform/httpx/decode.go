package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

// DefaultJSONLimit is a body limit that suits ordinary JSON requests.
const DefaultJSONLimit = 64 << 10

var (
	errUnsupportedMediaType = apperr.New("unsupported_media_type", http.StatusUnsupportedMediaType,
		"Send the request body as application/json.")
	errPayloadTooLarge = apperr.New("payload_too_large", http.StatusRequestEntityTooLarge,
		"The request is too large.")
	errInvalidJSON = apperr.New("invalid_json", http.StatusBadRequest,
		"The request body is not valid JSON.")
	errBodyNotObject = apperr.New("invalid_json", http.StatusBadRequest,
		"The request body must be a single JSON object.")
)

// DecodeJSON reads the request body into dst, which must be a pointer.
//
// It is deliberately strict, because a field the server silently ignores is a
// request the client believes was honoured: the Content-Type must be
// application/json, the body may not exceed maxBytes, it must hold exactly one JSON
// value, and that value may not contain fields dst does not declare. Violations are
// returned as *apperr.Error; wrong types and unknown fields name the field.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	if !hasJSONContentType(r) {
		return errUnsupportedMediaType
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	if err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			return errPayloadTooLarge
		}
		return errInvalidJSON.Wrap(err)
	}
	// encoding/json accepts null for any destination and leaves it untouched.
	if trimmed := bytes.TrimSpace(body); len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return errBodyNotObject
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return decodeError(err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errBodyNotObject
	}
	return nil
}

func hasJSONContentType(r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mediaType == "application/json"
}

// decodeError translates encoding/json's errors into ones a client can act on.
func decodeError(err error) error {
	if typeErr, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		if typeErr.Field == "" {
			return errBodyNotObject
		}
		return apperr.Validation(apperr.Field(typeErr.Field, "invalid_type", "Must be "+describeType(typeErr.Type)+"."))
	}
	// encoding/json has no typed error for an unknown field.
	if name, found := strings.CutPrefix(err.Error(), "json: unknown field "); found {
		if unquoted, err := strconv.Unquote(name); err == nil {
			name = unquoted
		}
		return apperr.Validation(apperr.Field(name, "unknown_field", "This field is not recognised."))
	}
	return errInvalidJSON.Wrap(err)
}

// describeType names the JSON type a Go destination expects.
func describeType(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "a string"
	case reflect.Bool:
		return "true or false"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "a whole number"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Slice, reflect.Array:
		return "a list"
	case reflect.Struct, reflect.Map:
		return "an object"
	case reflect.Pointer:
		return describeType(t.Elem())
	}
	return "a different type"
}
