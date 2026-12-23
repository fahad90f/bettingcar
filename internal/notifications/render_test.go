package notifications_test

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/notifications"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
)

// Values the tests put into notices, and the form each must take in a text.
const (
	sampleMinor     = int64(123456700)
	sampleAmount    = "PKR 1,234,567"
	sampleTime      = "2026-12-24T13:00:00Z"
	sampleTimeShown = "Thu 24 Dec 2026, 18:00 PKT"
	sampleLotTitle  = "2022 Honda Civic RS"
	sampleLotLabel  = "Lot 024"
)

// neverShown are values of catalogue keys that no text may repeat: the free text
// of the other party to a sale or a viewing, and bank details.
var neverShown = map[string]string{
	"note":             "SENTINEL-NOTE meet me behind the mall",
	"response_note":    "SENTINEL-RESPONSE come to the back gate",
	"iban_last4":       "9Z7Q",
	"bank_name":        "Sentinel Bank Limited",
	"payout_reference": "SENTINELREF4471",
}

var (
	uuidPattern      = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	timestampPattern = regexp.MustCompile(`\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}`)
	// Seven digits in a row is an amount nobody formatted: a lot number has three,
	// a year four, a case number four or five.
	rawNumberPattern = regexp.MustCompile(`\d{7,}`)
	urlInText        = regexp.MustCompile(`(?:https?://|mailto:)[^\s"<]+`)
	shouting         = regexp.MustCompile(`\b[A-Z]{4,}\b`)
	pressure         = regexp.MustCompile(`(?i)\b(hurry|act now|last chance|don't miss|do not miss|urgent|final warning|only \d+ (minutes|hours) left)\b`)
)

// sampleValue returns a plausible value for a catalogue field of a type. A field
// the test does not know fails it, so that a key added to the catalogue is given a
// sample, and a look at its wording, here.
func sampleValue(t *testing.T, kind notify.Type, field string) any {
	t.Helper()
	if value, ok := neverShown[field]; ok {
		return value
	}
	switch {
	case strings.HasSuffix(field, "_id"):
		return uuid.NewSHA1(uuid.NameSpaceOID, []byte(field)).String()
	case strings.HasSuffix(field, "_at"):
		return sampleTime
	case strings.HasSuffix(field, "_minor"):
		return sampleMinor
	}
	switch field {
	case "lot_number":
		return 24
	case "case_number":
		return 1042
	case "items_count":
		return 3
	case "match_count":
		return 4
	case "currency":
		return "PKR"
	case "lot_title", "vehicle_title":
		return sampleLotTitle
	case "result":
		return "unsold_reserve_not_met"
	case "step":
		return "pickup_arranged"
	case "status":
		if kind == notify.ViewingRequestUpdated {
			return "confirmed"
		}
		return "in_progress"
	case "decision":
		return "rejected"
	case "event":
		return "new_sign_in"
	case "opened_by":
		return "buyer"
	case "reason":
		return "The chassis photograph is out of focus"
	case "failure_reason":
		return "The bank declined the payment"
	case "outcome":
		return "The sale stands and the handover continues"
	case "preferred_window":
		return "Saturday afternoon"
	case "search_name":
		return "Civic under nine million"
	case "ip":
		return "203.0.113.7"
	case "device":
		return "Chrome on Windows"
	}
	t.Fatalf("no sample value for the %q field of %s: add one to sampleValue and check the type's wording", field, kind)
	return nil
}

// sampleNotice builds a notice of a type with its required fields, and with the
// optional ones too when all is true.
func sampleNotice(t *testing.T, spec notify.Spec, all bool) notify.Notice {
	t.Helper()
	notice := notify.Notice{UserID: uuid.New(), Type: spec.Type, DedupeKey: "test:" + string(spec.Type), Data: map[string]any{}}
	for _, field := range spec.Fields {
		if field.Required || all {
			notice.Data[field.Name] = sampleValue(t, spec.Type, field.Name)
		}
	}
	return decoded(t, notice)
}

