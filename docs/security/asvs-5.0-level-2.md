# OWASP ASVS 5.0.0, Level 2

An independent review of the application against every requirement of Level 1 and Level 2 of the
Application Security Verification Standard, version 5.0.0.

- **Date:** 24 December 2026
- **Commit reviewed:** `5d14c26`
- **Changed since:** 6.1.2 and 6.2.11, the first row on high bids in 5.1 that was missing, and the default of the
  container image (13.4.2). The rows below show the state after these changes, which were made and tested by the
  authors of the application, not by the reviewer.
- **Subject:** the source code, and the service and web application started from it on one machine.
  Nothing is deployed, so everything that belongs to a deployment is open.
- **Not a certificate.** The reviewer did not write the application but repaired it during the review (section 6).
  The bidding engine and the settlement were attacked by others, and are judged here only where a
  requirement asks for them.
- **Not seen by the reviewer:** the seller and staff pages of the web application, which were added afterwards.
  Their authors tested who gets in (`web/e2e/admin.spec.ts`), that each role is sent no private value
  (`web/e2e/private-values.spec.ts`) and that the files of a listing are closed to the seller's team
  (`internal/media/upload_test.go`). An independent review of these pages is still open.

## 1. Summary

| Chapter | Met | Partly met | Not met | Needs independent review | Not applicable | Total |
|---|---:|---:|---:|---:|---:|---:|
| V1 Encoding and sanitisation | 20 |  |  |  | 7 | 27 |
| V2 Validation and business logic | 9 | 2 |  |  |  | 11 |
| V3 Web frontend | 17 | 1 |  |  | 1 | 19 |
| V4 API and web service |  | 2 |  | 2 | 6 | 10 |
| V5 File handling | 7 | 2 |  |  |  | 9 |
| V6 Authentication | 21 | 7 | 2 |  | 5 | 35 |
| V7 Session management | 11 | 5 |  |  | 2 | 18 |
| V8 Authorisation | 5 | 1 |  |  | 1 | 7 |
| V9 Self-contained tokens | 5 |  |  |  | 2 | 7 |
| V10 OAuth and OIDC |  |  |  |  | 29 | 29 |
| V11 Cryptography | 9 | 4 |  |  | 1 | 14 |
| V12 Secure communication |  | 2 |  | 6 | 1 | 9 |
| V13 Configuration | 3 | 7 |  | 3 |  | 13 |
| V14 Data protection | 4 | 4 | 1 |  |  | 9 |
| V15 Secure coding and architecture | 5 | 6 | 1 |  | 1 | 13 |
| V16 Security logging and error handling | 10 | 5 |  | 1 |  | 16 |
| V17 WebRTC |  |  |  |  | 7 | 7 |
| **All** | **126** | **48** | **4** | **12** | **63** | **253** |

| Level | Met | Partly met | Not met | Needs independent review | Not applicable | Total |
|---|---:|---:|---:|---:|---:|---:|
| Level 1 | 51 | 6 | 1 | 4 | 8 | 70 |
| Level 2 | 75 | 42 | 3 | 8 | 55 | 183 |

What the words mean:

- **Met:** shown by a file and by a test or a command that was run.
- **Partly met:** true for the greater part. The gap says what is missing.
- **Not met:** missing.
- **Needs independent review:** cannot be shown from the code, because it depends on the deployment or on people.
- **Not applicable:** the application has nothing of the kind. The reason is given.

The gaps that matter most, in this order:

1. **Members can use a password alone** (6.3.3). A high bid asks for it again, but not for a second factor. New
   passwords are checked against common ones and our own words, but not against breached ones (6.2.4, 6.2.12).
2. **The edge decides whether addresses can be trusted.** Limits and records depend on an edge proxy that
   overwrites `X-Forwarded-For` (4.1.3, 15.3.4) and does not log queries (14.2.1).
3. **Unencrypted connections to PostgreSQL, Redis and the scanner are accepted** in production (12.3.1, 12.3.2).
4. **Nobody can recover an account whose second factor and codes are lost** (6.4.4). Without a procedure, someone
   will improvise one.
5. **No alarm and no separate log store.** Where logs go, who reads them and how long they stay is undecided
   (16.1.1, 16.3.3, 16.4.3).
6. **No classification of data, and most of the periods of retention are not carried out** (14.1.1, 14.1.2, 14.2.4).
7. **No time frame for repairing vulnerable components** (15.1.1), and no bill of materials (15.1.2).

## 2. How to run the evidence again

The names of tests are functions in the Go packages; `go test ./... -run '^TestName$'` runs one. The files
`*.test.ts` and `*.test.tsx` belong to the web application. The codes stand for these commands:

| Code | What | How |
|---|---|---|
| E1 | Go tests against a real PostgreSQL 16, vet, contract. In the one full run every package passed except `internal/bidding`: `TestCloseRacingABid` decided all 30 of its races correctly, but on the busy machine the close came first each time, and the test asks for both orders. It passed in five further runs | `TEST_DATABASE_URL=… go test -p 2 ./...`, `go vet ./...`, `go run ./tools/apibundle -check` |
| E2 | Web tests, types, lint, production build | in `web`: `pnpm test`, `pnpm typecheck`, `pnpm lint`, `pnpm build` |
| E3 | Responses as sent. Headers of pages, missing pages, the API, private files and build files; TRACE; four pages in a browser, looking for policy violations; signing out in a browser | `pnpm build && APP_ENV=production pnpm start`, then `curl -sD - -o /dev/null <address>` |
| E4 | Starting with a production configuration, sound at first, then with one setting changed at a time: all 23 changes tried were refused with exit code 3 | `APP_ENV=production … alder api` |
| E5 | Dependencies: no known vulnerability in the web application; checksums of the Go modules right. **`govulncheck` could not run, because its database was not reachable.** The build pipeline runs it | in `web`: `pnpm audit --prod`; `go mod verify` |
| E6 | Hostile uploads (HTML and SVG as pictures, a picture claiming 60,000 by 60,000 pixels, cut-off files, the harmless malware test file, a picture with HTML after its end, path and line-break names) and altered links to files; search of the built web files for secrets | requests to `/v1/uploads` and `/v1/files`; `grep -rE` in `web/.next/static` |
| E7 | Search of the sources, their history and the settings for constructs that must not occur, among them `dangerouslySetInnerHTML`, `eval`, `localStorage`, `document.cookie`, `postMessage`, `exec.Command`, `unsafe`, `crypto/md5`, joined SQL and keys | `git grep -nE '…'`, `git log -p` |
| E8 | A finished sale kept from `TestJourneyFromSubmissionToHandover`: 20 pages and 23 addresses of the API read as visitor, seller, buyer and runner-up, then a dump of the database, the queue, the messages and all logs, searched for the reserve, chassis and registration number, private address, storage keys, reasons of the review and addresses of others | the test, `alder api`, `curl`, `pg_dump`, `grep` |
| E9 | The API and the worker running as a login that does not own the tables | `TestTheServiceRunsAsTheApplicationRole`, `TestTheApplicationRoleCannotRewriteHistory`, and `alder api` with such a `DATABASE_URL` |
| E10 | Replacing keys under a running session | `docs/security/incident-response.md`, section 6 |

## 3. Requirements

