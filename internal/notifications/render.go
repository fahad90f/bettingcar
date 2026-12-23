package notifications

import (
	"fmt"
	"html"
	"net/netip"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
)

const (
	// preferencesPath is where the web application lets a person choose how they
	// are notified. Every email links to it.
	preferencesPath = "/account/notifications#preferences"

	// Bounds on what a notification may carry. They keep an in-app notification
	// readable, and the NOTIFY that announces it below PostgreSQL's 8000 byte
	// payload limit whatever a producer put in the notice.
	maxTitleRunes    = 160
	maxBodyRunes     = 900
	maxFreeTextRunes = 280
	maxNameRunes     = 120

	// dateTimeLayout is the product's one way of writing a moment:
	// "Thu 24 Dec 2026, 18:00", followed by the market's time zone label.
	dateTimeLayout = "Mon 2 Jan 2006, 15:04"
)

// style is how this deployment words and formats a message: the brand, the market's
// currency and time zone, the address links point at.
type style struct {
	brand        string
	shortName    string
	supportEmail string
	privacyEmail string
	language     string
	currency     string
	location     *time.Location
	zoneLabel    string
	// origin is the public address of the web application, without a trailing
	// slash. Links in emails and text messages are absolute.
	origin string
	demo   bool
	// steps names the handover steps of the market configuration by their code.
	steps map[string]string
}

// lot is what a notification may call the lot it is about. Any part can be
// missing; the texts fall back to plainer words.
type lot struct {
	Number int
	Title  string
	// Path is the lot's page, or "" when the lot is not public.
	Path string
}

// label is "Lot 024", or "" without a number.
func (l lot) label() string {
	if l.Number <= 0 {
		return ""
	}
	return fmt.Sprintf("Lot %03d", l.Number)
}

// short names the lot in a title: "Lot 024", else "the 2022 Honda Civic RS", else
// fallback.
func (l lot) short(fallback string) string {
	if label := l.label(); label != "" {
		return label
	}
	if l.Title != "" {
		return "the " + l.Title
	}
	return fallback
}

// full names the lot in a sentence: "Lot 024 (2022 Honda Civic RS)" when both
// parts are known.
func (l lot) full(fallback string) string {
	if label := l.label(); label != "" && l.Title != "" {
		return label + " (" + l.Title + ")"
	}
	return l.short(fallback)
}

// vehicle names the car rather than the lot: "the 2022 Honda Civic RS".
func (l lot) vehicle(fallback string) string {
	if l.Title != "" {
		return "the " + l.Title
	}
	if label := l.label(); label != "" {
		return label
	}
	return fallback
}

// yours names the recipient's own car: "your 2022 Honda Civic RS".
func (l lot) yours(fallback string) string {
	if l.Title != "" {
		return "your " + l.Title
	}
	if label := l.label(); label != "" {
		return label
	}
	return fallback
}

// facts is one notice seen through its type's data contract. The accessors return
// the zero value for a key the type's table entry does not declare, so the texts
// cannot come to depend on something producers were never asked for.
type facts struct {
	notice notify.Notice
	style  *style
	uses   map[string]bool
	lot    lot
	// role is the recipient's side of the sale a notice is about: "buyer",
	// "seller", or "" when it is not about a sale or they are neither.
	role string
}

func (f facts) declared(key string) bool { return f.uses[key] }

// text returns free text from the notice, tidied and safe to repeat: no control
// characters, bounded, and empty when it holds something a notification must not
// pass on (see safeToRepeat).
func (f facts) text(key string) string {
	if !f.declared(key) {
		return ""
	}
	value := clean(f.notice.Text(key), maxFreeTextRunes)
	if !safeToRepeat(value, f.style) {
		return ""
	}
	return value
}

// code returns an enumerated value such as a status, lower-cased.
func (f facts) code(key string) string {
	if !f.declared(key) {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(f.notice.Text(key)))
}

// id returns the UUID under key in its canonical form, or "" when it is absent or
// not a UUID. It is only ever used to build a link.
func (f facts) id(key string) string {
	if !f.declared(key) {
		return ""
	}
	switch v := f.notice.Data[key].(type) {
	case uuid.UUID:
		if v != uuid.Nil {
			return v.String()
		}
	case string:
		if parsed, err := uuid.Parse(v); err == nil && parsed != uuid.Nil {
			return parsed.String()
		}
	}
	return ""
}

// count returns a small positive whole number such as a case number.
func (f facts) count(key string) int64 {
	if !f.declared(key) {
		return 0
	}
	n, ok := f.notice.Int64(key)
	if !ok || n <= 0 {
		return 0
	}
	return n
}

