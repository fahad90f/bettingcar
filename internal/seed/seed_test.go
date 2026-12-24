package seed_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/seed"
)

// demoDir is the demo as it is checked in.
const demoDir = "../../seed/demo"

// smallDemo returns a directory with the same inventory and manifest in which the
// plates of every lot but the acceptance lot are replaced by small pictures. All of
// them go through every step of the media pipeline; the small ones only have fewer
// pixels to render, which is nearly all of the time a seed takes, and with the race
// detector many times that.
func smallDemo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	var manifest struct {
		Lots, Submissions map[string]struct {
			Images []struct{ File string }
		}
	}
	readDemo(t, "media/manifest.json", &manifest)
	files := []string{"inventory.json", "media/manifest.json"}
	var small []string
	for _, entries := range []map[string]struct{ Images []struct{ File string } }{manifest.Lots, manifest.Submissions} {
		for key, entry := range entries {
			for _, image := range entry.Images {
				if key == "24" {
					files = append(files, "media/"+image.File)
				} else {
					small = append(small, "media/"+image.File)
				}
			}
		}
	}
	write := func(name string, content []byte) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range files {
		content, err := os.ReadFile(filepath.Join(demoDir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		write(name, content)
	}
	slices.Sort(small)
	for i, name := range small {
		if _, err := os.Stat(filepath.Join(demoDir, filepath.FromSlash(name))); err != nil {
			t.Fatalf("the manifest lists a plate that is not there: %v", err)
		}
		picture := image.NewGray(image.Rect(0, 0, 400, 300))
		draw.Draw(picture, picture.Bounds(), image.NewUniform(color.Gray{Y: uint8(i)}), image.Point{}, draw.Src)
		var encoded bytes.Buffer
		if err := jpeg.Encode(&encoded, picture, nil); err != nil {
			t.Fatal(err)
		}
		write(name, encoded.Bytes())
	}
	return dir
}

// The inventory as the tests read it: only what they compare with the database.
type demoInventory struct {
	Accounts struct {
		Buyers  []struct{ Email string } `json:"buyers"`
		Sellers []struct {
			Email string
			Team  []struct{ Email string }
		} `json:"sellers"`
		Staff []struct {
			Email string
			Roles []string
		} `json:"staff"`
	} `json:"accounts"`
	Lots []struct {
		Lot   int    `json:"lot"`
		State string `json:"state"`
		Terms struct {
			Opening, Increment int64
			Reserve            *int64
		} `json:"terms"`
		History struct {
			Final, Current *int64
			Bids           int
			Winner, Leader string
			Extensions     int
		} `json:"history"`
		Settlement string            `json:"settlement"`
		Findings   []json.RawMessage `json:"findings"`
	} `json:"lots"`
	Submissions []struct{ Key, Status string } `json:"submissions"`
}

type demoManifest struct {
	Lots, Submissions map[string]struct {
		Images               []json.RawMessage `json:"images"`
		MissingRequiredSlots []string          `json:"missing_required_slots"`
	}
}

func readDemo(t *testing.T, name string, into any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(demoDir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}

// world is the one seeded database every test below reads.
type world struct {
	*testkit.Harness
	dir       string
	inventory demoInventory
	manifest  demoManifest
	result    seed.Result
}

func local(cfg *config.Config) { cfg.Env = config.EnvLocal }

// TestSeed seeds one database and looks at it from every side. The parts that only
// read run side by side; the ones that change something follow, in order.
func TestSeed(t *testing.T) {
	w := &world{Harness: testkit.NewApp(t, testkit.WithConfig(local)), dir: smallDemo(t)}
	readDemo(t, "inventory.json", &w.inventory)
	readDemo(t, "media/manifest.json", &w.manifest)
	var err error
	if w.result, err = seed.Run(t.Context(), w.App, seed.Options{Dir: w.dir}); err != nil {
		t.Fatal(err)
	}
	t.Logf("seeded in %s", w.result.Elapsed)

	t.Run("read", func(t *testing.T) {
		for name, test := range map[string]func(*testing.T, *world){
			"result":              testResult,
			"lots":                testLots,
			"ledger":              testLedger,
			"events":              testEvents,
			"closing example":     testClosingExample,
			"acceptance lot":      testAcceptanceLot,
			"home":                testHome,
			"catalogue":           testCatalogue,
			"nothing leaks":       testNothingLeaks,
			"everything is demo":  testEverythingIsDemo,
			"sign-in":             testSignIn,
			"confidential values": testConfidentialValues,
			"submissions":         testSubmissions,
			"member pages":        testMemberPages,
			"staff work":          testStaffWork,
			"history":             testHistory,
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				test(t, w)
			})
		}
	})
	t.Run("a second run is refused", func(t *testing.T) { testSecondRun(t, w) })
	t.Run("the workers find nothing wrong", func(t *testing.T) { testWorkers(t, w) })
	t.Run("the acceptance bid", func(t *testing.T) { testAcceptanceBid(t, w) })
}

// one reads a single value.
func one[T any](t *testing.T, w *world, sql string, args ...any) T {
	t.Helper()
	var value T
	if err := w.Pool.QueryRow(context.Background(), sql, args...).Scan(&value); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return value
}

func list[T any](t *testing.T, w *world, sql string, args ...any) []T {
	t.Helper()
	rows, err := w.Pool.Query(context.Background(), sql, args...)
	if err == nil {
		var values []T
		if values, err = pgx.CollectRows(rows, pgx.RowTo[T]); err == nil {
			return values
		}
	}
	t.Fatalf("%s: %v", sql, err)
	return nil
}

// dig walks a decoded document: names for objects, numbers for lists.
func dig(t *testing.T, document any, path ...any) any {
	t.Helper()
	for _, step := range path {
		switch at := step.(type) {
		case string:
			object, ok := document.(map[string]any)
			if !ok {
				t.Fatalf("%v: %q is not in an object", path, at)
			}
			document = object[at]
		case int:
			items, ok := document.([]any)
			if !ok || at >= len(items) {
				t.Fatalf("%v: there is no item %d", path, at)
			}
			document = items[at]
		}
	}
	return document
}