### V1 Encoding and sanitisation

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 1.1.1 | 2 | Input is decoded once, before it is checked | Met | `internal/platform/httpx/decode.go`, `internal/platform/httpx/params.go`; `TestDecodeJSONRejections`, `TestPathUUID`, `TestFSRefusesKeysThatWouldEscape` | A key given twice in a JSON body is accepted and the last one counts. |
| 1.1.2 | 2 | Output is encoded as the last step or by the interpreter | Met | `internal/platform/httpx/respond.go`, `internal/notifications/render.go`; `TestJSONEscapesMarkup`, `TestTextFromANoticeIsMadeSafe`; pages are encoded by React (E7) |  |
| 1.2.1 | 1 | Encoding fits the context (HTML, attributes, headers) | Met | `internal/platform/httpx/respond.go`, `web/src/lib/markdown/legal-markdown.test.ts`; `TestJSONEscapesMarkup`, `TestEmailLayout`; no raw HTML anywhere in the web application (E7) |  |
| 1.2.2 | 1 | Values in URLs are encoded; only safe protocols | Met | `web/src/lib/routes.ts`, `web/src/lib/routes.test.ts`, `internal/platform/storage/storage.go`; `TestValidateKey`, `TestTheWayBackIsAlwaysAPathOfOurs` |  |
| 1.2.3 | 1 | JavaScript and JSON are built with encoding | Met | `internal/platform/httpx/respond.go`; `TestJSONEscapesMarkup`; no script text is assembled in the web application (E7) |  |
| 1.2.4 | 1 | Database queries are parameterised | Met | `internal/identity/queries/users.sql` and the other `queries` folders (generated code, checked in the build pipeline), `internal/admin/search.go`; `TestSearchRecords`, `TestCatalogueRefusesInvalidParameters`; the only concatenated statements quote an identifier (E7) |  |
| 1.2.5 | 1 | No operating system command injection | Met | `cmd/alder/main.go`; the service starts no other program (E7) |  |
| 1.2.6 | 2 | No LDAP injection | Not applicable |  | No directory service is used. |
| 1.2.7 | 2 | No XPath injection | Not applicable |  | No XPath is used. |
| 1.2.8 | 2 | LaTeX processors are restricted | Not applicable |  | No LaTeX is used. |
| 1.2.9 | 2 | Special characters are escaped in regular expressions | Met | `internal/bidding/admin_view.go` (escapes the wildcards of a LIKE pattern), `internal/identity/queries/admin.sql` (plain substring search); every regular expression is a constant (E7) |  |
| 1.3.1 | 1 | HTML from editors is sanitised | Not applicable |  | No field accepts HTML. All text from people is shown as plain text. |
| 1.3.2 | 1 | No eval or other dynamic execution | Met | `web/src/lib/security/headers.ts` (the content policy has no `unsafe-eval` outside development), `web/src/lib/security/headers.test.ts`; E7 |  |
| 1.3.3 | 2 | Data for a dangerous context is restricted first | Met | `internal/auctions/filters.go`, `internal/media/inspect.go`; `TestControlCharactersAreRefused`, `TestTextWithANulCharacterIsInvalidInput`, `TestSanitiseFilename` |  |
| 1.3.4 | 2 | Uploaded SVG is made safe | Met | `internal/media/inspect.go`: SVG is not an accepted type, under its own name or another; `TestInspectRefusesWhatIsNotAnAcceptedFile`; E6 |  |
| 1.3.5 | 2 | Markdown, CSS and similar content is disabled or sanitised | Met | `web/src/lib/markdown/legal-markdown.test.ts`: the only Markdown is the legal text shipped with the service; text from people is never interpreted (E7) |  |
| 1.3.6 | 2 | No server-side request forgery | Met | `internal/platform/config/validate.go`: every address the service connects to comes from its configuration, none from a request; `TestValidateRules`; E7 |  |
| 1.3.7 | 2 | No template injection | Met | `internal/notifications/render.go`; `TestTextFromANoticeIsMadeSafe`; no template engine is used (E7) |  |
| 1.3.8 | 2 | No JNDI injection | Not applicable |  | No Java. |
| 1.3.9 | 2 | No memcache injection | Not applicable |  | No memcache. Redis holds only rate limit counters, under hashed keys (`TestRedisKeysHideTheCallersKey`). |
| 1.3.10 | 2 | Format strings cannot be supplied from outside | Met | `internal/platform/httpx/problem.go`; `go vet ./...` checks every format string (E1) |  |
| 1.3.11 | 2 | No SMTP or IMAP injection | Met | `internal/platform/mail/smtp.go`; `TestSMTPRefusesHeaderInjection` |  |
| 1.4.1 | 2 | Memory-safe strings and copies | Met | `go.mod`: Go and TypeScript only, without `unsafe` or C code of our own (E7) |  |
| 1.4.2 | 2 | No integer overflow | Met | `internal/fees/calc.go`, `internal/platform/httpx/params.go`; `TestOverflowIsAnErrorNotAWrongNumber`, `TestMulBpsMatchesArbitraryPrecision`, `TestQueryInt` |  |
| 1.4.3 | 2 | Memory and resources are released | Met | `internal/platform/events/hub.go`; `TestResourcesAreReleasedOnceNewestFirst`, `TestHubCancelEndsTheSubscription`, `TestConnLimiterReleaseIsIdempotent` |  |
| 1.5.1 | 1 | XML parsers do not resolve external entities | Not applicable |  | The service parses no XML from people. The storage client reads XML only from the configured object store. |
| 1.5.2 | 2 | Deserialisation accepts only expected types | Met | `internal/platform/httpx/decode.go`: JSON into fixed types, unknown fields refused; `TestDecodeJSONRejections`, `TestDecodeRejectsWhatEnqueueWouldNotHaveWritten` |  |

### V2 Validation and business logic

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 2.1.1 | 1 | Rules for the format of input are documented | Met | `api/openapi.yaml` gives type, pattern and length of every field; `go run ./tools/apibundle -check` (E1), and every test response is held against it (`TestContractCheckCatchesWrongResponses`) |  |
| 2.1.2 | 2 | Rules for combinations of input are documented | Partly met | `api/src/seller.yaml`, `api/src/bidding.yaml` describe them per operation | No single list, so nobody can check that none is missing. |
| 2.1.3 | 2 | Business limits are documented, per person and overall | Partly met | `config/market.json` (bid steps, extension, fees), `api/src/bidding.yaml` (personal bid limit), section 4 below | A personal bid limit is optional and holds for each bid alone. No stated limit on how much one bidder may have open at once, and no decision that there is none. |
| 2.2.1 | 1 | Input is validated against expectations | Met | `internal/platform/httpx/decode.go`, `internal/vehicles/input.go`; `TestUpdateSellerListing_Validation`, `TestSellerProfile_Validation`, `TestSignUpValidation`, `TestSavedSearchValidation` |  |
| 2.2.2 | 1 | Validation happens on the server | Met | `internal/platform/httpx/decode.go`; the same tests call the API without the web application, as did E6 |  |
| 2.2.3 | 2 | Combined values must make sense together | Met | `internal/vehicles/completeness.go`, `internal/bidding/decide.go`; `TestUpdateSellerListing_ReserveChoice`, `TestConfirmationMustMatchTheQuote`, `TestPickupIsAgreedByEqualTerms` |  |
| 2.3.1 | 1 | Steps happen in order and cannot be skipped | Met | `internal/settlement/party_actions.go`, `internal/vehicles/listing_flow.go`; `TestHandoverGoesStepByStep`, `TestSubmitListing_IncompleteListsWhatIsMissing`, `TestJourneyFromSubmissionToHandover` |  |
| 2.3.2 | 2 | Business limits are enforced | Met | `internal/bidding/decide.go`, `internal/vehicles/listing_write.go`; `TestDecidePriceRules`, `TestCreateSellerListing_DraftLimit`, `TestSavedSearchLimitHoldsUnderConcurrency` |  |
| 2.3.3 | 2 | A business operation succeeds whole or not at all | Met | `internal/platform/pg/tx.go`; `TestInTxRollsBackOnPanic`, `TestAbortedCloseLeavesNothingBehind`, `TestExecutorFailureRollsEverythingBack` |  |
| 2.3.4 | 2 | Limited things cannot be taken twice | Met | `internal/bidding/engine.go`; `TestHundredSimultaneousBidsForTheSameMinimum`, `TestCompetingClosingWorkers`, `TestSimultaneousCheckoutsOpenOneOrder` |  |
| 2.4.1 | 2 | Automation and excessive calls are held back | Met | `internal/platform/ratelimit/policies.go`, `internal/platform/httpx/middleware_guard.go`; `TestDefaultRateLimitIsPerClientAddress`, `TestRateLimitKeyOfAnIPv6ClientIsItsNetwork`, `TestAMalformedForwardedAddressIsStillLimited` | Limits are per address and per account. Traffic from many addresses has to be stopped at the edge. |

### V3 Web frontend

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 3.2.1 | 1 | Browsers cannot show a response in the wrong context | Met | `internal/platform/storage/fs_http.go`, `internal/platform/httpx/middleware_guard.go`; `TestPresentationOfSignedDownloads`, `TestSecurityHeaders`; E3, E6 |  |
| 3.2.2 | 1 | Text is shown as text | Met | `web/src/test/privacy.test.ts` and the component tests; `dangerouslySetInnerHTML`, `innerHTML` and `document.write` do not occur (E7) |  |
| 3.3.1 | 1 | Cookies are Secure and carry a protected prefix | Met | `internal/platform/authn/cookie.go`, `internal/identity/web.go`; `TestCookiesFollowTheConfiguration`, `TestDeployedEnvironmentsRefuseLocalConveniences`; E4 |  |
| 3.3.2 | 2 | SameSite is set for the purpose of the cookie | Met | `internal/platform/authn/cookie.go`; `TestCookieAttributes`, `TestSessionCookieAttributes` (Lax: links from emails must work) |  |
| 3.3.3 | 2 | Cookies carry the `__Host-` prefix | Met | `internal/platform/config/validate.go`; `TestAnonymousCSRFCookieFollowsTheSessionCookie`; a deployed service refuses another name (E4) |  |
| 3.3.4 | 2 | Session cookies are HttpOnly and sent only as a cookie | Met | `internal/platform/authn/cookie.go`; `TestSessionCookieAttributes`, `TestCSRFTokenIsNeverSentInACookieOrHeader` |  |
| 3.4.1 | 1 | Strict-Transport-Security of a year or more, with subdomains | Met | `web/src/proxy.ts`, `web/next.config.ts`, `internal/platform/httpx/middleware_guard.go`; `TestSecurityHeaders`, `web/src/proxy.test.ts`; E3 | The web server answers the TRACE method itself with an error that carries no headers. |
| 3.4.2 | 1 | Cross-origin access is fixed or on a list | Met | `internal/platform/httpx/middleware_guard.go`: no response allows another origin; `TestCrossOrigin`, `TestCrossOriginStateChangesAreRefused`; E3 |  |
| 3.4.3 | 2 | A content security policy with nonces, no objects, no base address | Met | `web/src/lib/security/headers.ts`, `web/src/lib/security/headers.test.ts`; four pages opened in a browser without a violation (E3) | `style` attributes are allowed inline. |
| 3.4.4 | 2 | `nosniff` on every response | Met | `web/src/proxy.ts`, `web/next.config.ts`; `TestSecurityHeaders`, `web/src/proxy.test.ts`; E3 |  |
| 3.4.5 | 2 | A referrer policy | Met | `web/src/lib/security/headers.ts`, `web/src/app/recover/reset/page.tsx` (no referrer from pages with a token); `web/src/lib/security/headers.test.ts`; E3 |  |
| 3.4.6 | 2 | `frame-ancestors` on every response | Met | `web/src/lib/security/headers.ts`, `web/next.config.ts`; `TestSecurityHeaders`, `web/src/proxy.test.ts`; E3 |  |
| 3.5.1 | 1 | State changes need a token that another site cannot send | Met | `internal/platform/authn/csrf.go`; `TestSessionCSRFProtectsEveryStateChange`, `TestVisitorsNeedTheCSRFPair`, `TestCrossOriginStateChangesAreRefused` |  |
| 3.5.2 | 1 | A simple request cannot reach a sensitive function | Met | `internal/platform/httpx/middleware_guard.go`; `TestRequireJSON`, `TestVerifyCSRF` |  |
| 3.5.3 | 1 | Sensitive functions do not answer to GET | Met | `api/openapi.yaml`, `internal/platform/httpx/router.go`; `TestRouterRoutesByMethodAndPath`; opening a link from an email changes nothing until a button is pressed |  |
| 3.5.4 | 2 | Separate applications have separate host names | Partly met | `internal/platform/config/config.go`: files are served from their own address in deployed environments (E4) | The staff console shares its host name, and so its cookie, with the public site. A script fault on a public page would reach staff functions. |
| 3.5.5 | 2 | Messages between windows are checked | Not applicable |  | No `postMessage` receiver exists (E7). |
| 3.7.1 | 2 | Only supported client technology | Met | `web/package.json`; no plugins (E7); E5 |  |
| 3.7.2 | 2 | Redirects to other sites only from a list | Met | `web/src/lib/routes.ts`, `web/src/lib/routes.test.ts`; `TestTheWayBackIsAlwaysAPathOfOurs`, `TestEmailVerificationReturnsToTheLot` |  |