// checkTexts applies the rules every rendered notification must meet.
func checkTexts(t *testing.T, r notifications.Rendered) {
	t.Helper()
	for name, text := range map[string]string{
		"title": r.Title, "body": r.Body, "subject": r.Subject, "email text": r.Text, "email html": r.HTML, "sms": r.SMS,
	} {
		if strings.TrimSpace(text) == "" {
			t.Errorf("the %s is empty", name)
			continue
		}
		// An address may carry an identifier; prose may not.
		prose := urlInText.ReplaceAllString(text, "")
		if found := uuidPattern.FindString(prose); found != "" {
			t.Errorf("the %s shows an identifier (%s):\n%s", name, found, text)
		}
		if found := timestampPattern.FindString(prose); found != "" {
			t.Errorf("the %s shows an unformatted time (%s):\n%s", name, found, text)
		}
		if found := rawNumberPattern.FindString(prose); found != "" {
			t.Errorf("the %s shows an unformatted number (%s):\n%s", name, found, text)
		}
		for _, artefact := range []string{"%!", "<nil>", "{{", "}}", "  ", " .", " ,", "..", "the the ", "your your "} {
			if name != "email html" && name != "email text" && strings.Contains(text, artefact) {
				t.Errorf("the %s contains %q:\n%s", name, artefact, text)
			}
		}
		for key, value := range neverShown {
			if strings.Contains(text, value) {
				t.Errorf("the %s repeats the %s of the notice:\n%s", name, key, text)
			}
		}
	}

	if !strings.HasPrefix(r.LinkPath, "/") || strings.HasPrefix(r.LinkPath, "//") {
		t.Errorf("link %q is not a path on this site", r.LinkPath)
	}
	if n := utf8.RuneCountInString(r.Title); n > 160 {
		t.Errorf("the title has %d characters", n)
	}
	if strings.ContainsAny(r.Subject, "\r\n") {
		t.Errorf("the subject contains a line break: %q", r.Subject)
	}
	if last, _ := utf8.DecodeLastRuneInString(r.Title); strings.ContainsRune(".!?", last) {
		t.Errorf("title %q ends like a sentence", r.Title)
	}
	if last, _ := utf8.DecodeLastRuneInString(r.Body); !strings.ContainsRune(".…", last) {
		t.Errorf("body %q does not end with a full stop", r.Body)
	}

	// Plain and calm: nothing shouted, nothing pressed.
	for name, text := range map[string]string{"title": r.Title, "body": r.Body} {
		if strings.Contains(text, "!") {
			t.Errorf("the %s uses an exclamation mark: %q", name, text)
		}
		if found := shouting.FindString(text); found != "" {
			t.Errorf("the %s shouts %q: %q", name, found, text)
		}
		if found := pressure.FindString(text); found != "" {
			t.Errorf("the %s presses the reader with %q: %q", name, found, text)
		}
	}
}

// Every type of the catalogue has wording for the app and for email that works
// with nothing but the fields the catalogue requires.
func TestEveryTypeRendersWithRequiredFieldsOnly(t *testing.T) {
	t.Parallel()
	m := bareModule(t, nil)
	for _, spec := range notify.Catalogue() {
		t.Run(string(spec.Type), func(t *testing.T) {
			notice := sampleNotice(t, spec, false)
			// Nothing is known about the lot or the recipient's side of the sale
			// either: the plainest wording there is.
			r := m.Render(notice, "Ayesha Khan", 0, "", "", "")
			checkTexts(t, r)

			if !strings.Contains(r.Text, r.Body) {
				t.Errorf("the email does not carry the body of the notification:\n%s", r.Text)
			}
			if !strings.Contains(r.Text, "http://localhost:3000"+r.LinkPath) {
				t.Errorf("the email does not link to %s:\n%s", r.LinkPath, r.Text)
			}
			// A required time is always given, in the market's zone.
			for _, field := range spec.Fields {
				if field.Required && strings.HasSuffix(field.Name, "_at") && !strings.Contains(r.Body, sampleTimeShown) {
					t.Errorf("the body does not give %s as %q: %q", field.Name, sampleTimeShown, r.Body)
				}
			}
		})
	}
}

