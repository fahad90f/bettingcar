package testkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// contractFile is the bundled contract, relative to the repository root.
const contractFile = "api/openapi.yaml"

// platformRefusals are the problem codes the platform layer can answer any
// operation with, and the status each travels under: the refusals that concern the
// session, which the contract documents once for every operation, and the
// failures of the HTTP layer itself. An operation need not list them; such a
// response is checked against the shared Problem schema instead. Any other status
// must be documented by the operation that returns it.
var platformRefusals = map[string]int{
	"unauthenticated":        http.StatusUnauthorized,
	"forbidden":              http.StatusForbidden,
	"csrf_invalid":           http.StatusForbidden,
	"cross_origin_forbidden": http.StatusForbidden,
	"verification_required":  http.StatusForbidden,
	"mfa_required":           http.StatusForbidden,
	"reauth_required":        http.StatusForbidden,
	"invalid_json":           http.StatusBadRequest,
	"method_not_allowed":     http.StatusMethodNotAllowed,
	"payload_too_large":      http.StatusRequestEntityTooLarge,
	"unsupported_media_type": http.StatusUnsupportedMediaType,
	"rate_limited":           http.StatusTooManyRequests,
	"internal_error":         http.StatusInternalServerError,
	"timeout":                http.StatusServiceUnavailable,
}

// contract is the API contract, ready to check exchanges against.
type contract struct {
	router  routers.Router
	schemas openapi3.Schemas
	problem *openapi3.Schema
}

var loaded struct {
	once     sync.Once
	contract *contract
	err      error
}

// loadContract parses api/openapi.yaml once per test binary.
func loadContract() (*contract, error) {
	loaded.once.Do(func() { loaded.contract, loaded.err = readContract() })
	return loaded.contract, loaded.err
}

func readContract() (*contract, error) {
	root, err := repositoryRoot()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, contractFile)
	doc, err := openapi3.NewLoader().LoadFromFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s does not exist: run `make api` to bundle it from api/src", contractFile)
	}
	if err != nil {
		return nil, fmt.Errorf("loading %s: %w", contractFile, err)
	}
	// Requests reach the handler directly, so the servers the contract lists (the
	// web proxy prefix, the local address) play no part in matching.
	doc.Servers = nil
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", contractFile, err)
	}
	problem := doc.Components.Schemas["Problem"]
	if problem == nil || problem.Value == nil {
		return nil, fmt.Errorf("%s has no components.schemas.Problem", contractFile)
	}
	registerFormats()
	return &contract{router: router, schemas: doc.Components.Schemas, problem: problem.Value}, nil
}

// repositoryRoot finds the directory that holds go.mod, starting from the
// directory `go test` runs the package in.
func repositoryRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod above the working directory: the test kit must run inside the repository")
		}
		dir = parent
	}
}

// registerFormats makes the validator check the string formats the contract uses
// beyond the ones kin-openapi checks by default (date, date-time), and teaches it
// that the bodies of uploads are files.
func registerFormats() {
	uuidPattern := regexp.MustCompile(openapi3.FormatOfStringForUUIDOfRFC9562)
	openapi3.DefineStringFormatValidator("uuid", openapi3.NewCallbackValidator(func(value string) error {
		if !uuidPattern.MatchString(value) {
			return errors.New("is not a UUID")
		}
		return nil
	}))
	openapi3.DefineStringFormatValidator("email", openapi3.NewRegexpFormatValidator(openapi3.FormatOfStringForEmail))
	openapi3.DefineStringFormatValidator("uri", openapi3.NewCallbackValidator(func(value string) error {
		if u, err := url.Parse(value); err != nil || u.Scheme == "" || u.Host == "" {
			return errors.New("is not an absolute URI")
		}
		return nil
	}))
	for _, mediaType := range []string{"image/jpeg", "image/png", "image/webp", "application/pdf"} {
		openapi3filter.RegisterBodyDecoder(mediaType, openapi3filter.FileBodyDecoder)
	}
}

