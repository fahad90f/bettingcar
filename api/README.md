# API contract

`api/src/*.yaml` is the authoritative HTTP contract of the marketplace: OpenAPI 3.0.3, written
as one fragment per area. `api/openapi.yaml` is the single document bundled from the
fragments. It is generated and committed. Never edit it by hand.

The contract currently has 162 paths, 182 operations and 443 schemas.

## Bundling

```sh
make api              # bundle api/src into api/openapi.yaml and regenerate the web client types
make contract-check   # fail when api/openapi.yaml is not what api/src bundles to (CI)
```

Without `make`, from the repository root:

```sh
go run ./tools/apibundle            # write api/openapi.yaml
go run ./tools/apibundle -check     # verify it is up to date
go run ./tools/apibundle -src <dir> -out <file>   # bundle a scratch copy while drafting
```

The bundler merges the fragments and validates the result, every example included. It
refuses to write when:

- a path, a component or a tag is defined in two fragments;
- a fragment has a top-level key other than `tags`, `paths` and `components` (only
  `_root.yaml` also carries `openapi`, `info` and `servers`);
- a `$ref` does not resolve, a schema is invalid, or an example does not match its schema.

Two things read the bundled file. The Go test kit (`internal/platform/testkit`) checks every
request and response of the HTTP tests against it, and the web application generates its
client types from it (`web/src/lib/api/schema.d.ts`). A change here is a change to both.

## Fragments

| Fragment | Covers | Operations | Schemas | Tags |
|---|---|---|---|---|
| `_root.yaml` | The shared part of the contract: info, servers, the security schemes and the parameters, headers, schemas and responses that every fragment uses. | 0 | 8 | - |
| `account.yaml` | The account home: the profile, bidder approval, the caller's bids and the counts shown on the account page. | 7 | 10 | bidding, identity |
| `admin-auctions.yaml` | Staff work on auctions: drafting, publishing and cancelling them, the featured selection, moderation of questions and answers, and suspicious-bidding flags. | 11 | 21 | auctions, bidding |
| `admin-operations.yaml` | Staff operations: the queue overview, cases, two-person approvals, payout destinations, settlements, payment reconciliation, search across records and the audit log. | 22 | 52 | admin, settlement, vehicles |
| `admin-reviews.yaml` | Staff review before anything is public: bidder and seller approval, listing review with verification labels, inspections and findings, media redaction and private documents, and the accounts and staff roles behind them. | 22 | 53 | identity, media, vehicles |
| `bidding.yaml` | Bidding: the public bid history, the caller's standing in an auction, bid quotes, bid placement and the stored outcome of a submitted bid. | 5 | 11 | bidding |
| `buyer-tools.yaml` | Buyer tools: the watchlist, saved searches, questions to the seller, viewing requests and reports about a lot. | 12 | 16 | auctions |
| `catalogue.yaml` | The public catalogue: home, search, lot pages, live auction state and its event stream, the sitemap and the photo credits. | 8 | 69 | auctions, bidding |
| `dev.yaml` | Local development and demonstration helpers: the mailbox of captured messages, the seeded demo accounts and the demo sign-in. | 4 | 7 | identity |
| `identity.yaml` | Identity: the session, sign-up and sign-in, the second factor, passkeys, verification of the email address and mobile number, password recovery, fresh verification and the account's security settings. | 30 | 40 | identity |
| `media.yaml` | Media: uploading photographs and documents, following them through quarantine, scanning and processing, editing their captions, and opening a private original. | 6 | 12 | media |
| `meta.yaml` | Probes, market metadata, legal terms, fee schedules and estimates, and the support form. | 11 | 34 | admin, auctions, system |
| `notifications.yaml` | Notifications: the caller's in-app notifications, how each type is delivered, and the private event stream that tells an open page about new notifications and about changes in the caller's bid standing. | 6 | 11 | notifications |
| `seller.yaml` | Selling: the seller profile, the seller's team, the payout destination, listings from first draft to relisting, the evidence and media of a listing, and the seller's side of questions, viewing requests and sales. | 28 | 62 | auctions, settlement, vehicles |
| `settlement.yaml` | Settlement: what happens after a lot sells. The buyer's wins, the settlement both parties share, payment through the provider's hosted page, the handover checklist, the pickup arrangement, disputes, messages to staff and the frozen invoices. | 9 | 33 | settlement |
| `webhooks.yaml` | Inbound webhooks: the events a payment provider sends about buyers' payments. | 1 | 4 | settlement |

