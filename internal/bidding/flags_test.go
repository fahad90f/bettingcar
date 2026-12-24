package bidding_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/bidding"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// bidFrom places a bid that has to be accepted from a given address and browser,
// and returns the id of its row in the ledger.
func (b buyer) bidFrom(t testing.TB, h *testkit.Harness, auction uuid.UUID, minor int64, address, browser string) uuid.UUID {
	t.Helper()
	from := []testkit.RequestOption{testkit.WithHeader("X-Forwarded-For", address), testkit.WithHeader("User-Agent", browser)}
	quote := b.client.POST(t, auctionPath(auction, "/bid-quotes"), map[string]any{"amount": amount(minor)}, from...).
		RequireStatus(t, http.StatusCreated)
	b.client.POST(t, auctionPath(auction, "/bids"), map[string]any{"quote_id": field[string](t, quote, "quote_id"), "amount": amount(minor)},
		append(from, testkit.WithHeader("Idempotency-Key", newKey()))...).RequireStatus(t, http.StatusCreated)
	var id uuid.UUID
	if err := h.Pool.QueryRow(testCtx, `SELECT id FROM bids WHERE auction_id = $1 AND amount_minor = $2`, auction, minor).Scan(&id); err != nil {
		t.Fatalf("the accepted bid is not in the ledger: %v", err)
	}
	return id
}

func analyse(t testing.TB, h *testkit.Harness, engine *bidding.Module, bid uuid.UUID) {
	t.Helper()
	if err := engine.AnalyseBid(testCtx, bid); err != nil {
		t.Fatalf("analysing bid %s: %v", bid, err)
	}
}

// aged makes accounts a month old: everything the kit creates is new, which one
// of the rules looks at.
func aged(t testing.TB, h *testkit.Harness, buyers ...buyer) {
	t.Helper()
	for _, b := range buyers {
		if _, err := h.Pool.Exec(testCtx, `UPDATE users SET created_at = now() - interval '30 days' WHERE id = $1`, b.ID); err != nil {
			t.Fatal(err)
		}
	}
}

type flagRow struct {
	ID       uuid.UUID
	Rule     string
	Subjects []uuid.UUID
	Evidence string
	Status   string
	Case     *uuid.UUID
}

func flagsOf(t testing.TB, h *testkit.Harness, auction uuid.UUID) []flagRow {
	t.Helper()
	rows, err := h.Pool.Query(testCtx, `
		SELECT id, rule_code, subject_user_ids, evidence::text, status, case_id FROM bidding_flags WHERE auction_id = $1 ORDER BY created_at, id`, auction)
	if err != nil {
		t.Fatal(err)
	}
	flags, err := pgx.CollectRows(rows, pgx.RowToStructByPos[flagRow])
	if err != nil {
		t.Fatal(err)
	}
	return flags
}

// fingerprint sums up every table the analysis has no business writing to.
func fingerprint(t testing.TB, h *testkit.Harness) string {
	t.Helper()
	var sum strings.Builder
	for _, table := range []string{"auctions", "bids", "auction_bidders", "auction_events", "auction_outcomes", "bid_commands", "bid_quotes",
		"users", "bidder_profiles", "seller_profiles", "sessions", "listings", "settlements", "dual_approvals", "notifications", "email_messages"} {
		var hash string
		if err := h.Pool.QueryRow(testCtx, `SELECT coalesce(md5(string_agg(r::text, '|' ORDER BY r::text)), '') FROM `+table+` r`).Scan(&hash); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		sum.WriteString(table + "=" + hash + "\n")
	}
	return sum.String()
}

// flagScene is a lot with bidders a month old, for one scenario.
type flagScene struct {
	h       *testkit.Harness
	engine  *bidding.Module
	auction testkit.Auction
	seller  testkit.User
	buyers  []buyer
	price   int64
	last    uuid.UUID
}

// bid places the next bid on the lot.
func (s *flagScene) bid(t *testing.T, who int, address, browser string) {
	t.Helper()
	s.last = s.buyers[who].bidFrom(t, s.h, s.auction.ID, s.price, address, browser)
	s.price += incrementMinor
}

