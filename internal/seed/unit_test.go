package seed

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestISODurations(t *testing.T) {
	for text, want := range map[string]time.Duration{
		"P1DT2H30M":    26*time.Hour + 30*time.Minute,
		"-P6DT23H25M":  -(6*24*time.Hour + 23*time.Hour + 25*time.Minute),
		"PT50S":        50 * time.Second,
		"-PT20H":       -20 * time.Hour,
		"P9D":          9 * 24 * time.Hour,
		"-P0DT0H0M10S": -10 * time.Second,
	} {
		if got, err := parseISODuration(text); err != nil || got != want {
			t.Errorf("%s = %s (%v), want %s", text, got, err, want)
		}
	}
	for _, text := range []string{"", "P", "PT", "1D", "P1Y", "P1W", "P1.5D", "PT-5M"} {
		if got, err := parseISODuration(text); err == nil {
			t.Errorf("%q was read as %s", text, got)
		}
	}
}

func TestDemoNumbersHaveTheFormOfRealOnes(t *testing.T) {
	seen := map[string]bool{}
	for number := range 40 {
		iban := demoIBAN("PK", number)
		if len(iban) != 24 || !strings.HasPrefix(iban, "PK") || seen[iban] {
			t.Errorf("%s is not a distinct Pakistani IBAN", iban)
		}
		seen[iban] = true
		// ISO 7064 mod 97-10, as the payout form checks it.
		remainder := 0
		for _, c := range iban[4:] + iban[:4] {
			if c >= 'A' {
				remainder = (remainder*100 + int(c-'A') + 10) % 97
			} else {
				remainder = (remainder*10 + int(c-'0')) % 97
			}
		}
		if remainder != 1 {
			t.Errorf("%s has the wrong check digits", iban)
		}
		if vin := (&listing{number: number}).vin(); len(vin) != 17 || strings.ContainsAny(vin, "IOQ") {
			t.Errorf("%s is not a chassis number", vin)
		}
	}
}

// The plan of every lot of the inventory follows the rules of the bid ledger. The
// database checks the same when the seed writes it; this says what is wrong without
// one.
func TestBidPlans(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	plan := bidPlan{
		lot: 24, count: 14, openingMinor: 790_000_000, incrementMinor: 2_500_000, finalMinor: 845_000_000,
		bidders: []string{"a", "b", "c", "d", "e"}, last: "c",
		startsAt: now.Add(-142 * time.Hour), scheduledEnd: now.Add(26 * time.Hour), until: now.Add(-30 * time.Minute),
		window: 2 * time.Minute, extension: 2 * time.Minute,
	}
	check := func(t *testing.T, p bidPlan) []plannedBid {
		t.Helper()
		bids, err := p.plan()
		if err != nil {
			t.Fatal(err)
		}
		if len(bids) != p.count || bids[0].amountMinor != p.openingMinor || bids[p.count-1].amountMinor != p.finalMinor || bids[p.count-1].bidder != p.last {
			t.Fatalf("the plan runs from %+v to %+v in %d bids", bids[0], bids[len(bids)-1], len(bids))
		}
		for i := 1; i < len(bids); i++ {
			rise := bids[i].amountMinor - bids[i-1].amountMinor
			if rise < p.incrementMinor || rise%p.incrementMinor != 0 {
				t.Errorf("bid %d rises by %d", i+1, rise)
			}
			if bids[i].bidder == bids[i-1].bidder {
				t.Errorf("bid %d: %s outbids themselves", i+1, bids[i].bidder)
			}
			if !bids[i].at.After(bids[i-1].at) {
				t.Errorf("bid %d comes at %s, before the one it beats", i+1, bids[i].at)
			}
		}
		if bids[0].at.Before(p.startsAt) {
			t.Errorf("the first bid comes at %s, before the opening", bids[0].at)
		}
		return bids
	}

	t.Run("a live lot", func(t *testing.T) {
		bids := check(t, plan)
		if last := bids[13].at; !last.Equal(plan.until) {
			t.Errorf("the last bid comes at %s, want %s", last, plan.until)
		}
		again, _ := plan.plan()
		if !slices.Equal(bids, again) {
			t.Error("the same plan gave another history")
		}
		if everyone := everyoneBids([]string{bids[0].bidder}, plan.bidders); everyone {
			t.Error("one bidder counts as everyone")
		}
	})
	t.Run("the closing example", func(t *testing.T) {
		p := plan
		p.scheduledEnd, p.until = now.Add(-48*time.Hour), now.Add(-49*time.Hour)
		p.extensions, p.leads = 2, []time.Duration{15 * time.Second, 15 * time.Second}
		bids := check(t, p)
		// Deadline 18:00:00, bid at 17:59:45 moves it to 18:01:45, bid at 18:01:30.
		if got := bids[12].at.Sub(p.scheduledEnd); got != -15*time.Second {
			t.Errorf("the first late bid comes %s from the deadline", got)
		}
		if got := bids[13].at.Sub(p.scheduledEnd); got != 90*time.Second {
			t.Errorf("the second late bid comes %s from the published deadline, want 1m30s", got)
		}
	})
	t.Run("two accounts trading bids", func(t *testing.T) {
		p := plan
		p.count, p.finalMinor, p.bidders, p.alternating = 6, p.openingMinor+5*p.incrementMinor, []string{"b", "c"}, true
		bids := check(t, p)
		order := make([]string, len(bids))
		for i, bid := range bids {
			order[i] = bid.bidder
		}
		if longestExchange(order) != 6 {
			t.Errorf("the order is %v", order)
		}
	})
	t.Run("plans that cannot be", func(t *testing.T) {
		for name, change := range map[string]func(*bidPlan){
			"an amount between increments": func(p *bidPlan) { p.finalMinor++ },
			"too small a rise":             func(p *bidPlan) { p.finalMinor = p.openingMinor + 3*p.incrementMinor },
			"a last bidder nobody named":   func(p *bidPlan) { p.last = "z" },
			"no time for the bids":         func(p *bidPlan) { p.until = p.startsAt.Add(20 * time.Minute) },
			"a late bid that is not late":  func(p *bidPlan) { p.extensions, p.leads = 1, []time.Duration{5 * time.Minute} },
			"one bidder alone":             func(p *bidPlan) { p.bidders = []string{"c"} },
		} {
			p := plan
			change(&p)
			if _, err := p.plan(); err == nil {
				t.Errorf("%s: the plan was made", name)
			}
		}
	})
}

func TestLocalDatabase(t *testing.T) {
	for url, name := range map[string]string{
		"postgres://alder:secret@127.0.0.1:5432/alder_dev?sslmode=disable": "alder_dev",
		"postgres://alder:secret@localhost/alder_dev":                      "alder_dev",
	} {
		if target, err := localDatabase(url); err != nil || target.Database != name {
			t.Errorf("%s was refused: %v", url, err)
		}
	}
	for _, url := range []string{
		"postgres://alder:secret@db.example.com/alder_dev",
		"postgres://alder:secret@10.0.0.4/alder_dev",
		"postgres://alder:secret@localhost,db.example.com/alder_dev",
		"postgres://alder:secret@localhost/alder_dev?host=db.example.com",
		"postgres://alder:secret@/alder_dev?host=/var/run/postgresql",
		"postgres://alder:secret@localhost/postgres",
		"postgres://alder:secret@localhost/template1",
		"not a url://",
	} {
		target, err := localDatabase(url)
		if err == nil {
			t.Errorf("%s was accepted: %s on %s", url, target.Database, target.Host)
		} else if strings.Contains(err.Error(), "secret") {
			t.Errorf("the refusal repeats the password: %v", err)
		}
	}
}