// exchange is one request and the response the application gave.
type exchange struct {
	method         string
	target         string // path and query
	requestHeader  http.Header
	requestBody    []byte
	status         int
	responseHeader http.Header
	responseBody   []byte
}

// check compares an exchange with the contract and returns a report of what does
// not conform, or "" when everything does.
//
//   - A request to something the contract does not describe must be refused.
//   - A request the contract does not allow (a missing field, a value outside its
//     range) must not succeed.
//   - A response must match the schema the operation documents for its status. A
//     status the operation does not document is accepted only for the platform
//     refusals, which are checked against the shared Problem schema.
func (c *contract) check(x exchange) string {
	request, err := http.NewRequest(x.method, "http://contract.invalid"+x.target, bytes.NewReader(x.requestBody))
	if err != nil {
		return fmt.Sprintf("%s %s cannot be checked against the contract: %v", x.method, x.target, err)
	}
	request.Header = x.requestHeader.Clone()

	route, pathParams, err := c.router.FindRoute(request)
	if err != nil {
		return c.checkUndescribed(x, err)
	}
	input := &openapi3filter.RequestValidationInput{
		Request:    request,
		PathParams: pathParams,
		Route:      route,
		Options: &openapi3filter.Options{
			MultiError: true,
			// Who may call an operation is the application's decision and is
			// tested as behaviour; the check here is about shapes.
			AuthenticationFunc:  openapi3filter.NoopAuthenticationFunc,
			SkipSettingDefaults: true,
		},
	}
	operation := fmt.Sprintf("%s %s (%s)", route.Method, route.Path, route.Operation.OperationID)

	if x.status < http.StatusBadRequest {
		if err := openapi3filter.ValidateRequest(context.Background(), input); err != nil {
			return report(fmt.Sprintf("%s answered %d to a request the contract does not allow", operation, x.status),
				err, "request body", x.requestBody)
		}
	}
	if err := c.checkResponse(input, x); err != nil {
		return report(fmt.Sprintf("%s: the %d response does not match %s", operation, x.status, contractFile),
			err, "response body", x.responseBody)
	}
	return ""
}

// checkUndescribed judges a request for which the contract has no operation: the
// application must refuse it.
func (c *contract) checkUndescribed(x exchange, routeErr error) string {
	what := "the contract has no such path"
	if errors.Is(routeErr, routers.ErrMethodNotAllowed) {
		what = "the contract does not allow this method on the path"
	}
	refused := x.status == http.StatusNotFound || platformRefusals[problemCode(x.responseBody)] == x.status
	if !refused {
		return fmt.Sprintf("%s %s answered %d, but %s (%s).\n"+
			"Describe the operation in api/src and run `make api`, or mark the path with testkit.OutsideContract.",
			x.method, x.target, x.status, what, contractFile)
	}
	if err := c.checkProblem(x); err != nil {
		return report(fmt.Sprintf("%s %s: the %d refusal is not a valid problem document", x.method, x.target, x.status),
			err, "response body", x.responseBody)
	}
	return ""
}

func (c *contract) checkResponse(input *openapi3filter.RequestValidationInput, x exchange) error {
	responses := input.Route.Operation.Responses
	if responses.Status(x.status) == nil && responses.Default() == nil {
		code := problemCode(x.responseBody)
		if status, known := platformRefusals[code]; !known || status != x.status {
			return fmt.Errorf("status %d (code %q) is not documented for this operation, "+
				"and is not one of the refusals every operation may give", x.status, code)
		}
		return c.checkProblem(x)
	}
	response := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: input,
		Status:                 x.status,
		Header:                 x.responseHeader,
		Options:                input.Options,
	}
	response.SetBodyBytes(x.responseBody)
	return openapi3filter.ValidateResponse(context.Background(), response)
}

// checkProblem validates a refusal against the shared Problem schema.
func (c *contract) checkProblem(x exchange) error {
	if mediaType := x.responseHeader.Get("Content-Type"); mediaType != "application/problem+json" {
		return fmt.Errorf("the Content-Type is %q, want application/problem+json", mediaType)
	}
	var document any
	if err := json.Unmarshal(x.responseBody, &document); err != nil {
		return fmt.Errorf("the body is not JSON: %w", err)
	}
	return c.problem.VisitJSON(document, openapi3.MultiErrors(), openapi3.VisitAsResponse())
}