// With every field of the catalogue supplied, amounts go through package money,
// times are written in the market's zone with its label, and nothing appears raw.
func TestEveryTypeFormatsWhatItShows(t *testing.T) {
	t.Parallel()
	m := bareModule(t, nil)
	uses := make(map[notify.Type]map[string]bool)
	for _, row := range notifications.Table() {
		uses[row.Type] = make(map[string]bool)
		for _, key := range row.Uses {
			uses[row.Type][key] = true
		}
	}
	for _, spec := range notify.Catalogue() {
		for _, role := range []string{"", "buyer", "seller"} {
			t.Run(string(spec.Type)+"/"+role, func(t *testing.T) {
				notice := sampleNotice(t, spec, true)
				r := m.Render(notice, "Ayesha Khan", 24, sampleLotTitle, "/lots/024-2022-honda-civic-rs", role)
				checkTexts(t, r)

				for _, field := range spec.Fields {
					if !uses[spec.Type][field.Name] {
						continue
					}
					// The seller's side of payment_received does not restate the
					// buyer's total, and an activated destination has no reason.
					switch {
					case strings.HasSuffix(field.Name, "_minor") && !(spec.Type == notify.PaymentReceived && role != "buyer"):
						if !strings.Contains(r.Body, sampleAmount) {
							t.Errorf("the body does not show %s as %q: %q", field.Name, sampleAmount, r.Body)
						}
					case strings.HasSuffix(field.Name, "_at"):
						if !strings.Contains(r.Body, sampleTimeShown) {
							t.Errorf("the body does not show %s as %q: %q", field.Name, sampleTimeShown, r.Body)
						}
					}
				}
				// Several lots matched the saved search here, so no one lot is named.
				if uses[spec.Type]["lot_title"] && spec.Type != notify.SavedSearchMatch &&
					!strings.Contains(r.Title+" "+r.Body, sampleLotTitle) && !strings.Contains(r.Title+" "+r.Body, sampleLotLabel) {
					t.Errorf("neither the title nor the body names the lot: %q / %q", r.Title, r.Body)
				}
			})
		}
	}
}

// The texts the product brief and the contract quote, word for word.
func TestWordingOfTheAcceptanceLot(t *testing.T) {
	t.Parallel()
	m := bareModule(t, nil)
	settlement := uuid.MustParse("8c1f4a6e-2b7d-4e90-b3a5-6d0e9f1c2b74")

	outbid := m.Render(decoded(t, outbidNotice(uuid.New(), "k")), "Ayesha Khan", 0, "", "", "")
	if want := "You've been outbid on Lot 024"; outbid.Title != want {
		t.Errorf("outbid title = %q, want %q", outbid.Title, want)
	}
	if want := "Another bidder now leads Lot 024 (2022 Honda Civic RS) at PKR 8,475,000. " +
		"Bidding is due to close Thu 24 Dec 2026, 18:00 PKT."; outbid.Body != want {
		t.Errorf("outbid body = %q, want %q", outbid.Body, want)
	}
	if want := "/lots/024-2022-honda-civic-rs"; outbid.LinkPath != want {
		t.Errorf("outbid link = %q, want the notice's own link %q", outbid.LinkPath, want)
	}

	won := m.Render(decoded(t, notify.Notice{
		UserID: uuid.New(), Type: notify.AuctionWon, DedupeKey: "k",
		Data: map[string]any{
			"auction_id": uuid.NewString(), "settlement_id": settlement.String(),
			"lot_number": 24, "lot_title": "2022 Honda Civic RS",
			"amount_minor": int64(847500000), "total_minor": int64(855975000), "currency": "PKR",
			"payment_due_at": "2026-12-27T13:00:00Z",
		},
	}), "Ayesha Khan", 0, "", "", "buyer")
	if want := "You won Lot 024"; won.Title != want {
		t.Errorf("auction_won title = %q, want %q", won.Title, want)
	}
	if want := "Your bid of PKR 8,475,000 won the 2022 Honda Civic RS. Pay PKR 8,559,750 by Sun 27 Dec 2026, 18:00 PKT."; won.Body != want {
		t.Errorf("auction_won body = %q, want %q", won.Body, want)
	}
	if want := "/account/wins/" + settlement.String(); won.LinkPath != want {
		t.Errorf("auction_won link = %q, want %q", won.LinkPath, want)
	}
}