func exec(t testing.TB, h *testkit.Harness, sql string, args ...any) {
	t.Helper()
	if _, err := h.Pool.Exec(testCtx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// Every rule finds its pattern, once, and leaves alone what only looks like it.
// An address and a browser of one's own are written a1, b1 and so on.
func TestSuspicionRules(t *testing.T) {
	t.Parallel()
	const a1, a2, a3, a4 = "10.1.0.1", "10.1.0.2", "10.1.0.3", "10.1.0.4"
	const b1, b2, b3, b4 = "Browser/1", "Browser/2", "Browser/3", "Browser/4"

	// iban gives an account a payout destination on a bank account.
	iban := func(t *testing.T, s *flagScene, user testkit.User, number string) {
		exec(t, s.h, `
			INSERT INTO payout_destinations (seller_user_id, bank_name, account_title, iban_encrypted, iban_hmac, iban_last4)
			VALUES ($1, 'Test Bank', 'Test', '\x00', $2, '0000')`, user.ID, []byte(number))
	}
	for _, tt := range []struct {
		name    string
		buyers  int
		arrange func(t *testing.T, s *flagScene)
		// want lists the rules raised, and the bidders each is about by number;
		// -1 is the seller.
		want map[string][]int
	}{
		{"strangers bidding from their own homes", 3, func(t *testing.T, s *flagScene) {
			s.bid(t, 0, a1, b1)
			s.bid(t, 1, a2, b2)
			s.bid(t, 2, a3, b3)
		}, nil},
		{"one bidder coming back again and again", 2, func(t *testing.T, s *flagScene) {
			s.bid(t, 0, a1, b1)
			s.bid(t, 1, a2, b2)
			s.bid(t, 0, a1, b1)
			s.bid(t, 1, a2, b2)
			s.bid(t, 0, a3, b1)
		}, nil},

		{"two accounts at one address", 2, func(t *testing.T, s *flagScene) {
			s.bid(t, 0, a1, b1)
			s.bid(t, 1, a1, b2)
		}, map[string][]int{"shared_address": {0, 1}}},
		{"two accounts at one address, written as IPv4-mapped IPv6", 2, func(t *testing.T, s *flagScene) {
			s.bid(t, 0, a1, b1)
			s.bid(t, 1, "::ffff:"+a1, b2)
		}, map[string][]int{"shared_address": {0, 1}}},

		{"two accounts with one unusual browser", 2, func(t *testing.T, s *flagScene) {
			s.bid(t, 0, a1, b1)
			s.bid(t, 1, a2, b1)
		}, map[string][]int{"shared_device": {0, 1}}},
		{"a browser everybody uses", 4, func(t *testing.T, s *flagScene) {
			// Four accounts have bid with it, on this lot and on another.
			other, _ := liveLot(t, s.h, testkit.AuctionOptions{})
			for i := 2; i < 4; i++ {
				s.h.AcceptTerms(t, s.buyers[i].User, other)
				s.buyers[i].bidFrom(t, s.h, other.ID, openingMinor+int64(i)*incrementMinor, fmt.Sprintf("10.9.0.%d", i), b1)
			}
			s.bid(t, 0, a1, b1)
			s.bid(t, 1, a2, b1)
		}, nil},

		{"a bid from where the seller signs in", 2, func(t *testing.T, s *flagScene) {
			home := s.h.SignIn(t, s.seller).IP.String()
			s.bid(t, 0, home, b1)
		}, map[string][]int{"seller_shared_address": {0, -1}}},
		{"a bid from where the seller signed in long ago", 1, func(t *testing.T, s *flagScene) {
			home := s.h.SignIn(t, s.seller).IP.String()
			exec(t, s.h, `UPDATE sessions SET created_at = now() - interval '200 days' WHERE user_id = $1`, s.seller.ID)
			s.bid(t, 0, home, b1)
		}, nil},
		{"a bid with the seller's browser", 1, func(t *testing.T, s *flagScene) {
			s.h.SignIn(t, s.seller)
			exec(t, s.h, `UPDATE sessions SET user_agent = $2 WHERE user_id = $1`, s.seller.ID, b1)
			s.bid(t, 0, a1, b1)
		}, map[string][]int{"seller_shared_device": {0, -1}}},
		{"a browser everybody uses, the seller too", 4, func(t *testing.T, s *flagScene) {
			s.h.SignIn(t, s.seller)
			exec(t, s.h, `UPDATE sessions SET user_agent = $2 WHERE user_id = $1`, s.seller.ID, b1)
			for i := range 4 {
				s.bid(t, i, fmt.Sprintf("10.2.0.%d", i+1), b1)
			}
		}, nil},

		{"two accounts trading six bids", 2, func(t *testing.T, s *flagScene) {
			for i := range 6 {
				s.bid(t, i%2, []string{a1, a2}[i%2], []string{b1, b2}[i%2])
			}
		}, map[string][]int{"alternating_bidders": {0, 1}}},
		{"two accounts trading five bids", 2, func(t *testing.T, s *flagScene) {
			for i := range 5 {
				s.bid(t, i%2, []string{a1, a2}[i%2], []string{b1, b2}[i%2])
			}
		}, nil},
		{"a third bidder among them", 3, func(t *testing.T, s *flagScene) {
			for _, i := range []int{0, 1, 0, 2, 0, 1, 0, 1, 2, 1, 0} {
				s.bid(t, i, []string{a1, a2, a3}[i], []string{b1, b2, b3}[i])
			}
		}, nil},

		{"four bids in minutes from accounts made this week", 2, func(t *testing.T, s *flagScene) {
			exec(t, s.h, `UPDATE users SET created_at = now() - interval '6 days' WHERE id = ANY($1)`, []uuid.UUID{s.buyers[0].ID, s.buyers[1].ID})
			for i := range 4 {
				s.bid(t, i%2, []string{a1, a2}[i%2], []string{b1, b2}[i%2])
			}
		}, map[string][]int{"new_account_burst": {0, 1}}},
		{"three bids from accounts made this week", 2, func(t *testing.T, s *flagScene) {
			exec(t, s.h, `UPDATE users SET created_at = now() WHERE id = ANY($1)`, []uuid.UUID{s.buyers[0].ID, s.buyers[1].ID})
			for i := range 3 {
				s.bid(t, i%2, []string{a1, a2}[i%2], []string{b1, b2}[i%2])
			}
		}, nil},
		{"four bids in minutes, one of the two accounts new", 2, func(t *testing.T, s *flagScene) {
			exec(t, s.h, `UPDATE users SET created_at = now() WHERE id = $1`, s.buyers[0].ID)
			for i := range 5 {
				s.bid(t, i%2, []string{a1, a2}[i%2], []string{b1, b2}[i%2])
			}
		}, nil},

		{"two accounts with one identity number", 2, func(t *testing.T, s *flagScene) {
			exec(t, s.h, `UPDATE bidder_profiles SET national_id_hmac = (SELECT national_id_hmac FROM bidder_profiles WHERE user_id = $1) WHERE user_id = $2`,
				s.buyers[0].ID, s.buyers[1].ID)
			s.bid(t, 0, a1, b1)
			s.bid(t, 1, a2, b2)
		}, map[string][]int{"shared_identity": {0, 1}}},
		{"a bidder with the seller's identity number", 1, func(t *testing.T, s *flagScene) {
			exec(t, s.h, `UPDATE bidder_profiles SET national_id_hmac = (SELECT national_id_hmac FROM seller_profiles WHERE user_id = $1) WHERE user_id = $2`,
				s.seller.ID, s.buyers[0].ID)
			s.bid(t, 0, a1, b1)
		}, map[string][]int{"shared_identity": {0, -1}}},
		{"one identity number on two lots", 2, func(t *testing.T, s *flagScene) {
			exec(t, s.h, `UPDATE bidder_profiles SET national_id_hmac = (SELECT national_id_hmac FROM bidder_profiles WHERE user_id = $1) WHERE user_id = $2`,
				s.buyers[0].ID, s.buyers[1].ID)
			other, _ := liveLot(t, s.h, testkit.AuctionOptions{})
			s.h.AcceptTerms(t, s.buyers[1].User, other)
			s.buyers[1].bidFrom(t, s.h, other.ID, openingMinor, a2, b2)
			s.bid(t, 0, a1, b1)
		}, nil},
		{"no identity numbers at all", 2, func(t *testing.T, s *flagScene) {
			exec(t, s.h, `UPDATE bidder_profiles SET national_id_hmac = NULL`)
			s.bid(t, 0, a1, b1)
			s.bid(t, 1, a2, b2)
		}, nil},

		{"two bidders paid into one bank account", 2, func(t *testing.T, s *flagScene) {
			iban(t, s, s.buyers[0].User, "PK00TEST01")
			iban(t, s, s.buyers[1].User, "PK00TEST01")
			s.bid(t, 0, a1, b1)
			s.bid(t, 1, a2, b2)
		}, map[string][]int{"shared_payout": {0, 1}}},
		{"a bidder paid into the seller's bank account", 1, func(t *testing.T, s *flagScene) {
			iban(t, s, s.buyers[0].User, "PK00TEST01")
			iban(t, s, s.seller, "PK00TEST01")
			s.bid(t, 0, a1, b1)
		}, map[string][]int{"shared_payout": {0, -1}}},
		{"bank accounts of their own", 2, func(t *testing.T, s *flagScene) {
			iban(t, s, s.buyers[0].User, "PK00TEST01")
			iban(t, s, s.buyers[1].User, "PK00TEST02")
			iban(t, s, s.seller, "PK00TEST03")
			s.bid(t, 0, a1, b1)
			s.bid(t, 1, a2, b2)
		}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := testkit.NewApp(t)
			engine, _ := newEngine(h)
			s := &flagScene{h: h, engine: engine, price: openingMinor}
			s.auction, s.seller = liveLot(t, h, testkit.AuctionOptions{})
			for range tt.buyers {
				s.buyers = append(s.buyers, newBuyer(t, h, s.auction))
			}
			aged(t, h, s.buyers...)
			tt.arrange(t, s)

			before := fingerprint(t, h)
			// The jobs of every bid, then the last one again, as a retried job
			// would: a pattern is flagged once.
			rows, err := h.Pool.Query(testCtx, `SELECT id FROM bids WHERE auction_id = $1 ORDER BY seq`, s.auction.ID)
			if err != nil {
				t.Fatal(err)
			}
			bids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			if err != nil {
				t.Fatal(err)
			}
			for _, bid := range append(bids, s.last) {
				analyse(t, h, engine, bid)
			}
			if after := fingerprint(t, h); after != before {
				t.Errorf("the analysis changed something it only looks at\nbefore:\n%s\nafter:\n%s", before, after)
			}

			got := map[string][]uuid.UUID{}
			for _, flag := range flagsOf(t, h, s.auction.ID) {
				if _, twice := got[flag.Rule]; twice {
					t.Errorf("%s was raised more than once", flag.Rule)
				}
				got[flag.Rule] = flag.Subjects
				if flag.Status != "open" || flag.Case == nil {
					t.Errorf("flag = %+v, want it open and in a case", flag)
				}
				// Evidence is about the pattern. It holds no address and no
				// browser, and neither does the case.
				for _, mark := range []string{"10.1.0", "10.2.0", "198.18", "Browser/", "PK00TEST"} {
					if strings.Contains(flag.Evidence, mark) {
						t.Errorf("the evidence of %s contains %q: %s", flag.Rule, mark, flag.Evidence)
					}
				}
			}
			if len(got) != len(tt.want) {
				t.Fatalf("rules raised: %v, want %v", got, tt.want)
			}
			for rule, who := range tt.want {
				var subjects []uuid.UUID
				for _, i := range who {
					if i < 0 {
						subjects = append(subjects, s.seller.ID)
					} else {
						subjects = append(subjects, s.buyers[i].ID)
					}
				}
				slices.SortFunc(subjects, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
				if !slices.Equal(got[rule], subjects) {
					t.Errorf("%s is about %v, want %v", rule, got[rule], subjects)
				}
			}
			if n := count(t, h, `SELECT count(*) FROM cases WHERE type = 'suspicious_bidding' AND opened_by_kind = 'system' AND status = 'open'`); n != int64(len(tt.want)) {
				t.Errorf("%d cases were opened, want %d", n, len(tt.want))
			}
		})
	}
}

// Many accounts of one burst are one matter for review, not one for every account
// that joins it.
func TestABurstIsFlaggedOnce(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine, _ := newEngine(h)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	for i := range 9 {
		bidder := newBuyer(t, h, auction)
		analyse(t, h, engine, bidder.bidFrom(t, h, auction.ID, openingMinor+int64(i)*incrementMinor, fmt.Sprintf("10.3.0.%d", i+1), fmt.Sprintf("Browser/%d", i)))
	}
	flags := flagsOf(t, h, auction.ID)
	if len(flags) != 1 || flags[0].Rule != "new_account_burst" || len(flags[0].Subjects) != 4 {
		t.Fatalf("nine new accounts in one burst raised %d flags: %+v", len(flags), flags)
	}
	if n := count(t, h, `SELECT count(*) FROM cases`); n != 1 {
		t.Errorf("%d cases were opened for one burst", n)
	}
}

// caseOf returns the one case of a flag.
func caseOf(t testing.TB, h *testkit.Harness, auction uuid.UUID, rule string) uuid.UUID {
	t.Helper()
	for _, flag := range flagsOf(t, h, auction) {
		if flag.Rule == rule && flag.Case != nil {
			return *flag.Case
		}
	}
	t.Fatalf("there is no %s flag with a case", rule)
	return uuid.Nil
}

func resolveCase(t testing.TB, client *testkit.Client, id uuid.UUID, body map[string]any) *testkit.Response {
	t.Helper()
	return client.POST(t, "/v1/admin/cases/"+id.String()+"/resolve", with(body, "reason", "Both accounts were contacted and explained themselves."))
}

// Whatever several rules find about the same accounts on the same lot goes into
// the one case that is open about them. Other accounts, and the same accounts on
// another lot, are other matters; and so is a new pattern after a decision.
func TestOneOpenCasePerSubject(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine, _ := newEngine(h)
	compliance, _ := staffClient(t, h, authz.RoleCompliance)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	other, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal, chand := newBuyer(t, h, auction), newBuyer(t, h, auction), newBuyer(t, h, auction)
	aged(t, h, alice, bilal, chand)
	const address = "10.4.0.1"

	// The same address and the same unusual browser: two rules, one case.
	analyse(t, h, engine, alice.bidFrom(t, h, auction.ID, openingMinor, address, "Browser/1"))
	analyse(t, h, engine, bilal.bidFrom(t, h, auction.ID, openingMinor+incrementMinor, address, "Browser/1"))
	first := caseOf(t, h, auction.ID, "shared_address")
	if second := caseOf(t, h, auction.ID, "shared_device"); second != first {
		t.Errorf("two patterns of the same two accounts are in two cases")
	}
	// Another account at the address: other subjects, other cases.
	analyse(t, h, engine, chand.bidFrom(t, h, auction.ID, openingMinor+2*incrementMinor, address, "Browser/3"))
	if n := count(t, h, `SELECT count(*) FROM cases`); n != 3 {
		t.Errorf("%d cases after a third account appeared, want one for each pair", n)
	}
	// The same pair on another lot.
	for i, b := range []buyer{alice, bilal} {
		h.AcceptTerms(t, b.User, other)
		analyse(t, h, engine, b.bidFrom(t, h, other.ID, openingMinor+int64(i)*incrementMinor, address, fmt.Sprintf("Browser/%d", 5+i)))
	}
	if caseOf(t, h, other.ID, "shared_address") == first {
		t.Errorf("two lots share one case")
	}

	// The first case is decided. A pattern found afterwards opens a new one, and
	// the next pattern joins that one instead of opening a third.
	resolveCase(t, compliance, first, map[string]any{"resolution_code": "no_action"}).RequireStatus(t, http.StatusOK)
	exec(t, h, `UPDATE bidder_profiles SET national_id_hmac = (SELECT national_id_hmac FROM bidder_profiles WHERE user_id = $1) WHERE user_id = $2`, alice.ID, bilal.ID)
	analyse(t, h, engine, alice.bidFrom(t, h, auction.ID, openingMinor+3*incrementMinor, "10.4.0.7", "Browser/7"))
	second := caseOf(t, h, auction.ID, "shared_identity")
	if second == first {
		t.Fatal("a new pattern was put into a case that is closed")
	}
	for _, user := range []testkit.User{alice.User, bilal.User} {
		exec(t, h, `INSERT INTO payout_destinations (seller_user_id, bank_name, account_title, iban_encrypted, iban_hmac, iban_last4)
			VALUES ($1, 'Test Bank', 'Test', '\x00', '\x01', '0000')`, user.ID)
	}
	analyse(t, h, engine, bilal.bidFrom(t, h, auction.ID, openingMinor+4*incrementMinor, "10.4.0.8", "Browser/8"))
	if third := caseOf(t, h, auction.ID, "shared_payout"); third != second {
		t.Errorf("the next pattern opened a case of its own although one about the same accounts is open")
	}
	// What was decided stays decided.
	for _, flag := range flagsOf(t, h, auction.ID) {
		if want := *flag.Case == first; (flag.Status == "reviewed") != want {
			t.Errorf("flag %s is %s", flag.Rule, flag.Status)
		}
	}
}

// A pattern found while a member of staff is closing the case about the same
// accounts must not slip into the case that is just being closed, where nobody
// would ever look at it, and it must not hold up the bidding on the lot.
func TestAFlagRaisedWhileItsCaseIsResolved(t *testing.T) {
	t.Parallel()
	// The analysis runs into the resolution either while its consequences are
	// being carried out or when all that is missing is the commit.
	for _, stage := range []string{"while accounts are being suspended", "just before the commit"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			h := testkit.NewApp(t)
			engine, _ := newEngine(h)
			auction, _ := liveLot(t, h, testkit.AuctionOptions{})
			alice, bilal, chand := newBuyer(t, h, auction), newBuyer(t, h, auction), newBuyer(t, h, auction)
			aged(t, h, alice, bilal, chand)
			analyse(t, h, engine, alice.bidFrom(t, h, auction.ID, openingMinor, "10.5.0.1", "Browser/1"))
			analyse(t, h, engine, bilal.bidFrom(t, h, auction.ID, openingMinor+incrementMinor, "10.5.0.1", "Browser/2"))
			closing := caseOf(t, h, auction.ID, "shared_address")
			exec(t, h, `UPDATE bidder_profiles SET national_id_hmac = (SELECT national_id_hmac FROM bidder_profiles WHERE user_id = $1) WHERE user_id = $2`, alice.ID, bilal.ID)
			next := alice.bidFrom(t, h, auction.ID, openingMinor+2*incrementMinor, "10.5.0.3", "Browser/3")

			reached, held := make(chan struct{}), make(chan struct{})
			release := sync.OnceFunc(func() { close(held) })
			var wg sync.WaitGroup
			defer func() { release(); wg.Wait() }()
			pause := func() { close(reached); <-held }

			// The resolution, by the engine's own resolver, with a suspension that
			// takes its time.
			resolver := bidding.New(h.Deps)
			resolver.SetAccountSuspender(suspenderFunc(func(context.Context, pgx.Tx, []uuid.UUID, uuid.UUID, string) error {
				if stage == "while accounts are being suspended" {
					pause()
				}
				return nil
			}))
			cases := casework.New()
			cases.RegisterResolver(casework.TypeSuspiciousBidding, resolver.CaseResolvers()[casework.TypeSuspiciousBidding])
			reviewer := h.Staff(t, authz.RoleCompliance)
			wg.Go(func() {
				err := pg.InTx(testCtx, h.Pool, func(tx pgx.Tx) error {
					_, err := cases.Resolve(testCtx, tx, closing, casework.ResolveInput{By: reviewer.ID, Code: "suspend_accounts", Reason: "Reviewed; one person."})
					if stage == "just before the commit" {
						pause()
					}
					return err
				})
				if err != nil {
					t.Errorf("resolving the case: %v", err)
				}
			})
			<-reached

			analysed := make(chan error, 1)
			go func() { analysed <- engine.AnalyseBid(testCtx, next) }()
			waitForLockOr(t, h, analysed)
			answered := make(chan struct{})
			wg.Go(func() {
				defer close(answered)
				chand.bidFrom(t, h, auction.ID, openingMinor+3*incrementMinor, "10.5.0.4", "Browser/4")
			})
			select {
			case <-answered:
			case <-time.After(5 * time.Second):
				t.Error("a bid has to wait until the review of an earlier one is done")
			}
			release()
			wg.Wait()
			if err := <-analysed; err != nil {
				t.Fatalf("the analysis failed: %v", err)
			}
			if n := count(t, h, `
				SELECT count(*) FROM bidding_flags f JOIN cases c ON c.id = f.case_id
				WHERE f.status = 'open' AND c.status IN ('resolved', 'dismissed')`); n != 0 {
				t.Errorf("%d open flags are in a closed case: nobody will ever be asked to look at them", n)
			}
			if caseOf(t, h, auction.ID, "shared_identity") == closing {
				t.Error("the new pattern is in the case that was being closed")
			}
		})
	}
}