// problemCode returns the "code" member of a problem document, or "".
func problemCode(body []byte) string {
	var document struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(body, &document)
	return document.Code
}

// report renders a contract violation for a person: the headline, one entry per
// difference saying where it is, what the contract wants and what was sent, and
// the body in question.
func report(headline string, err error, bodyLabel string, body []byte) string {
	var b strings.Builder
	b.WriteString("contract violation: " + headline + "\n")
	for _, difference := range differences(err) {
		b.WriteString("  - " + difference + "\n")
	}
	if bodyLabel == "response body" || len(bytes.TrimSpace(body)) > 0 {
		b.WriteString(bodyLabel + ":\n" + indent(prettyJSON(body)))
	}
	return strings.TrimRight(b.String(), "\n")
}

// differences flattens a validation error into one entry per difference.
func differences(err error) []string {
	switch e := err.(type) {
	case nil:
		return nil
	case openapi3.MultiError:
		var entries []string
		for _, each := range e {
			entries = append(entries, differences(each)...)
		}
		return entries
	case *openapi3.SchemaError:
		return []string{describeSchemaError(e)}
	case *openapi3filter.ResponseError:
		if e.Err != nil {
			return differences(e.Err)
		}
	case *openapi3filter.RequestError:
		if e.Err != nil {
			entries := differences(e.Err)
			for i := range entries {
				entries[i] = requestPart(e) + entries[i]
			}
			return entries
		}
	}
	return []string{firstLine(err.Error())}
}

// requestPart names the part of the request an error is about.
func requestPart(e *openapi3filter.RequestError) string {
	switch {
	case e.Parameter != nil:
		return fmt.Sprintf("%s parameter %q: ", e.Parameter.In, e.Parameter.Name)
	case e.RequestBody != nil:
		return "request body: "
	}
	return ""
}

// describeSchemaError says where a value is, what the contract requires there and
// what the value was. For a value that fits none of several alternatives (oneOf)
// it goes on to say, on further lines, why each alternative was ruled out.
func describeSchemaError(e *openapi3.SchemaError) string {
	// The reasons each alternative was ruled out travel wrapped in the origin.
	var alternatives openapi3.MultiError
	if e.SchemaField == "oneOf" && e.Origin != nil {
		alternatives, _ = errors.AsType[openapi3.MultiError](e.Origin)
	}
	reason := e.Reason
	if reason == "" && e.Origin != nil && alternatives == nil {
		reason = firstLine(e.Origin.Error())
	}
	if reason == "" {
		reason = "does not match the schema's " + e.SchemaField
	}
	entry := fmt.Sprintf("at /%s: %s", strings.Join(e.JSONPointer(), "/"), reason)
	// A missing or unexpected property is described fully by its reason; for
	// everything else the offending value is the other half of the difference.
	if e.SchemaField != "required" && e.SchemaField != "properties" {
		entry += "; got " + compactJSON(e.Value)
	}
	for i, alternative := range alternatives {
		for _, why := range differences(alternative) {
			entry += fmt.Sprintf("\n      not alternative %d: %s", i+1, strings.ReplaceAll(why, "\n", "\n  "))
		}
	}
	return entry
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// compactJSON renders a value on one line, shortened when it is long.
func compactJSON(value any) string {
	const limit = 120
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	if len(encoded) > limit {
		return string(encoded[:limit]) + "..."
	}
	return string(encoded)
}

// prettyJSON indents a JSON body for reading; anything else is shown as it is.
func prettyJSON(body []byte) string {
	if len(bytes.TrimSpace(body)) == 0 {
		return "(empty)"
	}
	var out bytes.Buffer
	if err := json.Indent(&out, body, "", "  "); err != nil {
		return string(body)
	}
	return out.String()
}

func indent(text string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n  ")
}