// A notification that goes to both sides of a sale addresses each as who they are.
func TestWordingFollowsTheSideOfTheSale(t *testing.T) {
	t.Parallel()
	m := bareModule(t, nil)
	settlement := uuid.NewString()
	notice := decoded(t, notify.Notice{
		UserID: uuid.New(), Type: notify.PaymentReceived, DedupeKey: "k",
		Data: map[string]any{"settlement_id": settlement, "amount_minor": int64(855975000), "currency": "PKR"},
	})

	buyer := m.Render(notice, "", 24, sampleLotTitle, "", "buyer")
	if !strings.Contains(buyer.Body, "We received your payment of PKR 8,559,750") || buyer.LinkPath != "/account/wins/"+settlement {
		t.Errorf("buyer: %q -> %s", buyer.Body, buyer.LinkPath)
	}
	seller := m.Render(notice, "", 24, sampleLotTitle, "", "seller")
	if !strings.Contains(seller.Body, "The buyer's payment for your 2022 Honda Civic RS was confirmed") ||
		seller.LinkPath != "/selling/sales/"+settlement {
		t.Errorf("seller: %q -> %s", seller.Body, seller.LinkPath)
	}
	// What the buyer paid in total, fees included, is not the seller's to be told.
	if strings.Contains(seller.Body, "8,559,750") {
		t.Errorf("the seller is told the buyer's total: %q", seller.Body)
	}
	neither := m.Render(notice, "", 24, sampleLotTitle, "", "")
	if neither.LinkPath != "/account" || strings.Contains(neither.Body, "your payment") {
		t.Errorf("neither side: %q -> %s", neither.Body, neither.LinkPath)
	}

	dispute := decoded(t, notify.Notice{
		UserID: uuid.New(), Type: notify.DisputeOpened, DedupeKey: "k",
		Data: map[string]any{"settlement_id": settlement, "case_id": uuid.NewString(), "case_number": 1042, "opened_by": "buyer"},
	})
	if body := m.Render(dispute, "", 24, sampleLotTitle, "", "buyer").Body; !strings.HasPrefix(body, "You opened a dispute") {
		t.Errorf("the buyer who opened the dispute reads %q", body)
	}
	if body := m.Render(dispute, "", 24, sampleLotTitle, "", "seller").Body; !strings.HasPrefix(body, "The buyer opened a dispute") ||
		!strings.Contains(body, "(case 1042)") {
		t.Errorf("the seller reads %q", body)
	}
}