// The same holds for an account that is locked by something else, such as its
// suspension in another matter: the analysis waits, the bidding does not.
func TestAnalysisWaitingForAnAccountHoldsNobodyUp(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine, _ := newEngine(h)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal, chand := newBuyer(t, h, auction), newBuyer(t, h, auction), newBuyer(t, h, auction)
	aged(t, h, alice, bilal, chand)
	alice.bidFrom(t, h, auction.ID, openingMinor, "10.8.0.1", "Browser/1")
	last := bilal.bidFrom(t, h, auction.ID, openingMinor+incrementMinor, "10.8.0.1", "Browser/2")

	holder, err := h.Pool.Begin(testCtx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(testCtx) }()
	if _, err := holder.Exec(testCtx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, bilal.ID); err != nil {
		t.Fatal(err)
	}
	analysed, answered := make(chan error, 1), make(chan struct{})
	go func() { analysed <- engine.AnalyseBid(testCtx, last) }()
	waitForLockOr(t, h, analysed)
	go func() {
		defer close(answered)
		chand.bidFrom(t, h, auction.ID, openingMinor+2*incrementMinor, "10.8.0.3", "Browser/3")
	}()
	select {
	case <-answered:
	case <-time.After(5 * time.Second):
		t.Error("a bid waits behind an analysis that waits for somebody else's account")
	}
	if err := holder.Rollback(testCtx); err != nil {
		t.Fatal(err)
	}
	<-answered
	if err := <-analysed; err != nil {
		t.Fatal(err)
	}
	if flags := flagsOf(t, h, auction.ID); len(flags) != 1 {
		t.Errorf("flags = %+v", flags)
	}
}