`_root.yaml` holds what every fragment shares: the security schemes, the parameters
`AuctionId`, `LotNumber`, `Page`, `PageSize` and `IdempotencyKey`, the `NoStore` header, the
schemas `Money`, `SignedMoney`, `MoneyInput`, `NullValue`, `PageInfo`, `FieldError`, `Problem`
and `Ok`, and the shared responses. The three `admin-*.yaml` fragments share
`AdminForbidden`, `AdminId`, `AdminReason` and the staff reference schemas, which
`admin-operations.yaml` and `admin-reviews.yaml` define.

- A path lives in exactly one fragment, with all its methods. That is why
  `GET /v1/auctions/{auction_id}/bids` sits in `bidding.yaml` beside `placeBid`, and
  `GET /v1/auctions/{auction_id}/questions` in `buyer-tools.yaml` beside `askAuctionQuestion`.
- Component names are global. A schema only staff receive starts with `Admin`, one of the
  local development helpers with `Dev`, the provider event with `Webhook`.
- Every `$ref` uses the bundled form, `#/components/schemas/Name`, so nothing is rewritten.
- The comment at the top of a fragment says what it holds and which of its schemas other
  fragments use.

## Tags

Every operation carries one tag: the domain (`internal/<domain>`) that implements it, which
is the owner of the tables the operation writes or of the records it returns.

| Tag | Operations | Declared in |
|---|---|---|
| `admin` | 15 | `admin-operations.yaml` |
| `bidding` | 18 | `bidding.yaml` |
| `auctions` | 32 | `catalogue.yaml` |
| `identity` | 48 | `identity.yaml` |
| `media` | 10 | `media.yaml` |
| `system` | 2 | `meta.yaml` |
| `notifications` | 6 | `notifications.yaml` |
| `vehicles` | 34 | `seller.yaml` |
| `settlement` | 17 | `settlement.yaml` |

`system` is the two probes, which belong to `internal/app`. A domain's tag description also
covers its staff operations; the rules common to every `/v1/admin` operation are in the
description of the `admin` tag. The path usually says which domain serves an operation. The
exceptions are the seller's side of records another domain owns: questions and viewing
requests under `/v1/seller` belong to `auctions` and `GET /v1/seller/sales` to `settlement`,
as `GET /v1/me/bids` and `GET /v1/me/overview` belong to `bidding`.

## Conventions

Operations

- `operationId` is unique and camelCase (`getLot`, `placeBid`). A staff operation has `Admin`
  in its name (`listAdminCases`).
- One tag, a one-line `summary`, and a description that says what happens, who may call, and
  every problem code the operation can answer with, each with its status.
- `security` is `sessionCookie` for a read, `sessionCookie` with `csrfToken` for POST, PUT,
  PATCH and DELETE, and an explicit `security: []` for a public operation. A public POST
  still needs a CSRF token: the session's when the request carries a session cookie, the
  visitor's (`GET /v1/session`) when it does not. Only the signed webhook is exempt.
- A path parameter is `{auction_id}`, `{lot_number}`, `{asset_id}` or `{user_id}` where the
  path names an auction, a lot, a media asset or an account, and `{id}` for any other
  record. A few are named for what they are: `{kind}`, `{version}`, `{code}`,
  `{idempotency_key}` and `{provider}`.
- An operation documents every status that says something about it, with the shared
  responses (`BadRequest`, `Unauthorized`, `Forbidden` or `AdminForbidden`, `NotFound`,
  `Conflict`, `PayloadTooLarge`, `UnsupportedMediaType`, `Unprocessable`, `TooManyRequests`,
  `OkResponse`). A response is written inline only when it has something of its own: a
  problem with extra members (`BidRejection`, `ListingVersionConflict`, `ListingIncomplete`,
  `AdminBlockedProblem`) or examples of the operation's own codes.
