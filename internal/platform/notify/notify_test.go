package notify

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/jobs/scratchdb"
)

func TestMain(m *testing.M) { scratchdb.Main(m) }

func outbidNotice(user, auction uuid.UUID) Notice {
	return Notice{
		UserID:    user,
		Type:      Outbid,
		DedupeKey: auction.String() + ":7",
		Link:      "/lots/024-2022-honda-civic-rs",
		Data: map[string]any{
			"auction_id":        auction,
			"lot_number":        24,
			"lot_title":         "2022 Honda Civic RS",
			"current_bid_minor": int64(847500000),
			"currency":          "PKR",
			"ends_at":           time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC),
		},
	}
}

func countJobs(t *testing.T, db *scratchdb.DB) int {
	t.Helper()
	var n int
	if err := db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM jobs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestEnqueueInsertsADispatchJob(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	user, auction := uuid.New(), uuid.New()
	if err := Enqueue(ctx, db.Pool, outbidNotice(user, auction)); err != nil {
		t.Fatal(err)
	}

	var kind, status, dedupeKey string
	var payload []byte
	if err := db.Pool.QueryRow(ctx, `SELECT kind, status, dedupe_key, payload FROM jobs`).
		Scan(&kind, &status, &dedupeKey, &payload); err != nil {
		t.Fatal(err)
	}
	if kind != "notification.dispatch" || status != "queued" {
		t.Fatalf("job kind=%s status=%s", kind, status)
	}
	if want := "notify:" + user.String() + ":outbid:" + auction.String() + ":7"; dedupeKey != want {
		t.Fatalf("dedupe key = %s, want %s", dedupeKey, want)
	}

	got, err := Decode(payload)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got.UserID != user || got.Type != Outbid || got.Link != "/lots/024-2022-honda-civic-rs" {
		t.Fatalf("decoded notice = %+v", got)
	}
	if got.Key() != "outbid:"+auction.String()+":7" {
		t.Fatalf("Key = %s", got.Key())
	}
	if got.Text("auction_id") != auction.String() || got.Text("lot_title") != "2022 Honda Civic RS" {
		t.Fatalf("strings: %q %q", got.Text("auction_id"), got.Text("lot_title"))
	}
	if amount, ok := got.Int64("current_bid_minor"); !ok || amount != 847500000 {
		t.Fatalf("current_bid_minor = %d, %v", amount, ok)
	}
	if lot, ok := got.Int64("lot_number"); !ok || lot != 24 {
		t.Fatalf("lot_number = %d, %v", lot, ok)
	}
	if ends, ok := got.Time("ends_at"); !ok || !ends.Equal(time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC)) {
		t.Fatalf("ends_at = %s, %v", ends, ok)
	}
	if _, ok := got.Int64("lot_title"); ok {
		t.Fatal("Int64 accepted text")
	}
	if _, ok := got.Time("missing"); ok || got.Text("missing") != "" {
		t.Fatal("absent keys must read as absent")
	}
}

func TestAmountsSurviveTheJobExactly(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	const huge = int64(9007199254740993) // not representable as a float64
	n := Notice{
		UserID: uuid.New(), Type: PaymentReceived, DedupeKey: "p1",
		Data: map[string]any{"settlement_id": uuid.New(), "amount_minor": huge, "currency": "PKR"},
	}
	if err := Enqueue(ctx, db.Pool, n); err != nil {
		t.Fatal(err)
	}
	var payload []byte
	if err := db.Pool.QueryRow(ctx, `SELECT payload FROM jobs`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	got, err := Decode(payload)
	if err != nil {
		t.Fatal(err)
	}
	if amount, ok := got.Int64("amount_minor"); !ok || amount != huge {
		t.Fatalf("amount_minor = %d (%v), want %d", amount, ok, huge)
	}
}

// A producer can read back what it put into a notice before it is encoded, with
// the same accessors a handler uses afterwards.
func TestGettersReadUnencodedData(t *testing.T) {
	due := time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)
	n := Notice{Data: map[string]any{
		"total_minor": int64(853475000), "lot_number": 24, "match_count": int32(3),
		"payment_due_at": due, "ratio": 0.5, "lot_title": "2022 Honda Civic RS",
	}}
	for key, want := range map[string]int64{"total_minor": 853475000, "lot_number": 24, "match_count": 3} {
		if got, ok := n.Int64(key); !ok || got != want {
			t.Errorf("Int64(%s) = %d, %v; want %d", key, got, ok, want)
		}
	}
	// Money is never read from a float, and text is not a number or a time.
	for _, key := range []string{"ratio", "lot_title", "absent"} {
		if _, ok := n.Int64(key); ok {
			t.Errorf("Int64(%s) reported a value", key)
		}
	}
	if got, ok := n.Time("payment_due_at"); !ok || !got.Equal(due) {
		t.Errorf("Time = %s, %v", got, ok)
	}
	if _, ok := n.Time("lot_title"); ok {
		t.Error("Time parsed a vehicle name")
	}
	if n.Text("lot_number") != "" {
		t.Error("Text returned a number")
	}
}