// suspenderFunc adapts a function to bidding.AccountSuspender.
type suspenderFunc func(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID, by uuid.UUID, reason string) error

func (f suspenderFunc) SuspendAccounts(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID, by uuid.UUID, reason string) error {
	return f(ctx, tx, userIDs, by, reason)
}

// waitForLockOr waits until something in the database waits for a lock, or until
// done delivers (and puts the value back).
func waitForLockOr(t testing.TB, h *testkit.Harness, done chan error) {
	t.Helper()
	deadline := time.Now().Add(eventWait)
	for lockWaiters(h) == 0 {
		select {
		case err := <-done:
			done <- err
			return
		case <-time.After(2 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("nothing is waiting for a lock")
		}
	}
}

// Two workers analyse bids of the same accounts at the same moment.
func TestConcurrentAnalysisRaisesEachFlagOnce(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, withPool(40))
	engine, _ := newEngine(h)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	aged(t, h, alice, bilal)
	bids := []uuid.UUID{
		alice.bidFrom(t, h, auction.ID, openingMinor, "10.6.0.1", "Browser/1"),
		bilal.bidFrom(t, h, auction.ID, openingMinor+incrementMinor, "10.6.0.1", "Browser/1"),
	}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() { analyse(t, h, engine, bids[i%2]) })
	}
	wg.Wait()
	flags := flagsOf(t, h, auction.ID)
	if len(flags) != 2 || *flags[0].Case != *flags[1].Case || count(t, h, `SELECT count(*) FROM cases`) != 1 {
		t.Fatalf("flags = %+v", flags)
	}
}

