package mail

import (
	"context"
	"errors"
	"fmt"
	netmail "net/mail"
	"net/textproto"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// Driver names accepted by NewSender and NewSMSSender, and recorded in the
// driver column of the outbox tables.
const (
	DriverCapture = "capture"
	DriverSMTP    = "smtp"
	DriverNone    = "none"
)

var (
	// ErrUnavailable means no delivery provider is configured for the channel.
	ErrUnavailable = errors.New("mail: no delivery provider is configured")
	// ErrInvalidMessage is returned for a message that cannot be sent as it is:
	// a malformed recipient, a missing subject or body, a header injection.
	ErrInvalidMessage = errors.New("mail: invalid message")
	// ErrNotFound is returned when an outbox row does not exist.
	ErrNotFound = errors.New("mail: message not found")
)

// Message is one email to one recipient.
type Message struct {
	// To is a single address, optionally with a display name.
	To      string
	Subject string
	// Text is the plain-text body and is required; HTML is an optional
	// alternative rendering of the same content.
	Text string
	HTML string
	// Template names the template the message was rendered from, for the outbox.
	Template string
	// UserID links the message to an account when there is one.
	UserID *uuid.UUID
	// DedupeKey makes queueing idempotent: a second message with the same key is
	// not stored.
	DedupeKey string
}

// Sender delivers email. Send returns the identifier the provider assigned to
// the message, if it assigns one.
type Sender interface {
	Name() string
	Send(ctx context.Context, m Message) (providerID string, err error)
}

// SMS is one text message to one phone number.
type SMS struct {
	// To is the number in E.164 form, such as +923001234567.
	To   string
	Body string
	// Template names the template the message was rendered from, for the outbox.
	Template string
	// UserID links the message to an account when there is one.
	UserID *uuid.UUID
}

// SMSSender delivers SMS.
type SMSSender interface {
	Name() string
	Send(ctx context.Context, m SMS) (providerID string, err error)
}

// LocalOnly is implemented by senders that deliver nowhere. The outbox records
// a message such a sender accepts as "captured", never as "sent".
type LocalOnly interface {
	LocalOnly() bool
}

// Capture is the email driver for local development: it accepts every valid
// message and delivers none. The message stays in the outbox, where the local
// mailbox reads it.
type Capture struct{}

func (Capture) Name() string    { return DriverCapture }
func (Capture) LocalOnly() bool { return true }

func (Capture) Send(_ context.Context, m Message) (string, error) {
	_, err := m.sendable()
	return "", err
}

// None is the email driver for a deployment without an email provider. It
// refuses every message.
type None struct{}

func (None) Name() string { return DriverNone }

func (None) Send(context.Context, Message) (string, error) { return "", ErrUnavailable }

// SMSCapture is the SMS driver for local development; see Capture.
type SMSCapture struct{}

func (SMSCapture) Name() string    { return DriverCapture }
func (SMSCapture) LocalOnly() bool { return true }

func (SMSCapture) Send(_ context.Context, m SMS) (string, error) { return "", m.validate() }

// SMSNone is the SMS driver for a deployment without an SMS provider. It refuses
// every message.
type SMSNone struct{}

func (SMSNone) Name() string { return DriverNone }

func (SMSNone) Send(context.Context, SMS) (string, error) { return "", ErrUnavailable }

// NewSender returns the email driver called name: "capture", "smtp" (configured
// by cfg) or "none".
func NewSender(name string, cfg SMTPConfig) (Sender, error) {
	switch name {
	case DriverCapture:
		return Capture{}, nil
	case DriverSMTP:
		return NewSMTP(cfg)
	case DriverNone:
		return None{}, nil
	}
	return nil, fmt.Errorf("mail: unknown email driver %q (want capture, smtp or none)", name)
}

// NewSMSSender returns the SMS driver called name: "capture" or "none".
func NewSMSSender(name string) (SMSSender, error) {
	switch name {
	case DriverCapture:
		return SMSCapture{}, nil
	case DriverNone:
		return SMSNone{}, nil
	}
	return nil, fmt.Errorf("mail: unknown SMS driver %q (want capture or none)", name)
}

// IsPermanent reports whether retrying a failed delivery cannot help: the
// message itself is invalid, or the provider rejected it for good (an SMTP 5xx
// reply). A missing provider is not permanent, since configuration can change.
func IsPermanent(err error) bool {
	if errors.Is(err, ErrInvalidMessage) {
		return true
	}
	var reply *textproto.Error
	return errors.As(err, &reply) && reply.Code >= 500 && reply.Code < 600
}

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidMessage, fmt.Sprintf(format, args...))
}

// sendable checks what every driver needs and returns the parsed recipient. A
// line break in the recipient or the subject would let whoever controls that
// text add headers of their own, so both are refused rather than cleaned up.
func (m Message) sendable() (*netmail.Address, error) {
	if strings.ContainsAny(m.To, "\r\n") {
		return nil, invalidf("the recipient contains a line break")
	}
	to, err := netmail.ParseAddress(m.To)
	if err != nil {
		return nil, invalidf("the recipient is not a valid address")
	}
	switch {
	case strings.TrimSpace(m.Subject) == "":
		return nil, invalidf("the subject is empty")
	case strings.ContainsAny(m.Subject, "\r\n"):
		return nil, invalidf("the subject contains a line break")
	case strings.TrimSpace(m.Text) == "":
		return nil, invalidf("the plain-text body is empty")
	}
	return to, nil
}

// validate checks a message before it is stored in the outbox.
func (m Message) validate() (*netmail.Address, error) {
	to, err := m.sendable()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(m.Template) == "" {
		return nil, invalidf("the template name is empty")
	}
	return to, nil
}

// e164 is the same shape the users table enforces for phone numbers.
var e164 = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

func (m SMS) validate() error {
	switch {
	case !e164.MatchString(m.To):
		return invalidf("the phone number is not in E.164 form")
	case strings.TrimSpace(m.Body) == "":
		return invalidf("the body is empty")
	case strings.TrimSpace(m.Template) == "":
		return invalidf("the template name is empty")
	}
	return nil
}