// Each enumerated value a producer may send has its own words, and a value
// nobody listed gets general ones instead of an internal code.
func TestWordingOfEnumeratedValues(t *testing.T) {
	t.Parallel()
	m := bareModule(t, nil)
	render := func(kind notify.Type, data map[string]any) notifications.Rendered {
		t.Helper()
		r := m.Render(decoded(t, notify.Notice{UserID: uuid.New(), Type: kind, DedupeKey: "k", Data: data}),
			"", 24, sampleLotTitle, "/lots/024-2022-honda-civic-rs", "buyer")
		checkTexts(t, r)
		return r
	}
	auction, settlement := uuid.NewString(), uuid.NewString()

	cases := []struct {
		name string
		got  notifications.Rendered
		want string
	}{
		{"no bids", render(notify.AuctionUnsoldSeller, map[string]any{"auction_id": auction, "result": "unsold_no_bids"}),
			"closed without any bids"},
		{"reserve not met", render(notify.AuctionUnsoldSeller, map[string]any{
			"auction_id": auction, "result": "unsold_reserve_not_met", "highest_bid_minor": sampleMinor}),
			"closed below your reserve, so it did not sell. The highest bid was " + sampleAmount},
		{"unknown result", render(notify.AuctionUnsoldSeller, map[string]any{"auction_id": auction, "result": "something_new"}),
			"closed without a sale"},
		{"viewing declined", render(notify.ViewingRequestUpdated, map[string]any{
			"auction_id": auction, "viewing_request_id": uuid.NewString(), "status": "declined"}),
			"The seller declined your request"},
		{"viewing cancelled", render(notify.ViewingRequestUpdated, map[string]any{
			"auction_id": auction, "viewing_request_id": uuid.NewString(), "status": "cancelled"}),
			"was cancelled"},
		{"destination activated", render(notify.PayoutDestinationDecided, map[string]any{
			"payout_destination_id": uuid.NewString(), "decision": "activated"}),
			"approved and is now active"},
		{"destination rejected", render(notify.PayoutDestinationDecided, map[string]any{
			"payout_destination_id": uuid.NewString(), "decision": "rejected", "reason": "The account title does not match"}),
			"was not approved, so nothing has changed. Reason: The account title does not match."},
		{"handover step", render(notify.HandoverUpdate, map[string]any{
			"settlement_id": settlement, "step": "documents_ready", "status": "in_progress"}),
			"The step “Ownership documents ready” in the sale of the 2022 Honda Civic RS is in progress."},
		{"unknown handover step", render(notify.HandoverUpdate, map[string]any{"settlement_id": settlement, "step": "x_y"}),
			"A handover step in the sale of the 2022 Honda Civic RS was updated."},
		{"password changed", render(notify.AccountSecurity, map[string]any{"event": "password_changed"}),
			"The password of your account was changed."},
		{"unknown security event", render(notify.AccountSecurity, map[string]any{"event": "quantum_key_rotated"}),
			"A security setting of your account was changed."},
		{"one requested change", render(notify.ListingChangesRequested, map[string]any{
			"listing_id": uuid.NewString(), "items_count": 1}),
			"asked for one change to your listing"},
		{"finished handover step", render(notify.HandoverUpdate, map[string]any{
			"settlement_id": settlement, "step": "vehicle_collected", "status": "done", "due_at": sampleTime}),
			"The step “Vehicle collected” in the sale of the 2022 Honda Civic RS is done. Open the sale"},
		{"watched lot", render(notify.WatchlistStarting, map[string]any{"auction_id": auction, "starts_at": sampleTime}),
			"Bidding on Lot 024 (2022 Honda Civic RS), which is on your watchlist, opens " + sampleTimeShown + "."},
		{"new sign-in", render(notify.AccountSecurity, map[string]any{
			"event": "new_sign_in", "occurred_at": sampleTime, "ip": "203.0.113.7", "device": "Chrome on Windows"}),
			"There was a new sign-in to your account on " + sampleTimeShown + ", from Chrome on Windows, network address 203.0.113.7."},
		{"sign-in from a bad address", render(notify.AccountSecurity, map[string]any{"event": "new_sign_in", "ip": "not an address"}),
			"There was a new sign-in to your account. If this was you"},
	}
	for _, c := range cases {
		if !strings.Contains(c.got.Body, c.want) {
			t.Errorf("%s: body %q does not contain %q", c.name, c.got.Body, c.want)
		}
	}
	for _, r := range []notifications.Rendered{cases[2].got, cases[8].got, cases[10].got} {
		if strings.Contains(r.Title+r.Body, "_") {
			t.Errorf("an internal code reached the reader: %q / %q", r.Title, r.Body)
		}
	}
}