func (w *world) member(t *testing.T, email string) *testkit.Client {
	t.Helper()
	return w.SignIn(t, testkit.User{ID: w.userID(t, email), Email: email})
}

func (w *world) userID(t *testing.T, email string) uuid.UUID {
	t.Helper()
	return one[uuid.UUID](t, w, `SELECT id FROM users WHERE email = $1`, email)
}

func minorOf(whole int64) int64 { return whole * 100 }

func amountOf(whole int64) string { return strconv.FormatInt(whole, 10) + ".00" }

func testResult(t *testing.T, w *world) {
	images := 0
	for _, group := range []map[string]struct {
		Images               []json.RawMessage `json:"images"`
		MissingRequiredSlots []string          `json:"missing_required_slots"`
	}{w.manifest.Lots, w.manifest.Submissions} {
		for _, entry := range group {
			images += len(entry.Images)
		}
	}
	bids := 0
	for _, lot := range w.inventory.Lots {
		bids += lot.History.Bids
	}
	if w.result.Lots != len(w.inventory.Lots) || w.result.Submissions != len(w.inventory.Submissions) ||
		w.result.Images != images || w.result.Bids != bids {
		t.Errorf("the seed reports %d lots, %d submissions, %d images and %d bids; the inventory has %d, %d, %d and %d",
			w.result.Lots, w.result.Submissions, w.result.Images, w.result.Bids,
			len(w.inventory.Lots), len(w.inventory.Submissions), images, bids)
	}
	if got := one[int](t, w, `SELECT count(*) FROM media_assets WHERE purpose = 'listing_photo' AND is_illustrative AND credit_author IS NOT NULL
	                          AND metadata_stripped AND status IN ('published', 'ready')`); got != images {
		t.Errorf("%d processed, credited illustrations are stored, want %d", got, images)
	}
	accounts := one[int](t, w, `SELECT count(*) FROM users`)
	if len(w.result.Accounts) != accounts {
		t.Errorf("the seed lists %d accounts of %d", len(w.result.Accounts), accounts)
	}
}

// Every lot has a page that conforms to the contract (the client checks each
// response against it), in the phase the inventory gives it.
func testLots(t *testing.T, w *world) {
	phases := map[string]string{"live": "live", "upcoming": "upcoming"}
	for _, lot := range w.inventory.Lots {
		page := w.GET(t, "/v1/lots/"+strconv.Itoa(lot.Lot)).RequireStatus(t, http.StatusOK).JSON
		id := dig(t, page, "auction_id").(string)
		phase, open := phases[lot.State]
		if !open {
			phase = "closed"
		}
		if got := dig(t, page, "state", "phase"); got != phase {
			t.Errorf("lot %d is %v, want %s", lot.Lot, got, phase)
		}
		result := dig(t, page, "state", "result")
		if want := any(lot.State); !open && result != want || open && result != nil {
			t.Errorf("lot %d has the result %v, want %s", lot.Lot, result, lot.State)
		}
		if dig(t, page, "is_demo") != true {
			t.Errorf("lot %d is not marked as demo", lot.Lot)
		}
		if got := len(dig(t, page, "condition", "findings").([]any)); got != len(lot.Findings) {
			t.Errorf("lot %d shows %d findings, want %d", lot.Lot, got, len(lot.Findings))
		}
		if got, want := dig(t, page, "media", "total").(json.Number).String(), len(w.manifest.Lots[strconv.Itoa(lot.Lot)].Images); got != strconv.Itoa(want) {
			t.Errorf("lot %d shows %s images, want %d", lot.Lot, got, want)
		}
		for i, finding := range dig(t, page, "condition", "findings").([]any) {
			if dig(t, finding, "marker") == nil || dig(t, finding, "context") == nil {
				t.Errorf("lot %d: finding %d is not located on an image", lot.Lot, i+1)
			}
		}
		for _, path := range []string{"/state", "/bids", "/questions"} {
			w.GET(t, "/v1/auctions/"+id+path).RequireStatus(t, http.StatusOK)
		}
	}
	// A rendition a page links to can be fetched.
	page := w.GET(t, "/v1/lots/24").JSON
	picture := w.GET(t, dig(t, page, "media", "cover", "sources", 0, "url").(string)).RequireStatus(t, http.StatusOK)
	if got := picture.Header.Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("the cover is served as %q", got)
	}
}

