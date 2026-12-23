package payments

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/money"
)

// The webhook wire format of the contract (receivePaymentWebhook): the sandbox
// signs with it and the endpoint verifies with it.
const (
	// HeaderTimestamp carries the Unix time in seconds at which the delivery was
	// signed.
	HeaderTimestamp = "X-Payment-Timestamp"
	// HeaderSignature carries one or more signatures, each "v1=" and 64 lowercase
	// hexadecimal characters, separated by commas.
	HeaderSignature = "X-Payment-Signature"

	// FreshnessWindow is how far the signing time may lie from the server clock,
	// earlier or later. A captured delivery cannot be replayed after it.
	FreshnessWindow = 5 * time.Minute

	signatureScheme = "v1="
	// maxSignatureHeader bounds the work an unauthenticated caller can ask for.
	maxSignatureHeader = 1024
)

// SignWebhook returns the signature header value for a body signed at timestamp:
// "v1=" followed by the HMAC-SHA256, in lowercase hexadecimal, of
// "<timestamp>.<body>" keyed with the shared secret.
func SignWebhook(secret string, timestamp int64, body []byte) string {
	return signatureScheme + hex.EncodeToString(webhookMAC(secret, strconv.FormatInt(timestamp, 10), body))
}

func webhookMAC(secret, timestamp string, body []byte) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte{'.'})
	mac.Write(body)
	return mac.Sum(nil)
}

// VerifyWebhook checks the signature of a delivery against the shared secrets and
// then its freshness. The signature is verified over the raw bytes, before
// anything is parsed, and every candidate is compared in constant time. Several
// secrets are accepted while one is being rotated.
//
// The order matters: a delivery with a wrong signature is ErrSignatureInvalid
// whatever its timestamp says, so the answer never tells an attacker that a
// timestamp alone was acceptable.
func VerifyWebhook(secrets []string, req WebhookRequest) error {
	timestamp := strings.TrimSpace(req.Header.Get(HeaderTimestamp))
	signedAt, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || signedAt < 0 {
		return ErrSignatureInvalid
	}
	header := req.Header.Get(HeaderSignature)
	if header == "" || len(header) > maxSignatureHeader {
		return ErrSignatureInvalid
	}

	valid := false
	for _, candidate := range strings.Split(header, ",") {
		hexMAC, ok := strings.CutPrefix(strings.TrimSpace(candidate), signatureScheme)
		if !ok {
			return ErrSignatureInvalid
		}
		given, err := hex.DecodeString(hexMAC)
		if err != nil || len(given) != sha256.Size || hexMAC != strings.ToLower(hexMAC) {
			return ErrSignatureInvalid
		}
		for _, secret := range secrets {
			if secret == "" {
				continue
			}
			// Every candidate is checked against every secret without stopping at the
			// first match, so the time taken does not depend on which one matched.
			if hmac.Equal(given, webhookMAC(secret, timestamp, req.Body)) {
				valid = true
			}
		}
	}
	if !valid {
		return ErrSignatureInvalid
	}

	age := req.Now.Sub(time.Unix(signedAt, 0))
	if age > FreshnessWindow || age < -FreshnessWindow {
		return ErrTimestampStale
	}
	return nil
}

// wireEvent is the contract's WebhookPaymentEvent. Pointers tell a missing member
// from an empty one.
type wireEvent struct {
	ID      *string        `json:"id"`
	Type    *string        `json:"type"`
	Created *string        `json:"created"`
	Data    *wireEventData `json:"data"`
}

// wireEventData is the contract's WebhookPaymentEventData.
type wireEventData struct {
	PaymentRef    *string `json:"payment_ref"`
	MerchantOrder *string `json:"merchant_order"`
	Amount        *string `json:"amount"`
	Currency      *string `json:"currency"`
	Refunded      *string `json:"refunded"`
}