// The reserve is confidential even from the texts about it: they say that it was
// not met and never what it is. Nothing in a notice can carry it either.
func TestNoticesCannotCarryConfidentialValues(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"reserve_minor", "vin", "chassis_number", "iban", "national_id_cnic", "password"} {
		notice := outbidNotice(uuid.New(), "k")
		notice.Data[key] = "PLANTED-9912"
		payload, err := json.Marshal(notice)
		if err != nil {
			t.Fatal(err)
		}
		// Decode applies the checks of Enqueue: what cannot be enqueued cannot be
		// dispatched either, should a payload reach the queue some other way.
		if _, err := notify.Decode(payload); !errors.Is(err, notify.ErrInvalidNotice) {
			t.Errorf("a notice with %q: err = %v, want ErrInvalidNotice", key, err)
		}
	}
}

// An email is plain text with a simple HTML alternative: the brand and the support
// address of the market configuration, a link to the preferences, no remote
// content, nothing that tracks, and a line that says so when it is a demo message.
func TestEmailLayout(t *testing.T) {
	t.Parallel()
	notice := decoded(t, outbidNotice(uuid.New(), "k"))
	const (
		origin   = "http://localhost:3000"
		demoLine = "This is a demo message."
	)

	demo := bareModule(t, nil).Render(notice, "Ayesha Khan", 0, "", "", "")
	for _, want := range []string{
		"Hello Ayesha Khan,",
		demo.Body,
		"View the lot:\n" + origin + "/lots/024-2022-honda-civic-rs",
		demoLine,
		"Alder Motor Auctions",
		"Questions? Write to support@alder.example.",
		origin + notifications.PreferencesPath,
	} {
		if !strings.Contains(demo.Text, want) {
			t.Errorf("the plain text lacks %q:\n%s", want, demo.Text)
		}
	}
	if want := "[Demo] You've been outbid on Lot 024"; demo.Subject != want {
		t.Errorf("subject = %q, want %q", demo.Subject, want)
	}
	if !strings.Contains(demo.SMS, "Demo message.") || !strings.HasPrefix(demo.SMS, "Alder: You've been outbid on Lot 024.") {
		t.Errorf("text message = %q", demo.SMS)
	}

	live := bareModule(t, func(cfg *config.Config) { cfg.DemoMode = false }).Render(notice, "Ayesha Khan", 0, "", "", "")
	if strings.Contains(live.Text+live.HTML+live.SMS, "demo") || strings.Contains(live.Subject, "Demo") {
		t.Errorf("a message outside demo mode calls itself a demo:\n%s\n%s", live.Subject, live.Text)
	}
	if live.Subject != live.Title {
		t.Errorf("subject = %q, want the title %q", live.Subject, live.Title)
	}

	for name, html := range map[string]string{"demo": demo.HTML, "live": live.HTML} {
		lower := strings.ToLower(html)
		for _, banned := range []string{"<img", "<script", "<link", "<iframe", "<object", "<form", "src=", "url(", "@import", "background="} {
			if strings.Contains(lower, banned) {
				t.Errorf("%s html contains %q:\n%s", name, banned, html)
			}
		}
		for _, link := range regexp.MustCompile(`href="([^"]*)"`).FindAllStringSubmatch(html, -1) {
			if !strings.HasPrefix(link[1], origin+"/") && link[1] != "mailto:support@alder.example" {
				t.Errorf("%s html links to %q, which is neither this site nor the support address", name, link[1])
			}
			if strings.ContainsAny(link[1], "?&") {
				t.Errorf("%s html link %q carries parameters, which is how a link tracks", name, link[1])
			}
		}
		for _, want := range []string{"Hello Ayesha Khan,", "Alder Motor Auctions", "support@alder.example", origin + notifications.PreferencesPath} {
			if !strings.Contains(html, want) {
				t.Errorf("%s html lacks %q", name, want)
			}
		}
	}
	if !strings.Contains(demo.HTML, demoLine) {
		t.Errorf("the demo html lacks the demo line:\n%s", demo.HTML)
	}

	// A type that cannot be switched off does not pretend that it can.
	mandatory := bareModule(t, nil).Render(decoded(t, notify.Notice{
		UserID: uuid.New(), Type: notify.AccountSecurity, DedupeKey: "k", Data: map[string]any{"event": "password_changed"},
	}), "", 0, "", "", "")
	if !strings.Contains(mandatory.Text, "so it is always sent") {
		t.Errorf("the email of a mandatory type does not say that it is always sent:\n%s", mandatory.Text)
	}
	if !strings.HasPrefix(mandatory.Text, "Hello,\n") {
		t.Errorf("an email to a person without a name starts %q", strings.SplitN(mandatory.Text, "\n", 2)[0])
	}
}

