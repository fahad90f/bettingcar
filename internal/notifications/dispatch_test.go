package notifications_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/notifications"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// A notice becomes a notification in the app and an email in the outbox, to the
// person it is for.
func TestDispatchDeliversInAppAndByEmail(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, bystander := h.VerifiedUser(t), h.VerifiedUser(t)

	enqueue(t, h, outbidNotice(user.ID, "auction-1:19"))
	h.RunJobs(t)

	stored := notificationsOf(t, h, user.ID)
	if len(stored) != 1 {
		t.Fatalf("the user has %d notifications, want 1", len(stored))
	}
	n := stored[0]
	if n.Type != "outbid" || n.Title != "You've been outbid on Lot 024" ||
		!strings.Contains(n.Body, "at PKR 8,475,000") || !strings.Contains(n.Body, "Thu 24 Dec 2026, 18:00 PKT") {
		t.Errorf("stored notification: %+v", n)
	}
	if n.LinkPath == nil || *n.LinkPath != "/lots/024-2022-honda-civic-rs" {
		t.Errorf("link = %v, want the notice's link", n.LinkPath)
	}
	if n.ReadAt != nil || n.emailState() != "queued" {
		t.Errorf("read_at = %v, email state = %q", n.ReadAt, n.emailState())
	}

	emails := emailsOf(t, h, user.ID)
	if len(emails) != 1 {
		t.Fatalf("the outbox has %d emails for the user, want 1", len(emails))
	}
	email := emails[0]
	if email.To != user.Email {
		t.Errorf("the email goes to %q, want %q", email.To, user.Email)
	}
	if email.Template != "notification_outbid" || email.Subject != "[Demo] You've been outbid on Lot 024" {
		t.Errorf("template %q, subject %q", email.Template, email.Subject)
	}
	// The capture driver delivers nowhere, and the outbox says exactly that.
	if email.Status != mail.StatusCaptured || email.SentAt != nil {
		t.Errorf("status = %q, sent_at = %v; a captured email was not sent", email.Status, email.SentAt)
	}
	for _, want := range []string{"Hello " + user.DisplayName + ",", n.Body, "http://localhost:3000/lots/024-2022-honda-civic-rs",
		"This is a demo message.", "support@alder.example", "http://localhost:3000" + notifications.PreferencesPath} {
		if !strings.Contains(email.Text, want) {
			t.Errorf("the email lacks %q:\n%s", want, email.Text)
		}
	}
	if email.HTML == "" || strings.Contains(strings.ToLower(email.HTML), "<img") {
		t.Errorf("the html alternative is missing or carries an image:\n%s", email.HTML)
	}

	if got := len(notificationsOf(t, h, bystander.ID)) + len(emailsOf(t, h, bystander.ID)); got != 0 {
		t.Errorf("somebody else received %d notifications or emails", got)
	}
	// The inbox shows what was stored.
	inbox := h.SignIn(t, user).GET(t, "/v1/me/notifications").RequireStatus(t, http.StatusOK)
	if list := items(t, inbox); len(list) != 1 || list[0]["id"] != n.ID.String() || list[0]["title"] != n.Title {
		t.Errorf("inbox: %s", inbox.Body)
	}
}