// amount formats the minor-unit amount under key in the notice's currency, or
// returns "" when there is none worth stating.
func (f facts) amount(key string) string {
	if !f.declared(key) {
		return ""
	}
	minor, ok := f.notice.Int64(key)
	if !ok || minor <= 0 {
		return ""
	}
	currency := f.style.currency
	if f.declared("currency") {
		if code := strings.ToUpper(strings.TrimSpace(f.notice.Text("currency"))); code != "" {
			currency = code
		}
	}
	// money.Display panics for a currency it does not know; an amount in one is
	// left out rather than shown with guessed decimals.
	if !money.Known(currency) {
		return ""
	}
	return money.Display(minor, currency)
}

// when formats the moment under key in the market's time zone, or returns "".
func (f facts) when(key string) string {
	if !f.declared(key) {
		return ""
	}
	t, ok := f.notice.Time(key)
	if !ok || t.IsZero() {
		return ""
	}
	return f.style.dateTime(t)
}

// dateTime writes a moment the way the product does everywhere:
// "Thu 24 Dec 2026, 18:00 PKT".
func (s *style) dateTime(t time.Time) string {
	return t.In(s.location).Format(dateTimeLayout) + " " + s.zoneLabel
}

// absolute turns a same-site path into the address an email can carry.
func (s *style) absolute(path string) string {
	return s.origin + path
}

// reason turns free text into a closing sentence, "Reason: <text>.", or "".
func reason(text string) string {
	return labelled("Reason", text)
}

// labelled writes "<label>: <text>." with exactly one full stop at the end.
func labelled(label, text string) string {
	if text == "" {
		return ""
	}
	if !strings.ContainsRune(".!?…", lastRune(text)) {
		text += "."
	}
	return label + ": " + text
}

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

// sentences joins the non-empty parts with single spaces.
func sentences(parts ...string) string {
	kept := parts[:0:0]
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, " ")
}

// upperFirst capitalises the first letter, for a phrase that opens a title.
func upperFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

// clean makes text from a notice safe to place in a sentence, a subject line or a
// stream event: control and formatting characters go (a line break in a subject
// would be a header injection), runs of white space collapse, and the result is
// cut at limit runes.
func clean(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), r == utf8.RuneError:
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	return truncate(s, limit)
}

// truncate cuts s at limit runes, marking the cut with an ellipsis.
func truncate(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	runes := []rune(s)
	return strings.TrimRight(string(runes[:limit-1]), " ,;:") + "…"
}