### V4 API and web service

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 4.1.1 | 1 | Content-Type matches the content and names the character set | Partly met | `internal/platform/httpx/respond.go`; `TestOKMatchesTheContract`; E3 | `robots.txt`, `sitemap.xml` and `icon.svg` are sent without a character set. |
| 4.1.2 | 2 | Only pages redirect from HTTP to HTTPS | Needs independent review | The application never redirects between them. | Set at the edge. The API address must refuse plain HTTP instead of redirecting. |
| 4.1.3 | 2 | Headers set by a proxy cannot be set by the caller | Partly met | `internal/platform/httpx/clientip.go`; `TestClientIP`, `TestAMalformedForwardedAddressIsStillLimited`; a trusted range that covers everyone is refused (`TestValidateRules`) | `web/src/lib/api/server.ts` passes on `X-Forwarded-For` as it arrives. The edge has to overwrite it. A caller may choose the request id, within a fixed format. |
| 4.2.1 | 2 | Message boundaries are read the same way everywhere | Needs independent review | Go `net/http` and Node are used unchanged. | Depends on the edge proxy in front of them. |
| 4.3.1 | 2 | GraphQL queries are bounded | Not applicable |  | No GraphQL. |
| 4.3.2 | 2 | GraphQL introspection is off | Not applicable |  | No GraphQL. |
| 4.4.1 | 1 | WebSockets use TLS | Not applicable |  | No WebSockets. Live updates are server-sent events under the ordinary session (`TestStreamRequiresASession`, `TestStreamEndsWithTheSession`). |
| 4.4.2 | 2 | The origin of a WebSocket is checked | Not applicable |  | No WebSockets. Live updates are server-sent events under the ordinary session (`TestStreamRequiresASession`, `TestStreamEndsWithTheSession`). |
| 4.4.3 | 2 | WebSocket tokens follow the session rules | Not applicable |  | No WebSockets. Live updates are server-sent events under the ordinary session (`TestStreamRequiresASession`, `TestStreamEndsWithTheSession`). |
| 4.4.4 | 2 | WebSocket tokens come from the session | Not applicable |  | No WebSockets. Live updates are server-sent events under the ordinary session (`TestStreamRequiresASession`, `TestStreamEndsWithTheSession`). |

### V5 File handling

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 5.1.1 | 2 | Permitted types, sizes and treatment of files are documented | Partly met | `api/src/media.yaml` (types per purpose, quarantine, what happens to a refused file) | The size per purpose and the pixel limit are only in `internal/media/purposes.go` and `internal/media/inspect.go`. |
| 5.2.1 | 1 | Files are limited to a size that can be handled | Met | `internal/media/purposes.go` (10 to 25 MiB), `internal/media/upload.go`; `TestUploadContentRefusesBadFilesAndKeepsNothing`, `TestRequestsLargerThanTheCeilingAreRefused`; E6 |  |
| 5.2.2 | 1 | The content must be of the type the file claims | Met | `internal/media/inspect.go`; `TestInspectReadsTypeAndDimensionsFromTheFileItself`, `TestInspectRefusesWhatIsNotAnAcceptedFile`, `TestWithExtensionFollowsTheContent`; E6 | Published pictures are drawn again. Private originals and PDF files are kept as they arrived. |
| 5.2.3 | 2 | Compressed files are checked before they are opened | Met | `internal/media/inspect.go`: no archives; a picture of more than 50 million pixels is refused before decoding; `TestInspectAcceptsAnImageAtThePixelCeiling`; E6 |  |
| 5.3.1 | 1 | Uploaded files are never run on the server | Met | `internal/platform/storage/fs_http.go`; `TestFSContentTypes`, `TestLocalFilesAreServedOnlyWithAValidLink`; E6 |  |
| 5.3.2 | 1 | File paths are not built from what people send | Met | `internal/media/keys.go`, `internal/platform/storage/storage.go`; `TestValidateKey`, `TestFSRefusesKeysThatWouldEscape`, `TestFSDoesNotFollowLinksOutOfItsRoot`; E6 |  |
| 5.4.1 | 2 | File names from people are checked, and downloads are named | Met | `internal/media/upload.go`, `internal/platform/storage/storage.go`; `TestSanitiseFilename`, `TestPresentationOfSignedDownloads` |  |
| 5.4.2 | 2 | File names are encoded in headers | Met | `internal/platform/storage/storage.go`; `TestPresentationOfSignedDownloads`, `TestSignedURLFixesThePresentation`; E6 |  |
| 5.4.3 | 2 | Files are scanned for malware | Partly met | `internal/media/scanner.go`; `TestClamAVScansThroughINSTREAM`, `TestClamAVFailuresAreNeverAVerdict`, `TestOnlyClamAVScansWhereRealUploadsArrive`; a deployed service refuses to start without a scanner (E4) | Never run with a real scanner, only with a stand-in that speaks its protocol. |