// The job may run any number of times, one after another or at once: the person
// is told once.
func TestRetriedJobSendsOnce(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)
	notice := outbidNotice(user.ID, "auction-1:19")

	// Enqueueing the same occurrence again adds no job.
	enqueue(t, h, notice)
	enqueue(t, h, notice)
	if got := count(t, h, `SELECT count(*) FROM jobs WHERE kind = $1`, notify.JobKind); got != 1 {
		t.Fatalf("%d dispatch jobs for one occurrence, want 1", got)
	}
	h.RunJobs(t)

	// The worker lost the result twice and ran the job again each time.
	for range 2 {
		exec(t, h, `UPDATE jobs SET status = 'queued', run_at = now(), finished_at = NULL WHERE kind = $1`, notify.JobKind)
		h.RunJobs(t)
	}
	assertSentOnce := func(userID uuid.UUID) {
		t.Helper()
		if got := len(notificationsOf(t, h, userID)); got != 1 {
			t.Errorf("%d notifications, want 1", got)
		}
		emails := emailsOf(t, h, userID)
		if len(emails) != 1 {
			t.Fatalf("%d emails, want 1", len(emails))
		}
		if got := count(t, h, `SELECT count(*) FROM jobs WHERE kind = $1 AND payload ->> 'message_id' = $2`,
			mail.JobDeliverEmail, emails[0].ID.String()); got != 1 {
			t.Errorf("%d delivery jobs for the email, want 1", got)
		}
	}
	assertSentOnce(user.ID)
	if got := emailsOf(t, h, user.ID)[0]; got.Status != mail.StatusCaptured || got.Attempts != 1 {
		t.Errorf("the email was attempted %d times and is %q", got.Attempts, got.Status)
	}

	// Two workers hold the same job at the same moment.
	m := notifications.New(h.Deps)
	for _, inApp := range []bool{true, false} {
		racer := h.VerifiedUser(t)
		if !inApp {
			// Without the notification row to collide on, the email's key has to do.
			exec(t, h, `INSERT INTO notification_preferences (user_id, type, in_app, email) VALUES ($1, 'outbid', false, true)`, racer.ID)
		}
		notice := decoded(t, outbidNotice(racer.ID, "auction-2:7"))
		var running sync.WaitGroup
		failures := make(chan error, 8)
		for range 8 {
			running.Go(func() { failures <- m.Dispatch(context.Background(), notice) })
		}
		running.Wait()
		close(failures)
		for err := range failures {
			if err != nil {
				t.Errorf("concurrent dispatch: %v", err)
			}
		}
		if inApp {
			assertSentOnce(racer.ID)
			continue
		}
		if notes, emails := len(notificationsOf(t, h, racer.ID)), len(emailsOf(t, h, racer.ID)); notes != 0 || emails != 1 {
			t.Errorf("in-app off: %d notifications and %d emails, want 0 and 1", notes, emails)
		}
	}
}

// Each channel follows the person's own switch for the type.
func TestPreferencesAreRespectedPerChannel(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)
	client := h.SignIn(t, user)

	client.PUT(t, "/v1/me/notification-preferences", map[string]any{"preferences": []map[string]any{
		{"type": "outbid", "in_app": true, "email": false},
		{"type": "closing_soon", "in_app": false, "email": true},
		{"type": "auction_lost", "in_app": false, "email": false},
	}}).RequireStatus(t, http.StatusOK)

	auction := uuid.NewString()
	for _, kind := range []notify.Type{notify.Outbid, notify.ClosingSoon, notify.AuctionLost, notify.QuestionAnswered} {
		enqueue(t, h, notify.Notice{UserID: user.ID, Type: kind, DedupeKey: "k", Data: map[string]any{
			"auction_id": auction, "ends_at": sampleTime, "question_id": uuid.NewString(),
		}})
	}
	h.RunJobs(t)

	inApp := map[string]string{}
	for _, n := range notificationsOf(t, h, user.ID) {
		inApp[n.Type] = n.emailState()
	}
	byEmail := map[string]bool{}
	for _, email := range emailsOf(t, h, user.ID) {
		byEmail[strings.TrimPrefix(email.Template, "notification_")] = true
	}
	for kind, want := range map[string]struct{ inApp, email bool }{
		"outbid":            {true, false},
		"closing_soon":      {false, true},
		"auction_lost":      {false, false},
		"question_answered": {true, true}, // never changed: both channels
	} {
		_, stored := inApp[kind]
		if stored != want.inApp || byEmail[kind] != want.email {
			t.Errorf("%s: in app %v, by email %v; want %v and %v", kind, stored, byEmail[kind], want.inApp, want.email)
		}
	}
	// The notification records that no email was made for it.
	if inApp["outbid"] != "off" || inApp["question_answered"] != "queued" {
		t.Errorf("email states: %v", inApp)
	}
}

