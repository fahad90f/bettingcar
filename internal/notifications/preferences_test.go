package notifications_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// preferencesOf decodes a preferences response by type, and checks that it lists
// every type of the catalogue once, in catalogue order.
func preferencesOf(t *testing.T, response *testkit.Response) map[string]map[string]any {
	t.Helper()
	response.RequireStatus(t, http.StatusOK)
	list, _ := response.JSON.(map[string]any)["preferences"].([]any)
	catalogue := notify.Catalogue()
	if len(list) != len(catalogue) {
		t.Fatalf("%d preferences for %d types: %s", len(list), len(catalogue), response.Body)
	}
	out := make(map[string]map[string]any, len(list))
	for i, entry := range list {
		preference := entry.(map[string]any)
		if preference["type"] != string(catalogue[i].Type) {
			t.Fatalf("entry %d is %v; the catalogue has %s there", i, preference["type"], catalogue[i].Type)
		}
		out[preference["type"].(string)] = preference
	}
	return out
}

// The preferences name every type with the words to show for it, deliver
// everything by default and mark the mandatory types as locked.
func TestGetNotificationPreferences(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	client := h.SignIn(t, h.VerifiedUser(t))

	response := client.GET(t, "/v1/me/notification-preferences")
	preferences := preferencesOf(t, response)
	if got := response.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}

	groups := []string{"bidding", "selling", "sales", "account"}
	labels := map[string]bool{}
	for _, spec := range notify.Catalogue() {
		p := preferences[string(spec.Type)]
		label, _ := p["label"].(string)
		description, _ := p["description"].(string)
		group, _ := p["group"].(string)
		if label == "" || description == "" || !slices.Contains(groups, group) {
			t.Errorf("%s: label %q, description %q, group %q", spec.Type, label, description, group)
		}
		if labels[label] {
			t.Errorf("two types share the label %q", label)
		}
		labels[label] = true
		if p["in_app"] != true || p["email"] != true {
			t.Errorf("%s: a type nobody changed is not delivered on both channels: %v", spec.Type, p)
		}
		if p["locked"] != spec.Mandatory {
			t.Errorf("%s: locked = %v, the catalogue says mandatory = %v", spec.Type, p["locked"], spec.Mandatory)
		}
	}
	// The examples of the contract, word for word.
	if p := preferences["outbid"]; p["label"] != "Outbid" || p["description"] != "When another bidder beats your leading bid." || p["group"] != "bidding" {
		t.Errorf("outbid: %v", p)
	}
	if p := preferences["payment_due"]; p["group"] != "sales" || p["locked"] != true {
		t.Errorf("payment_due: %v", p)
	}
}

// Saving changes the types that are listed and no others.
func TestSaveNotificationPreferences(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, other := h.VerifiedUser(t), h.VerifiedUser(t)
	client := h.SignIn(t, user)
	save := func(entries ...map[string]any) *testkit.Response {
		t.Helper()
		return client.PUT(t, "/v1/me/notification-preferences", map[string]any{"preferences": entries})
	}

	saved := preferencesOf(t, save(
		map[string]any{"type": "closing_soon", "in_app": true, "email": false},
		map[string]any{"type": "saved_search_match", "in_app": false, "email": false},
	))
	if saved["closing_soon"]["email"] != false || saved["closing_soon"]["in_app"] != true ||
		saved["saved_search_match"]["in_app"] != false || saved["outbid"]["email"] != true {
		t.Errorf("after the first save: %v / %v", saved["closing_soon"], saved["saved_search_match"])
	}

	// A later save that names one type leaves the others as they were.
	saved = preferencesOf(t, save(map[string]any{"type": "outbid", "in_app": false, "email": true}))
	if saved["outbid"]["in_app"] != false || saved["closing_soon"]["email"] != false || saved["saved_search_match"]["email"] != false {
		t.Errorf("a type that was left out changed: %v", saved)
	}
	// Saving the same type again replaces its setting; it is one row.
	saved = preferencesOf(t, save(map[string]any{"type": "outbid", "in_app": true, "email": true}))
	if saved["outbid"]["in_app"] != true {
		t.Errorf("outbid after switching it back on: %v", saved["outbid"])
	}
	if got := count(t, h, `SELECT count(*) FROM notification_preferences WHERE user_id = $1`, user.ID); got != 3 {
		t.Errorf("%d rows for three types", got)
	}
	// What was saved is what is read, and it is the caller's alone.
	read := preferencesOf(t, client.GET(t, "/v1/me/notification-preferences"))
	if read["closing_soon"]["email"] != false || read["saved_search_match"]["in_app"] != false {
		t.Errorf("read back: %v", read)
	}
	theirs := preferencesOf(t, h.SignIn(t, other).GET(t, "/v1/me/notification-preferences"))
	if theirs["closing_soon"]["email"] != true || theirs["saved_search_match"]["in_app"] != true {
		t.Errorf("another account's preferences changed: %v", theirs["closing_soon"])
	}

	// Confirming that a locked type is delivered is accepted and stores nothing.
	saved = preferencesOf(t, save(map[string]any{"type": "payment_due", "in_app": true, "email": true}))
	if saved["payment_due"]["locked"] != true || count(t, h, `SELECT count(*) FROM notification_preferences WHERE type = 'payment_due'`) != 0 {
		t.Errorf("payment_due: %v", saved["payment_due"])
	}
}