### V6 Authentication

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 6.1.1 | 1 | Defences against password guessing are documented | Partly met | Section 4 below; `api/src/identity.yaml` | Recorded as built. The owner has not decided on them. |
| 6.1.2 | 2 | A list of words that may not be used in passwords is documented | Met | `internal/identity/data/context-words.txt`: our name, the trade, cities and makes | To be revised with the brand and the market. |
| 6.1.3 | 2 | All ways to sign in are documented with their strength | Partly met | Section 4 below; `api/src/identity.yaml` | Recorded as built. The owner has not decided on them. |
| 6.2.1 | 1 | Passwords have at least 8 characters | Met | `internal/identity/passwords.go` (12); `TestPasswordPolicy` |  |
| 6.2.2 | 1 | People can change their password | Met | `internal/identity/reauth.go`; `TestChangePassword` |  |
| 6.2.3 | 1 | A change needs the current password | Met | `internal/identity/reauth.go`; `TestChangePassword` |  |
| 6.2.4 | 1 | New passwords are checked against the 3000 most common that fit the rules | Partly met | `internal/identity/passwords.go`, `internal/identity/data/common-passwords.txt`; `TestPasswordPolicy`: also refuses a common word with digits around it, or repeated | 2087 entries, of which 10 have twelve characters or more. |
| 6.2.5 | 1 | No rules about the kinds of characters | Met | `internal/identity/passwords.go`; `TestPasswordPolicy` |  |
| 6.2.6 | 1 | Password fields hide what is typed | Met | `web/src/components/auth/sign-in-form.tsx`, `web/src/components/account/security-panels.tsx`; every password field has `type="password"` (E7) |  |
| 6.2.7 | 1 | Pasting and password managers work | Met | `web/src/components/auth/sign-in-form.tsx` (`autocomplete` is set, no paste handler, E7) |  |
| 6.2.8 | 1 | The password is checked exactly as typed | Met | `internal/identity/passwords.go`; `TestPasswordPolicy`, `TestSignIn` |  |
| 6.2.9 | 2 | 64 characters and more are allowed | Met | `internal/identity/passwords.go` (128); `TestPasswordPolicy` |  |
| 6.2.10 | 2 | Passwords do not expire | Met | `db/migrations/00002_identity.sql`: no expiry exists; `TestSignIn` |  |
| 6.2.11 | 2 | The documented words are refused in passwords | Met | `internal/identity/passwords.go`; `TestSignUpValidation` | The names and the email address of the person are not checked. |
| 6.2.12 | 2 | New passwords are checked against breached passwords | Not met |  | No breached-password set or service is used. |
| 6.3.1 | 1 | Password guessing and stuffing are held back | Met | `internal/identity/signin.go`, `internal/platform/ratelimit/policies.go`; `TestSignInLockout`, `TestSignInRateLimits`, `TestFailuresFromElsewhereDoNotLockTheHolderOut` |  |
| 6.3.2 | 1 | No default accounts | Met | `internal/platform/config/database.go`, `cmd/alder/seed.go`; `TestProductionRefusesADemoDatabase`, `TestCheckDatabaseRefusesDemoDataWhenDeployed`; a migrated database holds no account (E9) | There is no command to create the first administrator. It takes a statement by the database owner. |
| 6.3.3 | 2 | A second factor is needed to use the application | Partly met | `internal/platform/authn/middleware.go`; `TestStaffNeedASecondFactor`, `TestRequireStaff`: always for staff | Bidders and sellers may use a password alone. The reason, and what makes up for it, has to be written down, or a second factor asked for above an amount. |
| 6.3.4 | 2 | No undocumented way to sign in, and the same strength on each | Partly met | `api/openapi.yaml`, `internal/identity/module.go`; `TestEveryOperationIsClosedToWhomTheContractSays`, `TestRecoveryDoesNotBypassTheSecondFactor`; `/v1/dev` is absent when deployed (E4) | No undocumented way was found. But a member who has added only a passkey can still sign in with the password alone. |
| 6.4.1 | 1 | First passwords and activation codes are random and short-lived | Met | `internal/identity/tokens.go`; `TestEmailVerificationTokensExpireAndAreBoundToTheirPurpose`, `TestPhoneCodesExpireAndAreAttemptLimited`; the service never makes up a password |  |
| 6.4.2 | 1 | No password hints or secret questions | Met | `api/openapi.yaml`, `db/migrations/00002_identity.sql`: no such field (E7) |  |
| 6.4.3 | 2 | Recovery does not go around the second factor | Met | `internal/identity/recovery.go`; `TestRecoveryDoesNotBypassTheSecondFactor`, `TestRecoveryCompletion`, `TestRecoverySessionsAreNotFresh` |  |
| 6.4.4 | 2 | A lost factor is replaced only after proof of identity | Not met | Recovery codes are the only way (`internal/identity/factors.go`). | No procedure and no staff function for somebody who has lost both the factor and the codes. |
| 6.5.1 | 2 | Codes work once | Met | `internal/identity/factors.go`; `TestSecondStepWithTOTP`, `TestSecondStepWithRecoveryCode`, `TestRecoveryCompletion` |  |
| 6.5.2 | 2 | Short recovery codes are stored with a salted password hash | Partly met | `internal/identity/factors.go`: keyed HMAC-SHA256 bound to the account; `TestSecondStepWithRecoveryCode` | 50 bits each. The key is outside the database, but the hash is not a slow, salted one. |
| 6.5.3 | 2 | Codes and seeds come from a secure random source | Met | `internal/platform/secrets/token.go`, `internal/identity/factors.go`; `TestTokensAreUnique`, `TestNewTokenRefusesWeakTokens`; `crypto/rand` for every secret (E7) |  |
| 6.5.4 | 2 | Codes have at least 20 bits | Met | `internal/identity/verify.go` (six digits), `internal/identity/factors.go` (50 bits); `TestPhoneVerification`, `TestTOTPEnrolment` |  |
| 6.5.5 | 2 | Codes sent out of band last 10 minutes at most, TOTP 30 seconds | Partly met | `internal/identity/tokens.go`, `internal/identity/factors.go`; `TestPhoneCodesExpireAndAreAttemptLimited`, `TestTOTPCodeWindow` | Phone codes last 10 minutes. The recovery link lasts 30 minutes, the email verification link 24 hours, and a TOTP code of the step before or after is accepted. |
| 6.6.1 | 2 | Text message codes only as a weaker choice | Not applicable |  | Phone codes confirm a number. They never sign anyone in and are not a second factor. |
| 6.6.2 | 2 | Codes belong to the request they were made for | Met | `internal/identity/verify.go`, `internal/identity/tokens.go`; `TestEmailVerificationTokensExpireAndAreBoundToTheirPurpose`, `TestPhoneVerification`, `TestPasskeySignInRefusals` |  |
| 6.6.3 | 2 | Codes cannot be guessed | Met | `internal/identity/verify.go`; `TestPhoneCodesExpireAndAreAttemptLimited`, `TestSecondStepRefusals` |  |
| 6.8.1 | 2 | Identities from several providers cannot be confused | Not applicable |  | No outside identity provider. |
| 6.8.2 | 2 | Signed assertions are always verified | Not applicable |  | No outside identity provider. |
| 6.8.3 | 2 | SAML assertions are used once | Not applicable |  | No outside identity provider. |
| 6.8.4 | 2 | The strength reported by a provider is checked | Not applicable |  | No outside identity provider. |

### V7 Session management

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 7.1.1 | 2 | Session time limits are documented and justified | Partly met | Section 4 below | No written reason for the 14 and 30 days of members compared with NIST SP 800-63B. |
| 7.1.2 | 2 | The number of sessions at once is documented | Partly met | Section 4 below: no limit | Whether that is acceptable, above all for staff, is undecided. |
| 7.1.3 | 2 | Federated sessions are documented | Not applicable |  | No single sign-on. |
| 7.2.1 | 1 | Sessions are verified on the server | Met | `internal/platform/authn/middleware.go`; `TestAuthenticateAttachesThePrincipal`, `TestCookiesThatCannotBeSessions` |  |
| 7.2.2 | 1 | Session tokens are generated, not fixed keys | Met | `internal/platform/authn/sessions.go`; `TestCreateStoresOnlyTheHashOfTheToken` |  |
| 7.2.3 | 1 | Session tokens are random, 128 bits or more | Met | `internal/platform/secrets/token.go` (256 bits); `TestNewTokenRefusesWeakTokens`, `TestTokensAreUnique` |  |
| 7.2.4 | 1 | A new token at each authentication; the old one ends | Met | `internal/identity/session.go`; `TestSignInReplacesTheBrowsersSession`, `TestRotate`, `TestReauthenticateWithPassword` |  |
| 7.3.1 | 2 | Sessions end when idle | Met | `internal/platform/authn/sessions.go`; `TestStaffSessionExpiresAfterThirtyMinutesIdle`, `TestMemberSessionLastsTwoWeeksIdle` |  |
| 7.3.2 | 2 | Sessions have a longest lifetime | Met | `internal/platform/authn/sessions.go`; `TestTouchNeverExtendsPastTheAbsoluteExpiry`, `TestStaffLimitsApplyToTheRolesHeldNow` |  |
| 7.4.1 | 1 | An ended session is useless | Met | `internal/platform/authn/sessions.go`; `TestARevokedOrExpiredSessionIsRefused`, `TestSignOutEndsTheSession`, `TestStreamEndsWithTheSession` |  |
| 7.4.2 | 1 | Disabling an account ends its sessions | Met | `internal/identity/suspension.go`; `TestSuspendAccountsFromACase`, `TestInactiveAccountsHaveNoSessions` | There is no way to close an account yet. |
| 7.4.3 | 2 | Other sessions can be ended after a factor changes | Partly met | `internal/identity/reauth.go`, `internal/identity/recovery.go`; `TestChangePassword`, `TestRecoveryCompletion`: a new password ends them | Adding or removing a passkey or an authenticator leaves them. The person has to use "sign out other sessions" on the same page. |
| 7.4.4 | 2 | Sign-out is easy to find on every private page | Met | `web/src/components/layout/account-menu.tsx`; opened in a browser on three pages, used, and nothing private came back with the back button (E3) |  |
| 7.4.5 | 2 | Administrators can end sessions | Partly met | `internal/identity/suspension.go`; `TestSuspendAccountsFromACase` | Only by suspending the account. Without that, or for everyone, it takes the statement in `docs/security/incident-response.md`. |
| 7.5.1 | 2 | Sensitive account changes need fresh authentication | Met | `internal/identity/module.go`; `TestEmailChange`, `TestReplacingAVerifiedPhoneNeedsFreshVerification`, `TestStaffFactorsAreChangedOnlyBehindASecondFactor` |  |
| 7.5.2 | 2 | People can see their sessions and end them after authenticating again | Partly met | `internal/identity/session.go`; `TestSessionsListAndRevocation` | Ending all others needs fresh authentication. Ending a single one does not. |
| 7.6.1 | 2 | Sessions with an identity provider follow the documentation | Not applicable |  | No identity provider. |
| 7.6.2 | 2 | A session starts only with an action of the person | Met | `internal/identity/signin.go`; `TestVisitorsNeedTheCSRFPair`, `TestEmailVerificationReturnsToTheLot` |  |