func TestConfidentialKeysAreFoundInsideLists(t *testing.T) {
	n := outbidNotice(uuid.New(), uuid.New())
	n.Data["lots"] = []map[string]any{{"lot_number": 24}, {"lot_number": 25, "reserve_minor": 900000000}}
	if err := n.validate(); !errors.Is(err, ErrInvalidNotice) {
		t.Fatalf("err = %v, want ErrInvalidNotice", err)
	}
	// A zero time is as good as a missing value for a required key.
	soon := Notice{UserID: uuid.New(), Type: ClosingSoon, DedupeKey: "k",
		Data: map[string]any{"auction_id": uuid.New(), "ends_at": time.Time{}}}
	if err := soon.validate(); !errors.Is(err, ErrInvalidNotice) {
		t.Fatalf("zero ends_at: err = %v, want ErrInvalidNotice", err)
	}
}

func TestEnqueueIsIdempotentPerUserTypeAndKey(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	alice, bob, auction := uuid.New(), uuid.New(), uuid.New()
	enqueue := func(n Notice) {
		t.Helper()
		if err := Enqueue(ctx, db.Pool, n); err != nil {
			t.Fatal(err)
		}
	}

	enqueue(outbidNotice(alice, auction))
	enqueue(outbidNotice(alice, auction)) // a retried producer
	if n := countJobs(t, db); n != 1 {
		t.Fatalf("%d jobs after a repeated enqueue, want 1", n)
	}

	enqueue(outbidNotice(bob, auction)) // another recipient
	next := outbidNotice(alice, auction)
	next.DedupeKey = auction.String() + ":8" // another occurrence
	enqueue(next)
	other := Notice{ // another type that happens to use the same key
		UserID: alice, Type: AuctionLost, DedupeKey: auction.String() + ":7",
		Data: map[string]any{"auction_id": auction},
	}
	enqueue(other)
	if n := countJobs(t, db); n != 4 {
		t.Fatalf("%d jobs, want 4 distinct notices", n)
	}
}

func TestEnqueueFollowsTheCallersTransaction(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := Enqueue(ctx, tx, outbidNotice(uuid.New(), uuid.New())); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if n := countJobs(t, db); n != 0 {
		t.Fatalf("%d jobs survived the rollback", n)
	}
}

