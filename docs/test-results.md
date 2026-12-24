# Test results

Recorded on 24 December 2026 at commit `f85fe34`, on one Linux machine (4 processors, 16 GB) with
Go 1.27.5, Node 22.24, PostgreSQL 16.16 and Chromium. The first table is
for that code, except the migration check, which ran at an earlier commit with the same migrations.
Everything that was not run is listed under [Not run](#not-run).

## Summary

| Check | Command | Result |
|---|---|---|
| Go tests on real PostgreSQL, with the race detector | `make test-go` | 2,203 passed, 0 failed, 0 skipped, no data race |
| Go formatting, vet, `golangci-lint` | `gofmt`, `go vet`, `golangci-lint run` | clean, 0 issues |
| API contract is bundled, valid and matches the typed client | `go run ./tools/apibundle -check`, `pnpm api:types` | up to date |
| Generated query code matches its SQL | `make sqlc` | up to date |
| Web unit and component tests | `pnpm test` | 1,128 passed, 0 failed |
| Web formatting, lint, types, production build | `pnpm format:check`, `lint`, `typecheck`, `build` | clean |
| Browser suite on the production build, desktop and phone | `make e2e` | 225 passed, 0 failed, 23 skipped |
| Published vulnerabilities in the web's production dependencies | `pnpm audit --prod` | none known |
| Migrations from an empty database, and `down` to zero and up again | `alder migrate` | all 12 pass; nothing is left after `down` |

The skipped browser tests are the ones that make sense on one kind of screen only: a phone sheet on
a desktop, a mouse on a phone, or a scan whose answers do not depend on the screen.

The Go figure counts tests and their subtests, in 36 packages. The four tests that need Redis ran
against a local one; without `REDIS_URL` they are skipped.

## The complete path

`web/e2e/journey.spec.ts` takes one car from submission to payout in a browser, each person in a
session of their own: the seller submits, a reviewer approves, an auction manager publishes, two
buyers bid, the lot is extended and closes by itself, the winner pays in the sandbox, both agree on a
pickup and confirm every handover step, two members of staff approve the payout account, and the
payout is recorded. `internal/app` runs the same path over HTTP
(`TestJourneyFromSubmissionToHandover`), and one where the reserve is not met.

## Bidding

All on real PostgreSQL, in `internal/bidding`. Where repetitions are given, the test was also
repeated on its own.

| Requirement | Test | Result |
|---|---|---|
| 100 simultaneous bids for the same minimum: one accepted, the count rises by one | `TestHundredSimultaneousBidsForTheSameMinimum` | passes; 25 repetitions, 0 failures |
| Closing workers compete: one closes, one winner, one settlement | `TestCompetingClosingWorkers` | passes; 25 repetitions, 0 failures |
| A close races a bid | `TestCloseRacingABid` | passes; 22 repetitions, 660 races, 0 failures |
| A repeated request returns the first outcome and places nothing | `TestDuplicateRetriesReturnTheOriginalOutcome`, `TestSameKeyRacedWithDifferentData` | passes |
| Rising bids from several buyers | `TestAscendingBidsFromAlternatingBidders` | passes |
| A bid that waits for the lock past the deadline is late | `TestBidWaitingOnTheRowLockPastTheDeadline` | passes |
| 18:00:00, extended by a bid at 17:59:45 to 18:01:45 and again to 18:03:30; a bid at 18:03:30 is late | `TestDecideClosingExample`, `TestRepeatedExtensions` | passes |
| A worker restarts with overdue lots | `TestWorkerRestartRecoversOverdueAuctions` | passes |
| Reserve not met, no bids, sold | `TestClosingOutcomes`, `TestJourneyReserveNotMet` | passes |
| Bid history cannot be changed, with the application's own database role | `TestTheDatabaseDefendsTheLedger`, `TestTheApplicationRoleCannotRewriteHistory` | passes |
| Two people for a live cancellation, also in the database | `TestCancellingALiveAuctionTakesTwoPeople`, `TestTheDatabaseDemandsTwoPeople` | passes |

**In two browsers** (`web/e2e/marketplace.spec.ts`): one buyer bids, the other outbids, the first is
told without reloading, confirms a minimum that has gone stale and is asked to review the new one, goes
offline and returns, and both see the same history. The example of Lot 024 is checked to the rupee:
bid PKR 8,475,000, fee PKR 84,750, total PKR 8,559,750.

## Permissions and private data

| Requirement | Where | Result |
|---|---|---|
| Every operation of the contract is refused to visitors, members and staff without the role | `TestEveryOperationIsClosedToWhomTheContractSays` | passes |
| Nobody reaches another person's records or documents | `TestStrangersDoNotReachPrivateRecords` | passes |
| Sellers, their team, staff and people without approval cannot bid | `TestWhoMayNotBid` | passes |
| Reserves and bidders' identities are in no public answer or event | `TestNothingLeaksTheReserveOrABidder`, `TestStreamPayloadsArePublic` | passes |
| No page, component data or API answer read by a browser carries a full chassis, identity or account number, or a reserve, except where the role needs it | `web/e2e/private-values.spec.ts`: a visitor, a buyer, a seller and each of six staff roles, on every kind of page | passes |
| Duplicate, late, forged and unknown payment events; refunds; default | `internal/settlement` (`webhook`, `reconcile`, `refund`, `default` tests) | passes |

The last scan first reported a defect: compliance and support staff were offered links to bidder and
seller profiles that their role does not open. No private value was exposed, and the links are gone.

The security checklist, with what is met and what is not, is in
[security/asvs-5.0-level-2.md](security/asvs-5.0-level-2.md).

## Accessibility and layout

- axe (WCAG 2.2 A and AA rules) finds nothing on any kind of page: public, account, seller, staff.
- No kind of page scrolls sideways at 320 pixels. The home, auction, lot and bidding pages were also
  checked at 390, 768, 1024 and 1440.
- By keyboard alone: preparing and abandoning a bid, the gallery, the Condition index, dialogs that keep
  and return focus, a visible focus ring, a skip link.
- With text enlarged to twice its size and with the text spacing of WCAG 1.4.12, nothing is cut off.
- A new bid and being outbid are announced once. The countdown is never announced.
- With reduced motion, nothing moves.

A late run found one defect: a page that refreshed in place could be without a title for up to 0.7 s on
a slow phone. After the fix, 72 refreshes at three speeds showed no gap. No test repeats this
measurement.

Automated rules find only part of what matters. **No screen reader was used**, and nobody who relies on
assistive technology has tried the application.

## Performance

Laboratory figures from `web/scripts/vitals.mjs`: a simulated mid-range phone (390 pixels, processor
slowed four times, 150 ms round trip, 1.6 Mbit/s), production build, demo data. Median of three runs.

| Page | Largest contentful paint | Layout shift | Slowest interaction | Transferred |
|---|---|---|---|---|
| `/` | 1.56 s | 0.001 | 112 ms | 620 KB |
| `/auctions` | 1.80 s | 0.000 | 96 ms | 648 KB |
| `/lots/24` | 1.71 s | 0.000 | 80 ms | 839 KB |

These are not field data. The targets (LCP 2.5 s, INP 200 ms, CLS 0.1) are defined for the 75th
percentile of real visits, which can only be measured after launch.

## Screenshots

[`docs/screenshots`](screenshots), at 1440 and 390 pixels, from the production build with demo data:
home, live auctions, results, lot, bid confirmation, a buyer's sale, the seller's overview, listings and
new listing, and the staff overview, review queue and one review. The vehicles are drawings labelled
as illustrations.

## Restore and start-up

- An encrypted backup was restored into an empty server. Bids, results, settlements, payments and audit
  entries were identical by fingerprint. Steps and timings are in
  [security/backup-and-restore.md](security/backup-and-restore.md).
- With `APP_ENV=production` the program refuses to start without its configuration, and with demo mode,
  the sandbox payment provider, insecure cookies or live payments. It also refuses a database that
  contains demo data. The pages below `/dev` answer 404.
- The steps of the README were followed in a fresh clone, and the application ran.

## Not run

| What | Why |
|---|---|
| The CI workflow | It runs on pull requests and on `main`. None has been opened |
| The Docker images and `docker compose` | There is no Docker daemon on this machine. The files were only read through |
| `govulncheck` | Its database, vuln.go.dev, is not reachable from this network. Run `make vuln` |
| Real mail, text messages, object storage, malware scanner, payment provider | None is connected. Payments run against the local sandbox; the drivers were tested against stand-ins |
| TLS, a proxy or CDN in front, several machines | Nothing has been deployed |
| Point-in-time recovery | Needs the chosen database host |
| Load | The tests prove correctness under contention on one machine, not capacity |
| Browsers other than Chromium | Only Chromium is installed |

## Known limits

**Money.** The seller's payout is recorded, not sent. A partial refund does not reduce the seller's
proceeds. One member of the finance team can refund or record a payout alone; only the payout account
and a live cancellation need two people. Partial refunds, holding a payout and comparing an order with
the provider are tested in the API and were tried by hand in the browser, but have no browser test.

**Auctions.** A lot whose deadline passes during an outage closes on the bids it had. The total of a
buyer's open bids is not limited beyond the limit for one bid. The review of a listing names what stands
in the way of an approval, but contact details in the seller's texts are found only when approval is tried.

**Accounts.** Members may use a password alone. New passwords are compared with a built-in list, not
with known breaches. There is no procedure for a lost second factor. One administrator can appoint
another. Closing an account goes through support.

**Data.** Most retention periods are a proposal that is not carried out yet:
[policies/data-retention.md](policies/data-retention.md) lists the gaps. Number plates in photographs are
covered by hand. `make demo-reset` leaves about 100 MB of image files from the previous run.

**Reviews.** The seller and staff pages were written after the internal security review and have been
checked by their own authors only. Nobody outside this project has reviewed anything:
[production-decisions.md](production-decisions.md) lists what needs an independent review.