### V8 Authorisation

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 8.1.1 | 1 | Rules for functions and records are documented | Met | `docs/ARCHITECTURE.md` section 3, `api/README.md` (operation index with the permission of each); held to the code by `TestRoleTable` and `TestEveryOperationIsClosedToWhomTheContractSays` |  |
| 8.1.2 | 2 | Rules for single fields are documented | Partly met | `api/src/admin-reviews.yaml`, `api/src/settlement.yaml` say what is withheld from whom | Spread over the descriptions of operations. |
| 8.2.1 | 1 | Functions are open only to those allowed | Met | `internal/platform/authz/authz.go`, `internal/app/access_test.go`; `TestEveryOperationIsClosedToWhomTheContractSays`, `TestSpecificDenials` |  |
| 8.2.2 | 1 | Records are open only to those allowed | Met | `internal/app/access_test.go`; `TestStrangersDoNotReachPrivateRecords`, `TestASaleExistsForItsTwoPartiesOnly`, `TestStaffDoNotDecideAboutTheirOwnLots`; E8 |  |
| 8.2.3 | 2 | Fields are open only to those allowed | Met | `internal/lotview/types.go`, `internal/vehicles/admin_listings.go`; `TestNothingConfidentialLeaves`, `TestGetAdminListing_WithheldByRole`, `TestStaffReadsWithholdAndAreAudited`; E8 |  |
| 8.3.1 | 1 | Rules are enforced on the server | Met | `internal/platform/authn/middleware.go`; `TestEveryOperationIsClosedToWhomTheContractSays` calls the API directly |  |
| 8.4.1 | 2 | Tenants are kept apart | Not applicable |  | One marketplace, not several. Sellers are kept apart as in V8.2.2. |

### V9 Self-contained tokens

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 9.1.1 | 1 | Self-contained tokens are verified before use | Met | `internal/platform/secrets/token.go`: signed file links are the only such tokens; `TestSignedURLValue`, `TestSignedURLCannotBeAltered`; E6 |  |
| 9.1.2 | 1 | Only listed algorithms | Met | `internal/platform/secrets/token.go`: HMAC-SHA256 always, no algorithm in the token; `TestSignedURLValue` |  |
| 9.1.3 | 1 | Keys come from the configuration only | Met | `internal/platform/config/load.go`, `internal/platform/platform.go`; `TestPublishedTestKeysAreRefusedWhenDeployed` |  |
| 9.2.1 | 1 | Expired tokens are refused | Met | `internal/platform/storage/fs_http.go`; `TestSignedURLExpires`, `TestSignedValueAndExpiryCannotBeRearranged` |  |
| 9.2.2 | 2 | A token works only for its purpose | Met | `internal/platform/platform.go` (one derived key per purpose); `TestDeriveKeySeparatesPurposes`, `TestSignedURLFixesThePresentation` |  |
| 9.2.3 | 2 | A token works only for its service | Not applicable |  | The one service that issues links also accepts them. |
| 9.2.4 | 2 | Tokens name their audience | Not applicable |  | As V9.2.3. |

### V10 OAuth and OIDC

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 10.1.1 | 2 | Tokens go only where they are needed | Not applicable |  | No OAuth or OpenID Connect. |
| 10.1.2 | 2 | Answers belong to a flow the same browser began | Not applicable |  | No OAuth or OpenID Connect. |
| 10.2.1 | 2 | The code flow is protected against forgery | Not applicable |  | No OAuth or OpenID Connect. |
| 10.2.2 | 2 | No mix-up between authorisation servers | Not applicable |  | No OAuth or OpenID Connect. |
| 10.3.1 | 2 | Access tokens are for this service | Not applicable |  | No OAuth or OpenID Connect. |
| 10.3.2 | 2 | Decisions follow the claims of the token | Not applicable |  | No OAuth or OpenID Connect. |
| 10.3.3 | 2 | People are identified by claims that cannot be reassigned | Not applicable |  | No OAuth or OpenID Connect. |
| 10.3.4 | 2 | Required strength and age are checked | Not applicable |  | No OAuth or OpenID Connect. |
| 10.4.1 | 1 | Redirect addresses are matched exactly | Not applicable |  | No OAuth or OpenID Connect. |
| 10.4.2 | 1 | Authorisation codes work once | Not applicable |  | No OAuth or OpenID Connect. |
| 10.4.3 | 1 | Authorisation codes are short-lived | Not applicable |  | No OAuth or OpenID Connect. |
| 10.4.4 | 1 | Only needed grants are allowed | Not applicable |  | No OAuth or OpenID Connect. |
| 10.4.5 | 1 | Refresh tokens cannot be replayed | Not applicable |  | No OAuth or OpenID Connect. |
| 10.4.6 | 2 | PKCE is required | Not applicable |  | No OAuth or OpenID Connect. |
| 10.4.7 | 2 | Client registration is controlled | Not applicable |  | No OAuth or OpenID Connect. |
| 10.4.8 | 2 | Refresh tokens expire | Not applicable |  | No OAuth or OpenID Connect. |
| 10.4.9 | 2 | Tokens can be revoked by the person | Not applicable |  | No OAuth or OpenID Connect. |
| 10.4.10 | 2 | Confidential clients authenticate | Not applicable |  | No OAuth or OpenID Connect. |
| 10.4.11 | 2 | Clients get only the scopes they need | Not applicable |  | No OAuth or OpenID Connect. |
| 10.5.1 | 2 | ID tokens cannot be replayed | Not applicable |  | No OAuth or OpenID Connect. |
| 10.5.2 | 2 | People are identified by the subject claim | Not applicable |  | No OAuth or OpenID Connect. |
| 10.5.3 | 2 | Server metadata must match the issuer | Not applicable |  | No OAuth or OpenID Connect. |
| 10.5.4 | 2 | The audience of ID tokens is checked | Not applicable |  | No OAuth or OpenID Connect. |
| 10.5.5 | 2 | Back-channel logout is protected | Not applicable |  | No OAuth or OpenID Connect. |
| 10.6.1 | 2 | Only safe response modes | Not applicable |  | No OAuth or OpenID Connect. |
| 10.6.2 | 2 | No forced logout | Not applicable |  | No OAuth or OpenID Connect. |
| 10.7.1 | 2 | Consent for each authorisation | Not applicable |  | No OAuth or OpenID Connect. |
| 10.7.2 | 2 | Consent is asked for clearly | Not applicable |  | No OAuth or OpenID Connect. |
| 10.7.3 | 2 | Consent can be reviewed and withdrawn | Not applicable |  | No OAuth or OpenID Connect. |

### V11 Cryptography

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 11.1.1 | 2 | A policy for keys and their life cycle | Partly met | `docs/security/incident-response.md`, section 6: every key, what it protects, how to replace it | No named holders, no interval for replacement and no approval. |
| 11.1.2 | 2 | An inventory of cryptography is kept | Partly met | `docs/security/incident-response.md`, section 6 | Certificates are missing, because nothing is deployed. Nobody is assigned to keep it. |
| 11.2.1 | 2 | Proven implementations are used | Met | `go.mod` (Go standard library, `argon2id`, `go-webauthn`); `TestEncryptDecryptRoundTrip`, `TestPasskeyRegistrationAndSignIn`; `go mod verify` (E5) |  |
| 11.2.2 | 2 | Algorithms and keys can be replaced and data encrypted again | Partly met | `internal/platform/secrets/keyring.go` (version and key id in every value); `TestKeyRotation`, `TestEnvelopeRecordsTheKey`; rehearsed with a second key (E10) | There is no job that encrypts old values again, published listings cannot be changed at all, and `BLIND_INDEX_KEY` has no second value during a change. |
| 11.2.3 | 2 | At least 128 bits of security | Met | `internal/platform/secrets/keyring.go` (AES-256), `internal/platform/config/validate.go` (keys of 32 bytes); `TestNewKeyringValidatesTheConfiguration`, `TestValidateRules` |  |
| 11.3.1 | 1 | No insecure block modes or padding | Met | `internal/platform/secrets/keyring.go` (GCM only); `TestEncryptIsRandomised`; E7 |  |
| 11.3.2 | 1 | Only approved ciphers | Met | `internal/platform/secrets/keyring.go`; `TestEncryptDecryptRoundTrip` |  |
| 11.3.3 | 2 | Encrypted data cannot be altered or moved | Met | `internal/platform/secrets/keyring.go`; `TestDecryptRejectsEveryTamperedByte`, `TestDecryptRejectsAnotherContext` |  |
| 11.4.1 | 1 | Only approved hash functions | Met | `internal/platform/secrets/blind.go` (SHA-256); no MD5 or SHA-1 of our own (E7). TOTP uses HMAC-SHA-1, as RFC 6238 and authenticator apps do; `TestTOTPCodeWindow` |  |
| 11.4.2 | 2 | Passwords are stored with a slow hash | Met | `internal/identity/passwords.go`, `internal/platform/config/config.go` (Argon2id, 64 MiB, 3 passes); `TestPasswordHashCost`; a weaker setting is refused (E4) |  |
| 11.4.3 | 2 | Hashes for integrity are collision resistant | Met | `internal/platform/secrets/token.go` (SHA-256); `TestHashTokenIsDeterministicAndSensitive` |  |
| 11.4.4 | 2 | Keys from passwords are stretched | Not applicable |  | No key is derived from a password. |
| 11.5.1 | 2 | Secrets come from a secure source with 128 bits | Partly met | `internal/platform/secrets/token.go` (256 bits); `TestNewTokenRefusesWeakTokens`; `crypto/rand` everywhere (E7) | Recovery codes have 50 bits, held back by limits on attempts. |
| 11.6.1 | 2 | Approved algorithms for keys and signatures | Met | `internal/identity/passkeys.go` (`go-webauthn` verifies the signature); `TestPasskeySignInRefusals`, `TestPasskeyRegistrationRefusals` |  |