// A type that concerns money owed, security, payouts or a dispute is delivered on
// both channels whatever the preferences table holds.
func TestMandatoryTypesIgnorePreferences(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)

	for _, spec := range notify.Catalogue() {
		if !spec.Mandatory {
			continue
		}
		// The API refuses to store this; a row from anywhere else changes nothing.
		exec(t, h, `INSERT INTO notification_preferences (user_id, type, in_app, email) VALUES ($1, $2, false, false)`,
			user.ID, string(spec.Type))
		notice := sampleNotice(t, spec, false)
		notice.UserID = user.ID
		enqueue(t, h, notice)
	}
	h.RunJobs(t)

	stored, emails := notificationsOf(t, h, user.ID), emailsOf(t, h, user.ID)
	mandatory := 0
	for _, spec := range notify.Catalogue() {
		if spec.Mandatory {
			mandatory++
		}
	}
	if mandatory == 0 || len(stored) != mandatory || len(emails) != mandatory {
		t.Errorf("%d mandatory types produced %d notifications and %d emails", mandatory, len(stored), len(emails))
	}
	for _, email := range emails {
		if !strings.Contains(email.Text, "so it is always sent") {
			t.Errorf("%s: the email does not say that it cannot be switched off", email.Template)
		}
	}
}

// A saved search has switches of its own: a match is delivered on a channel only
// when both the search and the type allow it.
func TestSavedSearchAddsItsOwnSwitches(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, other := h.VerifiedUser(t), h.VerifiedUser(t)

	search := func(owner testkit.User, inApp, email bool) uuid.UUID {
		t.Helper()
		id := uuid.New()
		exec(t, h, `INSERT INTO saved_searches (id, user_id, name, params, notify_in_app, notify_email)
			VALUES ($1, $2, 'Civic under nine million', '{}', $3, $4)`, id, owner.ID, inApp, email)
		return id
	}
	match := func(searchID uuid.UUID, key string) {
		t.Helper()
		enqueue(t, h, notify.Notice{UserID: user.ID, Type: notify.SavedSearchMatch, DedupeKey: key,
			Data: map[string]any{"saved_search_id": searchID.String(), "search_name": "Civic under nine million", "match_count": 2}})
	}
	delivered := func() (int, int) {
		t.Helper()
		h.RunJobs(t)
		return len(notificationsOf(t, h, user.ID)), len(emailsOf(t, h, user.ID))
	}

	match(search(user, true, false), "in-app only")
	if n, e := delivered(); n != 1 || e != 0 {
		t.Fatalf("search with email off: %d notifications, %d emails", n, e)
	}
	match(search(user, false, true), "email only")
	if n, e := delivered(); n != 1 || e != 1 {
		t.Fatalf("search with in-app off: %d notifications, %d emails in total", n, e)
	}
	// Somebody else's search, and one that was deleted, allow nothing.
	match(search(other, true, true), "not mine")
	match(uuid.New(), "gone")
	if n, e := delivered(); n != 1 || e != 1 {
		t.Fatalf("a search that is not the recipient's delivered something: %d notifications, %d emails in total", n, e)
	}
	// The type's switch still counts.
	h.SignIn(t, user).PUT(t, "/v1/me/notification-preferences", map[string]any{"preferences": []map[string]any{
		{"type": "saved_search_match", "in_app": true, "email": false},
	}}).RequireStatus(t, http.StatusOK)
	match(search(user, true, true), "type email off")
	if n, e := delivered(); n != 2 || e != 1 {
		t.Fatalf("type with email off: %d notifications, %d emails in total", n, e)
	}
}

