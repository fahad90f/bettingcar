package mail

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/jobs/scratchdb"
)

func TestMain(m *testing.M) { scratchdb.Main(m) }

// scriptedSender stands in for a real provider: it records what it was asked to
// send and answers with the next scripted error (nil once the script runs out).
type scriptedSender struct {
	delay time.Duration

	mu     sync.Mutex
	script []error
	sent   []Message
}

func (s *scriptedSender) Name() string { return "scripted" }

func (s *scriptedSender) Send(_ context.Context, m Message) (string, error) {
	time.Sleep(s.delay)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, m)
	if len(s.script) > 0 {
		err := s.script[0]
		s.script = s.script[1:]
		if err != nil {
			return "", err
		}
	}
	return "provider-id-" + m.Subject, nil
}

func (s *scriptedSender) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sent)
}

type scriptedSMS struct {
	err   error
	calls atomic.Int32
}

func (s *scriptedSMS) Name() string { return "scripted" }

func (s *scriptedSMS) Send(context.Context, SMS) (string, error) {
	s.calls.Add(1)
	return "", s.err
}

func welcome(to string) Message {
	return Message{
		To: to, Subject: "Verify your email", Text: "Open the link to verify.", HTML: "<p>Open the link.</p>",
		Template: "verify_email",
	}
}

func queueEmail(t *testing.T, o *Outbox, db *scratchdb.DB, m Message) uuid.UUID {
	t.Helper()
	id, err := o.QueueEmail(context.Background(), db.Pool, m)
	if err != nil {
		t.Fatalf("QueueEmail: %v", err)
	}
	return id
}

func getEmail(t *testing.T, o *Outbox, db *scratchdb.DB, id uuid.UUID) EmailRecord {
	t.Helper()
	record, err := o.GetEmail(context.Background(), db.Pool, id)
	if err != nil {
		t.Fatalf("GetEmail: %v", err)
	}
	return record
}

func TestQueueEmailStoresAQueuedMessage(t *testing.T) {
	db := scratchdb.New(t)
	o := NewOutbox(Capture{}, SMSCapture{})
	user := db.User(t)
	m := welcome("Zoë Khan <Zoe@Demo.Alder.Example>")
	m.UserID = &user
	m.DedupeKey = "verify_email:token-1"

	id := queueEmail(t, o, db, m)
	got := getEmail(t, o, db, id)
	if got.ID != id || got.UserID == nil || *got.UserID != user {
		t.Fatalf("id/user: %+v", got)
	}
	// The address is stored bare; the display name is not part of the envelope.
	if got.To != "Zoe@Demo.Alder.Example" || got.Template != "verify_email" || got.Subject != m.Subject ||
		got.Text != m.Text || got.HTML != m.HTML || got.DedupeKey != m.DedupeKey {
		t.Fatalf("stored message: %+v", got)
	}
	if got.Status != StatusQueued || got.Attempts != 0 || got.Driver != "" || got.Error != "" || got.SentAt != nil {
		t.Fatalf("a queued message must show no delivery: %+v", got)
	}
	if time.Since(got.CreatedAt) > time.Minute {
		t.Fatalf("created_at = %s", got.CreatedAt)
	}
}

func TestQueueEmailDeduplicatesOnTheKey(t *testing.T) {
	db := scratchdb.New(t)
	o := NewOutbox(Capture{}, nil)
	first := welcome("a@demo.alder.example")
	first.DedupeKey = "verify_email:token-1"
	second := welcome("a@demo.alder.example")
	second.DedupeKey = "verify_email:token-1"
	second.Subject = "A different rendering of the same message"

	id := queueEmail(t, o, db, first)
	if again := queueEmail(t, o, db, second); again != id {
		t.Fatalf("the duplicate got id %s, want the original %s", again, id)
	}
	// Messages without a key are never merged.
	queueEmail(t, o, db, welcome("a@demo.alder.example"))
	queueEmail(t, o, db, welcome("a@demo.alder.example"))

	all, err := o.ListEmails(context.Background(), db.Pool, EmailFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("%d rows, want 3", len(all))
	}
	if got := getEmail(t, o, db, id); got.Subject != "Verify your email" {
		t.Fatalf("the duplicate overwrote the original: %q", got.Subject)
	}
}