### V12 Secure communication

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 12.1.1 | 1 | Only TLS 1.2 and 1.3 | Needs independent review | The services speak HTTP behind an edge proxy. | Test the edge once it exists. |
| 12.1.2 | 2 | Only recommended cipher suites | Needs independent review |  | As V12.1.1. |
| 12.1.3 | 2 | Client certificates are verified | Not applicable |  | No client certificates. |
| 12.2.1 | 1 | TLS for every connection from outside | Needs independent review | A deployed service refuses web, API and file addresses that are not https (`TestDeployedEnvironmentsRefuseLocalConveniences`, E4). | Test the edge, including port 80 and the API host. |
| 12.2.2 | 1 | Publicly trusted certificates | Needs independent review |  | As V12.1.1. |
| 12.3.1 | 2 | Encryption for all connections, also inside | Partly met | `internal/platform/config/validate.go`: https for the object store, STARTTLS for a remote mail relay; `TestDeployedEnvironmentsRefuseLocalConveniences`; E4 | A deployed service still accepts `sslmode=disable` for PostgreSQL, `redis://` without TLS, and a scanner over plain TCP. |
| 12.3.2 | 2 | Certificates of other servers are checked | Partly met | `internal/platform/mail/smtp.go`; `TestSMTPRejectsAnUntrustedCertificate`, `TestSMTPRefusesToDowngradeWhenSTARTTLSIsMissing` | PostgreSQL checks the certificate only with `sslmode=verify-full`, which nothing asks for. |
| 12.3.3 | 2 | Encryption between our own services | Needs independent review |  | The web server calls the API at `API_INTERNAL_URL`, which may be plain HTTP. Decide with the network layout. |
| 12.3.4 | 2 | Internal certificates are trusted explicitly | Needs independent review |  | As V12.3.3. |

### V13 Configuration

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 13.1.1 | 2 | All connections are documented | Partly met | Section 4 below | Host names, ports and owners follow only with a deployment. |
| 13.2.1 | 2 | Services authenticate to each other with short-lived identities | Partly met | `internal/platform/config/load.go`: PostgreSQL, Redis, the object store and mail each have their own credentials; `TestParseReadsEveryVariable` | All are long-lived secrets. The scanner has none. |
| 13.2.2 | 2 | Services have only the rights they need | Partly met | `db/migrations/00008_app_role_privileges.sql`, `db/migrations/00012_runtime_role_hardening.sql`; `TestTheServiceRunsAsTheApplicationRole`, `TestTheApplicationRoleCannotRewriteHistory`; E9 | Shown for the database only. Nothing stops the service from running as the owner of the tables. |
| 13.2.3 | 2 | No default credentials between services | Partly met | `internal/platform/config/validate.go`; `TestPublishedTestKeysAreRefusedWhenDeployed`; E4 | The local database password from `.env.example` is not refused. |
| 13.2.4 | 2 | Outside systems are on a list | Partly met | `internal/platform/config/validate.go`: addresses come only from the configuration; `TestValidateRules`; E7 | No list at the network, so a taken-over service could connect anywhere. |
| 13.2.5 | 2 | The server can only reach listed systems | Partly met | As V13.2.4: `internal/platform/config/validate.go`, `TestValidateRules` | As V13.2.4. |
| 13.3.1 | 2 | Secrets are kept in a secrets store | Needs independent review | None in the repository, its history or the web bundle (E6, E7). They reach the service as environment variables. | Which store, who can read it, and how it is backed up. |
| 13.3.2 | 2 | Few can read the secrets | Needs independent review |  | As V13.3.1. |
| 13.4.1 | 1 | No source control data in a deployment | Needs independent review | The API is a single program without its sources. | No image or package exists yet to look into. |
| 13.4.2 | 2 | Debugging is off in production | Met | `internal/app/routes.go`, `cmd/alder/serve.go`; `TestDeployedEnvironmentsRefuseLocalConveniences`; `/debug/pprof` and `/v1/dev` answer 404 in production (E4) | `APP_ENV` left out counts as `local` in the API, where none of these rules hold. The container images set it to `production`; a deployment without them must set it. |
| 13.4.3 | 2 | No directory listings | Met | `internal/platform/storage/fs_http.go`; `TestFSADirectoryIsNotAnObject`; E6 |  |
| 13.4.4 | 2 | TRACE is not supported | Met | `internal/platform/httpx/router.go`; `TestUnmatchedRequestsGetProblemDocuments`; the API answers 405 and the web server 500, and neither repeats the request (E3) |  |
| 13.4.5 | 2 | Internal documents and monitoring are not public | Partly met | `internal/app/health.go`; `TestHealthIsLivenessOnly`; no metrics and no contract are served (E4) | `/api/healthz` and `/api/readyz` can be read by anyone through the web address. They say only whether the database is there and up to date. |

### V14 Data protection

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 14.1.1 | 2 | Sensitive data is identified and classified | Partly met | `docs/policies/data-retention.md` lists the kinds of personal and confidential data and where they are | No levels of protection. The list is a proposal. |
| 14.1.2 | 2 | Each level has its requirements | Not met |  | Needs V14.1.1 first. |
| 14.2.1 | 1 | No sensitive data in addresses | Partly met | `internal/platform/httpx/middleware_observe.go` (the API logs the route, never the query); `TestAccessLogTruncatesUnmatchedPaths`; pages with a token send no referrer (E3) | Links in emails carry their single-use token in the query, and staff search sends its text there. The edge must not log queries. |
| 14.2.2 | 2 | Sensitive data is not cached on the way | Met | `internal/platform/httpx/middleware_guard.go`, `web/src/proxy.ts`; `TestNoStore`, `TestCacheControl`, `TestSignedURLServesAPrivateObject`; E8 |  |
| 14.2.3 | 2 | No data goes to trackers or other third parties | Met | `web/src/lib/security/headers.ts` (only our own origin); `web/src/lib/security/headers.test.ts`; no third-party address in the bundle (E6) |  |
| 14.2.4 | 2 | Protection is implemented as documented | Partly met | `internal/vehicles/crypto.go`, `internal/platform/audit/redact.go`, `internal/media/housekeeping.go`; `TestSellerListing_IdentifiersAreStoredEncryptedAndReadMasked`, `TestRedactMasksSensitiveKeysAtAnyDepth` | Of the proposed periods, those for refused uploads, read notifications, sessions and sign-in records are carried out. Identity documents, originals of past lots, sent messages and accounts are never deleted. |
| 14.3.1 | 1 | Private data is cleared from the browser at sign-out | Partly met | `web/src/components/layout/account-menu.tsx`; checked in a browser (E3) | No `Clear-Site-Data`. Other open tabs keep what they show until they are used. |
| 14.3.2 | 2 | Private responses are not kept by the browser | Met | `internal/platform/httpx/middleware_guard.go`; `TestNoStore`, `TestCacheControl`; E8 |  |
| 14.3.3 | 2 | No sensitive data in browser storage | Met | `web/src/lib/api/client.ts`; storage is never used (E7) and was empty after signing in and out (E3) |  |

### V15 Secure coding and architecture

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 15.1.1 | 1 | Time frames for fixing vulnerable components are documented | Not met |  | None. The build pipeline fails on a known vulnerability, but only when something is pushed. |
| 15.1.2 | 2 | An inventory of components is kept | Partly met | `go.mod`, `go.sum`, `web/pnpm-lock.yaml` (exact versions with checksums); E5 | No bill of materials for what is deployed, and nobody assigned to it. |
| 15.1.3 | 2 | Expensive functions are documented | Partly met | Section 4 below | No load test shows where the limits are. |
| 15.2.1 | 1 | No component is past its time frame | Partly met | `web/pnpm-lock.yaml`: `pnpm audit --prod` finds nothing (E5) | No time frame to measure against. The Go vulnerability database could not be reached from here, so `govulncheck` must be run elsewhere. |
| 15.2.2 | 2 | Expensive functions cannot bring the service down | Met | `internal/identity/passwords.go` (hashes queue), `internal/media/module.go` (limited rendering), `internal/platform/ratelimit/conn.go`; `TestTimeout`, `TestUploadsAreRateLimitedPerAccount`, `TestOpenStreamsAreCountedOncePerClient` | An upload has no time limit for the whole request, only for its header. |
| 15.2.3 | 2 | Production has no test or development functions | Met | `internal/platform/config/validate.go`, `web/src/proxy.ts`; `TestDemoSessionsWorkOnlyInDemoMode`, `TestTheHostedPageExistsOnlyWithTheSandboxInDemoMode`, `web/src/proxy.test.ts`; E4 |  |
| 15.3.1 | 1 | Only the needed fields are returned | Met | `internal/lotview/types.go`; `TestEveryTypeEncodesExactlyThePropertiesOfItsSchema`, `TestPreviewSelectsExactlyTheColumnsOfThePublicView`; E8 |  |
| 15.3.2 | 2 | Calls to other services do not follow redirects | Not applicable |  | No calls to outside addresses. The object store client talks only to the configured endpoint. |
| 15.3.3 | 2 | Only intended fields can be written | Met | `internal/platform/httpx/decode.go`; `TestDecodeJSONRejections`, `TestUpdateSellerListing_Validation` |  |
| 15.3.4 | 2 | The address of the caller is taken from trusted data | Partly met | `internal/platform/httpx/clientip.go`; `TestClientIP`, `TestRequestsFromOurOwnProxiesAreNotLimitedByAddress` | As V4.1.3: right only if the edge overwrites `X-Forwarded-For`. |
| 15.3.5 | 2 | Types are checked and compared strictly | Met | `go.mod`, `web/tsconfig.json` (strict); `TestDecodeJSONFieldMessagesNameTheExpectedType`; type check and lint of the web application (E2) |  |
| 15.3.6 | 2 | No prototype pollution | Partly met | `web/src/components/catalogue/catalogue-query.logic.test.ts`; nothing merges objects or touches `__proto__` (E7) | Found by searching. No rule keeps it that way. |
| 15.3.7 | 2 | No parameter pollution | Partly met | `internal/platform/httpx/params.go`; `TestQueryString`; address, query, body and cookies are read separately | A query parameter given twice is accepted and the first counts. In a JSON body the last counts. |