// An address nobody confirmed gets no email, and an account that is closed or
// gone gets nothing at all.
func TestWhoIsNotWrittenTo(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)

	unverified := h.User(t)
	enqueue(t, h, outbidNotice(unverified.ID, "k"))
	closed := h.VerifiedUser(t)
	exec(t, h, `UPDATE users SET status = 'closed' WHERE id = $1`, closed.ID)
	enqueue(t, h, outbidNotice(closed.ID, "k"))
	suspended := h.VerifiedUser(t)
	exec(t, h, `UPDATE users SET status = 'suspended' WHERE id = $1`, suspended.ID)
	enqueue(t, h, outbidNotice(suspended.ID, "k"))
	enqueue(t, h, outbidNotice(uuid.New(), "k")) // no such account
	h.RunJobs(t)

	if stored := notificationsOf(t, h, unverified.ID); len(stored) != 1 || stored[0].emailState() != "unverified_address" {
		t.Errorf("unverified address: %+v", stored)
	}
	if got := len(emailsOf(t, h, unverified.ID)); got != 0 {
		t.Errorf("%d emails went to an address nobody confirmed", got)
	}
	if got := len(notificationsOf(t, h, closed.ID)) + len(emailsOf(t, h, closed.ID)); got != 0 {
		t.Errorf("a closed account received %d notifications or emails", got)
	}
	// A suspended account still has its obligations and is still told.
	if n, e := len(notificationsOf(t, h, suspended.ID)), len(emailsOf(t, h, suspended.ID)); n != 1 || e != 1 {
		t.Errorf("a suspended account received %d notifications and %d emails, want 1 and 1", n, e)
	}
	if got := count(t, h, `SELECT count(*) FROM email_messages`); got != 1 {
		t.Errorf("the outbox holds %d emails, want the suspended account's 1", got)
	}
	if got := count(t, h, `SELECT count(*) FROM jobs WHERE kind = $1 AND status <> 'done'`, notify.JobKind); got != 0 {
		t.Errorf("%d dispatch jobs did not finish", got)
	}
}

// Without a mail sender the notification is still stored in the app, and its
// email is recorded as not delivered. Nothing says "sent".
func TestWithoutAMailSenderNothingIsReportedSent(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithConfig(func(cfg *config.Config) { cfg.MailDriver = config.MailNone }))
	user := h.VerifiedUser(t)

	enqueue(t, h, outbidNotice(user.ID, "k"))
	h.RunJobs(t)

	if stored := notificationsOf(t, h, user.ID); len(stored) != 1 || stored[0].Title != "You've been outbid on Lot 024" {
		t.Fatalf("the notification was not stored in the app: %+v", stored)
	}
	emails := emailsOf(t, h, user.ID)
	if len(emails) != 1 {
		t.Fatalf("%d outbox rows, want the one that records the email", len(emails))
	}
	email := emails[0]
	if email.Status != mail.StatusFailed || email.SentAt != nil || email.ProviderMessageID != "" {
		t.Errorf("status = %q, sent_at = %v, provider id = %q: the email was not delivered and must not look as if it were",
			email.Status, email.SentAt, email.ProviderMessageID)
	}
	if email.Driver != mail.DriverNone || !strings.Contains(email.Error, "no delivery provider") || email.Attempts != 1 {
		t.Errorf("driver = %q, error = %q, attempts = %d", email.Driver, email.Error, email.Attempts)
	}
	if got := count(t, h, `SELECT count(*) FROM email_messages WHERE status IN ('sent', 'captured')`); got != 0 {
		t.Errorf("%d emails are recorded as sent or captured without a sender", got)
	}
	// The inbox works as ever.
	inbox := h.SignIn(t, user).GET(t, "/v1/me/notifications").RequireStatus(t, http.StatusOK)
	if len(items(t, inbox)) != 1 {
		t.Errorf("inbox: %s", inbox.Body)
	}
}

