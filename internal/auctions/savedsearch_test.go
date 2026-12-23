package auctions_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/auctions"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

const savedSearches = "/v1/me/saved-searches"

// civicSearch is the saved search of the contract's example.
func civicSearch() map[string]any {
	return map[string]any{
		"name": "Civic in Lahore under 9 million",
		"filters": map[string]any{
			"view": "live", "make": []string{"Honda"}, "model": []string{"Civic"}, "year_min": 2020,
			"price_max": "9000000", "city": []string{"Lahore"}, "transmission": "automatic",
		},
		"notify_in_app": true,
		"notify_email":  false,
	}
}

func TestSavedSearches(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	member := w.SignIn(t, w.VerifiedUser(t))

	empty := member.GET(t, savedSearches).RequireStatus(t, http.StatusOK)
	requireNoStore(t, "the saved searches", empty)
	if total(t, empty) != 0 {
		t.Errorf("a new account has saved searches: %s", empty.Body)
	}

	// Saving stores the filters as the server normalised them, and returns them
	// in the shape the catalogue echoes.
	created := object(t, member.POST(t, savedSearches, civicSearch()).RequireStatus(t, http.StatusCreated))
	id := fmt.Sprint(created["id"])
	filters := created["filters"].(map[string]any)
	if created["name"] != "Civic in Lahore under 9 million" || created["notify_in_app"] != true || created["notify_email"] != false ||
		created["last_notified_at"] != nil || created["created_at"] == nil {
		t.Errorf("the saved search = %v", created)
	}
	if filters["view"] != "live" || fmt.Sprint(filters["make"]) != "[Honda]" || fmt.Sprint(filters["model"]) != "[Civic]" ||
		number(t, filters["year_min"]) != 2020 || filters["year_max"] != nil || filters["price_min"] != nil ||
		filters["price_max"].(map[string]any)["amount"] != "9000000.00" || filters["price_max"].(map[string]any)["currency"] != "PKR" ||
		fmt.Sprint(filters["city"]) != "[Lahore]" || filters["transmission"] != "automatic" || filters["q"] != nil ||
		fmt.Sprint(filters["fuel_type"]) != "[]" || fmt.Sprint(filters["body_type"]) != "[]" || filters["reserve"] != nil || filters["outcome"] != nil {
		t.Errorf("the stored filters = %v", filters)
	}
	// What is stored is validated data, never the request as it was sent.
	stored := scalar[string](t, w, `SELECT params::text FROM saved_searches WHERE id = $1`, id)
	if !strings.Contains(stored, `"price_max_minor": 900000000`) || strings.Contains(stored, "9000000\"") {
		t.Errorf("the stored params are %s", stored)
	}

	// Normalisation: trimmed, repeated values dropped, the outcome only kept for
	// the results view.
	second := object(t, member.POST(t, savedSearches, map[string]any{
		"name": "  Sold Toyotas  ",
		"filters": map[string]any{
			"view": "results", "q": "  corolla   gli ", "make": []string{" Toyota ", "toyota"}, "outcome": "sold",
			"fuel_type": []string{"petrol", "petrol"}, "body_type": []string{"sedan"}, "reserve": "reserve_met",
			"price_min": "1000000.5", "mileage_max": 150000, "year_max": 2020,
		},
		"notify_in_app": false, "notify_email": true,
	}).RequireStatus(t, http.StatusCreated))
	normalised := second["filters"].(map[string]any)
	if second["name"] != "Sold Toyotas" || normalised["q"] != "corolla gli" || fmt.Sprint(normalised["make"]) != "[Toyota]" ||
		normalised["outcome"] != "sold" || fmt.Sprint(normalised["fuel_type"]) != "[petrol]" ||
		normalised["price_min"].(map[string]any)["amount"] != "1000000.50" || number(t, normalised["mileage_max"]) != 150000 {
		t.Errorf("the normalised search = %v", second)
	}
	dropped := object(t, member.POST(t, savedSearches, map[string]any{
		"name": "Everything live", "filters": map[string]any{"outcome": "sold"}, "notify_in_app": true, "notify_email": true,
	}).RequireStatus(t, http.StatusCreated))
	if got := dropped["filters"].(map[string]any); got["view"] != "live" || got["outcome"] != nil {
		t.Errorf("a search without a view = %v", got)
	}

	// Newest first.
	listed := member.GET(t, savedSearches).RequireStatus(t, http.StatusOK)
	var names []string
	for _, item := range items(t, listed) {
		names = append(names, fmt.Sprint(item["name"]))
	}
	if want := []string{"Everything live", "Sold Toyotas", "Civic in Lahore under 9 million"}; !slices.Equal(names, want) || total(t, listed) != 3 {
		t.Errorf("the list = %v, want %v", names, want)
	}
	paged := member.GET(t, savedSearches+query("page_size", "2", "page", "2")).RequireStatus(t, http.StatusOK)
	if entries := items(t, paged); len(entries) != 1 || entries[0]["id"] != id {
		t.Errorf("the second page of two = %s", paged.Body)
	}
	requireInvalid(t, member.GET(t, savedSearches+query("page_size", "0")), "page_size")

	// A patch changes only what it sends.
	patched := object(t, member.PATCH(t, savedSearches+"/"+id, map[string]any{"notify_email": true}).RequireStatus(t, http.StatusOK))
	if patched["notify_email"] != true || patched["notify_in_app"] != true || patched["name"] != "Civic in Lahore under 9 million" ||
		fmt.Sprint(patched["filters"].(map[string]any)["make"]) != "[Honda]" {
		t.Errorf("after patching the email flag: %v", patched)
	}
	renamed := object(t, member.PATCH(t, savedSearches+"/"+id, map[string]any{"name": "Civics"}).RequireStatus(t, http.StatusOK))
	if renamed["name"] != "Civics" || renamed["notify_email"] != true {
		t.Errorf("after renaming: %v", renamed)
	}
	// Filters, when sent, replace the stored filters as a whole.
	replaced := object(t, member.PATCH(t, savedSearches+"/"+id, map[string]any{
		"filters": map[string]any{"view": "upcoming", "body_type": []string{"suv"}},
	}).RequireStatus(t, http.StatusOK))
	if got := replaced["filters"].(map[string]any); got["view"] != "upcoming" || fmt.Sprint(got["make"]) != "[]" ||
		got["price_max"] != nil || fmt.Sprint(got["body_type"]) != "[suv]" || replaced["name"] != "Civics" {
		t.Errorf("after replacing the filters: %v", replaced)
	}

	// Deleting.
	member.DELETE(t, savedSearches+"/"+id).RequireStatus(t, http.StatusOK)
	requireProblem(t, member.DELETE(t, savedSearches+"/"+id), http.StatusNotFound, "not_found")
	requireProblem(t, member.PATCH(t, savedSearches+"/"+id, map[string]any{"name": "Gone"}), http.StatusNotFound, "not_found")
	if got := total(t, member.GET(t, savedSearches)); got != 2 {
		t.Errorf("%d saved searches after deleting one of three", got)
	}

	// Sessions and CSRF.
	requireProblem(t, w.GET(t, savedSearches), http.StatusUnauthorized, "unauthenticated")
	requireProblem(t, w.POST(t, savedSearches, civicSearch()), http.StatusUnauthorized, "unauthenticated")
	requireProblem(t, w.PATCH(t, savedSearches+"/"+id, map[string]any{"name": "x"}), http.StatusUnauthorized, "unauthenticated")
	requireProblem(t, w.DELETE(t, savedSearches+"/"+id), http.StatusUnauthorized, "unauthenticated")
	requireProblem(t, member.POST(t, savedSearches, civicSearch(), testkit.WithoutCSRF()), http.StatusForbidden, "csrf_invalid")
	requireInvalid(t, member.PATCH(t, savedSearches+"/nope", map[string]any{"name": "x"}), "id")
	requireInvalid(t, member.DELETE(t, savedSearches+"/nope"), "id")
}