### V16 Security logging and error handling

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 16.1.1 | 2 | An inventory of logs exists | Partly met | Section 4 below | No decision on where logs go, who reads them and for how long they are kept. |
| 16.2.1 | 2 | Entries say when, where, who and what | Met | `internal/platform/httpx/middleware_observe.go`, `internal/platform/audit/audit.go`; `TestAccessLogFields`, `TestRecordStoresARedactedEntry` |  |
| 16.2.2 | 2 | Clocks agree and times are in UTC | Partly met | `internal/platform/pg/pg.go`; `TestTimestampsAreScannedInUTC`, `TestClockNowIsTheDatabaseClock` | Clock synchronisation of the hosts. |
| 16.2.3 | 2 | Logs go only where the inventory says | Partly met | `cmd/alder/serve.go` (standard error), `internal/platform/audit/audit.go` (database); `TestAccessLogFields` | As V16.1.1. |
| 16.2.4 | 2 | Logs can be processed and correlated | Met | `internal/platform/httpx/middleware_observe.go` (JSON, one request id throughout); `TestLoggerFromCarriesTheRequestID`, `TestRequestIDIsGeneratedAndEchoed` |  |
| 16.2.5 | 2 | Sensitive data is not logged | Met | `internal/platform/audit/redact.go`; `TestRedactMasksSensitiveKeysAtAnyDepth`, `TestConfigNeverPrintsSecrets`, `TestPrincipalIsLoggedWithoutItsSecrets`; E8 | `email_messages` is not a log, but it keeps the text of every message, with links that may still be valid. |
| 16.3.1 | 2 | Every authentication is recorded | Met | `internal/identity/signin.go`, `internal/identity/queries/users.sql`; `TestPasskeySignInRefusals`, `TestSecondStepRefusals`; table `auth_events` with the method and the reason |  |
| 16.3.2 | 2 | Refused access is recorded | Met | `internal/platform/httpx/middleware_observe.go`; `TestAccessLogRecordsFailuresAsTheClientSawThem`, `TestAccessLogNamesTheUser` |  |
| 16.3.3 | 2 | Attempts to get around controls are recorded | Partly met | `internal/platform/httpx/middleware_observe.go`: the code of every refusal, limits included; `TestAccessLogNamesTheRouteWhenRouterWideMiddlewareRefuses` | No list of security events, and nothing raises an alarm. |
| 16.3.4 | 2 | Unexpected errors are recorded | Met | `internal/platform/httpx/problem.go`; `TestServerErrorsAreLoggedWithTheirCause`, `TestRecoverTurnsPanicsIntoLoggedServerErrors`, `TestFailedJobIsRetriedUntilItSucceeds` |  |
| 16.4.1 | 2 | Log entries cannot be forged | Met | `internal/platform/httpx/middleware_observe.go` (JSON); `TestRequestIDAcceptsOnlySaneInboundIDs`, `TestErrorTextIsMadeStorable` |  |
| 16.4.2 | 2 | Logs cannot be read or changed by others | Partly met | `db/migrations/00012_runtime_role_hardening.sql`; `TestAuditLogCannotBeRewritten`, `TestTheApplicationRoleCannotRewriteHistory`, `TestOnlyAdminManagesStaffAndReadsTheAuditLog` | The service can delete `auth_events` and can add audit entries with a time of its choice. Request logs depend on the host. |
| 16.4.3 | 2 | Logs are sent to a separate system | Needs independent review |  | Part of the deployment. |
| 16.5.1 | 2 | Errors say nothing about the inside | Met | `internal/platform/httpx/problem.go`; `TestProblemDocumentExactly`, `TestServerErrorsAreLoggedWithTheirCause`, `web/src/components/layout/error-view.test.tsx`; E8 |  |
| 16.5.2 | 2 | The service stays safe when something else fails | Met | `internal/platform/ratelimit/redis.go`, `internal/media/scanner.go`; `TestRedisOutageFallsBackToMemoryAndRecovers`, `TestClamAVFailuresAreNeverAVerdict`, `TestALostConfirmationIsFoundByReconciliation` |  |
| 16.5.3 | 2 | Failures never open anything | Met | `internal/platform/httpx/middleware_guard.go`; `TestRateLimitFailsClosedWhenTheLimiterFails`, `TestResolverFailureLeavesTheCaseUntouched`, `TestAuthenticateNeverFailsTheRequest` |  |

### V17 WebRTC

| Id | Level | Requirement, in short | Status | Evidence | Gap or reason |
|---|---|---|---|---|---|
| 17.1.1 | 2 | TURN reaches only public addresses | Not applicable |  | No WebRTC. |
| 17.2.1 | 2 | The DTLS key is managed | Not applicable |  | No WebRTC. |
| 17.2.2 | 2 | Approved DTLS cipher suites | Not applicable |  | No WebRTC. |
| 17.2.3 | 2 | SRTP is authenticated | Not applicable |  | No WebRTC. |
| 17.2.4 | 2 | Malformed SRTP does no harm | Not applicable |  | No WebRTC. |
| 17.3.1 | 2 | Signalling withstands floods | Not applicable |  | No WebRTC. |
| 17.3.2 | 2 | Signalling withstands malformed messages | Not applicable |  | No WebRTC. |

## 4. Settings as implemented

The standard asks that these decisions be written down. This is what the code does today. **None of it has been
approved by the owner.**

**Ways to sign in.** There are three, and no others outside local demonstrations.

| Way | Strength | Notes |
|---|---|---|
| Password | One factor, also when the account has a passkey. Once it has an authenticator, a second step is required | Not enough for staff functions |
| Password and second step (authenticator code, passkey or recovery code) | Two factors | Required for staff functions |
| Passkey alone | Two factors in one (the device checks its user) | Resists phishing |

The recovery link sets a new password. It asks for the second step where the account has an authenticator, ends all sessions, and
does not count as fresh authentication. Codes sent by text message confirm a number and sign nobody in.

**Sessions.** Members: 14 days idle, 30 days at most. Staff: 30 minutes idle, 12 hours at most, by the roles held at
that moment. Any number of sessions at once. Sensitive changes need authentication within the last 10 minutes.

**Links and codes.** Email verification 24 hours, email change 1 hour, recovery 30 minutes, phone code 10 minutes and a
few attempts, second step 10 minutes, passkey challenge 5 minutes, link to a private file 5 minutes. Each works once,
except the link to a file.

**Limits** (`internal/platform/ratelimit/policies.go`; an IPv6 client counts as its /64 network):

| What | Limit | Counted by |
|---|---|---|
| Sign-in and second step | 30 in 5 minutes | Address |
| The same account | 10 in 15 minutes | Account, separately for networks it has signed in from before |
| After 10 wrong passwords | Locked for 15 minutes | As above. A stranger cannot lock out the holder |
| Accounts created | 10 an hour | Address |
| Recovery | 5 an hour | Address and account |
| Codes sent and checked | 6 in 10 minutes | Account |
| Uploads | 120 in 10 minutes | Account |
| Bids, quotes | 30 and 60 a minute | Account |
| Live channels | 60 opened a minute; 30 open at once, 8 for one person | Address; account |
| Contact and report forms | 5 an hour | Address |
| Everything else | 600 a minute | Address |

With Redis the counters are shared by all processes. Without it, or when it fails, each process counts alone.

**Expensive work.** Password hashing takes 64 MiB each and queues for as many places as there are processors. Pictures are
drawn in the background, two at a time in each worker. Uploads have a limit of 10 to 25 MiB and of 50 million pixels.
A request header has 10 seconds, a response 5 minutes.

**Connections made by the service.** PostgreSQL, Redis if configured, the object store, the mail relay, the malware
scanner. The web server calls the API. No address ever comes from a user. No payment provider and no text message
provider is connected.

**Logs.**

| Where | What | Kept |
|---|---|---|
| Standard error of API and worker, JSON | Each request: time, request id, method, route, status, code, account, address, duration. Errors with their cause | By the host |
| `audit_log` | Decisions and changes by staff and members, and reading of private records; no values | For good; cannot be changed |
| `auth_events` | Each sign-in and refusal with its reason; changes of credentials | 180 days |
| `email_messages`, `sms_messages` | Every message with its text | For good. **Links that are still valid can be read here** |
| Standard output of the web server | Start and errors | By the host |

