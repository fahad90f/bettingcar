package auctions_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// contractOperations returns "METHOD path" for every operation of the contract
// that carries the tag.
func contractOperations(t *testing.T, tag string) []string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test's directory")
		}
		dir = parent
	}
	doc, err := openapi3.NewLoader().LoadFromFile(filepath.Join(dir, "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("loading the contract: %v", err)
	}
	var operations []string
	for path, item := range doc.Paths.Map() {
		for method, operation := range item.Operations() {
			if slices.Contains(operation.Tags, tag) {
				operations = append(operations, method+" "+path)
			}
		}
	}
	slices.Sort(operations)
	return operations
}

// TestEveryContractOperationIsServed walks the contract: every operation tagged
// auctions must reach a handler of this domain. Each is called by someone who is
// allowed to call it, on records that exist, so that a 404 or a 405 can only mean
// that no route was registered for it.
func TestEveryContractOperationIsServed(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	operations := contractOperations(t, "auctions")
	if len(operations) != 32 {
		t.Errorf("the contract has %d operations tagged auctions, this test was written for 32:\n  %s",
			len(operations), strings.Join(operations, "\n  "))
	}

	question := d.ask(t, d.askerC, d.lot, "Is the second key with the car?")
	d.publish(t, question, "question")
	viewing := fmt.Sprint(object(t, d.askerC.POST(t, viewingPath(d.lot), viewingBody).RequireStatus(t, http.StatusCreated))["id"])
	search := fmt.Sprint(object(t, d.askerC.POST(t, savedSearches, civicSearch()).RequireStatus(t, http.StatusCreated))["id"])
	admin := d.SignIn(t, d.Staff(t, authz.RoleAdmin))

	for _, operation := range operations {
		method, path, _ := strings.Cut(operation, " ")
		client := d.askerC
		id := search
		switch {
		case strings.HasPrefix(path, "/v1/admin/"):
			client, id = admin, question
		case strings.HasPrefix(path, "/v1/seller/listings/"):
			client, id = d.sellerC, d.lot.Listing.ID.String()
		case strings.HasPrefix(path, "/v1/seller/questions/"):
			client, id = d.sellerC, question
		case strings.HasPrefix(path, "/v1/seller/viewing-requests/"):
			client, id = d.sellerC, viewing
		}
		target := strings.NewReplacer(
			"{auction_id}", d.lot.Auction.ID.String(),
			"{lot_number}", fmt.Sprint(d.lot.Auction.LotNumber),
			"{kind}", "buyer_terms",
			"{version}", "0.1-draft",
			"{id}", id,
		).Replace(path)
		if strings.Contains(target, "{") {
			t.Errorf("%s has a path parameter this test does not know", operation)
			continue
		}
		// An empty object is not a valid body for any of the writes: a handler
		// that exists answers 400, and nothing is changed.
		var body any
		if method == http.MethodPost || method == http.MethodPatch {
			body = map[string]any{}
		}
		response := client.Do(t, method, target, body)
		switch response.Status {
		case http.StatusOK, http.StatusBadRequest:
		default:
			t.Errorf("%s answered %d %s: %s", operation, response.Status, response.Code(), response.Body)
		}
	}
}

// Text that is not text is refused as invalid input. A NUL in particular cannot be
// stored, and must not surface as a failure of the server.
func TestControlCharactersAreRefused(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	const nul = "bad\x00text that is long enough"

	requireInvalid(t, d.GET(t, "/v1/auctions"+query("q", "civ\x00ic")), "q")
	requireInvalid(t, d.GET(t, "/v1/auctions"+query("make", "Hon\x00da")), "make.0")
	requireInvalid(t, d.GET(t, "/v1/auctions"+query("city", "Lahore,Kara\x07chi")), "city.1")
	requireInvalid(t, d.askerC.POST(t, questionsPath(d.lot), map[string]any{"body": nul}), "body")
	requireInvalid(t, d.askerC.POST(t, viewingPath(d.lot), map[string]any{"preferred_window": nul}), "preferred_window")
	requireInvalid(t, d.askerC.POST(t, viewingPath(d.lot), map[string]any{"preferred_window": "Saturday", "message": nul}), "message")
	requireInvalid(t, d.visitor.POST(t, reportPath(d.lot), map[string]any{"reason_code": "other", "details": nul, "reporter_email": "v@example.com"}), "details")
	requireInvalid(t, d.visitor.POST(t, reportPath(d.lot), map[string]any{"reason_code": "other", "details": reportDetails, "reporter_email": "v\x00@example.com"}), "reporter_email")
	body := civicSearch()
	body["name"] = nul
	requireInvalid(t, d.askerC.POST(t, savedSearches, body), "name")
	body = civicSearch()
	body["filters"].(map[string]any)["q"] = "civ\x00ic"
	requireInvalid(t, d.askerC.POST(t, savedSearches, body), "filters.q")

	id := d.ask(t, d.askerC, d.lot, "A question over\nseveral lines,\twith a tab.")
	requireInvalid(t, d.moderatorC.POST(t, "/v1/admin/questions/"+id+"/moderate",
		map[string]any{"target": "question", "decision": "publish", "reason": nul}), "reason")
	d.publish(t, id, "question")
	requireInvalid(t, d.sellerC.POST(t, "/v1/seller/questions/"+id+"/answer", map[string]any{"body": nul}), "body")
	viewing := object(t, d.askerC.POST(t, viewingPath(d.lot), viewingBody).RequireStatus(t, http.StatusCreated))
	requireInvalid(t, d.sellerC.POST(t, respondPath(viewing["id"]), map[string]any{"status": "confirmed", "response_note": nul}), "response_note")

	// Line breaks and tabs are text.
	if got := bodies(t, d.visitor.GET(t, questionsPath(d.lot))); len(got) != 1 || got[0] != "A question over\nseveral lines,\twith a tab." {
		t.Errorf("the published question = %q", got)
	}
	var _ *testkit.Client = d.visitor
}