// A request that tries to switch a mandatory type off, or that is malformed, is
// refused as a whole: the entry at fault is named and nothing is saved.
func TestSaveNotificationPreferencesRefusals(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)
	client := h.SignIn(t, user)
	put := func(body any, opts ...testkit.RequestOption) *testkit.Response {
		t.Helper()
		return client.PUT(t, "/v1/me/notification-preferences", body, opts...)
	}
	entries := func(list ...map[string]any) map[string]any { return map[string]any{"preferences": list} }
	valid := map[string]any{"type": "outbid", "in_app": false, "email": false}

	cases := []struct {
		name string
		body any
		want []string
	}{
		{"a locked type's email", entries(valid, map[string]any{"type": "payment_due", "in_app": true, "email": false}),
			[]string{"preferences.1.email:locked"}},
		{"a locked type's in-app", entries(map[string]any{"type": "account_security", "in_app": false, "email": true}, valid),
			[]string{"preferences.0.in_app:locked"}},
		{"both channels of a locked type", entries(map[string]any{"type": "dispute_opened", "in_app": false, "email": false}),
			[]string{"preferences.0.in_app:locked", "preferences.0.email:locked"}},
		{"a type that does not exist", entries(valid, map[string]any{"type": "free_car", "in_app": true, "email": true}),
			[]string{"preferences.1.type:invalid"}},
		{"a type listed twice", entries(valid, map[string]any{"type": "outbid", "in_app": true, "email": true}),
			[]string{"preferences.1.type:duplicate"}},
		{"a switch left out", entries(map[string]any{"type": "outbid", "in_app": false}),
			[]string{"preferences.0.email:required"}},
		{"a type left out", entries(map[string]any{"in_app": false, "email": false}),
			[]string{"preferences.0.type:required"}},
		{"no entries", entries(), []string{"preferences:required"}},
		{"no list", map[string]any{}, []string{"preferences:required"}},
	}
	for _, c := range cases {
		response := put(c.body)
		if response.Status != http.StatusBadRequest || response.Code() != "validation_failed" {
			t.Errorf("%s: %d %s, want 400 validation_failed\n%s", c.name, response.Status, response.Code(), response.Body)
			continue
		}
		if got := fieldCodes(response); !slices.Equal(got, c.want) {
			t.Errorf("%s: field errors %v, want %v", c.name, got, c.want)
		}
	}

	// More entries than the contract allows, a member it does not know, a body
	// that is not JSON, and a request without the CSRF token.
	var many []map[string]any
	for range 65 {
		many = append(many, valid)
	}
	if response := put(entries(many...)); response.Status != http.StatusBadRequest {
		t.Errorf("65 entries: %d, want 400", response.Status)
	}
	if response := put(map[string]any{"preferences": []map[string]any{valid}, "user_id": user.ID}); response.Status != http.StatusBadRequest {
		t.Errorf("an unknown member: %d, want 400", response.Status)
	}
	if response := put(entries(map[string]any{"type": "outbid", "in_app": false, "email": false, "sms": true})); response.Status != http.StatusBadRequest {
		t.Errorf("an unknown switch: %d, want 400", response.Status)
	}
	if response := put(testkit.RawBody{ContentType: "text/plain", Data: []byte("outbid=off")}); response.Status != http.StatusUnsupportedMediaType {
		t.Errorf("a body that is not JSON: %d, want 415", response.Status)
	}
	if response := put(entries(valid), testkit.WithoutCSRF()); response.Status != http.StatusForbidden || response.Code() != "csrf_invalid" {
		t.Errorf("without the CSRF token: %d %s", response.Status, response.Code())
	}

	// None of it was saved, the valid entries of the refused requests included.
	if got := count(t, h, `SELECT count(*) FROM notification_preferences`); got != 0 {
		t.Errorf("%d preferences were saved by requests that were refused", got)
	}
	current := preferencesOf(t, client.GET(t, "/v1/me/notification-preferences"))
	if current["outbid"]["in_app"] != true || current["payment_due"]["email"] != true {
		t.Errorf("after the refusals: %v / %v", current["outbid"], current["payment_due"])
	}
}