// Every type, with every field its producer may send: the email reaches its own
// recipient and nobody else, and neither it nor the notification repeats what a
// notification must never carry.
func TestNothingConfidentialLeavesInANotification(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, other := h.VerifiedUser(t), h.VerifiedSeller(t)

	searchID := uuid.New()
	exec(t, h, `INSERT INTO saved_searches (id, user_id, name, params, notify_in_app, notify_email)
		VALUES ($1, $2, 'Civic under nine million', '{}', true, true)`, searchID, user.ID)

	catalogue := notify.Catalogue()
	for _, spec := range catalogue {
		notice := sampleNotice(t, spec, true)
		notice.UserID = user.ID
		if spec.Type == notify.SavedSearchMatch {
			notice.Data["saved_search_id"] = searchID.String()
		}
		enqueue(t, h, notice)
	}
	h.RunJobs(t)

	stored, emails := notificationsOf(t, h, user.ID), emailsOf(t, h, user.ID)
	if len(stored) != len(catalogue) || len(emails) != len(catalogue) {
		t.Fatalf("%d types produced %d notifications and %d emails", len(catalogue), len(stored), len(emails))
	}
	forbidden := map[string]string{
		"another person's email address": other.Email,
		"another person's phone number":  other.Phone,
		"the recipient's phone number":   user.Phone,
	}
	for key, value := range neverShown {
		forbidden["the notice's "+key] = value
	}
	check := func(where, text string) {
		t.Helper()
		for what, value := range forbidden {
			if value != "" && strings.Contains(text, value) {
				t.Errorf("%s contains %s (%q)", where, what, value)
			}
		}
		// The recipient's own name and address are random here and may look like a
		// number; they are theirs to read.
		prose := strings.NewReplacer(user.Email, "", user.DisplayName, "").Replace(urlInText.ReplaceAllString(text, ""))
		if found := uuidPattern.FindString(prose); found != "" {
			t.Errorf("%s shows an identifier: %s", where, found)
		}
		if found := rawNumberPattern.FindString(prose); found != "" {
			t.Errorf("%s shows an unformatted number: %s", where, found)
		}
	}
	for _, email := range emails {
		if email.To != user.Email {
			t.Errorf("%s went to %q, want %q", email.Template, email.To, user.Email)
		}
		if email.Status != mail.StatusCaptured {
			t.Errorf("%s is %q", email.Template, email.Status)
		}
		check(email.Template+" subject", email.Subject)
		check(email.Template+" text", email.Text)
		check(email.Template+" html", email.HTML)
	}
	for _, n := range stored {
		check(n.Type+" title", n.Title)
		check(n.Type+" body", n.Body)
		if n.LinkPath == nil || !strings.HasPrefix(*n.LinkPath, "/") {
			t.Errorf("%s has no link", n.Type)
		}
	}
	// Text messages belong to no type of the catalogue.
	if got := count(t, h, `SELECT count(*) FROM sms_messages`); got != 0 {
		t.Errorf("%d text messages were made; no notification type asks for one", got)
	}
	if got := count(t, h, `SELECT count(*) FROM email_messages WHERE user_id IS DISTINCT FROM $1`, user.ID); got != 0 {
		t.Errorf("%d emails were made for somebody else", got)
	}
}

