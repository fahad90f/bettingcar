package identity

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
)

// Delivery states of the contract's MessageDelivery. They say what the configured
// driver will do with a message, never more.
const (
	deliveryQueued      = "queued"
	deliveryCaptured    = "captured"
	deliveryUnavailable = "unavailable"
)

// Templates, as recorded in the outbox and shown in the local mailbox.
const (
	templateEmailVerify       = "email_verify"
	templateEmailChange       = "email_change"
	templateEmailChangeNotice = "email_change_notice"
	templatePasswordReset     = "password_reset"
	templatePhoneCode         = "phone_otp"
	templateAccountSuspended  = "account_suspended"
	templateAccountReinstated = "account_reinstated"
	demoMarker                = "[Demo] "
	demoNotice                = "This is a demonstration deployment. No real account, auction or payment is involved."
)

// emailDelivery says what happens to an email this deployment is asked to send.
func (m *Module) emailDelivery() string { return deliveryOf(m.deps.Email.Name()) }

// smsDelivery says what happens to a text message.
func (m *Module) smsDelivery() string { return deliveryOf(m.deps.SMS.Name()) }

func deliveryOf(driver string) string {
	switch driver {
	case mail.DriverCapture:
		return deliveryCaptured
	case mail.DriverNone:
		return deliveryUnavailable
	}
	return deliveryQueued
}

// dispatch is the contract's MessageDispatch.
type dispatch struct {
	Channel   string     `json:"channel"`
	Delivery  string     `json:"delivery"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// webLink builds an address in the web application.
func (m *Module) webLink(path string, query url.Values) string {
	link := m.deps.Config.PublicWebOrigin + path
	if len(query) > 0 {
		link += "?" + query.Encode()
	}
	return link
}

// email composes a plain-text message: a greeting, the paragraphs, and a footer
// with the brand and where to ask for help. There is no HTML part, no image and
// no link other than the ones the paragraphs name, so nothing in it can track.
func (m *Module) email(to, displayName, template, subject string, userID uuid.UUID, paragraphs ...string) mail.Message {
	brand := m.deps.Market.Brand
	var text strings.Builder
	if m.deps.Config.DemoEnabled() {
		subject = demoMarker + subject
		text.WriteString(demoNotice + "\n\n")
	}
	fmt.Fprintf(&text, "Hello %s,\n\n", displayName)
	for _, paragraph := range paragraphs {
		text.WriteString(paragraph + "\n\n")
	}
	fmt.Fprintf(&text, "%s\nQuestions? Write to %s.\n", brand.Name, brand.SupportEmail)
	return mail.Message{To: to, Subject: subject, Text: text.String(), Template: template, UserID: &userID}
}

// queueEmail stores a message and the job that delivers it, in the caller's
// transaction: it is sent only if the change that caused it commits.
func (m *Module) queueEmail(ctx context.Context, tx pgx.Tx, message mail.Message) error {
	id, err := m.deps.Mail.QueueEmail(ctx, tx, message)
	if err != nil {
		return fmt.Errorf("identity: queueing the %s email: %w", message.Template, err)
	}
	if _, err := jobs.Enqueue(ctx, tx, mail.JobDeliverEmail, mail.DeliverEmailJob{MessageID: id}); err != nil {
		return fmt.Errorf("identity: queueing the %s email: %w", message.Template, err)
	}
	return nil
}

func (m *Module) queueSMS(ctx context.Context, tx pgx.Tx, message mail.SMS) error {
	id, err := m.deps.Mail.QueueSMS(ctx, tx, message)
	if err != nil {
		return fmt.Errorf("identity: queueing the %s text message: %w", message.Template, err)
	}
	if _, err := jobs.Enqueue(ctx, tx, mail.JobDeliverSMS, mail.DeliverSMSJob{MessageID: id}); err != nil {
		return fmt.Errorf("identity: queueing the %s text message: %w", message.Template, err)
	}
	return nil
}

func (m *Module) verifyEmailMessage(to, displayName string, userID uuid.UUID, token string) mail.Message {
	link := m.webLink("/verify/email", url.Values{"token": {token}})
	return m.email(to, displayName, templateEmailVerify, "Confirm your email address", userID,
		"Please confirm your email address to finish setting up your "+m.deps.Market.Brand.ShortName+" account:",
		link,
		"The link works once and expires in 24 hours. If you did not create this account, you can ignore this message.")
}

func (m *Module) emailChangeMessage(to, displayName string, userID uuid.UUID, token string) mail.Message {
	link := m.webLink("/verify/email", url.Values{"token": {token}})
	return m.email(to, displayName, templateEmailChange, "Confirm your new email address", userID,
		"You asked to use this address for your "+m.deps.Market.Brand.ShortName+" account. Confirm it here:",
		link,
		"The link works once and expires in one hour. Until you open it, your account keeps its current address. "+
			"If you did not ask for this, you can ignore this message.")
}

func (m *Module) emailChangeNotice(to, displayName string, userID uuid.UUID) mail.Message {
	return m.email(to, displayName, templateEmailChangeNotice, "A change of your email address was requested", userID,
		"Someone signed in to your "+m.deps.Market.Brand.ShortName+" account asked to change its email address. "+
			"Nothing changes unless the new address is confirmed within one hour.",
		"If this was not you, change your password now and review the devices signed in to your account: "+
			m.webLink("/account/security", nil))
}

func (m *Module) passwordResetMessage(to, displayName string, userID uuid.UUID, token string) mail.Message {
	link := m.webLink("/recover/reset", url.Values{"token": {token}})
	return m.email(to, displayName, templatePasswordReset, "Set a new password", userID,
		"Use this link to set a new password for your "+m.deps.Market.Brand.ShortName+" account:",
		link,
		"The link works once and expires in 30 minutes. If you did not ask for it, you can ignore this message: your password has not changed.")
}

func (m *Module) suspendedMessage(to, displayName string, userID uuid.UUID, reason string) mail.Message {
	return m.email(to, displayName, templateAccountSuspended, "Your account has been suspended", userID,
		"Your "+m.deps.Market.Brand.ShortName+" account has been suspended and you have been signed out everywhere.",
		"The reason given: "+reason,
		"Bids that were already accepted and any sale in progress are not undone by this. "+
			"If you think the suspension is a mistake, reply to the address below.")
}

func (m *Module) reinstatedMessage(to, displayName string, userID uuid.UUID) mail.Message {
	return m.email(to, displayName, templateAccountReinstated, "Your account is active again", userID,
		"Your "+m.deps.Market.Brand.ShortName+" account has been reinstated. You can sign in again: "+m.webLink("/sign-in", nil))
}

func (m *Module) phoneCodeMessage(to string, userID uuid.UUID, code string) mail.SMS {
	body := fmt.Sprintf("Your %s verification code is %s. It expires in 10 minutes.", m.deps.Market.Brand.ShortName, code)
	if m.deps.Config.DemoEnabled() {
		body = demoMarker + body
	}
	return mail.SMS{To: to, Body: body, Template: templatePhoneCode, UserID: &userID}
}