- What the platform can answer to any request is documented once and not repeated: the
  refusals that concern the session under the `identity` tag, and `405`, `413`, `415`, `500`
  and `503` in the description of the API. The test kit accepts those without an entry on
  the operation (`platformRefusals` in `internal/platform/testkit/contract.go`); any other
  status must be documented by the operation that returns it.
- A problem `code` is snake_case and travels under one status. Three codes are documented
  exceptions: `invalid_credentials` and `invalid_code` are `401` before sign-in and `422`
  for a caller who is signed in, and `listing_incomplete` is `422` on submission and `409`
  on the preview.
- Every private GET, and every public GET that carries a price or a deadline, declares
  `Cache-Control` with the `NoStore` header.
- A collection is `{ items, page }` with the `Page` and `PageSize` parameters. A few carry
  more beside those two (`server_time`, `unread_count`, the echoed catalogue filters). The
  audit log is the one cursor-paged collection (`AdminAuditLogPage`, `before` and `limit`),
  because it is read while it is being appended to.
- An event stream is `text/event-stream` without a schema. The schemas of its events are
  listed under `x-sse-events` on the response.

Schemas

- Property names are snake_case. A request body is `...Input`, or `...Patch` when only the
  properties sent are changed; a collection is `...List`.
- Every object lists its `required` properties and sets `additionalProperties: false`. The
  exceptions are `Problem` and its four extensions, the WebAuthn objects the browser
  produces, and four free-form objects in staff schemas that mirror `jsonb` columns.
- A successful response has no optional property: what may be absent is present and
  `null`. `nullable: true` goes beside an explicit `type`; a property that is a reference
  or nothing is a `oneOf` of the schema and `NullValue`.
- Money is `Money` in a response and `MoneyInput` (the decimal string alone) in a request.
  `SignedMoney` is for a balance that can be below zero, which only net proceeds can be.
  There are no minor units and no JSON numbers for money: `type: number` appears only for
  positions on an image.
- A timestamp is `..._at`, `string` with `format: date-time`, in UTC. A calendar date is
  `..._on` with `format: date`. Identifiers are `string` with `format: uuid`, except the
  audit entry id, provider references and request ids.
- Enumerations are lowercase snake_case. One that mirrors a column equals the column's
  CHECK constraint, value for value and in the same order, and is defined once and
  referenced everywhere (`ListingStatus`, `SettlementStatus`, `StaffRole`, ...). A narrower
  enumeration says in its description what it leaves out and why (`PublicAuctionStatus`
  has no `draft`, `TermsStatus` neither, `MfaMethod` has no `demo`).
- The same fact has the same name in every schema. A lot is `auction_id` with `lot_number`,
  and a schema that points at a lot embeds `LotRef` or `LotCard`. Prices are `opening_bid`,
  `current_bid`, `min_next_bid`, `increment`, `winning_bid`, `buyer_fee`, `total` and
  `net_proceeds`. `staff_roles` is a list of role names and `role_grants` a list of grants.
- Examples use the acceptance lot: Lot 024, 2022 Honda Civic RS, Lahore, 38,400 km, current
  bid `8450000.00`, increment `25000.00`, next minimum `8475000.00`, buyer fee `84750.00`,
  total `8559750.00`, seller's net proceeds `8302500.00`. Dates and timestamps in examples
  are quoted, or YAML turns them into something else.

## Privacy

- A public response never carries a reserve value, a bidder's identity (only the
  per-auction alias, `Bidder 3`), a full chassis or registration number, an identity or
  ownership document, a payout detail or a pickup address. Public schemas are closed, so a
  contract test fails when a private field leaks into one.
- Full chassis, registration, national identity and bank account numbers are write-only for
  their owner: a response shows the masked form or the last four characters. Staff
  schemas show national identity and bank account numbers as their last four characters
  too. Only `AdminListingIdentification` holds a full chassis or registration number, for
  the staff who review listings.
- Documents are never embedded. A response names an asset, and the file is fetched through
  a short-lived address that is audited.