// Each outcome of a review does what it says and nothing more: bids stay in the
// ledger, the auction runs on, and accounts are touched only by suspend_accounts.
func TestResolvingSuspiciousBidding(t *testing.T) {
	t.Parallel()

	setUp := func(t *testing.T) (*testkit.Harness, testkit.Auction, []buyer, uuid.UUID) {
		h := testkit.NewApp(t)
		auction, _ := liveLot(t, h, testkit.AuctionOptions{})
		pair := []buyer{newBuyer(t, h, auction), newBuyer(t, h, auction)}
		aged(t, h, pair...)
		for i, b := range pair {
			b.bidFrom(t, h, auction.ID, openingMinor+int64(i)*incrementMinor, "10.7.0.1", fmt.Sprintf("Browser/%d", i))
		}
		// The whole way: the worker runs the jobs the bids left behind.
		h.RunJobs(t)
		if flags := flagsOf(t, h, auction.ID); len(flags) != 1 {
			t.Fatalf("flags = %+v, want the shared address", flags)
		}
		return h, auction, pair, caseOf(t, h, auction.ID, "shared_address")
	}
	warnings := func(t *testing.T, h *testkit.Harness, user testkit.User) int64 {
		return count(t, h, `SELECT count(*) FROM email_messages WHERE template = 'bidding_warning' AND user_id = $1 AND to_address = $2`, user.ID, user.Email)
	}
	untouched := func(t *testing.T, h *testkit.Harness, auction testkit.Auction, pair []buyer) {
		t.Helper()
		l := readLedger(t, h, auction.ID)
		if l.Status != "live" || l.Bids != 2 || l.Leader == nil || *l.Leader != pair[1].ID || l.Version != auction.Version+2 || l.Outcomes != 0 {
			t.Errorf("a review changed the auction: %+v", l)
		}
	}
	reviewed := func(t *testing.T, h *testkit.Harness, auction testkit.Auction, want string) {
		t.Helper()
		for _, flag := range flagsOf(t, h, auction.ID) {
			if flag.Status != want {
				t.Errorf("flag %s is %s, want %s", flag.Rule, flag.Status, want)
			}
		}
	}

	for name, body := range map[string]map[string]any{
		"no_action": {"resolution_code": "no_action"},
		"dismissed": {"dismiss": true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, auction, pair, id := setUp(t)
			compliance, _ := staffClient(t, h, authz.RoleCompliance)
			resolveCase(t, compliance, id, body).RequireStatus(t, http.StatusOK)
			reviewed(t, h, auction, "reviewed")
			untouched(t, h, auction, pair)
			for _, b := range pair {
				if warnings(t, h, b.User) != 0 || count(t, h, `SELECT count(*) FROM users WHERE id = $1 AND status = 'active'`, b.ID) != 1 {
					t.Errorf("%s touched an account", name)
				}
			}
			pair[0].mustBid(t, auction.ID, openingMinor+2*incrementMinor)
			requireCode(t, resolveCase(t, compliance, id, body), http.StatusConflict, "case_closed")
		})
	}

	t.Run("warn", func(t *testing.T) {
		t.Parallel()
		h, auction, pair, id := setUp(t)
		compliance, _ := staffClient(t, h, authz.RoleCompliance)
		resolveCase(t, compliance, id, map[string]any{"resolution_code": "warn"}).RequireStatus(t, http.StatusOK)
		reviewed(t, h, auction, "reviewed")
		untouched(t, h, auction, pair)
		for i, b := range pair {
			if n := warnings(t, h, b.User); n != 1 {
				t.Errorf("%d warnings to bidder %d, want 1", n, i)
			}
			// It says nothing about the other account.
			var text string
			if err := h.Pool.QueryRow(testCtx, `SELECT subject || body_text FROM email_messages WHERE template = 'bidding_warning' AND user_id = $1`, b.ID).Scan(&text); err != nil {
				t.Fatal(err)
			}
			other := pair[1-i]
			for _, mark := range []string{other.Email, other.DisplayName, other.ID.String(), "10.7.0.1", "address"} {
				if strings.Contains(text, mark) {
					t.Errorf("the warning mentions %q", mark)
				}
			}
		}
		h.RunJobs(t)
		if n := count(t, h, `SELECT count(*) FROM email_messages WHERE template = 'bidding_warning' AND status = 'captured'`); n != 2 {
			t.Errorf("%d warnings were delivered, want 2", n)
		}
		pair[0].mustBid(t, auction.ID, openingMinor+2*incrementMinor)
	})

	t.Run("suspend_accounts", func(t *testing.T) {
		t.Parallel()
		h, auction, pair, id := setUp(t)
		compliance, _ := staffClient(t, h, authz.RoleCompliance)
		// Bidder approval stands before the decision, and a quote is in hand.
		quoteID := pair[0].quote(t, auction.ID, openingMinor+2*incrementMinor)
		resolveCase(t, compliance, id, map[string]any{"resolution_code": "suspend_accounts"}).RequireStatus(t, http.StatusOK)
		reviewed(t, h, auction, "reviewed")
		untouched(t, h, auction, pair)
		for i, b := range pair {
			if n := count(t, h, `SELECT count(*) FROM users WHERE id = $1 AND status = 'suspended'`, b.ID); n != 1 {
				t.Errorf("bidder %d is not suspended", i)
			}
			if n := count(t, h, `SELECT count(*) FROM sessions WHERE user_id = $1 AND revoked_at IS NULL`, b.ID); n != 0 {
				t.Errorf("bidder %d keeps %d sessions", i, n)
			}
			if n := auditEntries(t, h, "user.suspended", b.ID.String()); n != 1 {
				t.Errorf("%d audit entries for the suspension of bidder %d", n, i)
			}
		}
		requireAnonymousRefusal(t, pair[0].confirm(t, auction.ID, quoteID, openingMinor+2*incrementMinor, newKey()))
		if l := readLedger(t, h, auction.ID); l.Bids != 2 {
			t.Errorf("a suspended account placed a bid: %+v", l)
		}
	})

	t.Run("refused as a whole", func(t *testing.T) {
		t.Parallel()
		h, auction, pair, id := setUp(t)
		compliance, _ := staffClient(t, h, authz.RoleCompliance)
		support, _ := staffClient(t, h, authz.RoleSupport)
		manager, _ := staffClient(t, h, authz.RoleAuctionManager)
		body := map[string]any{"resolution_code": "suspend_accounts"}
		requireCode(t, resolveCase(t, support, id, body), http.StatusForbidden, "forbidden")
		requireCode(t, resolveCase(t, manager, id, body), http.StatusForbidden, "forbidden")
		requireCode(t, resolveCase(t, pair[0].client, id, body), http.StatusForbidden, "forbidden")
		requireCode(t, resolveCase(t, compliance, id, map[string]any{"resolution_code": "mutual_cancel"}), http.StatusUnprocessableEntity, "resolution_not_applicable")
		// One of the accounts joined the staff: a case cannot suspend it, and then
		// it suspends nobody.
		exec(t, h, `INSERT INTO staff_roles (user_id, role) VALUES ($1, 'support')`, pair[1].ID)
		requireCode(t, resolveCase(t, compliance, id, body), http.StatusUnprocessableEntity, "resolution_blocked")
		reviewed(t, h, auction, "open")
		if n := count(t, h, `SELECT count(*) FROM users WHERE status <> 'active'`); n != 0 {
			t.Errorf("a refused resolution suspended %d accounts", n)
		}
	})
}

