// Package testkit is what the tests of every domain start from: a private
// PostgreSQL database per test, the whole application running on it, a client that
// behaves like a browser and checks every exchange against the API contract, and
// fixtures for the records most tests need.
//
// # A test
//
//	package bidding_test
//
//	func TestQuote(t *testing.T) {
//		t.Parallel()
//		h := testkit.NewApp(t)
//
//		seller := h.VerifiedSeller(t)
//		auction := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{})
//		buyer := h.SignIn(t, h.ApprovedBidder(t))
//
//		quote := buyer.POST(t, "/v1/auctions/"+auction.ID.String()+"/bid-quotes", map[string]any{
//			"amount":               "8000000.00",
//			"accept_terms_version": "0.1-draft",
//		}).RequireStatus(t, http.StatusCreated)
//		...
//	}
//
// Tests that use the kit live in the external test package (package bidding_test):
// the kit builds the application, which imports every domain, so a domain's
// internal test package cannot import the kit. A test that needs something
// unexported reaches it through an export_test.go file.
//
// # Databases
//
// [NewDB] gives a test its own database, cloned from a template that already holds
// the migrated schema and the bootstrapped fee schedules and legal documents.
// Cloning takes a few tens of milliseconds, so every test gets a fresh one and
// tests run in parallel without seeing each other's rows.
//
// The template is built once per schema, not once per test run: its name carries a
// hash of the migrations and the market configuration, so changing either builds a
// new template and leaves the old one to be removed when it has gone unused for a
// while. Test binaries that start together take turns under an advisory lock. The
// server comes from TEST_DATABASE_URL, whose role must be allowed to create
// databases.
//
// # The application
//
// [NewApp] builds the application with internal/app, exactly as the alder binary
// does, on a test configuration: file-system storage in a temporary directory,
// captured mail and SMS, the payment sandbox, and rate limits raised far enough
// that no test trips one by accident ([WithRealRateLimits] restores them). It is
// served over real HTTP on a loopback port, with its live feeds running;
// [Harness.RunJobs] runs the worker when a test wants queued jobs carried out.
//
// # Clients and the contract
//
// A [Client] keeps cookies, arrives from its own address and sends a CSRF token
// with state-changing requests: its session's, read from GET /v1/session like a
// browser when the test signed in over HTTP, or a visitor's pair while it has no
// session ([WithoutCSRF] leaves it out). [Harness.SignIn] skips the sign-in form
// and returns a client that already holds a session.
//
// Every exchange is compared with api/openapi.yaml (run `make api` after changing
// a fragment in api/src):
//
//   - the response must match the schema, the media type and the required headers
//     the operation documents for its status;
//   - a status the operation does not document is accepted only for the refusals
//     any operation can give (401 unauthenticated, 403 csrf_invalid, 429
//     rate_limited and the like), which must still be valid problem documents;
//   - a request the contract does not allow must not succeed, and a path or
//     method the contract does not describe must be refused.
//
// A mismatch fails the test with a report of each difference and the body
// concerned. The only way around the check is to say so: [OutsideContract] for a
// path that is deliberately not part of the API, [NoContract] for one request.
//
// [Client.Stream] opens an event stream and hands out its events one at a time,
// each checked against the schema the contract lists for it under x-sse-events.
//
// # Fixtures
//
// The fixtures are methods of [DB], promoted to [Harness]. They insert rows with
// plain SQL, in the order the product creates them, and never around the schema:
// every constraint and trigger applies, and a fixture the schema refuses fails the
// test with the database's message. Where the schema demands a second person or a
// frozen record, the fixture provides one: a payout destination is activated by a
// two-person approval between two members of staff, and an auction is published
// only after its listing is frozen.
//
// Confidential columns are filled with values encrypted under the keys of
// config.ForTest and bound to their row as [FieldAAD] describes.
//
// What fixtures leave out belongs to a domain: they write no auction_events, bid
// commands, quotes, notifications or settlements. A test that needs those goes
// through the domain's own code.
package testkit
