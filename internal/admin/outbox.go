package admin

import (
	"context"
	"fmt"
	netmail "net/mail"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
)

// What became of an email, in the words of the contract's MessageDelivery.
const (
	deliveryQueued      = "queued"
	deliveryCaptured    = "captured"
	deliveryUnavailable = "unavailable"
)

// Names of the emails in the outbox.
const (
	templateSupportReceived = "support_request_received"
	templateCaseMessage     = "case_message"
	templateApprovalDecided = "approval_decided"
)

// emailDelivery says what will become of an email queued now: handed to a real
// sender, kept in the local mailbox, or nothing at all because the deployment has
// no sender. It never claims more than the configured driver can do.
func (m *Module) emailDelivery() string {
	sender := m.deps.Email
	if sender == nil || sender.Name() == mail.DriverNone {
		return deliveryUnavailable
	}
	if local, ok := sender.(mail.LocalOnly); ok && local.LocalOnly() {
		return deliveryCaptured
	}
	return deliveryQueued
}

// sendableAddress reports whether the outbox would accept addr as a recipient: one
// bare address, with nothing that could add a header of its own.
func sendableAddress(addr string) bool {
	if strings.ContainsAny(addr, "\r\n") {
		return false
	}
	parsed, err := netmail.ParseAddress(addr)
	return err == nil && parsed.Address == addr
}

// queueEmail stores the message and enqueues its delivery, both in tx, so the email
// exists exactly when the change that causes it commits. Without an email sender it
// stores nothing and says so: a message that can only fail is not queued.
func (m *Module) queueEmail(ctx context.Context, tx pgx.Tx, message mail.Message) (string, error) {
	delivery := m.emailDelivery()
	if delivery == deliveryUnavailable {
		return delivery, nil
	}
	id, err := m.deps.Mail.QueueEmail(ctx, tx, message)
	if err != nil {
		return "", fmt.Errorf("admin: queueing the %s email: %w", message.Template, err)
	}
	payload := mail.DeliverEmailJob{MessageID: id}
	if _, err := jobs.Enqueue(ctx, tx, mail.JobDeliverEmail, payload, jobs.DedupeKey(mail.JobDeliverEmail+":"+id.String())); err != nil {
		return "", fmt.Errorf("admin: queueing the %s email: %w", message.Template, err)
	}
	return delivery, nil
}

// supportReceivedEmail acknowledges a support request. It repeats nothing the
// sender typed: the form is public, and an acknowledgement that echoed its fields
// would let anybody send their own words to any address from ours.
func (m *Module) supportReceivedEmail(to string, userID *uuid.UUID, requestID uuid.UUID, caseNumber int) mail.Message {
	brand := m.deps.Market.Brand
	return mail.Message{
		To:       to,
		Template: templateSupportReceived,
		Subject:  fmt.Sprintf("%s support: we have your message (case %d)", brand.Name, caseNumber),
		Text: fmt.Sprintf("Hello,\n\n"+
			"Thank you for writing to %s. Your message is with the support team as case %d. "+
			"Please quote that number if you write to us again.\n\n"+
			"A member of the team will reply to this address. This message was sent automatically, "+
			"so a reply to it is not read. To add something, write to %s.\n\n%s\n",
			brand.Name, caseNumber, brand.SupportEmail, brand.Name),
		UserID:    userID,
		DedupeKey: templateSupportReceived + ":" + requestID.String(),
	}
}

// caseMessageEmail carries a staff message to the person who sent a report or a
// support request, who has no page on which to read the case.
func (m *Module) caseMessageEmail(to string, userID *uuid.UUID, eventID uuid.UUID, caseNumber int, body string) mail.Message {
	brand := m.deps.Market.Brand
	return mail.Message{
		To:       to,
		Template: templateCaseMessage,
		Subject:  fmt.Sprintf("%s support: a message about case %d", brand.Name, caseNumber),
		Text: fmt.Sprintf("Hello,\n\n"+
			"The %s support team has written to you about case %d:\n\n%s\n\n"+
			"To answer, write to %s and quote case %d.\n\n%s\n",
			brand.Name, caseNumber, body, brand.SupportEmail, caseNumber, brand.Name),
		UserID:    userID,
		DedupeKey: templateCaseMessage + ":" + eventID.String(),
	}
}

// approvalDecidedEmail tells the member of staff who made a two-person request how
// it was decided. It names the lot by its public number and never carries a payout
// detail: those are read in the console, behind the permission.
func (m *Module) approvalDecidedEmail(requester userRef, deciderName string, approval approvalResponse, reason string) mail.Message {
	subject := "the payout destination change you requested"
	if approval.Action == string(dualcontrol.ActionCancelLiveAuction) {
		subject = "the cancellation you requested"
		if approval.Auction != nil {
			subject = fmt.Sprintf("the cancellation of Lot %03d you requested", approval.Auction.LotNumber)
		}
	}
	outcome := "rejected"
	consequence := "Nothing has changed."
	if approval.Status == string(dualcontrol.StatusApproved) {
		outcome = "approved"
		consequence = "The action has been carried out."
	}
	return mail.Message{
		To:       requester.Email,
		Template: templateApprovalDecided,
		Subject:  fmt.Sprintf("%s: %s was %s", m.deps.Market.Brand.Name, subject, outcome),
		Text: fmt.Sprintf("Hello %s,\n\n"+
			"%s %s %s. %s\n\n"+
			"Reason given: %s\n\n"+
			"The request is in the approvals queue of the staff console: %s/admin/approvals\n",
			requester.DisplayName, deciderName, outcome, subject, consequence, reason, m.deps.Config.PublicWebOrigin),
		UserID:    &requester.ID,
		DedupeKey: templateApprovalDecided + ":" + approval.ID.String(),
	}
}