// What staff see of a flag, and how the lists narrow it down.
func TestFlagViews(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	compliance, _ := staffClient(t, h, authz.RoleCompliance)
	id := raiseSharedAddressFlag(t, h)
	var auction uuid.UUID
	if err := h.Pool.QueryRow(testCtx, `SELECT auction_id FROM bidding_flags WHERE id = $1`, id).Scan(&auction); err != nil {
		t.Fatal(err)
	}
	single := compliance.GET(t, "/v1/admin/bidding-flags/"+id).RequireStatus(t, http.StatusOK)
	if field[string](t, single, "rule_code") != "shared_address" || field[string](t, single, "status") != "open" ||
		field[string](t, single, "auction", "auction_id") != auction.String() || field[string](t, single, "case", "status") != "open" {
		t.Errorf("flag = %s", single.Body)
	}
	aliases := []string{}
	for _, subject := range field[[]any](t, single, "subjects") {
		aliases = append(aliases, as[string](t, at(t, subject, "alias"), "alias"))
	}
	slices.Sort(aliases)
	if !slices.Equal(aliases, []string{"Bidder 1", "Bidder 2"}) {
		t.Errorf("subjects = %v", aliases)
	}
	for query, want := range map[string]int{
		"": 1, "?status=open": 1, "?status=reviewed": 0, "?auction_id=" + auction.String(): 1, "?auction_id=" + uuid.NewString(): 0, "?page=2": 0,
	} {
		list := compliance.GET(t, "/v1/admin/bidding-flags"+query).RequireStatus(t, http.StatusOK)
		if got := len(field[[]any](t, list, "items")); got != want {
			t.Errorf("%q lists %d flags, want %d", query, got, want)
		}
	}
	for _, bad := range []string{"?status=closed", "?auction_id=24", "?page_size=100"} {
		requireCode(t, compliance.GET(t, "/v1/admin/bidding-flags"+bad), http.StatusBadRequest, "validation_failed")
	}
	requireCode(t, compliance.GET(t, "/v1/admin/bidding-flags/"+uuid.NewString()), http.StatusNotFound, "not_found")
	shown := compliance.GET(t, adminPath(auction, "")).RequireStatus(t, http.StatusOK)
	if flags := field[[]any](t, shown, "flags"); len(flags) != 1 || !jsonEqual(t, flags[0], single.JSON) {
		t.Errorf("the auction shows flags %v", flags)
	}
}