// The text message path, which no type takes yet: a type that is switched on
// texts the verified number once, and only that type does.
func TestTextMessagesOnlyForTypesThatAskForThem(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, unverified := h.VerifiedUser(t), h.User(t)
	m := notifications.NewWithSMS(h.Deps, notify.PaymentOverdue)
	ctx := context.Background()

	overdue := func(userID uuid.UUID) notify.Notice {
		return decoded(t, notify.Notice{UserID: userID, Type: notify.PaymentOverdue, DedupeKey: "k", Data: map[string]any{
			"settlement_id": uuid.NewString(), "payment_due_at": sampleTime, "lot_title": sampleLotTitle,
		}})
	}
	for range 3 {
		if err := m.Dispatch(ctx, overdue(user.ID)); err != nil {
			t.Fatalf("dispatch: %v", err)
		}
	}
	if err := m.Dispatch(ctx, overdue(unverified.ID)); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if err := m.Dispatch(ctx, decoded(t, outbidNotice(user.ID, "k"))); err != nil {
		t.Fatalf("dispatch: %v", err)
	}

	texts, err := h.Deps.Mail.ListSMS(ctx, h.Pool, mail.SMSFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(texts) != 1 {
		t.Fatalf("%d text messages, want one: to the verified number, for the one type, once", len(texts))
	}
	text := texts[0]
	if text.To != user.Phone || text.Template != "notification_payment_overdue" {
		t.Errorf("to %q, template %q", text.To, text.Template)
	}
	if want := "Alder: Payment for the 2022 Honda Civic RS is overdue. http://localhost:3000/account/wins/"; !strings.HasPrefix(text.Body, want) ||
		!strings.HasSuffix(text.Body, "Demo message.") {
		t.Errorf("body = %q", text.Body)
	}
	h.RunJobs(t)
	delivered, err := h.Deps.Mail.GetSMS(ctx, h.Pool, text.ID)
	if err != nil {
		t.Fatal(err)
	}
	if delivered.Status != mail.StatusCaptured {
		t.Errorf("status = %q, want captured", delivered.Status)
	}
}

// A payload that is not a valid notice is put aside at once: it would fail the
// same way on every retry.
func TestInvalidNoticeIsNotRetried(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)

	for _, payload := range []string{
		`{"user_id":"` + user.ID.String() + `","type":"free_car","dedupe_key":"k"}`,
		`{"user_id":"` + user.ID.String() + `","type":"outbid","dedupe_key":"k","data":{}}`,
		`{"user_id":"` + user.ID.String() + `","type":"outbid","dedupe_key":"k","link":"https://elsewhere.example/","data":{"auction_id":"` + uuid.NewString() + `"}}`,
		`{"user_id":"` + user.ID.String() + `","type":"outbid","dedupe_key":"k","data":{"auction_id":"` + uuid.NewString() + `","reserve_minor":900000000}}`,
		`"not a notice at all"`,
	} {
		exec(t, h, `INSERT INTO jobs (kind, payload) VALUES ($1, $2::jsonb)`, notify.JobKind, payload)
	}
	h.RunJobs(t)

	if got := count(t, h, `SELECT count(*) FROM jobs WHERE kind = $1 AND status = 'dead' AND attempts = 1`, notify.JobKind); got != 5 {
		t.Errorf("%d of 5 invalid notices were put aside after one attempt", got)
	}
	if got := len(notificationsOf(t, h, user.ID)) + len(emailsOf(t, h, user.ID)); got != 0 {
		t.Errorf("an invalid notice produced %d notifications or emails", got)
	}
}

// A notice that names only its auction is worded with the lot's public number and
// name, and leads to the lot's page. An auction that is not public is not named.
func TestLotIsNamedFromThePublicProjection(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, seller := h.VerifiedUser(t), h.VerifiedSeller(t)
	published := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{})
	draft := h.DraftAuction(t, h.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{})

	for _, auctionID := range []uuid.UUID{published.ID, draft.ID} {
		enqueue(t, h, notify.Notice{UserID: user.ID, Type: notify.Outbid, DedupeKey: auctionID.String(),
			Data: map[string]any{"auction_id": auctionID.String()}})
	}
	h.RunJobs(t)

	byKey := map[string]storedNotification{}
	for _, n := range notificationsOf(t, h, user.ID) {
		byKey[*n.LinkPath] = n
	}
	ref, err := lotview.New(h.Deps).Ref(context.Background(), h.Pool, published.ID)
	if err != nil {
		t.Fatal(err)
	}
	lotPage := lotview.CanonicalPath(ref.LotNumber, ref.Slug)
	named, ok := byKey[lotPage]
	if !ok {
		t.Fatalf("no notification leads to %s: %+v", lotPage, byKey)
	}
	label := fmt.Sprintf("Lot %03d", published.LotNumber)
	if named.Title != "You've been outbid on "+label || !strings.Contains(named.Body, label+" (2022 Honda Civic RS)") {
		t.Errorf("published lot: %q / %q", named.Title, named.Body)
	}
	unnamed, ok := byKey["/account/bids"]
	if !ok || unnamed.Title != "You've been outbid on a lot" {
		t.Errorf("draft auction: %+v", byKey)
	}
}