## 5. Additional controls

These go beyond the standard, because of what is at stake here.

### 5.1 High bids

| Control | State | Evidence |
|---|---|---|
| Nobody bids without identity check, verified email and telephone, and accepted terms | In place | `TestWhoMayNotBid`, `TestTermsMustBeAcceptedAndAreRecorded` |
| The bidder confirms the full cost, and any change of price asks again | In place | `TestQuoteIsBoundToWhatTheBuyerReviewed`, `TestConfirmationMustMatchTheQuote` |
| A bid is counted once, decided by the database's clock, and never changed | In place | `TestDuplicateRetriesReturnTheOriginalOutcome`, `TestBidWaitingOnTheRowLockPastTheDeadline`, `TestTheApplicationRoleCannotRewriteHistory` |
| Sellers, their team and staff do not bid on their own lots | In place | `TestWhoMayNotBid`, `TestSellerTeam_MemberHasNoAccessAndCannotBid` |
| Patterns of false bidding are marked for people to look at | In place | `internal/bidding/flags.go` |
| Personal bid limit | Optional, set by a reviewer, for each bid alone | `internal/bidding/decide.go`, `TestDecideEligibility` |
| From an amount on (PKR 10,000,000 in the sample settings), a bid needs the password or a passkey again if the last time was more than an hour ago | In place, without a second factor. Below that amount a session stolen from a member can bid for up to 30 days | `bidding.high_bid` in `config/market.json`; `TestHighBidsNeedARecentVerification` |
| **Limit on all open bids together, or a deposit** | **Missing** | |

### 5.2 Staff privileges

| Control | State | Evidence |
|---|---|---|
| Second factor for every staff function, short sessions | In place | `TestStaffNeedASecondFactor`, `TestStaffSessionExpiresAfterThirtyMinutesIdle` |
| Each function has its permission, each role only what it needs | In place | `TestEveryOperationIsClosedToWhomTheContractSays`, `TestSpecificDenials` |
| Nobody decides about their own account, listing, lot, sale, photograph, question, report or case | In place, repaired in this review | `TestStaffDoNotDecideAboutTheirOwnLots`, `TestReviewAdminListing_OwnListingRefused`, `TestStaffDoNotDecideOnTheirOwnSale` |
| Cancelling a live lot and changing a payout account take two people, neither of them a party | In place, repaired in this review | `TestNeitherSeatOfALiveCancellationIsAParty`, `TestApprovalNeedsTwoPeople`, `TestPayoutDestination_OwnDestinationIsNotTheirsToApprove` |
| Roles are given by another administrator, with fresh authentication and a reason; one administrator always remains | In place | `TestStaffRolesAreChangedByAnotherAdministrator`, `TestTheLastAdministratorStays` |
| Every decision and every look at a private record is recorded for good | In place | `TestStaffActionsNeedAReason`, `TestStaffReadsWithholdAndAreAudited`, `TestAuditLogCannotBeRewritten` |
| **Two people to make an administrator** | **Missing.** One administrator can make a second account an administrator and then fill both seats of any decision | |
| **Regular review of roles, and of the audit log by somebody outside operations** | **Missing** (a process) | |
| **Staff console on its own address, or behind a network check** | **Missing** | |

### 5.3 Identity records

| Control | State | Evidence |
|---|---|---|
| National ids, account, chassis and registration numbers encrypted, bound to their row, shown in part | In place | `TestSellerListing_IdentifiersAreStoredEncryptedAndReadMasked`, `TestDecryptRejectsAnotherContext`, `TestApprovedBidderStoresItsIdentityNumberEncrypted` |
| Documents private, scanned, opened by short links, each opening recorded | In place; scanner not tried with a real one | `TestLocalFilesAreServedOnlyWithAValidLink`, `internal/media/admin.go` |
| Only roles that need documents see them | In place | `TestGetAdminListing_WithheldByRole`, `TestStrangersDoNotReachPrivateRecords` |
| Names, telephone numbers and email addresses encrypted | Not encrypted, protected by access to the database only | |
| **Deleting documents when they are no longer needed** | **Missing.** The periods are only proposed | `docs/policies/data-retention.md` |
| **Encrypting old values with a new key** | **Missing** | `docs/security/incident-response.md` |

### 5.4 Movement of money

| Control | State | Evidence |
|---|---|---|
| Amounts are whole numbers of the smallest unit, computed once and frozen | In place | `TestTotalsAlwaysEqualTheSumOfLines`, `TestOpeningComputesTheStatementToTheRupee` |
| Payment is believed only from a signed message that the provider confirms, once, for the right order and amount | In place, for the test provider | `TestWebhookRefusesABadSignature`, `TestWebhookDoesNotBelieveWhatTheProviderDoesNotConfirm`, `TestWebhookMismatchesNeverMarkAnythingPaid` |
| No staff function marks a sale as paid | In place | `TestNoStaffOperationMarksASalePaid` |
| Differences with the provider are found and kept until solved | In place | `TestWhatDisagreesIsReportedOnce`, `TestALostPaymentOfACancelledSaleIsFound` |
| Payouts only to an account that two people approved, with fresh authentication | In place | `TestPayoutNeedsTheSellersActiveDestination`, `TestPayoutDestination_TwoPersonApproval` |
| Refunds with their own permission and fresh authentication | In place | `TestRefundRefusals`, `TestTwoStaffRefundingAtOnce` |
| Live payments cannot be switched on | In place, on purpose | `TestValidateRules` |
| **Two people to record a payout or issue a refund above an amount** | **Missing.** One member of finance staff does either alone | |
| **Waiting time and a message after a payout account changes** | The change takes two people. No waiting time | `TestRequestPayoutDestination_NeedsFreshVerification` |

## 6. What this review changed

Each of these was reachable, was shown by a failing test or request first, and is repaired.

| Found | Repaired in |
|---|---|
| A sign-in link could send people on to another site (`/.//evil.example`) | `web/src/lib/routes.ts` |
| Pages whose address ends like a file (`/account/wins/x.png`) were sent without any security header; build files without two of them | `web/src/proxy.ts`, `web/next.config.ts` |
| Limits for each address could be passed with a malformed `X-Forwarded-For`, or by changing addresses within one IPv6 network | `internal/platform/httpx/clientip.go`, `internal/platform/httpx/state.go` |
| Anybody could keep a known account locked out of its password | `internal/identity/signin.go` |
| A person could hold twice the live channels allowed | `internal/platform/platform.go` |
| Running as the restricted database login, the service never became ready, and that login could write bids with a time of its choice | `db/migrations/00012_runtime_role_hardening.sql` |
| Staff who sell, bid, or are the subject could decide about their own photographs, documents, questions, reports and cases, and fill either seat of the cancellation of a lot they had a part in | `internal/media/admin.go`, `internal/auctions/reports.go`, `internal/admin/access.go`, `internal/bidding/admin_actions.go` |
| Production started with proxies trusted from everywhere, with an unencrypted remote mail relay, and with an unencrypted address for pictures | `internal/platform/config/validate.go` |
| The web application could not be built for production | `web/src/lib/session.ts` |

Known, and left as they are: signing up and changing an address say whether an address has an account (the
attempts are limited); an auction manager may prepare and open a lot of their own; a private original is kept with
everything it contains, though never shown as anything but a picture or a PDF file.

## 7. Requires independent review before launch

1. **A penetration test** by people from outside, against the deployment as it will run, with accounts of every
   role, including the seller and staff pages, the bidding engine under load and the settlement.
2. **The edge:** TLS versions, ciphers and certificates, plain HTTP, HTTP/2 and request smuggling, `X-Forwarded-For`,
   caching of private answers, logging without queries, protection against floods. Test from outside.
3. **Network and hosts:** encryption between all parts, which part may reach which, outgoing connections, access of
   administrators, clocks, the image that is deployed (none exists yet), and that `APP_ENV=production` is set.
4. **Key custody:** the secrets store, who can read which key, the second copy, a rehearsal of replacing each.
5. **The database login:** that the service runs as a member of `alder_app` and that nobody uses the owner's password.
6. **Counsel in Pakistan:** the terms, the binding nature of a bid, consumer law, the law of auctions and of vehicle transfer,
   tax, electronic identification, data protection and the duty to report a breach, periods of retention, and
   whether money may be held for others without a licence.
7. **A payment provider:** none is connected. The contract, its webhooks, refunds, disputes, and who holds the buyer's
   money until the handover need a design of their own and a new review of the settlement.
8. **Text messages:** none is connected. Cost by misuse needs a limit for each number and country before one is.
9. **Number plates, faces and addresses in photographs:** they are covered by hand, by the uploader and the reviewer. There is no
   automatic check. Measure how many are missed before relying on it.
10. **Identity checks:** the reviewers compare documents by eye. Whether that is enough, and how forged documents are recognised,
    is a question for specialists.
11. **The malware scanner** with real signatures, their updating, and what happens when it is down for a day.
12. **Vulnerable components:** run `govulncheck ./...` with access to its database, and name somebody who follows the reports.
13. **Backups:** a restore at real size, and going back to a point in time (`docs/security/backup-and-restore.md`).
14. **People:** the names in `docs/security/incident-response.md`, a rehearsal with them, how staff join and leave, and who
    reviews roles and the audit log.