- Some confidential values are returned to the person they belong to, and to nobody else
  outside staff:

  | Value | Schema | Who receives it |
  |---|---|---|
  | The seller's own reserve | `ListingReserve.reserve` | the seller; staff with `auctions.manage` |
  | The seller's pickup address | `ListingCollection.pickup_address` | the seller; staff with `listings.review` |
  | The pickup address and arrangement | `SettlementPickup` | buyer and seller, once payment is confirmed |
  | The other party's full name | `SettlementCounterparty.full_name` | buyer and seller, once payment is confirmed |
  | The seller's payout destination, masked | `PayoutDestination`, `SettlementPayout.destination_last4` | the seller |
  | The caller's own identity details | `Account`, `BidderProfile`, `SellerProfile` | the account holder |

- A staff record that several roles may read withholds what a role does not need: the
  value is null and the field is named in `withheld`.

## Changing the contract

1. Edit the fragment that owns the path. A new method on an existing path goes in the
   fragment that already has it.
2. Reuse before defining: an enumeration or a shape that exists is referenced, not copied.
   Check the migrations for the values and the nullability of what the response is
   served from.
3. Give the operation its `operationId`, tag, summary, security, constraints on every
   request property and every response it can give, with examples that validate.
4. Run `make api`, commit `api/openapi.yaml` with the fragments, and add the operation to
   the index below.

## Operation index

Generated from `api/openapi.yaml`, in the order public, account, buyer, seller, buyer or
seller, staff, payment provider, local development, infrastructure, and by path within an
audience. The domain is the operation's tag. The audience is derived from the path and the
security of the operation:

- `public` needs no session, and `account` any signed-in account;
- `buyer` needs bidder approval or concerns the caller's own bids and wins;
- `seller` is everything under `/v1/seller`;
- `buyer or seller` is a party to a sale, under `/v1/me/settlements` and `/v1/me/invoices`;
- `staff` is everything under `/v1/admin`, with the permission the operation names;
- `payment provider` is the signed webhook, `local development` is `/v1/dev`, which exists
  only with `APP_ENV=local` and `DEMO_MODE=true`, and `infrastructure` is the two probes.

| Audience | Operations |
|---|---|
| public | 30 |
| account | 45 |
| buyer | 9 |
| seller | 28 |
| buyer or seller | 8 |
| staff | 55 |
| payment provider | 1 |
| local development | 4 |
| infrastructure | 2 |