// sale is a sold lot with its settlement.
type sale struct {
	Seller, Buyer testkit.User
	Auction       testkit.Auction
	SettlementID  uuid.UUID
}

// soldLot takes a lot through bidding and closing with the fixtures and opens its
// settlement the way the schema demands.
func soldLot(t *testing.T, h *testkit.Harness) sale {
	t.Helper()
	s := sale{Seller: h.VerifiedSeller(t), Buyer: h.ApprovedBidder(t)}
	s.Auction = h.PublishedAuction(t, h.Listing(t, s.Seller, testkit.ListingOptions{}),
		testkit.AuctionOptions{StartsIn: -2 * time.Hour, EndsIn: -time.Minute})
	h.AcceptTerms(t, s.Buyer, s.Auction)
	h.PlaceBidSQLAt(t, s.Auction, s.Buyer, s.Auction.OpeningMinor, time.Now().Add(-time.Hour))
	if outcome := h.CloseAuctionSQL(t, s.Auction); outcome.Result != "sold" {
		t.Fatalf("the fixture lot closed as %q", outcome.Result)
	}
	err := h.Pool.QueryRow(context.Background(), `
		INSERT INTO settlements (auction_id, listing_id, buyer_user_id, seller_user_id, winning_bid_id, fee_schedule_id,
		                         currency, hammer_minor, buyer_fee_minor, buyer_total_minor,
		                         seller_commission_minor, seller_net_minor, payment_due_at)
		SELECT a.id, a.listing_id, o.winner_user_id, a.seller_user_id, o.winning_bid_id, a.fee_schedule_id,
		       a.currency, o.final_amount_minor, 0, o.final_amount_minor, 0, o.final_amount_minor, now() + interval '72 hours'
		FROM auctions a JOIN auction_outcomes o ON o.auction_id = a.id
		WHERE a.id = $1
		RETURNING id`, s.Auction.ID).Scan(&s.SettlementID)
	if err != nil {
		t.Fatalf("opening the settlement: %v", err)
	}
	return s
}

// A notice about a sale finds out which side its recipient is on, names the lot
// the sale came from, and tells a stranger nothing about either.
func TestBothSidesOfASaleAreAddressedAsWhoTheyAre(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	s := soldLot(t, h)
	stranger := h.VerifiedUser(t)

	for _, recipient := range []testkit.User{s.Buyer, s.Seller, stranger} {
		enqueue(t, h, notify.Notice{UserID: recipient.ID, Type: notify.PaymentReceived, DedupeKey: s.SettlementID.String(),
			Data: map[string]any{"settlement_id": s.SettlementID.String(), "amount_minor": s.Auction.OpeningMinor}})
	}
	h.RunJobs(t)
	one := func(user testkit.User) storedNotification {
		t.Helper()
		stored := notificationsOf(t, h, user.ID)
		if len(stored) != 1 {
			t.Fatalf("%d notifications, want 1", len(stored))
		}
		return stored[0]
	}

	buyer := one(s.Buyer)
	if !strings.HasPrefix(buyer.Body, "We received your payment of PKR ") || !strings.Contains(buyer.Body, "for the 2022 Honda Civic RS") ||
		*buyer.LinkPath != "/account/wins/"+s.SettlementID.String() {
		t.Errorf("buyer: %q -> %s", buyer.Body, *buyer.LinkPath)
	}
	seller := one(s.Seller)
	if !strings.HasPrefix(seller.Body, "The buyer's payment for your 2022 Honda Civic RS was confirmed") ||
		*seller.LinkPath != "/selling/sales/"+s.SettlementID.String() {
		t.Errorf("seller: %q -> %s", seller.Body, *seller.LinkPath)
	}
	outsider := one(stranger)
	if strings.Contains(outsider.Title+outsider.Body, "Civic") || strings.Contains(outsider.Title+outsider.Body, "Lot ") ||
		*outsider.LinkPath != "/account" {
		t.Errorf("somebody who is no party to the sale reads %q / %q -> %s", outsider.Title, outsider.Body, *outsider.LinkPath)
	}
}
