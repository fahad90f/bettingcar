package jobs

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/jobs/scratchdb"
)

func TestEnqueueStoresTheJob(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()

	type payload struct {
		AssetID string `json:"asset_id"`
		Width   int    `json:"width"`
	}
	id := mustEnqueue(t, db.Pool, "media.process", payload{AssetID: "a1", Width: 1600})
	emptyID := mustEnqueue(t, db.Pool, "tick", nil)

	var kind, body, status string
	var maxAttempts int
	if err := db.Pool.QueryRow(ctx,
		`SELECT kind, payload::text, status, max_attempts FROM jobs WHERE id = $1`, id).
		Scan(&kind, &body, &status, &maxAttempts); err != nil {
		t.Fatal(err)
	}
	if kind != "media.process" || status != "queued" || maxAttempts != DefaultMaxAttempts {
		t.Fatalf("stored kind=%s status=%s max_attempts=%d", kind, status, maxAttempts)
	}
	if want := `{"width": 1600, "asset_id": "a1"}`; body != want {
		t.Fatalf("payload = %s, want %s", body, want)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT payload::text FROM jobs WHERE id = $1`, emptyID).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if body != "{}" {
		t.Fatalf("nil payload stored as %s, want {}", body)
	}
}

func TestEnqueueOptions(t *testing.T) {
	db := scratchdb.New(t)
	later := time.Now().Add(time.Hour)
	id := mustEnqueue(t, db.Pool, "reminder", nil, RunAt(later), MaxAttempts(3))

	row := loadJob(t, db.Pool, id)
	if row.MaxAttempts != 3 {
		t.Fatalf("max_attempts = %d, want 3", row.MaxAttempts)
	}
	if row.DueIn < 59*time.Minute || row.DueIn > 61*time.Minute {
		t.Fatalf("job is due in %s, want about an hour", row.DueIn)
	}
}

func TestEnqueueRejectsBadInput(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	if _, err := Enqueue(ctx, db.Pool, "", nil); err == nil {
		t.Error("an empty kind was accepted")
	}
	if _, err := Enqueue(ctx, db.Pool, "k", nil, MaxAttempts(0)); err == nil {
		t.Error("zero max attempts was accepted")
	}
	if _, err := Enqueue(ctx, db.Pool, "k", make(chan int)); err == nil {
		t.Error("a payload that cannot be marshalled was accepted")
	}
	var count int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rejected input left %d rows (err %v)", count, err)
	}
}

func TestEnqueueDedupeKeyIsANoOpReturningTheExistingID(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()

	first := mustEnqueue(t, db.Pool, "notify", map[string]string{"n": "first"}, DedupeKey("outbid:lot24:7"))
	second := mustEnqueue(t, db.Pool, "notify", map[string]string{"n": "second"}, DedupeKey("outbid:lot24:7"))
	other := mustEnqueue(t, db.Pool, "notify", nil, DedupeKey("outbid:lot24:8"))
	if second != first {
		t.Fatalf("duplicate returned id %d, want the existing %d", second, first)
	}
	if other == first {
		t.Fatal("a different key reused the id")
	}

	var count int
	var body string
	if err := db.Pool.QueryRow(ctx,
		`SELECT count(*), min(payload->>'n') FROM jobs WHERE dedupe_key = 'outbid:lot24:7'`).Scan(&count, &body); err != nil {
		t.Fatal(err)
	}
	if count != 1 || body != "first" {
		t.Fatalf("rows = %d, payload = %q; want the single original row", count, body)
	}

	// The key stays taken after the job has finished.
	if _, err := db.Pool.Exec(ctx, `UPDATE jobs SET status = 'done', finished_at = now() WHERE id = $1`, first); err != nil {
		t.Fatal(err)
	}
	if again := mustEnqueue(t, db.Pool, "notify", nil, DedupeKey("outbid:lot24:7")); again != first {
		t.Fatalf("after completion the key produced job %d, want %d", again, first)
	}
}

func TestEnqueueDedupeUnderConcurrency(t *testing.T) {
	db := scratchdb.New(t)
	const callers = 16
	ids := make([]int64, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			// Each caller has its own transaction, as request handlers would.
			tx, err := db.Pool.Begin(context.Background())
			if err != nil {
				errs[i] = err
				return
			}
			defer func() { _ = tx.Rollback(context.Background()) }()
			if ids[i], errs[i] = Enqueue(context.Background(), tx, "once", nil, DedupeKey("same")); errs[i] == nil {
				errs[i] = tx.Commit(context.Background())
			}
		})
	}
	wg.Wait()
	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("caller %d got job %d, caller 0 got %d", i, ids[i], ids[0])
		}
	}
	var count int
	if err := db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM jobs`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("rows = %d (err %v), want 1", count, err)
	}
}