| Method | Path | operationId | Audience | Domain |
|---|---|---|---|---|
| GET | `/v1/auctions` | `listAuctions` | public | auctions |
| GET | `/v1/auctions/facets` | `getAuctionFacets` | public | auctions |
| GET | `/v1/auctions/{auction_id}/bids` | `listAuctionBids` | public | bidding |
| GET | `/v1/auctions/{auction_id}/events` | `streamAuctionEvents` | public | bidding |
| GET | `/v1/auctions/{auction_id}/questions` | `listAuctionQuestions` | public | auctions |
| POST | `/v1/auctions/{auction_id}/reports` | `reportAuction` | public | auctions |
| GET | `/v1/auctions/{auction_id}/state` | `getAuctionState` | public | bidding |
| POST | `/v1/auth/email/verify` | `verifyEmail` | public | identity |
| POST | `/v1/auth/mfa/recovery-code` | `completeMfaWithRecoveryCode` | public | identity |
| POST | `/v1/auth/mfa/totp` | `completeMfaWithTotp` | public | identity |
| POST | `/v1/auth/passkeys/login/options` | `beginPasskeyLogin` | public | identity |
| POST | `/v1/auth/passkeys/login/verify` | `finishPasskeyLogin` | public | identity |
| POST | `/v1/auth/recovery/complete` | `completePasswordRecovery` | public | identity |
| POST | `/v1/auth/recovery/start` | `startPasswordRecovery` | public | identity |
| POST | `/v1/auth/sign-in` | `signIn` | public | identity |
| POST | `/v1/auth/sign-up` | `signUp` | public | identity |
| POST | `/v1/fees/buyer-estimate` | `estimateBuyerCosts` | public | auctions |
| GET | `/v1/fees/schedule` | `getCurrentFeeSchedule` | public | auctions |
| POST | `/v1/fees/seller-estimate` | `estimateSellerProceeds` | public | auctions |
| GET | `/v1/home` | `getHome` | public | auctions |
| GET | `/v1/lots/{lot_number}` | `getLot` | public | auctions |
| GET | `/v1/meta` | `getMeta` | public | auctions |
| GET | `/v1/photo-credits` | `listPhotoCredits` | public | auctions |
| GET | `/v1/session` | `getSession` | public | identity |
| GET | `/v1/sitemap/lots` | `listSitemapLots` | public | auctions |
| POST | `/v1/support/requests` | `createSupportRequest` | public | admin |
| GET | `/v1/terms` | `listTerms` | public | auctions |
| GET | `/v1/terms/{kind}` | `getCurrentTerms` | public | auctions |
| GET | `/v1/terms/{kind}/versions` | `listTermsVersions` | public | auctions |
| GET | `/v1/terms/{kind}/versions/{version}` | `getTermsVersion` | public | auctions |
| POST | `/v1/auctions/{auction_id}/questions` | `askAuctionQuestion` | account | auctions |
| POST | `/v1/auctions/{auction_id}/viewing-requests` | `createViewingRequest` | account | auctions |
| POST | `/v1/auth/email/resend` | `resendEmailVerification` | account | identity |
| POST | `/v1/auth/passkeys/reauth/options` | `beginPasskeyReauth` | account | identity |
| POST | `/v1/auth/passkeys/reauth/verify` | `finishPasskeyReauth` | account | identity |
| POST | `/v1/auth/phone/start` | `startPhoneVerification` | account | identity |
| POST | `/v1/auth/phone/verify` | `verifyPhone` | account | identity |
| POST | `/v1/auth/reauth` | `reauthenticate` | account | identity |
| POST | `/v1/auth/sign-out` | `signOut` | account | identity |
| GET | `/v1/me` | `getAccount` | account | identity |
| PATCH | `/v1/me` | `updateAccount` | account | identity |
| POST | `/v1/me/email-change` | `requestEmailChange` | account | identity |
| GET | `/v1/me/events` | `streamMyEvents` | account | notifications |
| GET | `/v1/me/notification-preferences` | `getNotificationPreferences` | account | notifications |
| PUT | `/v1/me/notification-preferences` | `saveNotificationPreferences` | account | notifications |
| GET | `/v1/me/notifications` | `listNotifications` | account | notifications |
| POST | `/v1/me/notifications/read-all` | `markAllNotificationsRead` | account | notifications |
| POST | `/v1/me/notifications/{id}/read` | `markNotificationRead` | account | notifications |
| GET | `/v1/me/overview` | `getAccountOverview` | account | bidding |
| GET | `/v1/me/passkeys` | `listPasskeys` | account | identity |
| POST | `/v1/me/passkeys/register/options` | `beginPasskeyRegistration` | account | identity |
| POST | `/v1/me/passkeys/register/verify` | `finishPasskeyRegistration` | account | identity |
| PATCH | `/v1/me/passkeys/{id}` | `renamePasskey` | account | identity |
| DELETE | `/v1/me/passkeys/{id}` | `deletePasskey` | account | identity |
| POST | `/v1/me/password` | `changePassword` | account | identity |
| GET | `/v1/me/saved-searches` | `listSavedSearches` | account | auctions |
| POST | `/v1/me/saved-searches` | `createSavedSearch` | account | auctions |
| PATCH | `/v1/me/saved-searches/{id}` | `updateSavedSearch` | account | auctions |
| DELETE | `/v1/me/saved-searches/{id}` | `deleteSavedSearch` | account | auctions |
| GET | `/v1/me/sessions` | `listSessions` | account | identity |
| POST | `/v1/me/sessions/revoke-others` | `revokeOtherSessions` | account | identity |
| DELETE | `/v1/me/sessions/{id}` | `revokeSession` | account | identity |
| DELETE | `/v1/me/totp` | `disableTotp` | account | identity |
| POST | `/v1/me/totp/confirm` | `confirmTotp` | account | identity |
| POST | `/v1/me/totp/enroll` | `enrollTotp` | account | identity |
| GET | `/v1/me/viewing-requests` | `listMyViewingRequests` | account | auctions |
| GET | `/v1/me/watchlist` | `listWatchlist` | account | auctions |
| PUT | `/v1/me/watchlist/{auction_id}` | `watchAuction` | account | auctions |
| DELETE | `/v1/me/watchlist/{auction_id}` | `unwatchAuction` | account | auctions |
| GET | `/v1/media/{asset_id}` | `getMediaAsset` | account | media |
| PATCH | `/v1/media/{asset_id}` | `updateMediaAsset` | account | media |
| DELETE | `/v1/media/{asset_id}` | `deleteMediaAsset` | account | media |
| GET | `/v1/media/{asset_id}/access` | `getMediaAccess` | account | media |
| POST | `/v1/uploads` | `createUpload` | account | media |
| PUT | `/v1/uploads/{asset_id}/content` | `uploadContent` | account | media |
| POST | `/v1/auctions/{auction_id}/bid-quotes` | `createBidQuote` | buyer | bidding |
| POST | `/v1/auctions/{auction_id}/bids` | `placeBid` | buyer | bidding |
| GET | `/v1/auctions/{auction_id}/me` | `getMyAuctionStatus` | buyer | bidding |
| GET | `/v1/me/bid-commands/{idempotency_key}` | `getBidCommand` | buyer | bidding |
| GET | `/v1/me/bidder-profile` | `getBidderProfile` | buyer | identity |
| PUT | `/v1/me/bidder-profile` | `saveBidderProfile` | buyer | identity |
| POST | `/v1/me/bidder-profile/submit` | `submitBidderProfile` | buyer | identity |
| GET | `/v1/me/bids` | `listMyBids` | buyer | bidding |
| GET | `/v1/me/wins` | `listMyWins` | buyer | settlement |
| GET | `/v1/seller/listings` | `listSellerListings` | seller | vehicles |
| POST | `/v1/seller/listings` | `createSellerListing` | seller | vehicles |
| GET | `/v1/seller/listings/{id}` | `getSellerListing` | seller | vehicles |
| PATCH | `/v1/seller/listings/{id}` | `updateSellerListing` | seller | vehicles |
| DELETE | `/v1/seller/listings/{id}` | `deleteSellerListing` | seller | vehicles |
| PUT | `/v1/seller/listings/{id}/disclosures` | `replaceListingDisclosures` | seller | vehicles |
| PUT | `/v1/seller/listings/{id}/findings` | `replaceListingFindings` | seller | vehicles |
| GET | `/v1/seller/listings/{id}/media` | `getListingMedia` | seller | vehicles |
| GET | `/v1/seller/listings/{id}/preview` | `previewListing` | seller | vehicles |
| POST | `/v1/seller/listings/{id}/proceeds-estimate` | `estimateListingProceeds` | seller | vehicles |
| GET | `/v1/seller/listings/{id}/questions` | `listListingQuestions` | seller | auctions |
| POST | `/v1/seller/listings/{id}/relist` | `relistListing` | seller | vehicles |
| POST | `/v1/seller/listings/{id}/resubmit` | `resubmitListing` | seller | vehicles |
| PUT | `/v1/seller/listings/{id}/service-records` | `replaceListingServiceRecords` | seller | vehicles |
| POST | `/v1/seller/listings/{id}/submit` | `submitListing` | seller | vehicles |
| GET | `/v1/seller/listings/{id}/viewing-requests` | `listListingViewingRequests` | seller | auctions |
| POST | `/v1/seller/listings/{id}/withdraw` | `withdrawListing` | seller | vehicles |
| GET | `/v1/seller/payout-destination` | `getPayoutDestination` | seller | vehicles |
| POST | `/v1/seller/payout-destination` | `requestPayoutDestination` | seller | vehicles |
| GET | `/v1/seller/profile` | `getSellerProfile` | seller | vehicles |
| PUT | `/v1/seller/profile` | `saveSellerProfile` | seller | vehicles |
| POST | `/v1/seller/profile/submit` | `submitSellerProfile` | seller | vehicles |
| POST | `/v1/seller/questions/{id}/answer` | `answerQuestion` | seller | auctions |
| GET | `/v1/seller/sales` | `listSellerSales` | seller | settlement |
| GET | `/v1/seller/team` | `listSellerTeam` | seller | vehicles |
| POST | `/v1/seller/team` | `addSellerTeamMember` | seller | vehicles |
| DELETE | `/v1/seller/team` | `removeSellerTeamMember` | seller | vehicles |
| POST | `/v1/seller/viewing-requests/{id}/respond` | `respondToViewingRequest` | seller | auctions |
| GET | `/v1/me/invoices/{id}` | `getInvoice` | buyer or seller | settlement |
| GET | `/v1/me/settlements/{id}` | `getSettlement` | buyer or seller | settlement |
| POST | `/v1/me/settlements/{id}/checkout` | `createSettlementCheckout` | buyer or seller | settlement |
| POST | `/v1/me/settlements/{id}/disputes` | `openSettlementDispute` | buyer or seller | settlement |
| POST | `/v1/me/settlements/{id}/messages` | `sendSettlementMessage` | buyer or seller | settlement |
| GET | `/v1/me/settlements/{id}/payment` | `getSettlementPayment` | buyer or seller | settlement |
| PUT | `/v1/me/settlements/{id}/pickup` | `setSettlementPickup` | buyer or seller | settlement |
| POST | `/v1/me/settlements/{id}/steps/{code}/confirm` | `confirmSettlementStep` | buyer or seller | settlement |
| GET | `/v1/admin/approvals` | `listAdminApprovals` | staff | admin |
| GET | `/v1/admin/approvals/{id}` | `getAdminApproval` | staff | admin |
| POST | `/v1/admin/approvals/{id}/approve` | `approveAdminApproval` | staff | admin |
| POST | `/v1/admin/approvals/{id}/reject` | `rejectAdminApproval` | staff | admin |
| POST | `/v1/admin/approvals/{id}/withdraw` | `withdrawAdminApproval` | staff | admin |
| GET | `/v1/admin/auctions` | `listAdminAuctions` | staff | bidding |
| POST | `/v1/admin/auctions` | `createAdminAuction` | staff | bidding |
| GET | `/v1/admin/auctions/{auction_id}` | `getAdminAuction` | staff | bidding |
| PATCH | `/v1/admin/auctions/{auction_id}` | `updateAdminAuction` | staff | bidding |
| POST | `/v1/admin/auctions/{auction_id}/cancel` | `cancelAdminAuction` | staff | bidding |
| PUT | `/v1/admin/auctions/{auction_id}/featured` | `setAdminAuctionFeatured` | staff | bidding |
| POST | `/v1/admin/auctions/{auction_id}/publish` | `publishAdminAuction` | staff | bidding |
| GET | `/v1/admin/audit-log` | `listAdminAuditLog` | staff | admin |
| GET | `/v1/admin/bidder-profiles` | `listAdminBidderProfiles` | staff | identity |
| GET | `/v1/admin/bidder-profiles/{user_id}` | `getAdminBidderProfile` | staff | identity |
| POST | `/v1/admin/bidder-profiles/{user_id}/decision` | `decideAdminBidderProfile` | staff | identity |
| GET | `/v1/admin/bidding-flags` | `listAdminBiddingFlags` | staff | bidding |
| GET | `/v1/admin/bidding-flags/{id}` | `getAdminBiddingFlag` | staff | bidding |
| GET | `/v1/admin/cases` | `listAdminCases` | staff | admin |
| GET | `/v1/admin/cases/{id}` | `getAdminCase` | staff | admin |
| POST | `/v1/admin/cases/{id}/assign` | `assignAdminCase` | staff | admin |
| POST | `/v1/admin/cases/{id}/events` | `addAdminCaseEvent` | staff | admin |
| POST | `/v1/admin/cases/{id}/resolve` | `resolveAdminCase` | staff | admin |
| POST | `/v1/admin/cases/{id}/status` | `setAdminCaseStatus` | staff | admin |
| GET | `/v1/admin/listings` | `listAdminListings` | staff | vehicles |
| GET | `/v1/admin/listings/{id}` | `getAdminListing` | staff | vehicles |
| PUT | `/v1/admin/listings/{id}/findings` | `setAdminListingFindings` | staff | vehicles |
| POST | `/v1/admin/listings/{id}/inspections` | `createAdminListingInspection` | staff | vehicles |
| POST | `/v1/admin/listings/{id}/review` | `reviewAdminListing` | staff | vehicles |
| PUT | `/v1/admin/listings/{id}/verifications` | `setAdminListingVerifications` | staff | vehicles |
| GET | `/v1/admin/media/{asset_id}` | `getAdminMediaAsset` | staff | media |
| GET | `/v1/admin/media/{asset_id}/access` | `getAdminMediaAccess` | staff | media |
| POST | `/v1/admin/media/{asset_id}/redaction` | `reviewAdminMediaRedaction` | staff | media |
| POST | `/v1/admin/media/{asset_id}/reject` | `rejectAdminMediaAsset` | staff | media |
| GET | `/v1/admin/overview` | `getAdminOverview` | staff | admin |
| GET | `/v1/admin/payments/reconciliation` | `listAdminPaymentDiscrepancies` | staff | settlement |
| GET | `/v1/admin/payout-destinations` | `listAdminPayoutDestinations` | staff | vehicles |
| POST | `/v1/admin/payout-destinations/{id}/request-approval` | `requestAdminPayoutDestinationApproval` | staff | vehicles |
| GET | `/v1/admin/questions` | `listAdminQuestions` | staff | auctions |
| POST | `/v1/admin/questions/{id}/moderate` | `moderateAdminQuestion` | staff | auctions |
| GET | `/v1/admin/search` | `searchAdminRecords` | staff | admin |
| GET | `/v1/admin/seller-profiles` | `listAdminSellerProfiles` | staff | vehicles |
| GET | `/v1/admin/seller-profiles/{user_id}` | `getAdminSellerProfile` | staff | vehicles |
| POST | `/v1/admin/seller-profiles/{user_id}/decision` | `decideAdminSellerProfile` | staff | vehicles |
| GET | `/v1/admin/settlements` | `listAdminSettlements` | staff | settlement |
| GET | `/v1/admin/settlements/{id}` | `getAdminSettlement` | staff | settlement |
| POST | `/v1/admin/settlements/{id}/payout` | `decideAdminSettlementPayout` | staff | settlement |
| POST | `/v1/admin/settlements/{id}/reconcile` | `reconcileAdminSettlement` | staff | settlement |
| POST | `/v1/admin/settlements/{id}/refund` | `refundAdminSettlement` | staff | settlement |
| GET | `/v1/admin/staff` | `listAdminStaff` | staff | identity |
| PUT | `/v1/admin/staff/{user_id}/roles` | `setAdminStaffRoles` | staff | identity |
| GET | `/v1/admin/users` | `listAdminUsers` | staff | identity |
| GET | `/v1/admin/users/{user_id}` | `getAdminUser` | staff | identity |
| POST | `/v1/admin/users/{user_id}/reinstate` | `reinstateAdminUser` | staff | identity |
| POST | `/v1/admin/users/{user_id}/suspend` | `suspendAdminUser` | staff | identity |
| POST | `/v1/webhooks/payments/{provider}` | `receivePaymentWebhook` | payment provider | settlement |
| GET | `/v1/dev/demo-accounts` | `listDevDemoAccounts` | local development | identity |
| POST | `/v1/dev/demo-login` | `signInAsDemoAccount` | local development | identity |
| GET | `/v1/dev/mailbox` | `listDevMailbox` | local development | identity |
| GET | `/v1/dev/mailbox/{id}` | `getDevMailboxMessage` | local development | identity |
| GET | `/healthz` | `getHealth` | infrastructure | system |
| GET | `/readyz` | `getReadiness` | infrastructure | system |
