package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	netmail "net/mail"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/notifications/store"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

const (
	// userEventsChannel is the NOTIFY channel of committed changes that concern one
	// person (docs/ARCHITECTURE.md, "Live channels").
	userEventsChannel = "user_events"

	eventNotification = "notification"
	eventBidStanding  = "bid_standing"

	// maxEventPayload keeps an announcement below PostgreSQL's limit of 8000 bytes
	// for a NOTIFY payload, with room for the envelope.
	maxEventPayload = 7600

	// templatePrefix starts the template name of every notification email and text
	// message, as the outbox records it: "notification_outbid".
	templatePrefix = "notification_"
)

// What became of a channel for one notification, as notifications.data records it
// under "email" and "sms". The outbox row (email_messages, sms_messages) stays the
// record of the delivery itself; "queued" here only says that one was made.
const (
	channelQueued     = "queued"
	channelOff        = "off"
	channelUnverified = "unverified_address"
	channelInvalid    = "invalid_address"
	channelFailed     = "failed" // written by the delivery follow-up
)

// notification is the contract's Notification.
type notification struct {
	ID        uuid.UUID  `json:"id"`
	Type      string     `json:"type"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	LinkPath  *string    `json:"link_path"`
	ReadAt    *time.Time `json:"read_at"`
	CreatedAt time.Time  `json:"created_at"`
}

// userStreamNotification is the data of a "notification" stream event.
type userStreamNotification struct {
	Notification        notification `json:"notification"`
	UnreadNotifications int64        `json:"unread_notifications"`
}

// userEvent is the payload of NOTIFY user_events.
type userEvent struct {
	UserID uuid.UUID       `json:"user_id"`
	Event  string          `json:"event"`
	Data   json.RawMessage `json:"data"`
}

// delivery is what notifications.data holds.
type delivery struct {
	Email *channelState `json:"email,omitempty"`
	SMS   *channelState `json:"sms,omitempty"`
}

type channelState struct {
	Status string `json:"status"`
}

// plan says on which channels one notice goes out.
type plan struct {
	inApp bool
	email bool
	sms   bool
	// emailState records why the email channel is not used, when it is not.
	emailState string
}

func (p plan) nothing() bool { return !p.inApp && !p.email && !p.sms }

// handleDispatch is the handler of notify.JobKind.
func (m *Module) handleDispatch(ctx context.Context, job jobs.Job) error {
	notice, err := notify.Decode(job.Payload)
	if err != nil {
		// A notice that breaks its contract breaks it on every attempt.
		return jobs.Permanent(err)
	}
	return m.dispatch(ctx, notice)
}

// dispatch turns one notice into an in-app notification, an email and, for the
// types that have one, a text message, as the recipient's preferences allow.
//
// It is idempotent. The notification's dedupe key, the email's and the delivery
// jobs' all derive from the notice, so a job that runs again finds its work done.
func (m *Module) dispatch(ctx context.Context, notice notify.Notice) error {
	info, ok := types[notice.Type]
	if !ok {
		return jobs.Permanent(fmt.Errorf("notifications: type %q has no wording", notice.Type))
	}
	queries := store.New(m.deps.Pool)

	recipient, err := queries.GetRecipient(ctx, notice.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		m.deps.Logger.Info("notification dropped: the account no longer exists", "type", string(notice.Type))
		return nil
	}
	if err != nil {
		return fmt.Errorf("notifications: reading the recipient: %w", err)
	}
	if recipient.Status == authn.StatusClosed {
		// A closed account receives nothing and gathers no further records.
		return nil
	}

	channels, err := m.plan(ctx, queries, notice, recipient)
	if err != nil {
		return err
	}
	if channels.nothing() {
		return nil
	}
	msg := m.render(ctx, queries, notice, info, recipient)

	return pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		return m.deliver(ctx, tx, notice, recipient, channels, msg)
	})
}

// plan applies the recipient's preferences. A mandatory type ignores them, and a
// saved search adds its own two switches to those of its type.
func (m *Module) plan(ctx context.Context, queries *store.Queries, notice notify.Notice, recipient store.GetRecipientRow) (plan, error) {
	p := plan{inApp: true, email: true}
	if !notice.Type.Mandatory() {
		saved, err := queries.GetNotificationPreference(ctx, store.GetNotificationPreferenceParams{
			UserID: recipient.ID, Type: string(notice.Type),
		})
		switch {
		case err == nil:
			p.inApp, p.email = saved.InApp, saved.Email
		case !errors.Is(err, pgx.ErrNoRows):
			return plan{}, fmt.Errorf("notifications: reading preferences: %w", err)
		}
		if notice.Type == notify.SavedSearchMatch {
			search, err := m.savedSearchSwitches(ctx, queries, notice, recipient.ID)
			if err != nil {
				return plan{}, err
			}
			p.inApp, p.email = p.inApp && search.NotifyInApp, p.email && search.NotifyEmail
		}
	}

	switch _, err := netmail.ParseAddress(recipient.Email); {
	case !p.email:
		p.emailState = channelOff
	case !recipient.EmailVerified:
		// An address nobody confirmed may belong to someone else.
		p.email, p.emailState = false, channelUnverified
	case err != nil:
		p.email, p.emailState = false, channelInvalid
	}

	// Text messages have no switch of their own: a type either uses them or not.
	p.sms = m.textsBySMS(notice.Type) && recipient.PhoneVerified && recipient.Phone != ""
	return p, nil
}

// savedSearchSwitches reads the switches of the saved search a match is for. A
// search that is gone, or that belongs to someone else, allows nothing.
func (m *Module) savedSearchSwitches(ctx context.Context, queries *store.Queries, notice notify.Notice, userID uuid.UUID) (store.GetSavedSearchChannelsRow, error) {
	id, err := uuid.Parse(notice.Text("saved_search_id"))
	if err != nil {
		return store.GetSavedSearchChannelsRow{}, nil
	}
	search, err := queries.GetSavedSearchChannels(ctx, store.GetSavedSearchChannelsParams{ID: id, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.GetSavedSearchChannelsRow{}, nil
	}
	if err != nil {
		return store.GetSavedSearchChannelsRow{}, fmt.Errorf("notifications: reading the saved search: %w", err)
	}
	return search, nil
}

// render words the notice. What it looks up besides the notice (the lot's public
// name, the recipient's side of a sale) only improves the wording, so a lookup
// that fails is logged and the plainer wording is used: a notification is never
// lost over its phrasing.
func (m *Module) render(ctx context.Context, queries *store.Queries, notice notify.Notice, info typeInfo, recipient store.GetRecipientRow) message {
	f := m.factsOf(notice, info)

	auctionID, _ := uuid.Parse(f.id("auction_id"))
	if id, err := uuid.Parse(f.id("settlement_id")); err == nil {
		party, err := queries.GetSettlementParty(ctx, store.GetSettlementPartyParams{UserID: recipient.ID, SettlementID: id})
		switch {
		case err == nil && party.Role != "":
			f.role = party.Role
			if auctionID == uuid.Nil {
				auctionID = party.AuctionID
			}
		case err != nil && !errors.Is(err, pgx.ErrNoRows):
			m.deps.Logger.Warn("notification worded without the sale", "type", string(notice.Type), "error", err.Error())
		}
	}
	if auctionID != uuid.Nil {
		ref, err := m.lots.Ref(ctx, m.deps.Pool, auctionID)
		switch {
		case err == nil:
			f.lot = lot{Number: ref.LotNumber, Title: clean(ref.Title, maxNameRunes), Path: lotview.CanonicalPath(ref.LotNumber, ref.Slug)}
		case !errors.Is(err, lotview.ErrNotFound):
			m.deps.Logger.Warn("notification worded without the lot", "type", string(notice.Type), "error", err.Error())
		}
	}
	return m.word(f, info, recipient.DisplayName)
}

// word lays out the wording of a notice whose lot and side of the sale have been
// looked up. What the producer said about the lot at the moment of the event
// comes before what was looked up.
func (m *Module) word(f facts, info typeInfo, recipientName string) message {
	if number := f.count("lot_number"); number > 0 && number < 1_000_000 {
		f.lot.Number = int(number)
	}
	if title := f.text("lot_title"); title != "" {
		f.lot.Title = truncate(title, maxNameRunes)
	}
	return m.style.compose(info.compose(f), f.notice.Link, recipientName, f.notice.Type.Mandatory())
}

// factsOf starts the facts of a notice with the keys its type's texts may read.
func (m *Module) factsOf(notice notify.Notice, info typeInfo) facts {
	f := facts{notice: notice, style: m.style, uses: make(map[string]bool, len(info.Uses))}
	for _, key := range info.Uses {
		f.uses[key] = true
	}
	return f
}

// deliver writes everything one notice produces, in one transaction: the email
// and the text message with their delivery jobs, the notification, and the
// announcement to open streams. The messages come first because the notification
// records what was made of them; when the notification turns out to exist already,
// their keys have made the same statements no-ops.
func (m *Module) deliver(ctx context.Context, tx pgx.Tx, notice notify.Notice, recipient store.GetRecipientRow, channels plan, msg message) error {
	queries := store.New(tx)
	noticeKey := "notify:" + recipient.ID.String() + ":" + notice.Key()
	if err := queries.LockNotice(ctx, noticeKey); err != nil {
		return fmt.Errorf("notifications: locking the notice: %w", err)
	}

	record := delivery{Email: &channelState{Status: channels.emailState}}
	if channels.email {
		if err := m.queueEmail(ctx, tx, notice, recipient, msg, noticeKey); err != nil {
			return err
		}
		record.Email.Status = channelQueued
	}
	if channels.sms {
		if err := m.queueSMS(ctx, tx, queries, notice, recipient, msg, noticeKey); err != nil {
			return err
		}
		record.SMS = &channelState{Status: channelQueued}
	}
	if !channels.inApp {
		return nil
	}

	data, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("notifications: encoding the delivery record: %w", err)
	}
	var link *string
	if msg.LinkPath != "" {
		link = &msg.LinkPath
	}
	row, err := queries.InsertNotification(ctx, store.InsertNotificationParams{
		UserID:    recipient.ID,
		Type:      string(notice.Type),
		Title:     msg.Title,
		Body:      msg.Body,
		LinkPath:  link,
		Data:      data,
		DedupeKey: notice.Key(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Dispatched before: the first run committed everything above with it.
		return nil
	}
	if err != nil {
		return fmt.Errorf("notifications: storing the notification: %w", err)
	}
	return m.announce(ctx, queries, recipient.ID, row)
}

// queueEmail stores the email in the outbox with the job that delivers it. The
// outbox records what the delivery came to; with no mail sender configured that is
// "failed", with the reason, and never "sent".
func (m *Module) queueEmail(ctx context.Context, tx pgx.Tx, notice notify.Notice, recipient store.GetRecipientRow, msg message, noticeKey string) error {
	id, err := m.deps.Mail.QueueEmail(ctx, tx, mail.Message{
		To:        recipient.Email,
		Subject:   msg.Subject,
		Text:      msg.Text,
		HTML:      msg.HTML,
		Template:  templatePrefix + string(notice.Type),
		UserID:    &recipient.ID,
		DedupeKey: noticeKey,
	})
	if err != nil {
		return fmt.Errorf("notifications: queueing the email: %w", err)
	}
	_, err = jobs.Enqueue(ctx, tx, mail.JobDeliverEmail, mail.DeliverEmailJob{MessageID: id},
		jobs.DedupeKey(emailJobKey(id)))
	if err != nil {
		return fmt.Errorf("notifications: queueing the email delivery: %w", err)
	}
	return nil
}

// emailJobKey is the dedupe key of the job that delivers one notification email.
// The delivery follow-up finds the job of a message by it.
func emailJobKey(messageID uuid.UUID) string {
	return mail.JobDeliverEmail + ":" + messageID.String()
}

// queueSMS stores the text message with its delivery job. The job's dedupe key
// derives from the notice and is what keeps a repeated dispatch from texting twice.
func (m *Module) queueSMS(ctx context.Context, tx pgx.Tx, queries *store.Queries, notice notify.Notice, recipient store.GetRecipientRow, msg message, noticeKey string) error {
	jobKey := mail.JobDeliverSMS + ":" + noticeKey
	sent, err := queries.SMSDispatched(ctx, &jobKey)
	if err != nil {
		return fmt.Errorf("notifications: checking the text message: %w", err)
	}
	if sent {
		return nil
	}
	id, err := m.deps.Mail.QueueSMS(ctx, tx, mail.SMS{
		To:       recipient.Phone,
		Body:     msg.SMS,
		Template: templatePrefix + string(notice.Type),
		UserID:   &recipient.ID,
	})
	if err != nil {
		return fmt.Errorf("notifications: queueing the text message: %w", err)
	}
	if _, err := jobs.Enqueue(ctx, tx, mail.JobDeliverSMS, mail.DeliverSMSJob{MessageID: id}, jobs.DedupeKey(jobKey)); err != nil {
		return fmt.Errorf("notifications: queueing the text message delivery: %w", err)
	}
	return nil
}

// announce tells the person's open streams about the new notification, in the
// transaction that created it.
func (m *Module) announce(ctx context.Context, queries *store.Queries, userID uuid.UUID, row store.InsertNotificationRow) error {
	created := notification{
		ID: row.ID, Type: row.Type, Title: row.Title, Body: row.Body,
		LinkPath: row.LinkPath, ReadAt: row.ReadAt, CreatedAt: row.CreatedAt,
	}
	unread, err := queries.CountUnreadNotifications(ctx, userID)
	if err != nil {
		return fmt.Errorf("notifications: counting unread notifications: %w", err)
	}
	data, err := encodeJSON(userStreamNotification{Notification: created, UnreadNotifications: unread})
	if err != nil {
		return fmt.Errorf("notifications: encoding the stream event: %w", err)
	}
	payload, err := encodeJSON(userEvent{UserID: userID, Event: eventNotification, Data: data})
	if err != nil {
		return fmt.Errorf("notifications: encoding the stream event: %w", err)
	}
	if len(payload) > maxEventPayload {
		// The stream is a hint, never the record: the notification is stored and
		// the next read of the list shows it.
		m.deps.Logger.Warn("notification not announced to streams: the event is too large for NOTIFY",
			"type", row.Type, "bytes", len(payload))
		return nil
	}
	err = queries.PublishUserEvent(ctx, store.PublishUserEventParams{Channel: userEventsChannel, Payload: string(payload)})
	if err != nil {
		return fmt.Errorf("notifications: announcing the notification: %w", err)
	}
	return nil
}

// encodeJSON is json.Marshal without the escaping of <, > and &, which would
// triple the size of a title that holds them and has no purpose outside HTML.
func encodeJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}
