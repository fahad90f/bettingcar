package notifications_test

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/notifications"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
)

// expectedTypes is the table the other domains work from: each type of the
// catalogue, the domain that enqueues it, the data keys its texts use and the
// channels it is delivered on. The package documentation carries the same table
// and the code is built from the same facts; this test keeps the three identical,
// so a change to one is a change to all of them, made on purpose.
var expectedTypes = []struct {
	Type     notify.Type
	Producer string
	Uses     string
	Channels string
}{
	{notify.Outbid, "bidding", "auction_id, lot_number, lot_title, current_bid_minor, currency, ends_at", "in-app, email"},
	{notify.ClosingSoon, "bidding", "auction_id, ends_at, lot_number, lot_title, current_bid_minor, currency", "in-app, email"},
	{notify.AuctionWon, "bidding", "auction_id, settlement_id, lot_number, lot_title, amount_minor, total_minor, currency, payment_due_at", "in-app, email"},
	{notify.AuctionLost, "bidding", "auction_id, lot_number, lot_title, final_amount_minor, currency", "in-app, email"},
	{notify.AuctionSoldSeller, "bidding", "auction_id, settlement_id, lot_number, lot_title, amount_minor, currency", "in-app, email"},
	{notify.AuctionUnsoldSeller, "bidding", "auction_id, result, lot_number, lot_title, highest_bid_minor, currency", "in-app, email"},
	{notify.AuctionCancelled, "bidding", "auction_id, lot_number, lot_title, reason", "in-app, email"},
	{notify.PaymentDue, "settlement", "settlement_id, payment_due_at, auction_id, lot_number, lot_title, total_minor, currency", "in-app, email"},
	{notify.PaymentReceived, "settlement", "settlement_id, auction_id, lot_title, amount_minor, currency, paid_at", "in-app, email"},
	{notify.PaymentFailed, "settlement", "settlement_id, auction_id, lot_title, total_minor, currency, payment_due_at, failure_reason", "in-app, email"},
	{notify.PaymentOverdue, "settlement", "settlement_id, payment_due_at, auction_id, lot_title, total_minor, currency", "in-app, email"},
	{notify.HandoverUpdate, "settlement", "settlement_id, step, status, due_at, lot_title", "in-app, email"},
	{notify.ListingSubmitted, "vehicles", "listing_id, vehicle_title", "in-app, email"},
	{notify.ListingChangesRequested, "vehicles", "listing_id, vehicle_title, reason, items_count", "in-app, email"},
	{notify.ListingApproved, "vehicles", "listing_id, vehicle_title", "in-app, email"},
	{notify.ListingRejected, "vehicles", "listing_id, vehicle_title, reason", "in-app, email"},
	{notify.ListingScheduled, "bidding", "listing_id, auction_id, starts_at, ends_at, lot_number, lot_title", "in-app, email"},
	{notify.QuestionReceived, "auctions", "auction_id, lot_number, lot_title", "in-app, email"},
	{notify.QuestionAnswered, "auctions", "auction_id, lot_number, lot_title", "in-app, email"},
	{notify.ViewingRequestReceived, "auctions", "auction_id, lot_title, preferred_window", "in-app, email"},
	{notify.ViewingRequestUpdated, "auctions", "auction_id, status, lot_title", "in-app, email"},
	{notify.BidderApproved, "identity", "bid_limit_minor, currency", "in-app, email"},
	{notify.BidderRejected, "identity", "reason", "in-app, email"},
	{notify.SellerVerified, "vehicles", "-", "in-app, email"},
	{notify.SellerRejected, "vehicles", "reason", "in-app, email"},
	{notify.WatchlistStarting, "auctions", "auction_id, starts_at, lot_number, lot_title", "in-app, email"},
	{notify.SavedSearchMatch, "auctions", "saved_search_id, search_name, auction_id, lot_title, match_count", "in-app, email"},
	{notify.DisputeOpened, "settlement", "settlement_id, case_number, lot_title, opened_by", "in-app, email"},
	{notify.DisputeResolved, "settlement", "settlement_id, case_number, lot_title, outcome", "in-app, email"},
	{notify.PayoutReleased, "settlement", "settlement_id, amount_minor, currency", "in-app, email"},
	{notify.PayoutDestinationDecided, "vehicles", "decision, reason", "in-app, email"},
	{notify.AccountSecurity, "identity", "event, occurred_at, ip, device", "in-app, email"},
}