var (
	moneyInputPattern = regexp.MustCompile(`^[0-9]{1,15}(\.[0-9]{1,2})?$`)
	currencyPattern   = regexp.MustCompile(`^[A-Z]{3}$`)
	uuidPattern       = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

const maxWireText = 128

// ParseEvent reads the body of a verified delivery as the contract's
// WebhookPaymentEvent. It is strict: a member the contract does not name, a
// missing member or a value outside its range makes the whole event malformed,
// because a provider event is never partly believed.
func ParseEvent(body []byte) (Event, error) {
	var wire wireEvent
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return Event{}, decodeProblem(err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Event{}, &MalformedEventError{NotJSON: true}
	}

	var problems []FieldProblem
	missing := func(field string) {
		problems = append(problems, FieldProblem{Field: field, Code: "required", Message: "This member is required."})
	}
	invalid := func(field, message string) {
		problems = append(problems, FieldProblem{Field: field, Code: "invalid", Message: message})
	}
	text := func(field string, value *string) string {
		switch {
		case value == nil:
			missing(field)
		case *value == "" || len(*value) > maxWireText:
			invalid(field, "Must be between 1 and 128 characters.")
		default:
			return *value
		}
		return ""
	}

	event := Event{ID: text("id", wire.ID)}

	switch {
	case wire.Type == nil:
		missing("type")
	default:
		switch EventType(*wire.Type) {
		case EventPaymentSucceeded, EventPaymentFailed, EventPaymentPending, EventPaymentRefunded:
			event.Type = EventType(*wire.Type)
		default:
			invalid("type", "Is not a payment event type.")
		}
	}

	switch {
	case wire.Created == nil:
		missing("created")
	default:
		created, err := time.Parse(time.RFC3339Nano, *wire.Created)
		if err != nil {
			invalid("created", "Must be an RFC 3339 date-time.")
		}
		event.Created = created.UTC()
	}

	if wire.Data == nil {
		missing("data")
		return Event{}, &MalformedEventError{Fields: problems}
	}
	data := wire.Data
	event.PaymentRef = text("data.payment_ref", data.PaymentRef)

	switch {
	case data.MerchantOrder == nil:
		missing("data.merchant_order")
	case !uuidPattern.MatchString(*data.MerchantOrder):
		invalid("data.merchant_order", "Must be a UUID.")
	default:
		event.MerchantOrder = uuid.MustParse(*data.MerchantOrder)
	}

	switch {
	case data.Currency == nil:
		missing("data.currency")
	case !currencyPattern.MatchString(*data.Currency):
		invalid("data.currency", "Must be a three-letter currency code.")
	default:
		event.Currency = *data.Currency
	}

	amountOK, refundedOK := false, false
	switch {
	case data.Amount == nil:
		missing("data.amount")
	case !moneyInputPattern.MatchString(*data.Amount):
		invalid("data.amount", "Must be a decimal amount in major units.")
	default:
		event.Amount, amountOK = *data.Amount, true
	}
	switch {
	case data.Refunded == nil:
		missing("data.refunded")
	case !moneyInputPattern.MatchString(*data.Refunded):
		invalid("data.refunded", "Must be a decimal amount in major units.")
	default:
		refundedOK = true
	}

	if len(problems) > 0 {
		return Event{}, &MalformedEventError{Fields: problems}
	}

	// A well-formed event in a currency this deployment does not handle is still an
	// event: it is recorded, as a mismatch, rather than turned away.
	if amountOK && refundedOK {
		amount, errAmount := money.Parse(*data.Amount, event.Currency)
		refunded, errRefunded := money.Parse(*data.Refunded, event.Currency)
		if errAmount == nil && errRefunded == nil {
			event.AmountMinor, event.RefundedMinor, event.AmountsKnown = amount, refunded, true
		}
	}
	if event.AmountsKnown && event.AmountMinor <= 0 {
		return Event{}, &MalformedEventError{Fields: []FieldProblem{{
			Field: "data.amount", Code: "invalid", Message: "Must be greater than zero.",
		}}}
	}
	return event, nil
}

// decodeProblem says what encoding/json objected to: text that is not JSON at all,
// or JSON that is not shaped like an event.
func decodeProblem(err error) *MalformedEventError {
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return &MalformedEventError{NotJSON: true}
	}
	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &wrongType) {
		return &MalformedEventError{Fields: []FieldProblem{{
			Field: wrongType.Field, Code: "invalid", Message: "Has the wrong JSON type.",
		}}}
	}
	if name, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return &MalformedEventError{Fields: []FieldProblem{{
			Field: strings.Trim(name, `"`), Code: "unknown_field", Message: "A payment event has no such member.",
		}}}
	}
	return &MalformedEventError{Fields: []FieldProblem{{
		Field: "body", Code: "invalid", Message: "The body does not have the shape of a payment event.",
	}}}
}

// wireBody is what the sandbox sends: the contract's WebhookPaymentEvent.
type wireBody struct {
	ID      string       `json:"id"`
	Type    EventType    `json:"type"`
	Created string       `json:"created"`
	Data    wireBodyData `json:"data"`
}

type wireBodyData struct {
	PaymentRef    string `json:"payment_ref"`
	MerchantOrder string `json:"merchant_order"`
	Amount        string `json:"amount"`
	Currency      string `json:"currency"`
	Refunded      string `json:"refunded"`
}

// parseWebhook is the verification every driver that speaks this wire format
// shares.
func parseWebhook(secrets []string, req WebhookRequest) (Event, error) {
	if err := VerifyWebhook(secrets, req); err != nil {
		return Event{}, err
	}
	return ParseEvent(req.Body)
}

// signedHeader builds the headers of a signed delivery.
func signedHeader(secret string, signedAt time.Time, body []byte) http.Header {
	header := make(http.Header)
	header.Set("Content-Type", "application/json")
	header.Set(HeaderTimestamp, strconv.FormatInt(signedAt.Unix(), 10))
	header.Set(HeaderSignature, SignWebhook(secret, signedAt.Unix(), body))
	return header
}