func TestEnqueueRejectsNoticesThatBreakTheContract(t *testing.T) {
	db := scratchdb.New(t)
	user, auction := uuid.New(), uuid.New()
	cases := map[string]struct {
		change func(n *Notice)
		want   error
	}{
		"unknown type":            {func(n *Notice) { n.Type = "wire_transfer_cleared" }, ErrUnknownType},
		"no type":                 {func(n *Notice) { n.Type = "" }, ErrUnknownType},
		"no recipient":            {func(n *Notice) { n.UserID = uuid.Nil }, ErrInvalidNotice},
		"no dedupe key":           {func(n *Notice) { n.DedupeKey = "" }, ErrInvalidNotice},
		"oversized dedupe key":    {func(n *Notice) { n.DedupeKey = strings.Repeat("k", 201) }, ErrInvalidNotice},
		"absolute link":           {func(n *Notice) { n.Link = "https://evil.example/lots/1" }, ErrInvalidNotice},
		"protocol-relative link":  {func(n *Notice) { n.Link = "//evil.example/lots/1" }, ErrInvalidNotice},
		"backslash link":          {func(n *Notice) { n.Link = `/\evil.example` }, ErrInvalidNotice},
		"script link":             {func(n *Notice) { n.Link = "javascript:alert(1)" }, ErrInvalidNotice},
		"relative link":           {func(n *Notice) { n.Link = "lots/1" }, ErrInvalidNotice},
		"link with a line break":  {func(n *Notice) { n.Link = "/lots/1\nSet-Cookie: x" }, ErrInvalidNotice},
		"link with a space":       {func(n *Notice) { n.Link = "/lots/1 2" }, ErrInvalidNotice},
		"required key missing":    {func(n *Notice) { delete(n.Data, "auction_id") }, ErrInvalidNotice},
		"required key nil":        {func(n *Notice) { n.Data["auction_id"] = nil }, ErrInvalidNotice},
		"required key blank":      {func(n *Notice) { n.Data["auction_id"] = "  " }, ErrInvalidNotice},
		"required key zero uuid":  {func(n *Notice) { n.Data["auction_id"] = uuid.Nil }, ErrInvalidNotice},
		"no data at all":          {func(n *Notice) { n.Data = nil }, ErrInvalidNotice},
		"reserve value":           {func(n *Notice) { n.Data["reserve_minor"] = 900000000 }, ErrInvalidNotice},
		"nested confidential key": {func(n *Notice) { n.Data["vehicle"] = map[string]string{"vin": "JHM..."} }, ErrInvalidNotice},
		"credential":              {func(n *Notice) { n.Data["reset_token"] = "abc" }, ErrInvalidNotice},
	}
	for name, c := range cases {
		n := outbidNotice(user, auction)
		c.change(&n)
		if err := Enqueue(context.Background(), db.Pool, n); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	if n := countJobs(t, db); n != 0 {
		t.Fatalf("%d rejected notices were enqueued", n)
	}

	// What is allowed: no link, extra keys, display suffixes and public reserve facts.
	ok := outbidNotice(user, auction)
	ok.Link = ""
	ok.Data["reserve_status"] = "reserve_met"
	ok.Data["extra_hint"] = "ignored by renderers"
	if err := Enqueue(context.Background(), db.Pool, ok); err != nil {
		t.Fatalf("a valid notice was rejected: %v", err)
	}
	withQuery := outbidNotice(user, uuid.New())
	withQuery.Link = "/account/wins/1?tab=payment#pay"
	if err := Enqueue(context.Background(), db.Pool, withQuery); err != nil {
		t.Fatalf("a link with a query was rejected: %v", err)
	}
}

func TestDecodeRejectsWhatEnqueueWouldNotHaveWritten(t *testing.T) {
	for name, payload := range map[string]string{
		"not json":      `{`,
		"unknown type":  `{"user_id":"7d9f2c1e-8a44-4f0b-9a57-6a1e2b3c4d5e","type":"nope","dedupe_key":"k"}`,
		"no recipient":  `{"type":"seller_verified","dedupe_key":"k"}`,
		"missing field": `{"user_id":"7d9f2c1e-8a44-4f0b-9a57-6a1e2b3c4d5e","type":"outbid","dedupe_key":"k"}`,
	} {
		if _, err := Decode([]byte(payload)); err == nil {
			t.Errorf("%s: Decode accepted %s", name, payload)
		}
	}
	n, err := Decode([]byte(`{"user_id":"7d9f2c1e-8a44-4f0b-9a57-6a1e2b3c4d5e","type":"seller_verified","dedupe_key":"k"}`))
	if err != nil || n.Type != SellerVerified || n.Data != nil {
		t.Fatalf("Decode of a notice without data: %+v, %v", n, err)
	}
}

// The job is consumed by the notifications domain through a jobs.Runner.
func TestDispatchJobReachesItsHandler(t *testing.T) {
	db := scratchdb.New(t)
	user, auction := uuid.New(), uuid.New()
	received := make(chan Notice, 1)
	reg := jobs.NewRegistry()
	reg.Register(JobKind, func(_ context.Context, job jobs.Job) error {
		n, err := Decode(job.Payload)
		if err != nil {
			return jobs.Permanent(err)
		}
		received <- n
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	runner := &jobs.Runner{Pool: db.Pool, Registry: reg, PollInterval: 20 * time.Millisecond, Logger: slog.New(slog.DiscardHandler)}
	go func() { done <- runner.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})

	if err := Enqueue(context.Background(), db.Pool, outbidNotice(user, auction)); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-received:
		if n.UserID != user || n.Type != Outbid || n.Text("auction_id") != auction.String() {
			t.Fatalf("handler received %+v", n)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the dispatch job never reached its handler")
	}
}

func TestCatalogueCoversEveryType(t *testing.T) {
	want := []Type{
		"outbid", "closing_soon", "auction_won", "auction_lost", "auction_sold_seller", "auction_unsold_seller",
		"auction_cancelled", "payment_due", "payment_received", "payment_failed", "payment_overdue",
		"handover_update", "listing_submitted", "listing_changes_requested", "listing_approved", "listing_rejected",
		"listing_scheduled", "question_received", "question_answered", "viewing_request_received",
		"viewing_request_updated", "bidder_approved", "bidder_rejected", "seller_verified", "seller_rejected",
		"watchlist_starting", "saved_search_match", "dispute_opened", "dispute_resolved", "payout_released",
		"payout_destination_decided", "account_security",
	}
	var got []Type
	for _, spec := range Catalogue() {
		got = append(got, spec.Type)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("catalogue types\n got: %v\nwant: %v", got, want)
	}

	// The types a user may not switch off: security, money owed and its
	// deadlines, where proceeds are paid, and disputes.
	wantMandatory := []Type{
		"account_security", "auction_won", "dispute_opened", "dispute_resolved",
		"payment_due", "payment_failed", "payment_overdue", "payout_destination_decided",
	}
	var mandatory []Type
	for _, typ := range got {
		if typ.Mandatory() {
			mandatory = append(mandatory, typ)
		}
	}
	if !slices.Equal(mandatory, wantMandatory) {
		t.Fatalf("mandatory types = %v, want %v", mandatory, wantMandatory)
	}
	if Type("unheard_of").Valid() || Type("unheard_of").Mandatory() {
		t.Fatal("an unknown type must be neither valid nor mandatory")
	}
}

func TestCatalogueContractsAreWellFormed(t *testing.T) {
	snakeCase := regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	for _, spec := range Catalogue() {
		if !snakeCase.MatchString(string(spec.Type)) || strings.TrimSpace(spec.Summary) == "" {
			t.Errorf("%s: needs a snake_case name and a summary", spec.Type)
		}
		seen := map[string]bool{}
		for _, field := range spec.Fields {
			switch {
			case !snakeCase.MatchString(field.Name):
				t.Errorf("%s: field %q is not snake_case", spec.Type, field.Name)
			case seen[field.Name]:
				t.Errorf("%s: field %q is listed twice", spec.Type, field.Name)
			case field.Description == "":
				t.Errorf("%s: field %q has no description", spec.Type, field.Name)
			case audit.SensitiveKey(field.Name):
				t.Errorf("%s: field %q would be refused as confidential", spec.Type, field.Name)
			}
			seen[field.Name] = true
		}
	}
}

func TestLookupReturnsACopy(t *testing.T) {
	spec, ok := Lookup(Outbid)
	if !ok || spec.Type != Outbid || len(spec.Fields) == 0 || !spec.Fields[0].Required {
		t.Fatalf("Lookup(Outbid) = %+v, %v", spec, ok)
	}
	spec.Fields[0].Required = false
	Catalogue()[0].Fields[0].Name = "tampered"
	again, _ := Lookup(Outbid)
	if !again.Fields[0].Required || again.Fields[0].Name != "auction_id" {
		t.Fatal("callers can modify the catalogue through what Lookup and Catalogue return")
	}
	if _, ok := Lookup("unheard_of"); ok {
		t.Fatal("Lookup found an unknown type")
	}
}