func TestQueueEmailRejectsInvalidMessagesAndRollsBackWithTheCaller(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	o := NewOutbox(Capture{}, nil)
	for name, change := range map[string]func(m *Message){
		"bad recipient":   func(m *Message) { m.To = "not-an-address" },
		"two recipients":  func(m *Message) { m.To = "a@demo.alder.example, b@demo.alder.example" },
		"injected header": func(m *Message) { m.Subject = "Hi\r\nBcc: x@example.com" },
		"no subject":      func(m *Message) { m.Subject = " " },
		"no text":         func(m *Message) { m.Text = "" },
		"no template":     func(m *Message) { m.Template = "" },
	} {
		m := welcome("a@demo.alder.example")
		change(&m)
		if _, err := o.QueueEmail(ctx, db.Pool, m); !errors.Is(err, ErrInvalidMessage) {
			t.Errorf("%s: err = %v, want ErrInvalidMessage", name, err)
		}
	}

	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.QueueEmail(ctx, tx, welcome("a@demo.alder.example")); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if all, err := o.ListEmails(ctx, db.Pool, EmailFilter{}); err != nil || len(all) != 0 {
		t.Fatalf("%d rows stored (err %v), want none", len(all), err)
	}
}

func TestDeliverEmailWithTheCaptureDriverMarksItCaptured(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	o := NewOutbox(Capture{}, nil)
	id := queueEmail(t, o, db, welcome("a@demo.alder.example"))

	if err := o.DeliverEmail(ctx, db.Pool, id); err != nil {
		t.Fatalf("DeliverEmail: %v", err)
	}
	got := getEmail(t, o, db, id)
	if got.Status != StatusCaptured || got.Driver != "capture" || got.Attempts != 1 {
		t.Fatalf("after capture: %+v", got)
	}
	// Nothing was delivered, so nothing may claim otherwise.
	if got.SentAt != nil || got.ProviderMessageID != "" || got.Error != "" {
		t.Fatalf("a captured message looks delivered: %+v", got)
	}

	// A repeated job is a no-op.
	if err := o.DeliverEmail(ctx, db.Pool, id); err != nil {
		t.Fatalf("second DeliverEmail: %v", err)
	}
	if got := getEmail(t, o, db, id); got.Attempts != 1 {
		t.Fatalf("a captured message was processed again: attempts = %d", got.Attempts)
	}
}

func TestDeliverEmailRecordsWhatTheProviderSaid(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	provider := &scriptedSender{script: []error{errors.New("451 4.3.0 try again later"), nil}}
	o := NewOutbox(provider, nil)
	id := queueEmail(t, o, db, welcome("a@demo.alder.example"))

	err := o.DeliverEmail(ctx, db.Pool, id)
	if err == nil || !strings.Contains(err.Error(), "451 4.3.0 try again later") {
		t.Fatalf("first attempt: err = %v, want the provider's error", err)
	}
	failed := getEmail(t, o, db, id)
	if failed.Status != StatusFailed || failed.Attempts != 1 || failed.Error != "451 4.3.0 try again later" ||
		failed.Driver != "scripted" || failed.SentAt != nil {
		t.Fatalf("after a failed attempt: %+v", failed)
	}

	if err := o.DeliverEmail(ctx, db.Pool, id); err != nil {
		t.Fatalf("retry: %v", err)
	}
	sent := getEmail(t, o, db, id)
	if sent.Status != StatusSent || sent.Attempts != 2 || sent.Error != "" ||
		sent.ProviderMessageID != "provider-id-Verify your email" {
		t.Fatalf("after the retry: %+v", sent)
	}
	if sent.SentAt == nil || time.Since(*sent.SentAt) > time.Minute {
		t.Fatalf("sent_at = %v", sent.SentAt)
	}
	if provider.calls() != 2 || provider.sent[1].To != "a@demo.alder.example" || provider.sent[1].HTML != "<p>Open the link.</p>" {
		t.Fatalf("the provider was handed %+v", provider.sent)
	}

	if err := o.DeliverEmail(ctx, db.Pool, id); err != nil || provider.calls() != 2 {
		t.Fatalf("a sent message was sent again (err %v, calls %d)", err, provider.calls())
	}
}

