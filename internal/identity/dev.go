package identity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// The handlers in this file exist only in a demo deployment: Register adds their
// routes when config.DemoEnabled() is true and not otherwise, and a staging or
// production process cannot start with demo mode on at all.

var errNotDemoAccount = apperr.Unprocessable("not_a_demo_account",
	"Only the seeded demo accounts can be entered this way.")

// mailboxSummary is the contract's DevMailboxMessageSummary.
type mailboxSummary struct {
	ID        uuid.UUID `json:"id"`
	Channel   string    `json:"channel"`
	To        string    `json:"to"`
	Template  string    `json:"template"`
	Subject   *string   `json:"subject"`
	Preview   string    `json:"preview"`
	Links     []string  `json:"links"`
	Codes     []string  `json:"codes"`
	CreatedAt time.Time `json:"created_at"`
}

// mailboxMessage is the contract's DevMailboxMessage.
type mailboxMessage struct {
	mailboxSummary
	BodyText string  `json:"body_text"`
	BodyHTML *string `json:"body_html"`
}

var (
	linkPattern = regexp.MustCompile(`https?://[^\s<>"']+`)
	codePattern = regexp.MustCompile(`(^|[^0-9A-Za-z.,:/#-])([0-9]{4,8})($|[^0-9A-Za-z/#-])`)
)

// summarize builds the summary of a captured message: the start of its text, the
// links in it and, for a message that speaks of a code, the codes.
func summarize(id uuid.UUID, channel, to, template, subject, text string, createdAt time.Time) mailboxSummary {
	summary := mailboxSummary{
		ID: id, Channel: channel, To: to, Template: template, CreatedAt: createdAt,
		Preview: preview(text), Links: []string{}, Codes: []string{},
	}
	if channel == "email" {
		summary.Subject = &subject
	}
	for _, link := range linkPattern.FindAllString(text, -1) {
		summary.Links = append(summary.Links, strings.TrimRight(link, ".,;:!?)"))
	}
	// A number is a one-time code only in a message about a code; elsewhere it is
	// a year or an amount.
	if strings.Contains(strings.ToLower(text), "code") {
		for _, match := range codePattern.FindAllStringSubmatch(text, -1) {
			summary.Codes = append(summary.Codes, match[2])
		}
	}
	return summary
}

// preview returns at most 200 characters of the text on one line.
func preview(text string) string {
	line := strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(line) <= 200 {
		return line
	}
	return string([]rune(line)[:199]) + "…"
}

// captured reports which channels have the capture driver: a message still
// queued for one of them belongs in the mailbox, because that is where it will
// end up.
func (m *Module) captured() (email, sms bool) {
	return m.deps.Email.Name() == mail.DriverCapture, m.deps.SMS.Name() == mail.DriverCapture
}