func TestSavedSearchValidation(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	member := w.SignIn(t, w.VerifiedUser(t))
	existing := fmt.Sprint(object(t, member.POST(t, savedSearches, civicSearch()).RequireStatus(t, http.StatusCreated))["id"])

	with := func(change func(body, filters map[string]any)) map[string]any {
		body := civicSearch()
		change(body, body["filters"].(map[string]any))
		return body
	}
	tests := []struct {
		name  string
		body  map[string]any
		field string
	}{
		{"no name", with(func(b, _ map[string]any) { delete(b, "name") }), "name"},
		{"a blank name", with(func(b, _ map[string]any) { b["name"] = "   " }), "name"},
		{"a long name", with(func(b, _ map[string]any) { b["name"] = strings.Repeat("n", 81) }), "name"},
		{"no filters", with(func(b, _ map[string]any) { delete(b, "filters") }), "filters"},
		{"no in-app flag", with(func(b, _ map[string]any) { delete(b, "notify_in_app") }), "notify_in_app"},
		{"no email flag", with(func(b, _ map[string]any) { delete(b, "notify_email") }), "notify_email"},
		{"a flag that is not a boolean", with(func(b, _ map[string]any) { b["notify_email"] = "yes" }), "notify_email"},
		{"an unknown property", with(func(b, _ map[string]any) { b["user_id"] = uuid.NewString() }), "user_id"},
		{"an unknown filter", with(func(_, f map[string]any) { f["seller"] = "x" }), "seller"},
		{"sorting is not a filter", with(func(_, f map[string]any) { f["sort"] = "newest" }), "sort"},
		{"an unknown view", with(func(_, f map[string]any) { f["view"] = "drafts" }), "filters.view"},
		{"a blank query", with(func(_, f map[string]any) { f["q"] = "  " }), "filters.q"},
		{"a long query", with(func(_, f map[string]any) { f["q"] = strings.Repeat("q", 81) }), "filters.q"},
		{"a blank make", with(func(_, f map[string]any) { f["make"] = []string{"Honda", ""} }), "filters.make.1"},
		{"a make with a comma", with(func(_, f map[string]any) { f["make"] = []string{"Honda,Toyota"} }), "filters.make.0"},
		{"too many makes", with(func(_, f map[string]any) { f["make"] = strings.Split(strings.Repeat("m,", 21), ",")[:21] }), "filters.make"},
		{"a make that is not a list", with(func(_, f map[string]any) { f["make"] = "Honda" }), "filters.make"},
		{"a year out of range", with(func(_, f map[string]any) { f["year_min"] = 1800 }), "filters.year_min"},
		{"a year that is not a number", with(func(_, f map[string]any) { f["year_min"] = "2020" }), "filters.year_min"},
		{"years the wrong way round", with(func(_, f map[string]any) { f["year_max"] = 2019 }), "filters.year_max"},
		{"a price that is a number", with(func(_, f map[string]any) { f["price_max"] = 9000000 }), "filters.price_max"},
		{"a price that is not an amount", with(func(_, f map[string]any) { f["price_max"] = "nine million" }), "filters.price_max"},
		{"prices the wrong way round", with(func(_, f map[string]any) { f["price_min"] = "9000001" }), "filters.price_max"},
		{"a mileage out of range", with(func(_, f map[string]any) { f["mileage_max"] = 2000001 }), "filters.mileage_max"},
		{"an unknown transmission", with(func(_, f map[string]any) { f["transmission"] = "cvt" }), "filters.transmission"},
		{"an unknown fuel", with(func(_, f map[string]any) { f["fuel_type"] = []string{"coal"} }), "filters.fuel_type.0"},
		{"an unknown body", with(func(_, f map[string]any) { f["body_type"] = []string{"sedan", "tank"} }), "filters.body_type.1"},
		{"a reserve value", with(func(_, f map[string]any) { f["reserve"] = "9000000" }), "filters.reserve"},
		{"an unknown outcome", with(func(_, f map[string]any) { f["outcome"] = "cancelled" }), "filters.outcome"},
	}
	for _, tc := range tests {
		response := member.POST(t, savedSearches, tc.body)
		if response.Status != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400\n%s", tc.name, response.Status, response.Body)
			continue
		}
		requireInvalid(t, response, tc.field)
	}
	if stored := scalar[int](t, w, `SELECT count(*)::int FROM saved_searches`); stored != 1 {
		t.Errorf("%d saved searches are stored after the refused ones, want the one that was valid", stored)
	}

	// A patch is validated the same way, and needs something to change.
	for _, tc := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{}, ""},
		{map[string]any{"name": ""}, "name"},
		{map[string]any{"filters": map[string]any{"view": "nowhere"}}, "filters.view"},
		{map[string]any{"filters": map[string]any{"price_min": "5", "price_max": "4"}}, "filters.price_max"},
		{map[string]any{"notify_in_app": "no"}, "notify_in_app"},
		{map[string]any{"id": uuid.NewString()}, "id"},
		{map[string]any{"last_notified_at": nil}, "last_notified_at"},
	} {
		requireInvalid(t, member.PATCH(t, savedSearches+"/"+existing, tc.body), tc.field)
	}
	unchanged := items(t, member.GET(t, savedSearches))[0]
	if unchanged["name"] != "Civic in Lahore under 9 million" || fmt.Sprint(unchanged["filters"].(map[string]any)["make"]) != "[Honda]" {
		t.Errorf("a refused patch changed the search: %v", unchanged)
	}
}