func TestDeliverEmailNeverFabricatesSuccessWithoutAProvider(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	for name, o := range map[string]*Outbox{
		"none driver": NewOutbox(None{}, SMSNone{}),
		"nil driver":  NewOutbox(nil, nil),
	} {
		id := queueEmail(t, o, db, welcome("a@demo.alder.example"))
		err := o.DeliverEmail(ctx, db.Pool, id)
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s: err = %v, want ErrUnavailable", name, err)
		}
		got := getEmail(t, o, db, id)
		if got.Status != StatusFailed || got.SentAt != nil || got.ProviderMessageID != "" {
			t.Fatalf("%s: an undelivered message is recorded as %+v", name, got)
		}
		if got.Driver != "none" || got.Attempts != 1 || got.Error != "mail: no delivery provider is configured" {
			t.Fatalf("%s: the reason is not recorded: %+v", name, got)
		}
	}
}

func TestDeliverEmailSendsOnceUnderConcurrency(t *testing.T) {
	db := scratchdb.New(t)
	provider := &scriptedSender{delay: 50 * time.Millisecond}
	o := NewOutbox(provider, nil)
	id := queueEmail(t, o, db, welcome("a@demo.alder.example"))

	const workers = 6
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() { errs[i] = o.DeliverEmail(context.Background(), db.Pool, id) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
	if provider.calls() != 1 {
		t.Fatalf("the message was sent %d times", provider.calls())
	}
	if got := getEmail(t, o, db, id); got.Status != StatusSent || got.Attempts != 1 {
		t.Fatalf("after concurrent delivery: %+v", got)
	}
}

// If the caller's deadline passes while the provider is accepting the message,
// the acceptance must still be recorded, or a retry would send it twice.
func TestDeliverEmailRecordsASendThatOutlivedTheDeadline(t *testing.T) {
	db := scratchdb.New(t)
	provider := &scriptedSender{delay: 150 * time.Millisecond}
	o := NewOutbox(provider, nil)
	id := queueEmail(t, o, db, welcome("a@demo.alder.example"))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := o.DeliverEmail(ctx, db.Pool, id); err != nil {
		t.Fatalf("DeliverEmail: %v", err)
	}
	if got := getEmail(t, o, db, id); got.Status != StatusSent || got.Attempts != 1 {
		t.Fatalf("the accepted message was not recorded: %+v", got)
	}
}

func TestDeliverEmailSkipsSuppressedAndUnknownMessages(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	provider := &scriptedSender{}
	o := NewOutbox(provider, nil)
	id := queueEmail(t, o, db, welcome("a@demo.alder.example"))
	if _, err := db.Pool.Exec(ctx, `UPDATE email_messages SET status = 'suppressed' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}

	if err := o.DeliverEmail(ctx, db.Pool, id); err != nil {
		t.Fatalf("DeliverEmail of a suppressed message: %v", err)
	}
	if provider.calls() != 0 {
		t.Fatal("a suppressed message was sent")
	}
	if err := o.DeliverEmail(ctx, db.Pool, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id: err = %v, want ErrNotFound", err)
	}
	if _, err := o.GetEmail(ctx, db.Pool, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetEmail of an unknown id: err = %v, want ErrNotFound", err)
	}
}

func TestOutboxDeliversThroughARealSMTPSession(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	relay := startRelay(t, &fakeRelay{})
	o := NewOutbox(newSMTP(t, SMTPConfig{Addr: relay.Addr}), nil)
	id := queueEmail(t, o, db, welcome("Buyer <buyer@demo.alder.example>"))

	if err := o.DeliverEmail(ctx, db.Pool, id); err != nil {
		t.Fatalf("DeliverEmail: %v", err)
	}
	received := relay.messages()
	if len(received) != 1 || received[0].To != "buyer@demo.alder.example" {
		t.Fatalf("relay received %+v", received)
	}
	got := getEmail(t, o, db, id)
	if got.Status != StatusSent || got.Driver != "smtp" || got.SentAt == nil {
		t.Fatalf("outbox row: %+v", got)
	}
	if !strings.Contains(received[0].Data, "Message-ID: "+got.ProviderMessageID+"\r\n") {
		t.Fatalf("provider id %q is not the Message-ID that was sent", got.ProviderMessageID)
	}
}

func TestListEmailsFiltersAndPages(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	o := NewOutbox(Capture{}, nil)
	user := db.User(t)

	var ids []uuid.UUID
	for i, m := range []Message{
		{To: "a@demo.alder.example", Subject: "1", Text: "x", Template: "verify_email"},
		{To: "b@demo.alder.example", Subject: "2", Text: "x", Template: "verify_email", UserID: &user},
		{To: "a@demo.alder.example", Subject: "3", Text: "x", Template: "outbid", UserID: &user},
		{To: "c@demo.alder.example", Subject: "4", Text: "x", Template: "outbid"},
	} {
		id := queueEmail(t, o, db, m)
		ids = append(ids, id)
		// Spread the rows over time so that "newest first" has one answer.
		if _, err := db.Pool.Exec(ctx,
			`UPDATE email_messages SET created_at = now() - make_interval(mins => $2) WHERE id = $1`, id, 10-i); err != nil {
			t.Fatal(err)
		}
	}
	if err := o.DeliverEmail(ctx, db.Pool, ids[3]); err != nil {
		t.Fatal(err)
	}

	subjects := func(f EmailFilter) string {
		t.Helper()
		records, err := o.ListEmails(ctx, db.Pool, f)
		if err != nil {
			t.Fatalf("ListEmails: %v", err)
		}
		var out []string
		for _, r := range records {
			out = append(out, r.Subject)
		}
		return strings.Join(out, ",")
	}
	for name, c := range map[string]struct {
		filter EmailFilter
		want   string
	}{
		"everything, newest first": {EmailFilter{}, "4,3,2,1"},
		"by recipient":             {EmailFilter{To: "A@DEMO.alder.example"}, "3,1"}, // addresses compare without case
		"by user":                  {EmailFilter{UserID: &user}, "3,2"},
		"by status":                {EmailFilter{Status: StatusCaptured}, "4"},
		"by template":              {EmailFilter{Template: "verify_email"}, "2,1"},
		"combined":                 {EmailFilter{To: "a@demo.alder.example", Template: "outbid"}, "3"},
		"first page":               {EmailFilter{Limit: 3}, "4,3,2"},
		"second page":              {EmailFilter{Limit: 3, Offset: 3}, "1"},
		"nothing matches":          {EmailFilter{To: "nobody@demo.alder.example"}, ""},
	} {
		if got := subjects(c.filter); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestSMSOutbox(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	user := db.User(t)
	otp := SMS{To: "+923001234567", Body: "Your Alder code is 493817", Template: "phone_otp", UserID: &user}

	t.Run("capture", func(t *testing.T) {
		o := NewOutbox(nil, SMSCapture{})
		id, err := o.QueueSMS(ctx, db.Pool, otp)
		if err != nil {
			t.Fatal(err)
		}
		queued, err := o.GetSMS(ctx, db.Pool, id)
		if err != nil || queued.Status != StatusQueued || queued.To != otp.To || queued.Body != otp.Body ||
			queued.Template != "phone_otp" || queued.UserID == nil || *queued.UserID != user || queued.Driver != "" {
			t.Fatalf("queued SMS: %+v, %v", queued, err)
		}
		if err := o.DeliverSMS(ctx, db.Pool, id); err != nil {
			t.Fatalf("DeliverSMS: %v", err)
		}
		got, _ := o.GetSMS(ctx, db.Pool, id)
		if got.Status != StatusCaptured || got.Driver != "capture" || got.SentAt != nil || got.Error != "" {
			t.Fatalf("captured SMS: %+v", got)
		}
	})

	t.Run("no provider", func(t *testing.T) {
		o := NewOutbox(nil, nil)
		id, err := o.QueueSMS(ctx, db.Pool, otp)
		if err != nil {
			t.Fatal(err)
		}
		if err := o.DeliverSMS(ctx, db.Pool, id); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
		got, _ := o.GetSMS(ctx, db.Pool, id)
		if got.Status != StatusUnavailable || got.Driver != "none" || got.SentAt != nil ||
			got.Error != "mail: no delivery provider is configured" {
			t.Fatalf("SMS without a provider: %+v", got)
		}

		// Once a provider is configured the same message can still go out.
		provider := &scriptedSMS{}
		if err := NewOutbox(nil, provider).DeliverSMS(ctx, db.Pool, id); err != nil {
			t.Fatalf("DeliverSMS with a provider: %v", err)
		}
		got, _ = o.GetSMS(ctx, db.Pool, id)
		if got.Status != StatusSent || got.SentAt == nil || got.Error != "" || provider.calls.Load() != 1 {
			t.Fatalf("SMS after a provider appeared: %+v", got)
		}
		if err := NewOutbox(nil, provider).DeliverSMS(ctx, db.Pool, id); err != nil || provider.calls.Load() != 1 {
			t.Fatalf("a sent SMS was sent again (err %v)", err)
		}
	})

	t.Run("provider failure", func(t *testing.T) {
		o := NewOutbox(nil, &scriptedSMS{err: errors.New("gateway timeout")})
		id, err := o.QueueSMS(ctx, db.Pool, otp)
		if err != nil {
			t.Fatal(err)
		}
		if err := o.DeliverSMS(ctx, db.Pool, id); err == nil {
			t.Fatal("a failed send returned nil")
		}
		got, _ := o.GetSMS(ctx, db.Pool, id)
		if got.Status != StatusFailed || got.Error != "gateway timeout" || got.SentAt != nil {
			t.Fatalf("failed SMS: %+v", got)
		}
	})

	t.Run("validation and lookup", func(t *testing.T) {
		o := NewOutbox(nil, SMSCapture{})
		for name, m := range map[string]SMS{
			"local number": {To: "03001234567", Body: "x", Template: "t"},
			"no body":      {To: "+923001234567", Template: "t"},
			"no template":  {To: "+923001234567", Body: "x"},
		} {
			if _, err := o.QueueSMS(ctx, db.Pool, m); !errors.Is(err, ErrInvalidMessage) {
				t.Errorf("%s: err = %v, want ErrInvalidMessage", name, err)
			}
		}
		if err := o.DeliverSMS(ctx, db.Pool, uuid.New()); !errors.Is(err, ErrNotFound) {
			t.Errorf("DeliverSMS of an unknown id: %v", err)
		}
		if _, err := o.GetSMS(ctx, db.Pool, uuid.New()); !errors.Is(err, ErrNotFound) {
			t.Errorf("GetSMS of an unknown id: %v", err)
		}
	})

	o := NewOutbox(nil, nil)
	all, err := o.ListSMS(ctx, db.Pool, SMSFilter{})
	if err != nil || len(all) != 3 {
		t.Fatalf("ListSMS: %d rows, %v; want 3", len(all), err)
	}
	captured, err := o.ListSMS(ctx, db.Pool, SMSFilter{Status: StatusCaptured, To: "+923001234567", UserID: &user, Template: "phone_otp"})
	if err != nil || len(captured) != 1 {
		t.Fatalf("filtered ListSMS: %d rows, %v; want 1", len(captured), err)
	}
}

func TestDeliveryJobPayloadsAreStable(t *testing.T) {
	id := uuid.MustParse("7d9f2c1e-8a44-4f0b-9a57-6a1e2b3c4d5e")
	for name, payload := range map[string]any{
		"email": DeliverEmailJob{MessageID: id},
		"sms":   DeliverSMSJob{MessageID: id},
	} {
		raw, err := json.Marshal(payload)
		if err != nil || string(raw) != `{"message_id":"7d9f2c1e-8a44-4f0b-9a57-6a1e2b3c4d5e"}` {
			t.Errorf("%s payload = %s (%v)", name, raw, err)
		}
	}
	if JobDeliverEmail != "mail.deliver_email" || JobDeliverSMS != "mail.deliver_sms" {
		t.Error("job kinds are part of the stored data and must not change")
	}
}