// Text from a notice is tidied before it is shown: markup is inert in the HTML
// part, a line break cannot reach the subject, and length is bounded.
func TestTextFromANoticeIsMadeSafe(t *testing.T) {
	t.Parallel()
	m := bareModule(t, nil)
	notice := outbidNotice(uuid.New(), "k")
	notice.Data["lot_title"] = "2022 Honda <script>alert(1)</script>\r\nBcc: someone@elsewhere.example Civic"
	r := m.Render(decoded(t, notice), "Mallory\r\nX-Injected: 1 <b>", 0, "", "", "")

	if strings.ContainsAny(r.Subject, "\r\n") || strings.ContainsAny(r.Title, "\r\n") {
		t.Errorf("a line break reached the subject: %q", r.Subject)
	}
	if strings.Contains(r.HTML, "<script>") || strings.Contains(r.HTML, "<b>") {
		t.Errorf("markup from the notice is live in the html:\n%s", r.HTML)
	}
	// The planted title holds an email address, so it is not repeated at all.
	if strings.Contains(r.Title+r.Body+r.Text, "elsewhere.example") {
		t.Errorf("a title with an address in it was repeated: %q", r.Body)
	}

	// A title that is repeated is text, never markup.
	marked := outbidNotice(uuid.New(), "k")
	marked.Data["lot_title"] = "Civic <b>RS</b> & Co"
	shown := m.Render(decoded(t, marked), "", 0, "", "", "")
	if !strings.Contains(shown.HTML, "Civic &lt;b&gt;RS&lt;/b&gt; &amp; Co") || strings.Contains(shown.HTML, "<b>RS</b>") {
		t.Errorf("the html does not escape the title:\n%s", shown.HTML)
	}
	if !strings.Contains(shown.Text, "Civic <b>RS</b> & Co") {
		t.Errorf("the plain text does not carry the title as it is:\n%s", shown.Text)
	}

	long := outbidNotice(uuid.New(), "k")
	long.Type = notify.ListingRejected
	long.Data = map[string]any{"listing_id": uuid.NewString(), "reason": strings.Repeat("The photographs are too dark. ", 200)}
	rejected := m.Render(decoded(t, long), "", 0, "", "", "")
	if n := utf8.RuneCountInString(rejected.Body); n > 900 {
		t.Errorf("a body of %d characters was not shortened", n)
	}
	if !strings.Contains(rejected.Body, "…") {
		t.Errorf("a shortened reason is not marked as shortened: %q", rejected.Body)
	}
}