func TestSavedSearchLimit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob := w.SignIn(t, w.VerifiedUser(t)), w.SignIn(t, w.VerifiedUser(t))

	var last string
	for i := range auctions.MaxSavedSearches {
		body := civicSearch()
		body["name"] = fmt.Sprintf("Search %d", i+1)
		last = fmt.Sprint(object(t, alice.POST(t, savedSearches, body).RequireStatus(t, http.StatusCreated))["id"])
	}
	refused := alice.POST(t, savedSearches, civicSearch())
	requireProblem(t, refused, http.StatusConflict, "saved_search_limit_reached")
	if got := number(t, object(t, refused)["limit"]); got != auctions.MaxSavedSearches {
		t.Errorf("the refusal names the limit as %d", got)
	}
	if got := total(t, alice.GET(t, savedSearches)); got != auctions.MaxSavedSearches {
		t.Errorf("%d saved searches, want %d", got, auctions.MaxSavedSearches)
	}
	// The limit is per account.
	bob.POST(t, savedSearches, civicSearch()).RequireStatus(t, http.StatusCreated)
	// Changing one does not count against it, and deleting one makes room.
	alice.PATCH(t, savedSearches+"/"+last, map[string]any{"name": "Renamed at the limit"}).RequireStatus(t, http.StatusOK)
	alice.DELETE(t, savedSearches+"/"+last).RequireStatus(t, http.StatusOK)
	alice.POST(t, savedSearches, civicSearch()).RequireStatus(t, http.StatusCreated)
	requireProblem(t, alice.POST(t, savedSearches, civicSearch()), http.StatusConflict, "saved_search_limit_reached")
}