var (
	emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+`)
	urlPattern   = regexp.MustCompile(`(?i)\b(?:[a-z][a-z0-9+.-]*://|www\.)\S+`)
	// A run of digits with the separators people put in phone numbers.
	phoneCandidate = regexp.MustCompile(`\+?[0-9][0-9 ().-]{6,}[0-9]`)
	// A 17-character vehicle identification number, and the shorter frame number
	// of an imported car ("NZE141-1234567").
	vinPattern   = regexp.MustCompile(`\b[A-HJ-NPR-Z0-9]{17}\b`)
	framePattern = regexp.MustCompile(`\b[A-Z][A-Z0-9]{2,7}-[0-9]{6,7}\b`)
	// An international bank account number: country, check digits, account.
	ibanPattern = regexp.MustCompile(`\b[A-Z]{2}[0-9]{2} ?[A-Z0-9]{4}(?: ?[A-Z0-9]{4}){2,6}(?: ?[A-Z0-9]{1,3})?\b`)
)

// safeToRepeat reports whether free text from a notice can be shown to its
// recipient. Such text may have been typed by the other party to a sale or a
// viewing, or by staff with a record open in front of them, and a notification is
// the wrong place for what it might hold: somebody's phone number, email address
// (other than the brand's own) or link, a chassis number, a bank account. Text
// with any of those is left out whole, and the notification sends the reader to
// the page, where the product's own rules decide what they may see.
func safeToRepeat(text string, s *style) bool {
	if urlPattern.MatchString(text) || ibanPattern.MatchString(text) || framePattern.MatchString(text) {
		return false
	}
	for _, candidate := range vinPattern.FindAllString(text, -1) {
		// Seventeen capitals or digits with both kinds present; a long word or a
		// plain number is something else.
		if strings.ContainsAny(candidate, "0123456789") && strings.ContainsAny(candidate, "ABCDEFGHJKLMNPRSTUVWXYZ") {
			return false
		}
	}
	for _, address := range emailPattern.FindAllString(text, -1) {
		if !strings.EqualFold(address, s.supportEmail) && !strings.EqualFold(address, s.privacyEmail) {
			return false
		}
	}
	for _, candidate := range phoneCandidate.FindAllString(text, -1) {
		if looksLikePhone(candidate) {
			return false
		}
	}
	return true
}

// looksLikePhone tells a phone number from the other numbers a sentence holds.
// Dates, times and amounts have fewer digits in one run than a number written
// with its country or trunk prefix.
func looksLikePhone(candidate string) bool {
	digits := 0
	for _, r := range candidate {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	switch {
	case strings.HasPrefix(candidate, "+"):
		return digits >= 9
	case strings.HasPrefix(candidate, "0"):
		return digits >= 10
	}
	return digits >= 11
}

// address returns the network address under key when it really is one.
func (f facts) address(key string) string {
	if !f.declared(key) {
		return ""
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(f.notice.Text(key)))
	if err != nil {
		return ""
	}
	return addr.String()
}

// message is a notification laid out for every channel.
type message struct {
	Title    string
	Body     string
	LinkPath string
	Subject  string
	Text     string
	HTML     string
	SMS      string
}

// compose lays the wording out for the app, for email and for a text message.
func (s *style) compose(w wording, link, recipientName string, mandatory bool) message {
	title := clean(w.Title, maxTitleRunes)
	body := clean(w.Body, maxBodyRunes)
	if link == "" {
		link = w.Link
	}
	m := message{Title: title, Body: body, LinkPath: link, Subject: title}
	if s.demo {
		m.Subject = "[Demo] " + title
	}

	greeting := "Hello,"
	if name := clean(recipientName, maxNameRunes); name != "" {
		greeting = "Hello " + name + ","
	}
	action := w.Action
	if action == "" {
		action = "Open " + s.shortName
	}
	settings := "You can choose which emails you receive in your notification settings"
	if mandatory {
		// Saying that a setting exists for this email would be untrue.
		settings = "This notice concerns your account, a payment or a dispute, so it is always sent. " +
			"You can choose which other emails you receive in your notification settings"
	}
	const demoLine = "This is a demo message. It comes from a demonstration of the service: " +
		"no real sale, payment or vehicle is involved."
	settingsURL := s.absolute(preferencesPath)

	var text strings.Builder
	text.WriteString(greeting + "\n\n" + body + "\n")
	if link != "" {
		text.WriteString("\n" + action + ":\n" + s.absolute(link) + "\n")
	}
	if s.demo {
		text.WriteString("\n" + demoLine + "\n")
	}
	text.WriteString("\n-- \n" + s.brand + "\n")
	text.WriteString("Questions? Write to " + s.supportEmail + ".\n")
	text.WriteString(settings + ":\n" + settingsURL + "\n")
	m.Text = text.String()

	esc := html.EscapeString
	var page strings.Builder
	page.WriteString("<!doctype html>\n<html lang=\"" + esc(s.language) + "\">\n<head>\n<meta charset=\"utf-8\">\n<title>" +
		esc(m.Subject) + "</title>\n</head>\n" +
		"<body style=\"margin:0;padding:24px;background:#ffffff;color:#1c1c1a;" +
		"font-family:Arial,Helvetica,sans-serif;font-size:16px;line-height:1.5\">\n")
	page.WriteString("<p>" + esc(greeting) + "</p>\n<p>" + esc(body) + "</p>\n")
	if link != "" {
		page.WriteString("<p><a href=\"" + esc(s.absolute(link)) + "\">" + esc(action) + "</a></p>\n")
	}
	if s.demo {
		page.WriteString("<p><strong>" + esc(demoLine) + "</strong></p>\n")
	}
	page.WriteString("<hr style=\"border:0;border-top:1px solid #d9d9d4\">\n" +
		"<p style=\"font-size:13px;color:#555550\">" + esc(s.brand) + "<br>\n" +
		"Questions? Write to <a href=\"mailto:" + esc(s.supportEmail) + "\">" + esc(s.supportEmail) + "</a>.<br>\n" +
		esc(settings) + ": <a href=\"" + esc(settingsURL) + "\">" + esc(settingsURL) + "</a></p>\n" +
		"</body>\n</html>\n")
	m.HTML = page.String()

	sms := s.shortName + ": " + title + "."
	if strings.ContainsRune(".!?…", lastRune(title)) {
		sms = s.shortName + ": " + title
	}
	if link != "" {
		sms += " " + s.absolute(link)
	}
	if s.demo {
		sms += " Demo message."
	}
	m.SMS = sms
	return m
}