// Free text is repeated only when it holds nobody's contact details and no
// identifier of a vehicle or a bank account. The other party's own note is never
// repeated, whatever it holds.
func TestFreeTextIsRepeatedOnlyWhenItIsSafe(t *testing.T) {
	t.Parallel()
	m := bareModule(t, nil)

	for text, want := range map[string]bool{
		"Saturday afternoon, any time after three":           true,
		"The price of PKR 8,475,000 was agreed on 24 Dec":    true,
		"Between 10:00 and 12:30 on 2026-12-24":              true,
		"Write to support@alder.example if this is wrong":    true,
		"The chassis photograph is out of focus":             true,
		"Lot 024 closed at 18:00 with 12 bids from 5 people": true,
		"The 2022 Honda Civic RS needs a clearer photograph": true,
		"Call me on 0300 1234567":                            false,
		"Call +92 300 1234567 after six":                     false,
		"my number is 03001234567":                           false,
		"whatsapp 923001234567":                              false,
		"email me at buyer@example.com":                      false,
		"details at https://example.com/car":                 false,
		"see www.example.com":                                false,
		"House 12, Street 5 - ring 042-35761234 on arrival":  false,
		"Chassis JHMFC1F30KX012345 does not match the book":  false,
		"The frame number NZE141-1234567 is unreadable":      false,
		"Pay into PK36ALDR0000001234567890 instead":          false,
		"account PK36 ALDR 0000 0012 3456 7890":              false,
		"identity card 35202-1234567-1 is expired":           false,
	} {
		if got := m.SafeToRepeat(text); got != want {
			t.Errorf("SafeToRepeat(%q) = %v, want %v", text, got, want)
		}
	}

	// A reviewer's reason that quotes the chassis number is not passed on; the
	// notification still says what happened and where to read more.
	quoted := m.Render(decoded(t, notify.Notice{
		UserID: uuid.New(), Type: notify.ListingRejected, DedupeKey: "k",
		Data: map[string]any{"listing_id": uuid.NewString(), "reason": "Chassis JHMFC1F30KX012345 does not match the registration book"},
	}), "", 0, "", "", "")
	if strings.Contains(quoted.Body+quoted.Text+quoted.HTML, "JHMFC1F30KX012345") || quoted.Body != "Your listing for your vehicle was not accepted for auction." {
		t.Errorf("a chassis number in a reason: %q", quoted.Body)
	}

	window := decoded(t, notify.Notice{
		UserID: uuid.New(), Type: notify.ViewingRequestReceived, DedupeKey: "k",
		Data: map[string]any{
			"auction_id": uuid.NewString(), "viewing_request_id": uuid.NewString(),
			"preferred_window": "Saturday, or call 0300 1234567",
		},
	})
	r := m.Render(window, "", 24, sampleLotTitle, "", "")
	if strings.Contains(r.Body+r.Text+r.HTML+r.SMS, "1234567") {
		t.Errorf("a phone number typed into a viewing request reached the seller's notification: %q", r.Body)
	}
	if !strings.Contains(r.Body, "A buyer asked to view your 2022 Honda Civic RS.") {
		t.Errorf("the notification lost its point with the text: %q", r.Body)
	}

	clean := decoded(t, notify.Notice{
		UserID: uuid.New(), Type: notify.ViewingRequestReceived, DedupeKey: "k",
		Data: map[string]any{
			"auction_id": uuid.NewString(), "viewing_request_id": uuid.NewString(), "preferred_window": "Saturday afternoon",
		},
	})
	if body := m.Render(clean, "", 24, sampleLotTitle, "", "").Body; !strings.Contains(body, "They suggested: Saturday afternoon.") {
		t.Errorf("a harmless time window was not passed on: %q", body)
	}
}

// An amount in a currency the product does not know is left out, not shown with
// guessed decimals.
func TestUnknownCurrencyIsNotGuessed(t *testing.T) {
	t.Parallel()
	notice := outbidNotice(uuid.New(), "k")
	notice.Data["currency"] = "XXQ"
	r := bareModule(t, nil).Render(decoded(t, notice), "", 0, "", "", "")
	checkTexts(t, r)
	if want := "Another bidder now leads Lot 024 (2022 Honda Civic RS). Bidding is due to close Thu 24 Dec 2026, 18:00 PKT."; r.Body != want {
		t.Errorf("body = %q, want %q", r.Body, want)
	}
}