// Two requests racing for the last free place cannot both get it.
func TestSavedSearchLimitHoldsUnderConcurrency(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	member := w.SignIn(t, w.VerifiedUser(t))
	for range auctions.MaxSavedSearches - 1 {
		member.POST(t, savedSearches, civicSearch()).RequireStatus(t, http.StatusCreated)
	}
	const racers = 8
	statuses := make(chan int, racers)
	for range racers {
		go func() { statuses <- member.POST(t, savedSearches, civicSearch()).Status }()
	}
	created := 0
	for range racers {
		switch status := <-statuses; status {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
		default:
			t.Errorf("a racing request answered %d", status)
		}
	}
	if stored := scalar[int](t, w, `SELECT count(*)::int FROM saved_searches`); created != 1 || stored != auctions.MaxSavedSearches {
		t.Errorf("%d of the racing requests were accepted and %d searches are stored, want 1 and %d", created, stored, auctions.MaxSavedSearches)
	}
}

func TestSavedSearchesArePrivateToTheirOwner(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob := w.VerifiedUser(t), w.VerifiedUser(t)
	aliceC, bobC := w.SignIn(t, alice), w.SignIn(t, bob)

	hers := fmt.Sprint(object(t, aliceC.POST(t, savedSearches, civicSearch()).RequireStatus(t, http.StatusCreated))["id"])
	body := civicSearch()
	body["name"] = "Bob's search"
	his := fmt.Sprint(object(t, bobC.POST(t, savedSearches, body).RequireStatus(t, http.StatusCreated))["id"])

	ids := func(client *testkit.Client, path string) []string {
		var out []string
		for _, item := range items(t, client.GET(t, path).RequireStatus(t, http.StatusOK)) {
			out = append(out, fmt.Sprint(item["id"]))
		}
		return out
	}
	if got := ids(aliceC, savedSearches); !slices.Equal(got, []string{hers}) {
		t.Errorf("Alice lists %v, want her own search", got)
	}
	for _, attempt := range []string{"", query("user_id", alice.ID.String()), query("owner", alice.ID.String())} {
		if got := ids(bobC, savedSearches+attempt); !slices.Equal(got, []string{his}) {
			t.Errorf("Bob lists %v with %q, want his own search", got, attempt)
		}
	}
	// To Bob, Alice's search does not exist: he can neither change nor delete it.
	requireProblem(t, bobC.PATCH(t, savedSearches+"/"+hers, map[string]any{"name": "Taken over", "notify_email": true}), http.StatusNotFound, "not_found")
	requireProblem(t, bobC.DELETE(t, savedSearches+"/"+hers), http.StatusNotFound, "not_found")
	requireProblem(t, w.SignIn(t, w.Staff(t, "admin")).DELETE(t, savedSearches+"/"+hers), http.StatusNotFound, "not_found")
	still := items(t, aliceC.GET(t, savedSearches))
	if len(still) != 1 || still[0]["name"] != "Civic in Lahore under 9 million" || still[0]["notify_email"] != false {
		t.Errorf("after Bob's attempts Alice's search is %v", still)
	}
	if owner := scalar[uuid.UUID](t, w, `SELECT user_id FROM saved_searches WHERE id = $1`, hers); owner != alice.ID {
		t.Errorf("Alice's search now belongs to %s", owner)
	}
}