func TestEnqueueFollowsTheCallersTransaction(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	ran := make(chan int64, 4)
	reg := NewRegistry()
	reg.Register("tx", func(_ context.Context, job Job) error {
		ran <- job.ID
		return nil
	})
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg})

	rolledBack, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mustEnqueue(t, rolledBack, "tx", nil)
	if err := rolledBack.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	committed, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := mustEnqueue(t, committed, "tx", nil)
	select {
	case got := <-ran:
		t.Fatalf("job %d ran before its transaction committed", got)
	case <-time.After(150 * time.Millisecond):
	}
	if err := committed.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	select {
	case got := <-ran:
		if got != id {
			t.Fatalf("job %d ran, want %d", got, id)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the committed job never ran")
	}
	select {
	case got := <-ran:
		t.Fatalf("job %d ran although its transaction was rolled back", got)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestJobDecode(t *testing.T) {
	var p struct {
		N int64 `json:"n"`
	}
	if err := (Job{Kind: "k", Payload: []byte(`{"n": 9007199254740993}`)}).Decode(&p); err != nil {
		t.Fatal(err)
	}
	if p.N != 9007199254740993 {
		t.Fatalf("n = %d: a 64-bit integer lost precision", p.N)
	}

	err := (Job{Kind: "k", Payload: []byte(`"not an object"`)}).Decode(&p)
	if err == nil || !IsPermanent(err) {
		t.Fatalf("Decode error = %v, want a permanent one", err)
	}
}

func TestPruneRemovesOnlyOldFinishedJobs(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	insert := func(status, finishedAgo string) int64 {
		t.Helper()
		var id int64
		err := db.Pool.QueryRow(ctx, `
			INSERT INTO jobs (kind, status, finished_at, dedupe_key)
			VALUES ('k', $1, now() - $2::interval, $1 || ':' || $2) RETURNING id`, status, finishedAgo).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	oldDone := insert("done", "40 days")
	recentDone := insert("done", "2 days")
	oldDead := insert("dead", "40 days")
	queued := mustEnqueue(t, db.Pool, "k", nil)

	removed, err := Prune(ctx, db.Pool, 30*24*time.Hour)
	if err != nil || removed != 1 {
		t.Fatalf("Prune removed %d (err %v), want 1", removed, err)
	}
	var left []int64
	rows, err := db.Pool.Query(ctx, `SELECT id FROM jobs ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		left = append(left, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(left) != 3 || left[0] != recentDone || left[1] != oldDead || left[2] != queued {
		t.Fatalf("jobs left: %v (pruned candidate was %d)", left, oldDone)
	}
	// The pruned job's dedupe key is free again.
	if id := mustEnqueue(t, db.Pool, "k", nil, DedupeKey("done:40 days")); id == oldDone {
		t.Fatal("a pruned job's id was returned for its old dedupe key")
	}
	if _, err := Prune(ctx, db.Pool, -time.Hour); err == nil {
		t.Fatal("a negative age was accepted")
	}
}

func TestPermanent(t *testing.T) {
	if Permanent(nil) != nil {
		t.Fatal("Permanent(nil) must stay nil")
	}
	cause := errors.New("recipient does not exist")
	err := Permanent(cause)
	if !IsPermanent(err) || !errors.Is(err, cause) || err.Error() != cause.Error() {
		t.Fatalf("Permanent lost the cause: %v", err)
	}
	if IsPermanent(cause) {
		t.Fatal("an ordinary error is not permanent")
	}
}