// The table covers the catalogue exactly, in catalogue order, and says what the
// code does.
func TestTypeTable(t *testing.T) {
	t.Parallel()
	catalogue := notify.Catalogue()
	rows := notifications.Table()
	if len(expectedTypes) != len(catalogue) || len(rows) != len(catalogue) {
		t.Fatalf("the catalogue has %d types, the test's table %d and the package's %d", len(catalogue), len(expectedTypes), len(rows))
	}
	domains := []string{"identity", "media", "vehicles", "auctions", "bidding", "settlement", "admin"}
	groups := []string{"bidding", "selling", "sales", "account"}

	for i, spec := range catalogue {
		want, row := expectedTypes[i], rows[i]
		if want.Type != spec.Type || row.Type != spec.Type {
			t.Fatalf("row %d is %s in the test and %s in the package; the catalogue has %s there", i, want.Type, row.Type, spec.Type)
		}
		if !row.Described {
			t.Errorf("%s: the package has no entry, so the type has no wording", spec.Type)
			continue
		}
		if got := row.DocRow(); got != string(want.Type)+" | "+want.Producer+" | "+want.Uses+" | "+want.Channels {
			t.Errorf("%s: the package says\n  %s\nand the test expects\n  %s | %s | %s | %s",
				spec.Type, got, want.Type, want.Producer, want.Uses, want.Channels)
		}
		if !slices.Contains(domains, row.Producer) {
			t.Errorf("%s: %q is not a domain", spec.Type, row.Producer)
		}
		if !slices.Contains(groups, row.Group) || row.Label == "" {
			t.Errorf("%s: group %q, label %q", spec.Type, row.Group, row.Label)
		}

		// The texts read nothing the catalogue does not declare for the type.
		declared := make(map[string]bool, len(spec.Fields))
		for _, field := range spec.Fields {
			declared[field.Name] = true
		}
		for _, key := range row.Uses {
			if !declared[key] {
				t.Errorf("%s: the texts use %q, which the catalogue does not declare for the type", spec.Type, key)
			}
		}
		// And nothing that must never be repeated.
		for _, key := range []string{"note", "response_note", "iban_last4", "bank_name", "payout_reference"} {
			if slices.Contains(row.Uses, key) {
				t.Errorf("%s: the texts use %q, which no notification may repeat", spec.Type, key)
			}
		}
		// Neither the catalogue nor the contract sends any type as a text message.
		if slices.Contains(row.Channels, "sms") {
			t.Errorf("%s is sent as a text message, which nothing asks for", spec.Type)
		}
	}
}

// The package documentation carries the table, row for row.
func TestTypeTableIsInThePackageDocumentation(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("doc.go")
	if err != nil {
		t.Fatalf("reading the package documentation: %v", err)
	}
	var documented []string
	for _, line := range strings.Split(string(source), "\n") {
		if row, ok := strings.CutPrefix(line, "//\t"); ok && strings.Count(row, " | ") == 3 && !strings.HasPrefix(row, "type | ") {
			documented = append(documented, row)
		}
	}
	rows := notifications.Table()
	if len(documented) != len(rows) {
		t.Fatalf("doc.go lists %d types, the catalogue has %d", len(documented), len(rows))
	}
	for i, row := range rows {
		if documented[i] != row.DocRow() {
			t.Errorf("doc.go, row %d:\n  %s\nthe code:\n  %s", i+1, documented[i], row.DocRow())
		}
	}
}

// What the contract promises about the stream and the policy promises about
// retention are constants here; a test that shortens one must not hide a change
// to the other.
func TestPromisedIntervals(t *testing.T) {
	t.Parallel()
	if notifications.HeartbeatEvery != 15*time.Second {
		t.Errorf("heartbeat every %s; the contract says 15 seconds", notifications.HeartbeatEvery)
	}
	if notifications.RetentionMonths != 12 {
		t.Errorf("read notifications are kept %d months; docs/policies/data-retention.md says 12", notifications.RetentionMonths)
	}
	if notifications.MaxStreamsPerUser != 8 {
		t.Errorf("an account may hold %d streams; the contract (api/src/notifications.yaml) says eight", notifications.MaxStreamsPerUser)
	}
	policy, err := os.ReadFile("../../docs/policies/data-retention.md")
	if err != nil {
		t.Fatalf("reading the retention policy: %v", err)
	}
	if !strings.Contains(string(policy), "notifications 12 months") {
		t.Error("docs/policies/data-retention.md no longer says \"notifications 12 months\": bring retentionMonths in line with it")
	}
}