// listDevMailbox lists the email and text messages that were captured instead of
// sent, newest first.
func (m *Module) listDevMailbox(w http.ResponseWriter, r *http.Request) error {
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	var invalid problems
	channel := httpx.QueryString(r, "channel")
	if channel != "" && channel != "email" && channel != "sms" {
		invalid.add("channel", "invalid", "Must be email or sms.")
	}
	to := httpx.QueryString(r, "to")
	if to != "" && (len(to) < 3 || len(to) > 254) {
		invalid.add("to", "invalid", "Must be an email address or a phone number.")
	}
	if err := invalid.err(); err != nil {
		return err
	}
	emailCaptured, smsCaptured := m.captured()
	params := store.ListMailboxParams{
		EmailCaptured: emailCaptured, SMSCaptured: smsCaptured, Channel: channel, Recipient: to,
		PageLimit: page.Limit(), PageOffset: page.Offset(),
	}
	rows, err := m.q.ListMailbox(r.Context(), params)
	if err != nil {
		return fmt.Errorf("identity: listing captured messages: %w", err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].Total
	} else if page.Number > 1 {
		params.PageLimit, params.PageOffset = 1, 0
		if first, err := m.q.ListMailbox(r.Context(), params); err != nil {
			return fmt.Errorf("identity: counting captured messages: %w", err)
		} else if len(first) > 0 {
			total = first[0].Total
		}
	}
	items := make([]mailboxSummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, summarize(row.ID, row.Channel, row.Recipient, row.Template, row.Subject, row.BodyText, row.CreatedAt))
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// getDevMailboxMessage returns one captured message with its full text.
func (m *Module) getDevMailboxMessage(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	emailCaptured, smsCaptured := m.captured()
	email, err := m.q.GetMailboxEmail(ctx, store.GetMailboxEmailParams{ID: id, EmailCaptured: emailCaptured})
	if err == nil {
		return httpx.JSON(w, http.StatusOK, mailboxMessage{
			mailboxSummary: summarize(email.ID, "email", email.Recipient, email.Template, email.Subject, email.BodyText, email.CreatedAt),
			BodyText:       email.BodyText, BodyHTML: email.BodyHTML,
		})
	}
	if !isNotFound(err) {
		return fmt.Errorf("identity: reading a captured email: %w", err)
	}
	sms, err := m.q.GetMailboxSMS(ctx, store.GetMailboxSMSParams{ID: id, SMSCaptured: smsCaptured})
	if isNotFound(err) {
		return apperr.NotFound("message")
	}
	if err != nil {
		return fmt.Errorf("identity: reading a captured text message: %w", err)
	}
	return httpx.JSON(w, http.StatusOK, mailboxMessage{
		mailboxSummary: summarize(sms.ID, "sms", sms.Recipient, sms.Template, "", sms.Body, sms.CreatedAt),
		BodyText:       sms.Body,
	})
}

// HashDemoPassword returns what users.password_hash holds for a password that the
// demo seed gives its accounts. The password passes the rules of any new password
// and is hashed as one, so signing in with it takes the ordinary path. It refuses
// to run outside demo mode.
func (m *Module) HashDemoPassword(ctx context.Context, password string) (string, error) {
	if !m.deps.Config.DemoEnabled() {
		return "", errors.New("identity: demo passwords exist only in demo mode (APP_ENV local or test with DEMO_MODE=true)")
	}
	if m.initErr != nil {
		return "", fmt.Errorf("identity: %w", m.initErr)
	}
	if problem, ok := checkNewPassword("password", password); !ok {
		return "", fmt.Errorf("identity: the demo password is not acceptable: %s", problem.Message)
	}
	hash, err := m.hasher.Hash(ctx, password)
	if err != nil {
		return "", fmt.Errorf("identity: hashing the demo password: %w", err)
	}
	return hash, nil
}

// demoAccount is the contract's DevDemoAccount.
type demoAccount struct {
	Email        string   `json:"email"`
	DisplayName  string   `json:"display_name"`
	City         *string  `json:"city"`
	Summary      string   `json:"summary"`
	BidderStatus *string  `json:"bidder_status"`
	SellerStatus *string  `json:"seller_status"`
	SellerType   *string  `json:"seller_type"`
	StaffRoles   []string `json:"staff_roles"`
}

// What each staff role is for, in the words of the demo accounts page.
var roleSummaries = map[string]string{
	authz.RoleSupport:        "Support. Reads records, moderates questions and handles reports and support requests.",
	authz.RoleReviewer:       "Reviewer. Reviews sellers, bidders, listings and media, and may open private documents.",
	authz.RoleAuctionManager: "Auction manager. Drafts, publishes and cancels auctions.",
	authz.RoleFinance:        "Finance. Works settlements, payouts and refunds.",
	authz.RoleCompliance:     "Compliance. Reviews suspicious bidding, handles disputes, suspends accounts and gives second approvals.",
	authz.RoleAdmin:          "Admin. Holds every permission, including staff roles and the audit log.",
}

// describeDemoAccount says what a demo account is set up to show, from the state
// the seed left it in.
func describeDemoAccount(row store.ListDemoAccountsRow) string {
	if len(row.StaffRoles) > 0 {
		parts := make([]string, 0, len(row.StaffRoles))
		for _, role := range row.StaffRoles {
			parts = append(parts, roleSummaries[role])
		}
		return strings.Join(parts, " ")
	}
	var parts []string
	if row.SellerStatus != nil {
		kind := "individual seller"
		if deref(row.SellerType) == "dealer" {
			kind = "dealer"
		}
		switch *row.SellerStatus {
		case "verified":
			parts = append(parts, "Verified "+kind+".")
		case "pending":
			parts = append(parts, "A new "+kind+" whose profile is waiting for review.")
		default:
			parts = append(parts, "A "+kind+" whose profile is "+*row.SellerStatus+".")
		}
	}
	switch deref(row.BidderStatus) {
	case bidderApproved:
		parts = append(parts, "Approved bidder.")
	case bidderPending:
		parts = append(parts, "Bidder approval is pending, so this account cannot bid yet.")
	case bidderRejected:
		parts = append(parts, "Bidder application was rejected and can be corrected.")
	case bidderSuspended:
		parts = append(parts, "Bidder approval is suspended.")
	case bidderDraft:
		parts = append(parts, "Has started, but not submitted, an application to bid.")
	default:
		if row.SellerStatus == nil {
			parts = append(parts, "A new account that has not applied to bid.")
		}
	}
	if row.ActsFor != "" {
		parts = append(parts, "Acts for "+row.ActsFor+", so it can never bid on that seller's lots.")
	}
	return strings.Join(parts, " ")
}

// listDevDemoAccounts lists the seeded demo accounts by what they are for.
func (m *Module) listDevDemoAccounts(w http.ResponseWriter, r *http.Request) error {
	rows, err := m.q.ListDemoAccounts(r.Context())
	if err != nil {
		return fmt.Errorf("identity: listing demo accounts: %w", err)
	}
	out := struct {
		Buyers  []demoAccount `json:"buyers"`
		Sellers []demoAccount `json:"sellers"`
		Staff   []demoAccount `json:"staff"`
	}{[]demoAccount{}, []demoAccount{}, []demoAccount{}}
	for _, row := range rows {
		account := demoAccount{
			Email: row.Email, DisplayName: row.DisplayName, City: row.City, Summary: describeDemoAccount(row),
			BidderStatus: row.BidderStatus, SellerStatus: row.SellerStatus, SellerType: row.SellerType, StaffRoles: row.StaffRoles,
		}
		switch {
		case len(row.StaffRoles) > 0:
			out.Staff = append(out.Staff, account)
		case row.SellerStatus != nil:
			out.Sellers = append(out.Sellers, account)
		default:
			out.Buyers = append(out.Buyers, account)
		}
	}
	return httpx.JSON(w, http.StatusOK, out)
}

type demoLoginInput struct {
	Email string `json:"email"`
}

// signInAsDemoAccount starts a session for a seeded demo account without its
// password. The session is recorded as a demo sign-in, which authn refuses to
// create or to honour outside demo mode; for a staff account the second factor is
// recorded as satisfied by the demo method, so the staff console works locally.
func (m *Module) signInAsDemoAccount(w http.ResponseWriter, r *http.Request) error {
	var in demoLoginInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	email, ok := normalizeEmail(in.Email)
	if !ok {
		return apperr.Validation(apperr.Field("email", "invalid", "Enter the address of a demo account."))
	}
	ctx := r.Context()
	// Found only when the account is flagged as demo: any other address, with or
	// without an account, is refused in the same way.
	account, err := m.q.GetDemoAccount(ctx, email)
	if isNotFound(err) {
		return errNotDemoAccount
	}
	if err != nil {
		return fmt.Errorf("identity: reading a demo account: %w", err)
	}
	mfaMethod := ""
	if len(account.StaffRoles) > 0 {
		mfaMethod = authn.MFADemo
	}

	var issued issuedSession
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		if err := q.NoteSuccessfulLogin(ctx, account.ID); err != nil {
			return fmt.Errorf("identity: recording a demo sign-in: %w", err)
		}
		if err := recordEvent(ctx, q, "demo_login", &account.ID, "", metaOf(r), nil); err != nil {
			return err
		}
		kind := audit.ActorUser
		if len(account.StaffRoles) > 0 {
			kind = audit.ActorStaff
		}
		err := audit.Record(ctx, tx, audit.Entry{
			ActorUserID: &account.ID, ActorKind: kind, ActorRoles: account.StaffRoles,
			Action: "session.demo_started", TargetType: audit.TargetUser, TargetID: account.ID.String(),
			Reason:    "Demo sign-in on a local demonstration deployment.",
			Metadata:  map[string]any{"auth_method": authn.MethodDemo},
			RequestID: httpx.RequestIDFrom(ctx), IP: httpx.ClientIPFrom(ctx),
		})
		if err != nil {
			return err
		}
		issued, err = m.startSession(ctx, tx, r, account.ID, authn.MethodDemo, mfaMethod)
		return err
	})
	if err != nil {
		return err
	}
	m.clearPendingCookie(w, r)
	m.setSessionCookie(w, issued)
	return httpx.JSON(w, http.StatusOK, struct {
		Email       string   `json:"email"`
		DisplayName string   `json:"display_name"`
		StaffRoles  []string `json:"staff_roles"`
		AuthMethod  string   `json:"auth_method"`
		MFAVerified bool     `json:"mfa_verified"`
	}{account.Email, account.DisplayName, account.StaffRoles, authn.MethodDemo, mfaMethod != ""})
}