// The ledger of every lot ends at the amount, the count and the bidder the
// inventory states.
func testLedger(t *testing.T, w *world) {
	for _, lot := range w.inventory.Lots {
		var row struct {
			count, extensions int
			current, opening  *int64
			increment         int64
			leader, result    *string
			settlement        *string
		}
		err := w.Pool.QueryRow(context.Background(), `
			SELECT a.bid_count, a.extension_count, a.current_bid_minor, a.opening_minor, a.increment_minor,
			       split_part(u.email::text, '.', 1), o.result, s.status
			FROM auctions a
			LEFT JOIN users u ON u.id = a.leader_user_id
			LEFT JOIN auction_outcomes o ON o.auction_id = a.id
			LEFT JOIN settlements s ON s.auction_id = a.id
			WHERE a.lot_number = $1`, lot.Lot).Scan(&row.count, &row.extensions, &row.current, &row.opening, &row.increment,
			&row.leader, &row.result, &row.settlement)
		if err != nil {
			t.Fatalf("lot %d: %v", lot.Lot, err)
		}
		highest, bidder := lot.History.Final, lot.History.Winner
		if highest == nil {
			highest = lot.History.Current
		}
		if bidder == "" {
			bidder = lot.History.Leader
		}
		if row.count != lot.History.Bids || row.extensions != lot.History.Extensions {
			t.Errorf("lot %d has %d bids and %d extensions, want %d and %d", lot.Lot, row.count, row.extensions, lot.History.Bids, lot.History.Extensions)
		}
		if (row.current == nil) != (highest == nil) || row.current != nil && *row.current != minorOf(*highest) {
			t.Errorf("lot %d stands at %v, want %v", lot.Lot, row.current, highest)
		}
		if got := value(row.leader); got != bidder {
			t.Errorf("lot %d is led by %q, want %q", lot.Lot, got, bidder)
		}
		if got := value(row.settlement); got != lot.Settlement {
			t.Errorf("the settlement of lot %d is %q, want %q", lot.Lot, got, lot.Settlement)
		}

		amounts := list[int64](t, w, `SELECT b.amount_minor FROM bids b JOIN auctions a ON a.id = b.auction_id WHERE a.lot_number = $1 ORDER BY b.seq`, lot.Lot)
		if len(amounts) != lot.History.Bids {
			t.Errorf("lot %d has %d rows in the ledger, want %d", lot.Lot, len(amounts), lot.History.Bids)
		}
		for i, amount := range amounts {
			if i == 0 && amount < minorOf(lot.Terms.Opening) || i > 0 && amount < amounts[i-1]+minorOf(lot.Terms.Increment) {
				t.Errorf("lot %d: bid %d of %d does not respect the increment", lot.Lot, i+1, amount)
			}
		}
		// Every accepted bid has its quote, its command and its audit entry.
		for what, sql := range map[string]string{
			"quotes":        `SELECT count(*) FROM bids b JOIN bid_quotes q ON q.id = b.quote_id AND q.consumed_at = b.accepted_at AND q.amount_minor = b.amount_minor`,
			"commands":      `SELECT count(*) FROM bids b JOIN bid_commands c ON c.bid_id = b.id AND c.status = 'accepted' AND c.decided_at = b.accepted_at`,
			"audit entries": `SELECT count(*) FROM bids b JOIN audit_log l ON l.action = 'bid.accepted' AND l.target_id = b.id::text AND l.occurred_at = b.accepted_at`,
		} {
			if got := one[int](t, w, sql+` JOIN auctions a ON a.id = b.auction_id WHERE a.lot_number = $1`, lot.Lot); got != lot.History.Bids {
				t.Errorf("lot %d has %d %s for %d bids", lot.Lot, got, what, lot.History.Bids)
			}
		}
	}
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// There is one event per auction version, in order, each holding the state as it was
// then.
func testEvents(t *testing.T, w *world) {
	if broken := list[int](t, w, `
		SELECT a.lot_number FROM auctions a
		WHERE (SELECT count(*) FROM auction_events e WHERE e.auction_id = a.id) <> a.version - 1
		   OR (SELECT max(version) FROM auction_events e WHERE e.auction_id = a.id) <> a.version`); len(broken) > 0 {
		t.Errorf("lots %v do not have an event for every version", broken)
	}
	if broken := list[int](t, w, `
		SELECT DISTINCT a.lot_number FROM auctions a
		JOIN auction_events e ON e.auction_id = a.id JOIN auction_events p ON p.auction_id = a.id AND p.version = e.version - 1
		WHERE e.occurred_at <= p.occurred_at`); len(broken) > 0 {
		t.Errorf("the events of lots %v are out of order", broken)
	}
	if broken := list[string](t, w, `
		SELECT a.lot_number || ' v' || e.version FROM auctions a JOIN auction_events e ON e.auction_id = a.id
		WHERE (e.payload->>'version')::bigint <> e.version
		   OR e.payload->>'phase' <> CASE e.type WHEN 'published' THEN 'upcoming' WHEN 'closed' THEN 'closed' ELSE 'live' END
		   OR (e.payload->>'server_time')::timestamptz <> e.occurred_at`); len(broken) > 0 {
		t.Errorf("events that do not hold the state of their moment: %v", broken)
	}
	if early := list[int](t, w, `SELECT lot_number FROM auctions WHERE published_at >= starts_at OR published_at > now()`); len(early) > 0 {
		t.Errorf("lots %v were published too late", early)
	}
}

// Lot 18 is the published closing example.
func testClosingExample(t *testing.T, w *world) {
	rows, err := w.Pool.Query(context.Background(), `
		SELECT extract(epoch FROM b.accepted_at - a.scheduled_ends_at)::int, extract(epoch FROM b.ends_at_after - a.scheduled_ends_at)::int, b.extended
		FROM bids b JOIN auctions a ON a.id = b.auction_id WHERE a.lot_number = 18 ORDER BY b.seq DESC LIMIT 3`)
	if err != nil {
		t.Fatal(err)
	}
	type late struct {
		At, Deadline int
		Extended     bool
	}
	got, err := pgx.CollectRows(rows, pgx.RowToStructByPos[late])
	if err != nil {
		t.Fatal(err)
	}
	// Deadline 18:00:00: 17:59:45 moves it to 18:01:45, 18:01:30 to 18:03:30.
	if got[0] != (late{90, 210, true}) || got[1] != (late{-15, 105, true}) || got[2].Extended {
		t.Errorf("the last three bids, newest first: %+v", got)
	}
}

func testAcceptanceLot(t *testing.T, w *world) {
	page := w.GET(t, "/v1/lots/24").RequireStatus(t, http.StatusOK).JSON
	for path, want := range map[string]any{
		"phase": "live", "reserve_status": "reserve_met",
		"opening_bid.amount": "7900000.00", "increment.amount": "25000.00", "current_bid.amount": "8450000.00",
		"min_next_bid.amount": "8475000.00", "bid_count": json.Number("14"),
	} {
		steps := []any{"state"}
		for _, step := range strings.Split(path, ".") {
			steps = append(steps, step)
		}
		if got := dig(t, page, steps...); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
	if got := dig(t, page, "title"); got != "2022 Honda Civic RS" {
		t.Errorf("the title is %v", got)
	}
	left := time.Until(one[time.Time](t, w, `SELECT ends_at FROM auctions WHERE lot_number = 24`))
	if left < 25*time.Hour+50*time.Minute || left > 26*time.Hour+time.Minute {
		t.Errorf("lot 24 closes in %s, want about 26 hours", left)
	}
	ayesha := w.member(t, "ayesha.buyer@demo.alder.example")
	me := ayesha.GET(t, "/v1/auctions/"+dig(t, page, "auction_id").(string)+"/me").RequireStatus(t, http.StatusOK).JSON
	if dig(t, me, "can_bid") != true || dig(t, me, "my_alias") != nil || dig(t, me, "my_bid_count") != json.Number("0") {
		t.Errorf("ayesha on lot 24: %v", me)
	}
}

func testHome(t *testing.T, w *world) {
	home := w.GET(t, "/v1/home").RequireStatus(t, http.StatusOK).JSON
	if dig(t, home, "featured", "lot_number") != json.Number("24") || dig(t, home, "featured_reason") != "live" {
		t.Errorf("the featured lot is %v (%v)", dig(t, home, "featured", "lot_number"), dig(t, home, "featured_reason"))
	}
	states := map[string]int{}
	for _, lot := range w.inventory.Lots {
		states[lot.State]++
	}
	closed := len(w.inventory.Lots) - states["live"] - states["upcoming"]
	for section, want := range map[string]int{"ending_soon": states["live"], "upcoming": states["upcoming"], "recent_results": closed} {
		if got := len(dig(t, home, section).([]any)); got != want {
			t.Errorf("%s holds %d lots, want %d", section, got, want)
		}
	}
	if first := dig(t, home, "ending_soon", 0); dig(t, first, "lot_number") != json.Number("29") || dig(t, first, "extended") != true {
		t.Errorf("the lot ending first is %v, extended %v; want lot 29 in its extension", dig(t, first, "lot_number"), dig(t, first, "extended"))
	}
}

func testCatalogue(t *testing.T, w *world) {
	want := map[string][]int{}
	for _, lot := range w.inventory.Lots {
		view := lot.State
		if view != "live" && view != "upcoming" {
			view = "results"
		}
		want[view] = append(want[view], lot.Lot)
	}
	for view, lots := range want {
		page := w.GET(t, "/v1/auctions?view="+view).RequireStatus(t, http.StatusOK).JSON
		var got []int
		for _, card := range dig(t, page, "items").([]any) {
			number, _ := strconv.Atoi(dig(t, card, "lot_number").(json.Number).String())
			got = append(got, number)
			if dig(t, card, "cover") == nil {
				t.Errorf("the card of lot %d has no cover", number)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, lots) {
			t.Errorf("the %s view holds the lots %v, want %v", view, got, lots)
		}
		facets := w.GET(t, "/v1/auctions/facets?view="+view).RequireStatus(t, http.StatusOK).JSON
		if dig(t, facets, "total") != json.Number(strconv.Itoa(len(lots))) {
			t.Errorf("the facets of %s count %v lots, want %d", view, dig(t, facets, "total"), len(lots))
		}
		for _, facet := range []string{"makes", "cities", "body_types", "fuel_types", "transmissions", "reserve_statuses"} {
			if len(dig(t, facets, facet).([]any)) == 0 {
				t.Errorf("the %s view has no %s to filter by", view, facet)
			}
		}
	}
	diesel := w.GET(t, "/v1/auctions?view=upcoming&fuel_type=diesel&q=cruiser").RequireStatus(t, http.StatusOK).JSON
	if got := dig(t, diesel, "page", "total"); got != json.Number("1") {
		t.Errorf("searching for a diesel cruiser finds %v lots", got)
	}
}

var anyUUID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// No public response holds a reserve, a full chassis or registration number, or
// anything about the people behind the demo.
func testNothingLeaks(t *testing.T, w *world) {
	visitor := w.NewClient()
	var paths []string
	for _, view := range []string{"live", "upcoming", "results"} {
		paths = append(paths, "/v1/auctions?view="+view, "/v1/auctions/facets?view="+view)
	}
	paths = append(paths, "/v1/home", "/v1/meta")
	byLot := map[int][]string{}
	for _, lot := range w.inventory.Lots {
		id := one[uuid.UUID](t, w, `SELECT id FROM auctions WHERE lot_number = $1`, lot.Lot).String()
		byLot[lot.Lot] = []string{"/v1/lots/" + strconv.Itoa(lot.Lot), "/v1/auctions/" + id + "/state", "/v1/auctions/" + id + "/bids", "/v1/auctions/" + id + "/questions"}
		paths = append(paths, byLot[lot.Lot]...)
	}

	forbidden := list[string](t, w, `
		SELECT DISTINCT lower(secret) FROM (
		  SELECT email::text FROM users UNION SELECT phone_e164 FROM users UNION SELECT ltrim(phone_e164, '+') FROM users
		  UNION SELECT display_name FROM users UNION SELECT legal_name FROM users
		  UNION SELECT address_line FROM bidder_profiles UNION SELECT address_line FROM seller_profiles
		  UNION SELECT pickup_address_private FROM listings UNION SELECT id::text FROM users) s(secret)
		WHERE secret IS NOT NULL`)
	forbidden = append(forbidden, "demxaldra", "dem-1", "dem1", "@demo.alder.example", "00000-0", "demo inspector")
	for _, path := range paths {
		body := strings.ToLower(string(visitor.GET(t, path).RequireStatus(t, http.StatusOK).Body))
		blanked := anyUUID.ReplaceAllString(body, "<id>")
		for _, secret := range forbidden {
			text := blanked
			if anyUUID.MatchString(secret) {
				text = body
			}
			if strings.Contains(text, secret) {
				t.Errorf("%s contains %q", path, secret)
			}
		}
	}

	// A reserve may equal an amount somebody bid. Anywhere else it must not appear.
	for _, lot := range w.inventory.Lots {
		if lot.Terms.Reserve == nil {
			continue
		}
		bid := one[bool](t, w, `SELECT EXISTS (SELECT 1 FROM bids b JOIN auctions a ON a.id = b.auction_id
		                        WHERE a.lot_number = $1 AND b.amount_minor = $2)`, lot.Lot, minorOf(*lot.Terms.Reserve))
		for _, path := range byLot[lot.Lot] {
			if bid && strings.HasSuffix(path, "/bids") {
				continue
			}
			body := string(visitor.GET(t, path).Body)
			for _, form := range []string{amountOf(*lot.Terms.Reserve), strconv.FormatInt(minorOf(*lot.Terms.Reserve), 10)} {
				if strings.Contains(body, `"`+form+`"`) || strings.Contains(body, ":"+form) {
					t.Errorf("%s contains the reserve %s", path, form)
				}
			}
			if strings.Contains(body, "reserve_minor") {
				t.Errorf("%s names the reserve", path)
			}
		}
	}
}

func testEverythingIsDemo(t *testing.T, w *world) {
	if kind, err := config.DatabaseKind(context.Background(), w.Pool); err != nil || kind != config.EnvironmentKindDemo {
		t.Errorf("the database is marked %q (%v)", kind, err)
	}
	production := w.Config
	production.Env = config.EnvProduction
	if err := production.CheckDatabase(context.Background(), w.Pool); !errors.Is(err, config.ErrDemoDatabase) {
		t.Errorf("a production process would accept the database: %v", err)
	}
	for what, sql := range map[string]string{
		"accounts": `SELECT count(*) FROM users WHERE NOT is_demo OR email::text NOT LIKE '%@demo.alder.example'`,
		"listings": `SELECT count(*) FROM listings WHERE NOT is_demo`,
		"auctions": `SELECT count(*) FROM auctions WHERE NOT is_demo`,
		"phones":   `SELECT count(*) FROM users WHERE phone_e164 NOT LIKE '+92300000%'`,
		"emails":   `SELECT count(*) FROM email_messages WHERE to_address::text NOT LIKE '%@demo.alder.example'`,
		"sessions": `SELECT count(*) FROM sessions WHERE user_agent = 'alder seed'`,
	} {
		if got := one[int](t, w, sql); got != 0 {
			t.Errorf("%d %s are not what demo data has to be", got, what)
		}
	}
}

// A member signs in with the documented password; staff only through the demo
// sign-in.
func testSignIn(t *testing.T, w *world) {
	for _, email := range []string{"ayesha.buyer@demo.alder.example", "dealer@demo.alder.example", "new.buyer@demo.alder.example"} {
		visitor := w.NewClient()
		visitor.POST(t, "/v1/auth/sign-in", map[string]any{"email": email, "password": seed.Password}).RequireStatus(t, http.StatusOK)
		if got := dig(t, visitor.GET(t, "/v1/me").RequireStatus(t, http.StatusOK).JSON, "email"); got != email {
			t.Errorf("signed in as %v, want %s", got, email)
		}
	}
	hashes := list[string](t, w, `SELECT password_hash FROM users WHERE password_hash IS NOT NULL`)
	if len(slices.Compact(slices.Sorted(slices.Values(hashes)))) != len(hashes) || !strings.HasPrefix(hashes[0], "$argon2id$") {
		t.Error("the members' passwords do not each have an Argon2id hash with a salt of its own")
	}
	visitor := w.NewClient()
	if got := visitor.POST(t, "/v1/auth/sign-in", map[string]any{"email": "admin@demo.alder.example", "password": seed.Password}).Status; got != http.StatusUnauthorized {
		t.Errorf("a member of staff signed in with the members' password: %d", got)
	}
	for _, staff := range w.inventory.Accounts.Staff {
		visitor := w.NewClient()
		answer := visitor.POST(t, "/v1/dev/demo-login", map[string]any{"email": staff.Email}).RequireStatus(t, http.StatusOK).JSON
		if dig(t, answer, "mfa_verified") != true || len(dig(t, answer, "staff_roles").([]any)) != len(staff.Roles) {
			t.Errorf("%s: %v", staff.Email, answer)
		}
		visitor.GET(t, "/v1/admin/overview").RequireStatus(t, http.StatusOK)
	}
	listed := w.GET(t, "/v1/dev/demo-accounts").RequireStatus(t, http.StatusOK).JSON
	if got := len(dig(t, listed, "sellers").([]any)); got != len(w.inventory.Accounts.Sellers) {
		t.Errorf("%d sellers are listed among the demo accounts, want %d", got, len(w.inventory.Accounts.Sellers))
	}
}

// The confidential columns hold what the domains would have stored: ciphertext bound
// to its row and a blind index of the same value.
func testConfidentialValues(t *testing.T, w *world) {
	for _, column := range []struct{ table, column, key, purpose string }{
		{"listings", "vin", "id", "vin"},
		{"listings", "registration_no", "id", "registration_no"},
		{"bidder_profiles", "national_id", "user_id", "national_id"},
		{"seller_profiles", "national_id", "user_id", "national_id"},
		{"payout_destinations", "iban", "id", "iban"},
	} {
		rows, err := w.Pool.Query(context.Background(), fmt.Sprintf(`SELECT %s, %s_encrypted, %s_hmac FROM %s`,
			column.key, column.column, column.column, column.table))
		if err != nil {
			t.Fatal(err)
		}
		type sealed struct {
			ID                uuid.UUID
			Ciphertext, Index []byte
		}
		stored, err := pgx.CollectRows(rows, pgx.RowToStructByPos[sealed])
		if err != nil || len(stored) == 0 {
			t.Fatalf("%s: %d rows, %v", column.table, len(stored), err)
		}
		for _, row := range stored {
			plain, err := w.Keyring.Decrypt(row.Ciphertext, testkit.FieldAAD(column.table, column.column, row.ID))
			if err != nil {
				t.Errorf("%s.%s of %s cannot be read: %v", column.table, column.column, row.ID, err)
				continue
			}
			if string(w.Keyring.BlindIndex(column.purpose, string(plain))) != string(row.Index) {
				t.Errorf("%s.%s of %s has another value's index", column.table, column.column, row.ID)
			}
		}
	}
}

func testSubmissions(t *testing.T, w *world) {
	reviewer := w.member(t, "reviewer@demo.alder.example")
	sellers := map[string]string{
		"draft_corolla": "sana.seller@demo.alder.example", "submitted_picanto": "nadia.seller@demo.alder.example",
		"changes_brv": "kamran.seller@demo.alder.example", "approved_mghs": "dealer@demo.alder.example",
	}
	for _, submission := range w.inventory.Submissions {
		images := len(w.manifest.Submissions[submission.Key].Images)
		id := one[uuid.UUID](t, w, `
			SELECT l.id FROM listings l JOIN users u ON u.id = l.seller_user_id
			WHERE u.email = $1 AND l.status = $2 AND NOT EXISTS (SELECT 1 FROM auctions a WHERE a.listing_id = l.id)`,
			sellers[submission.Key], submission.Status).String()
		view := w.member(t, sellers[submission.Key]).GET(t, "/v1/seller/listings/"+id).RequireStatus(t, http.StatusOK).JSON

		missing := dig(t, view, "completeness", "sections", "photos", "missing").([]any)
		want := w.manifest.Submissions[submission.Key].MissingRequiredSlots
		if len(missing) != len(want) {
			t.Errorf("%s lacks the photographs %v, want %v", submission.Key, missing, want)
		}
		if complete := dig(t, view, "completeness", "complete"); complete != (submission.Status != "draft") {
			t.Errorf("%s: complete = %v: %v", submission.Key, complete, dig(t, view, "completeness"))
		}
		// Only an approved listing has published photographs.
		published := one[int](t, w, `SELECT count(*) FROM media_assets WHERE listing_id = $1 AND status = 'published'`, id)
		if want := map[bool]int{true: images}[submission.Status == "approved"]; published != want {
			t.Errorf("%s has %d published photographs, want %d", submission.Key, published, want)
		}
		if submission.Status != "draft" {
			reviewer.GET(t, "/v1/admin/listings/"+id).RequireStatus(t, http.StatusOK)
		}
		if submission.Status == "changes_requested" {
			if text := fmt.Sprint(dig(t, view, "reviews")); !strings.Contains(text, "odometer photograph is out of focus") {
				t.Errorf("the review does not mention the odometer photograph: %s", text)
			}
			if got := one[string](t, w, `SELECT alt_text FROM media_assets WHERE listing_id = $1 AND slot = 'odometer'`, id); !strings.Contains(got, "out of focus") {
				t.Errorf("the odometer photograph under review is %q", got)
			}
		}
	}
}

// The private pages of the demo's people have something to show, and every response
// conforms to the contract.
func testMemberPages(t *testing.T, w *world) {
	filled := func(client *testkit.Client, who, path string) {
		t.Helper()
		page := client.GET(t, path).RequireStatus(t, http.StatusOK).JSON
		if len(dig(t, page, "items").([]any)) == 0 {
			t.Errorf("%s of %s is empty", path, who)
		}
	}
	ayesha := w.member(t, "ayesha.buyer@demo.alder.example")
	for _, path := range []string{"/v1/me/wins", "/v1/me/bids", "/v1/me/watchlist", "/v1/me/saved-searches", "/v1/me/viewing-requests", "/v1/me/notifications"} {
		filled(ayesha, "ayesha", path)
	}
	for _, path := range []string{"/v1/me/overview", "/v1/me/bidder-profile", "/v1/me/notification-preferences"} {
		ayesha.GET(t, path).RequireStatus(t, http.StatusOK)
	}
	for _, email := range list[string](t, w, `SELECT DISTINCT u.email::text FROM users u JOIN settlements s ON u.id IN (s.buyer_user_id, s.seller_user_id)`) {
		party := w.member(t, email)
		for _, id := range list[uuid.UUID](t, w, `SELECT s.id FROM settlements s JOIN users u ON u.id IN (s.buyer_user_id, s.seller_user_id) WHERE u.email = $1`, email) {
			sale := party.GET(t, "/v1/me/settlements/"+id.String()).RequireStatus(t, http.StatusOK).JSON
			for _, invoice := range list[uuid.UUID](t, w, `
				SELECT i.id FROM invoices i JOIN settlements s ON s.id = i.settlement_id
				WHERE s.id = $1 AND i.kind = $2`, id, map[any]string{"buyer": "buyer_invoice", "seller": "seller_statement"}[dig(t, sale, "role")]) {
				party.GET(t, "/v1/me/invoices/"+invoice.String()).RequireStatus(t, http.StatusOK)
			}
		}
	}
	dealer := w.member(t, "dealer@demo.alder.example")
	filled(dealer, "the dealer", "/v1/seller/listings")
	filled(dealer, "the dealer", "/v1/seller/sales")
	filled(dealer, "the dealer", "/v1/seller/team")
	if dig(t, dealer.GET(t, "/v1/seller/payout-destination").RequireStatus(t, http.StatusOK).JSON, "active") == nil {
		t.Error("the dealer has no active payout destination")
	}
	for _, id := range list[uuid.UUID](t, w, `SELECT listing_id FROM auctions a JOIN users u ON u.id = a.seller_user_id WHERE u.email = 'sana.seller@demo.alder.example'`) {
		sana := w.member(t, "sana.seller@demo.alder.example")
		for _, path := range []string{"", "/questions", "/viewing-requests", "/media", "/preview"} {
			sana.GET(t, "/v1/seller/listings/"+id.String()+path).RequireStatus(t, http.StatusOK)
		}
	}
}

// The operations area has one open item of every kind, made like the real ones.
func testStaffWork(t *testing.T, w *world) {
	admin := w.member(t, "admin@demo.alder.example")
	overview := admin.GET(t, "/v1/admin/overview").RequireStatus(t, http.StatusOK).JSON
	for queue, want := range map[string]string{
		"seller_reviews": "1", "bidder_reviews": "1", "listing_reviews": "1", "questions_to_moderate": "1", "reports": "1",
		"suspicious_bidding": "1", "disputes": "1", "default_reviews": "1", "pending_approvals": "1", "settlement_exceptions": "0",
	} {
		if got := dig(t, overview, "queues", queue); got != json.Number(want) {
			t.Errorf("%s = %v, want %s", queue, got, want)
		}
	}
	for signal, count := range dig(t, overview, "health").(map[string]any) {
		if count != json.Number("0") {
			t.Errorf("the health signal %s is raised: %v", signal, count)
		}
	}
	for _, path := range []string{"/v1/admin/cases", "/v1/admin/approvals", "/v1/admin/bidding-flags", "/v1/admin/settlements", "/v1/admin/auctions",
		"/v1/admin/listings", "/v1/admin/questions", "/v1/admin/bidder-profiles", "/v1/admin/seller-profiles", "/v1/admin/payout-destinations",
		"/v1/admin/users", "/v1/admin/audit-log"} {
		page := admin.GET(t, path).RequireStatus(t, http.StatusOK).JSON
		items := dig(t, page, "items").([]any)
		if len(items) == 0 {
			t.Errorf("%s is empty", path)
		}
		// Whatever has a page of its own is opened, for the contract to check.
		if strings.HasSuffix(path, "/cases") || strings.HasSuffix(path, "/settlements") || strings.HasSuffix(path, "/approvals") {
			for _, item := range items {
				admin.GET(t, path+"/"+dig(t, item, "id").(string)).RequireStatus(t, http.StatusOK)
			}
		}
	}
	if got := one[int](t, w, `SELECT lot_number FROM bidding_flags f JOIN auctions a ON a.id = f.auction_id JOIN cases c ON c.id = f.case_id AND c.type = 'suspicious_bidding'`); got != 37 {
		t.Errorf("the suspicious-bidding flag is on lot %d, want 37", got)
	}
	if got := one[int](t, w, `SELECT count(*) FROM dual_approvals WHERE status = 'approved' AND decided_by <> requested_by AND executed_at IS NOT NULL AND expires_at > decided_at`); got != 3 {
		t.Errorf("%d payout destinations went through a recorded two-person approval, want 3", got)
	}
}

func testHistory(t *testing.T, w *world) {
	// (Reading a record needs none, and the other tests read as staff meanwhile.)
	if got := one[int](t, w, `SELECT count(*) FROM audit_log WHERE actor_kind = 'staff' AND coalesce(reason, '') = '' AND action !~ '(viewed|accessed)$'`); got != 0 {
		t.Errorf("%d staff actions carry no reason", got)
	}
	if got := one[int](t, w, `SELECT count(*) FROM audit_log WHERE occurred_at > clock_timestamp()`); got != 0 {
		t.Errorf("%d audit entries are dated in the future", got)
	}
	// Notifications were delivered, dated like what they tell about, and the old ones
	// have been read.
	if got := one[int](t, w, `SELECT count(*) FROM jobs WHERE status <> 'done'`); got != 0 {
		t.Errorf("%d jobs are left", got)
	}
	if oldest := one[time.Time](t, w, `SELECT min(created_at) FROM notifications`); time.Since(oldest) < 30*24*time.Hour {
		t.Errorf("the oldest notification is from %s", oldest)
	}
	if unread, read := one[int](t, w, `SELECT count(*) FROM notifications WHERE read_at IS NULL`), one[int](t, w, `SELECT count(*) FROM notifications WHERE read_at IS NOT NULL`); unread == 0 || read == 0 {
		t.Errorf("%d notifications are unread and %d read; both should exist", unread, read)
	}
	if got := one[int](t, w, `SELECT count(*) FROM email_messages WHERE status <> 'captured'`); got != 0 {
		t.Errorf("%d emails were not captured", got)
	}
	// Nobody bid before they had accepted the terms, or watched before they had an
	// account.
	for what, sql := range map[string]string{
		"bids before their terms":                        `SELECT count(*) FROM bids b JOIN terms_acceptances t ON t.user_id = b.bidder_user_id AND t.terms_version_id = b.terms_version_id WHERE t.accepted_at > b.accepted_at`,
		"watchlist entries of a time before the account": `SELECT count(*) FROM watchlist w JOIN users u ON u.id = w.user_id WHERE w.created_at < u.created_at`,
		"steps done in the future":                       `SELECT count(*) FROM handover_steps WHERE completed_at > now()`,
		"payouts before their destination":               `SELECT count(*) FROM settlements s JOIN payout_destinations p ON p.id = s.payout_destination_id WHERE p.activated_at > s.payout_released_at`,
		"listings approved before their submission":      `SELECT count(*) FROM listings WHERE approved_at <= submitted_at OR submitted_at <= created_at OR frozen_at <= approved_at`,
		"photographs published before the approval":      `SELECT count(*) FROM media_assets m JOIN listings l ON l.id = m.listing_id WHERE m.published_at < l.approved_at`,
	} {
		if got := one[int](t, w, sql); got != 0 {
			t.Errorf("%d %s", got, what)
		}
	}
}

func testSecondRun(t *testing.T, w *world) {
	before := one[int](t, w, `SELECT count(*) FROM users`)
	if _, err := seed.Run(t.Context(), w.App, seed.Options{Dir: w.dir}); !errors.Is(err, seed.ErrNotEmpty) || !strings.Contains(err.Error(), "make demo-reset") {
		t.Errorf("a second run: %v", err)
	}
	if after := one[int](t, w, `SELECT count(*) FROM users`); after != before {
		t.Errorf("the refused run changed the number of accounts from %d to %d", before, after)
	}
}

// The workers run over the seeded database as they would after `make demo-reset`.
func testWorkers(t *testing.T, w *world) {
	live := list[int](t, w, `SELECT lot_number FROM auctions WHERE status = 'live' AND ends_at > clock_timestamp() + interval '5 seconds' ORDER BY 1`)
	if len(live) < 7 {
		t.Fatalf("only the lots %v are live", live)
	}
	cases := one[int](t, w, `SELECT count(*) FROM cases`)
	w.RunJobs(t)
	if failed := list[string](t, w, `SELECT kind || ': ' || coalesce(last_error, '') FROM jobs WHERE status IN ('failed', 'dead')`); len(failed) > 0 {
		t.Errorf("jobs failed: %v", failed)
	}
	if still := list[int](t, w, `SELECT lot_number FROM auctions WHERE status = 'live' AND ends_at > clock_timestamp() AND lot_number = ANY($1) ORDER BY 1`, live); !slices.Equal(still, live) {
		t.Errorf("the lots %v were live and %v still are", live, still)
	}
	if after := one[int](t, w, `SELECT count(*) FROM cases`); after != cases {
		t.Errorf("the workers opened %d more cases", after-cases)
	}
	if open := one[int](t, w, `SELECT count(*) FROM payment_discrepancies`); open != 0 {
		t.Errorf("reconciliation found %d disagreements with the payment provider", open)
	}
}

// The demo buyer places the bid the demonstration is about.
func testAcceptanceBid(t *testing.T, w *world) {
	ayesha := w.member(t, "ayesha.buyer@demo.alder.example")
	auction := "/v1/auctions/" + one[uuid.UUID](t, w, `SELECT id FROM auctions WHERE lot_number = 24`).String()
	quote := ayesha.POST(t, auction+"/bid-quotes", map[string]any{"amount": "8475000"}).RequireStatus(t, http.StatusCreated).JSON
	if got := dig(t, quote, "total", "amount"); got != "8559750.00" {
		t.Errorf("the total is %v", got)
	}
	bid := ayesha.POST(t, auction+"/bids", map[string]any{"quote_id": dig(t, quote, "quote_id"), "amount": "8475000"},
		testkit.WithHeader("Idempotency-Key", uuid.NewString())).RequireStatus(t, http.StatusCreated).JSON
	if dig(t, bid, "bid", "seq") != json.Number("15") || dig(t, bid, "state", "current_bid", "amount") != "8475000.00" {
		t.Errorf("the bid: %v", bid)
	}
	next := one[int](t, w, `SELECT nextval('lot_number_seq')::int`)
	if next != 44 {
		t.Errorf("the next lot staff draft would be %d, want 44", next)
	}
}

// Anywhere but in a local process in demo mode nothing is written, not even the
// marker.
func TestSeedRefusesOtherEnvironments(t *testing.T) {
	t.Parallel()
	for name, adjust := range map[string]func(*config.Config){
		"another environment": func(cfg *config.Config) { cfg.Env = config.EnvTest },
		"demo mode off":       func(cfg *config.Config) { cfg.Env, cfg.DemoMode = config.EnvLocal, false },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := testkit.NewApp(t, testkit.WithConfig(adjust))
			if _, err := seed.Run(t.Context(), h.App, seed.Options{Dir: demoDir}); !errors.Is(err, seed.ErrNotLocal) {
				t.Errorf("the seed answered %v", err)
			}
			if kind, err := config.DatabaseKind(t.Context(), h.Pool); err != nil || kind != "" {
				t.Errorf("the database was marked %q (%v)", kind, err)
			}
			var accounts int
			if err := h.Pool.QueryRow(t.Context(), `SELECT count(*) FROM users`).Scan(&accounts); err != nil || accounts != 0 {
				t.Errorf("%d accounts were created (%v)", accounts, err)
			}
		})
	}
	deployed := config.ForTest()
	deployed.Env = config.EnvProduction
	if err := seed.CheckEnvironment(deployed); !errors.Is(err, seed.ErrNotLocal) {
		t.Errorf("production: %v", err)
	}
}

// An inventory that cannot be read stops the seed before it writes anything.
func TestSeedNeedsItsInventory(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithConfig(local))
	if _, err := seed.Run(t.Context(), h.App, seed.Options{Dir: t.TempDir()}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the seed answered %v", err)
	}
	if kind, err := config.DatabaseKind(t.Context(), h.Pool); err != nil || kind != "" {
		t.Errorf("the database was marked %q (%v)", kind, err)
	}
}

func TestRecreateDatabase(t *testing.T) {
	t.Parallel()
	db := testkit.NewDB(t)
	cfg := config.ForTest()
	cfg.DatabaseURL = db.URL
	if err := seed.RecreateDatabase(t.Context(), cfg); !errors.Is(err, seed.ErrNotLocal) {
		t.Errorf("outside the local environment: %v", err)
	}
	cfg.Env = config.EnvLocal
	elsewhere := cfg
	elsewhere.DatabaseURL = "postgres://alder:secret@db.example.com:5432/alder"
	if err := seed.RecreateDatabase(t.Context(), elsewhere); !errors.Is(err, seed.ErrNotLocalDatabase) {
		t.Errorf("on another host: %v", err)
	}
	tables := func(ctx context.Context) (n int) {
		conn, err := pgx.Connect(ctx, db.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close(ctx) }()
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if tables(t.Context()) == 0 {
		t.Fatal("the database has no tables to begin with")
	}
	if err := seed.RecreateDatabase(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	if n := tables(t.Context()); n != 0 {
		t.Errorf("the recreated database has %d tables", n)
	}
}
