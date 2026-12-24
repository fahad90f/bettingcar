# Data retention and deletion schedule

> **Proposal for review.** Every period in this schedule is a proposal for counsel and the
> business to confirm. None has been approved, and no automatic deletion has been built yet.

## 1. Purpose and status

This document proposes how long Alder Motor Auctions keeps each kind of personal and
confidential data, and how that data is deleted or made anonymous at the end of the period.
The Privacy Notice (`config/legal/privacy-notice.md`, section 6) refers to it and
deliberately promises no periods until this schedule is confirmed.

- **Status.** Proposal, drafted alongside version 0.1-draft of the legal documents. No period
  has been confirmed by counsel or by the business.
- **Implementation.** At the time of writing the codebase has no retention job, no
  account-closure flow and no purge of original uploads. `media_assets.purged_at` is the only
  hook the schema provides. The schedule cannot be honoured until those exist (section 6).
- **Source of truth.** The data model is `db/migrations`. The "where it lives" column and
  every statement below about what the database allows or refuses were checked against a
  database built from migrations 00001 to 00008.
- **Owners.** The owner column names a function, not a person. No operating company exists
  yet, so the owners are proposals too.

## 2. Principles

1. **Keep the auction record.** Bids, outcomes, the published listing, acceptances of terms,
   statements, invoices, payment events, case history and the audit log are what make a result
   trustworthy. They are kept, and most of them cannot be changed at all.
2. **Keep identity data only while its purpose lasts.** Identity documents, identity numbers,
   ownership documents and bank details are collected for a check or a payment. When that
   need and any dispute period have passed, they go.
3. **Originals are private and short-lived.** The file a seller uploads may show a number
   plate, a face or a location. Only the redacted copy is public, and the original is deleted
   first.
4. **Delete where possible; where a record cannot be changed, say so.** This schedule does
   not claim a deletion the schema cannot perform. Those cases are listed in section 6.
5. **A hold suspends deletion.** An open dispute, default review, case, or request from an
   authority stops the deletion of the records it concerns until it is closed.
6. **Deletion is recorded.** Each run writes what it removed, by category and count, to the
   audit log, without the data itself.

## 3. How deletion works with append-only records

### 3.1 Records that cannot be changed

These tables refuse every UPDATE and DELETE, for every database role including the owner of
the tables. `audit_log` and `bids` also refuse TRUNCATE.

`audit_log`, `bids`, `bid_commands`, `auction_events`, `auction_outcomes`, `auction_bidders`,
`terms_acceptances`, `listing_reviews`, `settlement_lines`, `invoices`, `payment_events`,
`case_events`.

Other tables are guarded rather than append-only:

| Table | What the database refuses |
|---|---|
| `auctions` | Deleting a published auction; changing the terms of a published one; changing a closed or cancelled one in any way except its presentation rank. |
| `listings` | Deleting anything but a draft; changing any column except `status`, `updated_at`, `version`, `closed_reason` and `draft_step` once `frozen_at` is set. |
| `condition_findings`, `service_records`, `disclosures`, `inspections`, `listing_verifications` | Any insert, update or delete once the listing is frozen. |
| `media_assets` | Deleting a row, unless it is still waiting for its upload. On a frozen listing: adding a public asset, or changing one other than `status` (to `removed`), `removed_reason` and `purged_at`. |
| `settlements` | Deleting a row; changing the parties or the amounts. |
| `payout_destinations` | Deleting a row; changing the bank name, account title or account number. |
| `dual_approvals` | Deleting a row; changing a decided approval. |
| `fee_schedules`, `terms_versions` | Deleting a published row, or changing it other than to retire or supersede it. |

### 3.2 Anonymise the account, keep the ledger

The ledger names a person only by an account id, which is a random identifier. Names, email
addresses, phone numbers and identity numbers live in `users`, `bidder_profiles` and
`seller_profiles`, and documents live in `media_assets`. Removing them there leaves every
auction complete and checkable, but no longer tied to a named person. Public pages are not
affected: they already show bidders only under an alias that belongs to one auction.

The account row itself usually cannot be deleted. Forty columns in other tables point at it
without a cascade, among them bids, acceptances of terms, auctions and settlements, and the
database refuses the delete while any of them refers to the account. Only an account that
has never done anything can be removed outright.

### 3.3 Closing an account, step by step

1. **Check for holds.** An open settlement, an open case, a live auction in which the account
   is the seller or the leading bidder, or a pending approval postpones everything below.
2. **At once.** Set `users.status` to `closed` with a reason and delete the account's
   `sessions`. From this moment the account cannot sign in, and the database refuses a bid
   from it.
3. **After the waiting period** (proposal: 30 days), in one transaction:
   - Delete the rows in `auth_tokens`, `webauthn_credentials`, `webauthn_challenges`,
     `totp_factors`, `recovery_codes`, `watchlist`, `saved_searches`, `notifications`,
     `notification_preferences` and `seller_team_members`, and the account's `auth_events`,
     `email_messages` and `sms_messages`.
   - Anonymise the `users` row. `email` and `display_name` are NOT NULL and `email` is
     unique, so they take placeholders: `closed-<account id>@anonymised.invalid` and
     `Closed account`. Set `phone_e164`, both verification times, `password_hash`,
     `legal_name`, `city` and the lockout columns to NULL.
   - Clear the identity columns of `bidder_profiles` and `seller_profiles`: legal name,
     business name, identity number (ciphertext and last four), address and city. Keep the
     status, the decision date and the member of staff who decided.
   - Retire the account's payout destinations by status. Their bank details cannot be
     erased today (gap G1).
   - Write one `audit_log` entry for the closure (the audit package defines `user.closed`),
     with the actor and the reason and no personal data.
4. **Documents and files** follow their own rows in the schedule. Closing an account does
   not shorten a period the law requires, and does not lengthen one.

### 3.4 What is left afterwards

After these steps the following still exists and still relates to the closed account. It is
pseudonymous, not anonymous, for as long as anything in it can be tied back to the person.

| Where | What remains |
|---|---|
| `bids`, `auction_bidders`, `bid_commands`, confirmed `bid_quotes` | Account id, amounts and times; on `bids`, keyed hashes of the IP address and user agent. |
| `auctions`, `auction_outcomes`, `settlements` | Account ids of the seller, the leader, the winner and the buyer. |
| `terms_acceptances` | Account id, IP address and user agent. |
| `audit_log` | Actor id, IP address and redacted metadata. |
| `invoices.snapshot` | The document as issued, which may name the parties. |
| `case_events.body` | Free text written during a case. |
| `payout_destinations` | Bank name, account title, encrypted account number and its last four characters. |
| Published `listings` | Encrypted chassis and registration numbers, the private pickup address, and the seller's statements. |
| Published `lot_questions` | The text of the question and the answer. |

### 3.5 Staff accounts

A staff account is not anonymised when the person leaves. The audit log records the actor by
account id only, so the name behind that id must stay resolvable for as long as the log is
relied on. Remove the `staff_roles` rows, close the account, and keep the display name and
the work email address. (Proposal.)

## 4. The schedule

Every period is a proposal to be confirmed by counsel and the business. "Tombstone" means:
delete the file from storage, set `status = 'removed'`, `removed_reason` and `purged_at`, and
clear `original_key`, `original_filename` and `sha256`. The row stays because media rows
cannot be deleted.

| Data category | Where it lives in the schema | Purpose | Proposed retention | Deletion or anonymisation method | Owner |
|---|---|---|---|---|---|
| Account profile | `users` (`email`, `phone_e164`, `display_name`, `legal_name`, `city`, status and lockout columns) | Run the account, contact its holder, protect sign-in | Proposal: while the account is open. On closure see "Closed accounts". | Anonymise the row in place (section 3.3). It cannot be deleted once other records refer to it. | Support |
| Sign-in methods | `users.password_hash`; `webauthn_credentials`; `totp_factors`; `recovery_codes` | Authenticate the holder | Proposal: until replaced or removed by the holder; all deleted when the account is anonymised. | Delete rows; set `password_hash` to NULL. | Engineering |
| Sessions | `sessions` (hash of the cookie value, `ip`, `user_agent`, timestamps) | Keep a user signed in; review suspicious access | Proposal: 30 days after the session expires or is revoked. | Delete rows. | Engineering |
| Single-use tokens and passkey challenges | `auth_tokens` (`target` holds the address or number being verified); `webauthn_challenges` | Verify an email address or phone number, recover a password, complete a passkey ceremony | Proposal: 7 days after expiry or use. | Delete rows. | Engineering |
| Sign-in and security events | `auth_events` (`email`, `ip`, `user_agent`, `detail`) | Detect and investigate account takeover and abuse | Proposal: 12 months. | Delete rows. | Compliance |
| Server logs and rate-limit counters | Outside the database: process logs, the log platform, and the rate limiter's memory or Redis | Operate, debug and secure the service | Proposal: 90 days for logs. Rate-limit counters expire within minutes. | Expiry set on the log platform. Logs are written without request bodies, cookies, tokens, documents, identity numbers, bank account numbers, chassis numbers or reserve values. | Engineering |
| Identity documents | `media_assets` with `purpose = 'identity_document'` (private), referenced by `bidder_profiles.id_document_asset_id` and `seller_profiles.id_document_asset_id`; the file is in private storage at `original_key` | Check who a bidder or seller is before approval; evidence in fraud and default cases | Proposal: application rejected or never completed: 90 days after the decision or the last change. Approved: until 12 months after the account is closed or the approval is withdrawn. Counsel to say whether a customer identification rule sets a longer minimum, and whether the image could instead be deleted soon after approval. | Tombstone, and clear the reference on the profile. | Compliance |
| National identity numbers | `bidder_profiles` and `seller_profiles`: `national_id_encrypted`, `national_id_hmac` (keyed blind index), `national_id_last4` | Identity check; detect one person holding several accounts | Proposal: ciphertext and last four: as the identity document. Blind index: a further 3 years where the account was suspended or closed for cause, so that a new registration by the same person is noticed; otherwise cleared with the ciphertext. | Set the columns to NULL. | Compliance |
| Profile details and decisions | `bidder_profiles` (`legal_name`, `address_line`, `city`, `bid_limit_minor`, decision columns); `seller_profiles` (`legal_name`, `business_name`, `address_line`, `city`, decision columns); `seller_team_members` | Decide who may bid and sell; record who acts for a seller | Proposal: while the account is open. Identity columns are cleared when the account is anonymised; the status, the decision date and the deciding member of staff are kept with the ledger. | Set identity columns to NULL. Review `decision_reason`, which is free text, and clear it if it names the person. Delete team links. | Compliance |
| Ownership and authority documents | `media_assets` with `purpose` `ownership_document` or `authority_document` (private), linked by `listing_id` | Check authority to sell; support the verification labels; evidence if ownership is later disputed | Proposal: listing never published: 90 days after it ends. Lot unsold or auction cancelled: 6 months after the auction ends. Lot sold: 3 years after the settlement completes. | Tombstone. | Compliance |
| Inspection reports and service evidence | `media_assets` with `purpose` `inspection_report` or `service_evidence` (private); the findings themselves are in `inspections`, `condition_findings` and `service_records` | Support what the lot page says about condition and history | Proposal: files as for ownership documents. The findings are part of the published listing. | Tombstone. | Review team |
| Chassis and registration numbers | `listings`: `vin_encrypted`, `vin_hmac`, `vin_last6`, `registration_no_encrypted`, `registration_no_hmac` | Identify the vehicle; allow one active listing per vehicle; fraud checks | Proposal: listing never published: cleared 12 months after it ends. Published listing: kept with the auction record. `vin_last6` is public on the lot page. | Never published: set to NULL. Published: not possible today because the listing is frozen (gap G2). | Compliance |
| Private pickup address and collection details | `listings.pickup_address_private`, `listings.viewing_notes`; `handover_arrangements` (`pickup_location`, `contact_note`); `handover_steps.note` | Arrange a viewing and the collection of the vehicle | Proposal: 90 days after the settlement completes, or after the listing ends if there was no sale. | `handover_arrangements` and `handover_steps`: set to NULL. `listings`: possible only if the listing was never published (gap G2). | Support |
| Published listing | `listings` (frozen columns), `condition_findings`, `service_records`, `disclosures`, `inspections`, `listing_verifications`, `listing_reviews` | The description every bidder relied on; the reference in a dispute | Retained with the auction record. Proposal: for the life of the service, with a review of need every 7 years. | None. The rows are frozen by triggers, and `listing_reviews` is append-only. | Auction operations |
| Drafts and listings never published | `listings` with no `frozen_at`, in status `draft`, `withdrawn` or `rejected`, with their evidence rows and media | Let a seller prepare and submit a listing | Proposal: a draft untouched for 12 months is deleted. A withdrawn or rejected listing has its confidential columns cleared after 12 months. | Draft: tombstone its media rows and detach them from the listing, then delete the row; the evidence rows go with it. Others: set the confidential columns to NULL. | Review team |
| Original uploads | `media_assets.original_key`, pointing into private storage, with `original_filename`, `sha256`, `byte_size`, `width` and `height` | Source for checking, redaction and re-encoding; evidence if a published photograph is questioned. May show number plates, people and embedded location data. | Proposal: published listing: 12 months after the auction ends, or 90 days after the settlement completes if that is later. Listing never published: 90 days after it ends. Upload rejected or replaced: 30 days. | Delete the file from private storage and set `purged_at`. This is allowed on a frozen listing and leaves the public copy in place. On a frozen listing the row keeps `original_key` and `original_filename` as dead references (gap G4). | Engineering |
| Public derivatives | `media_assets.derivatives`, pointing into public storage: re-encoded copies with metadata removed and with number plates and personal details redacted | The lot page and the results | Proposal: while the lot is shown; removed from public view 24 months after the auction ends. Removed at once when a privacy take-down is upheld. | Set `status = 'removed'` with `removed_reason`, which is allowed on a frozen listing, and delete the files from public storage. | Auction operations |
| Bids and the auction ledger | `bids`, `bid_commands`, `auction_bidders`, `auction_events`, `auction_outcomes`, `auctions`; `bid_quotes` that were confirmed | The record that decides every result | Retained; append-only. Proposal: for the life of the service, with a review of need every 7 years. `bid_quotes` never confirmed: 30 days after expiry. | None for the ledger: the database refuses UPDATE and DELETE. The person behind a bid is removed by anonymising the account (section 3). `bids.ip_hash` and `bids.user_agent_hash` are keyed hashes and stay. Unconfirmed quotes: delete rows. | Compliance |
| Audit log | `audit_log` (`actor_user_id`, `actor_roles`, `action`, `target_type`, `target_id`, `reason`, redacted `metadata`, `request_id`, `ip`) | Accountability for actions by staff, by the system and by the payment provider | Retained; append-only. Proposal: for the life of the service, with a review of need every 7 years. | None: UPDATE, DELETE and TRUNCATE are refused. It holds IP addresses in clear (gap G5). | Compliance |
| Acceptances of terms | `terms_acceptances` (`user_id`, `terms_version_id`, `accepted_at`, `ip`, `user_agent`); `listings.seller_terms_version_id` and `listings.seller_terms_accepted_at` | Prove which terms a person agreed to, and when | Retained; append-only. Proposal: for the life of the service. | None. It holds IP addresses and user agents in clear (gap G5). | Compliance |
| Settlements, statements and invoices | `settlements`, `settlement_lines`, `invoices` (`snapshot` is the document as issued and may name the parties) | The sale and its amounts; accounting and tax records | Proposal: 6 years after the end of the financial year of the sale. Counsel to confirm the statutory minimum. | None today. Settlements cannot be deleted; statement lines and invoices are append-only (gap G3). | Finance |
| Payment records | `payment_orders` (`provider_ref`, `amount_minor`, `status`, `hosted_url`); `payment_events` (redacted `payload`); `deposit_holds` | Take, reconcile and refund payments | Proposal: as settlements. `hosted_url` cleared when the order reaches a final status. No card data is stored. | `payment_events` is append-only, and a payment order that has events cannot be deleted. `hosted_url`: set to NULL. | Finance |
| Payout destinations and approvals | `payout_destinations` (`bank_name`, `account_title`, `iban_encrypted`, `iban_hmac`, `iban_last4`); `dual_approvals` | Pay sellers; prove that two people approved a destination | Proposal: while it is the seller's active destination; then 6 years after the last payout made to it, or 12 months after it was superseded, rejected or withdrawn if it was never used. | Not possible today: the details are immutable and the rows cannot be deleted (gap G1). A destination can only be retired by status. `dual_approvals` rows are permanent. | Finance |
| Handover evidence | `media_assets` with `purpose` `handover_evidence`, `transfer_evidence` or `payment_receipt` (private, linked by `settlement_id`); `handover_steps` | Show that the vehicle and its documents changed hands and that the transfer was applied for | Proposal: files 3 years after the settlement completes. Checklist rows are kept with the settlement. | Tombstone. | Finance |
| Cases and disputes | `cases` (`summary`, `details`); `case_events` (`body`); `media_assets` with `purpose = 'dispute_evidence'`; `bidding_flags` (`subject_user_ids`, `evidence`) | Decide disputes, defaults, reports and suspected coordinated bidding, and record the reasons | Proposal: 3 years after the case is resolved or dismissed. | Evidence files: tombstone. `cases.summary` and `cases.details`: clear. `case_events` cannot be edited or deleted (gap G3). `bidding_flags` that led to no case: delete rows. | Compliance |
| Reports and support requests | `listing_reports` (`reporter_email`, `details`); `support_requests` (`name`, `email`, `message`) | Act on a report; answer an enquiry | Proposal: 24 months after the linked case closes, or after receipt if there is no case. | Delete rows. | Support |
| Questions, answers and viewing requests | `lot_questions`; `viewing_requests` | Public questions on a lot; arranging a viewing | Proposal: published questions and answers: kept with the published listing. Questions never published: 12 months. Viewing requests: 90 days after the auction ends. | Delete rows. | Support |
| Watchlist, saved searches and notifications | `watchlist`, `saved_searches`, `notifications`, `notification_preferences` | Buyer tools and notices inside the service | Proposal: while the account is open; notifications 12 months. | Delete rows. | Engineering |
| Email and SMS records (production) | `email_messages` (`to_address`, `subject`, `body_text`, `body_html`); `sms_messages` (`to_phone`, `body`) | Send messages; show that a notice was sent; troubleshoot delivery | Proposal: message content 90 days, because it can contain single-use links and codes; the envelope (recipient, template, status, time) 12 months. | After 90 days blank `subject`, `body_text` and `body` (they are NOT NULL, so set an empty string) and set `body_html` to NULL. After 12 months delete rows. | Engineering |
| Captured local mail (development only) | The same two tables with `status = 'captured'`, written by the `capture` driver and shown at `/dev/mailbox` | Lets a developer read the messages the application would have sent. Nothing is delivered. | Exists only in local and test environments (`MAIL_DRIVER=capture`, `SMS_DRIVER=capture`). Proposal: deleted after 7 days and whenever the local database is reset. It can never exist in staging or production: a process there refuses to start with a capture driver or with demo mode switched on. | Delete rows. | Engineering |
| Background jobs | `jobs` (`payload`, `last_error`) | Durable queue for side effects such as email | Proposal: finished jobs 30 days; dead jobs 90 days after review. | Delete rows. | Engineering |
| Closed accounts | `users` with `status = 'closed'`, and everything keyed to that account | Honour a request to close an account while keeping the ledger | Proposal: sign-in stopped at once; anonymisation 30 days after the request, once no settlement, case or approval is open. The anonymised row is kept as long as the ledger. | Section 3.3. | Support for the request, Compliance for holds, Engineering for the job |
| Backups | Database and file storage backups, outside the schema | Disaster recovery | Proposal: 35 days. A deletion reaches the backups when they age out. After a restore the retention job must run before the service reopens. | Expiry. | Engineering |
| Demo data | Rows flagged `is_demo`, created only by `alder seed` where `APP_ENV=local` | Local demonstration | Not personal data: the demo accounts are fictional and the images are illustrative. It exists only in local databases. | Recreate the local database. | Engineering |

## 5. Finding one person's records

A request for a copy of someone's data, or to close their account, starts from the account
id. These are the columns that point at `users`, grouped by what the database does if the
account row were deleted.

- **Deleted with the account row** (delete them explicitly when anonymising, because the row
  stays): `sessions`, `webauthn_credentials`, `webauthn_challenges`, `totp_factors`,
  `recovery_codes`, `auth_tokens`, `bidder_profiles`, `seller_profiles`,
  `seller_team_members`, `watchlist`, `saved_searches`, `notifications`,
  `notification_preferences`, `staff_roles`.
- **Set to NULL**: `auth_events.user_id`, `email_messages.user_id`, `sms_messages.user_id`.
  The address or number in the same row stays until the row is deleted.
- **Block the delete** (forty columns): the account columns of `terms_acceptances`, `bids`,
  `auction_bidders`, `bid_quotes`, `bid_commands`, `auction_outcomes`, `auctions`, `listings`,
  `listing_reviews`, `listing_verifications`, `media_assets`, `payout_destinations`,
  `settlements`, `payment_orders`, `deposit_holds`, `handover_steps`, `handover_arrangements`,
  `lot_questions`, `viewing_requests`, `cases`, `case_events`, `dual_approvals`,
  `listing_reports` and `support_requests`, and the "decided by" and "granted by" columns of
  `bidder_profiles`, `seller_profiles` and `staff_roles`.
- **Not linked by a key**: `audit_log.actor_user_id`, `bidding_flags.subject_user_ids`,
  `auth_events.email`, `listing_reports.reporter_email`, `support_requests.email`,
  `email_messages.to_address`, `sms_messages.to_phone`. Search these by value.

## 6. Gaps to close before the schedule can be applied

G1 to G5 were confirmed by attempting the change against a database built from the
migrations and seeing it refused.

- **G1. Bank details cannot be erased.** `payout_destinations_guard` refuses any change to
  `bank_name`, `account_title`, `iban_encrypted`, `iban_hmac` and `iban_last4`, and refuses
  DELETE. Needed: a one-way redaction for a destination that is no longer active, for example
  allowing those columns to be overwritten once, with a new `redacted_at` column, when the
  status is `superseded`, `rejected` or `withdrawn`. The row must stay for
  `settlements.payout_destination_id` and for the approval history.
- **G2. A published listing cannot be redacted.** Once `frozen_at` is set, `listings_guard`
  allows changes only to `status`, `updated_at`, `version`, `closed_reason` and `draft_step`.
  Four confidential values that are never public are therefore permanent:
  `vin_encrypted`, `registration_no_encrypted`, `pickup_address_private` (stored in clear) and
  `viewing_notes`. Needed: allow exactly these columns to be cleared after the auction has
  ended, with a `redacted_at` stamp. The public columns stay frozen.
- **G3. Append-only records that hold personal data have no end of life.**
  `invoices.snapshot`, `case_events.body`, `terms_acceptances`, `audit_log` and `bids` cannot
  be edited or deleted by any role. If counsel sets a maximum period for any of them, deleting
  will need a reviewed migration run by the owner of the schema, for example partitioning by
  year and dropping a partition. Until then this schedule can only say "retained".
- **G4. Media rows on a frozen listing keep dead references.** Only `status`,
  `removed_reason` and `purged_at` may change, so `original_key`, `original_filename` and
  `sha256` remain after the file is gone. `original_filename` comes from the uploader and could
  contain a name. Needed: stop storing the uploader's file name for public photographs, or add
  these columns to the take-down list in `media_assets_guard`.
- **G5. IP addresses are stored in clear in two append-only tables.** `audit_log.ip` and
  `terms_acceptances.ip` can never be shortened or removed later. Decide before launch whether
  to store them truncated or as a keyed hash, as `bids.ip_hash` already is. `sessions.ip` and
  `auth_events.ip` are also in clear but can be deleted on schedule.
- **G6. Nothing runs the schedule.** There is no retention job, no account-closure flow and
  nothing that writes `purged_at`. Section 7 describes what is needed.

Two further points are not gaps but need a decision:

- The blind indexes (`national_id_hmac`, `vin_hmac`, `registration_no_hmac`, `iban_hmac`) are
  personal data in keyed form. Anyone who holds the key can test a guessed number against
  them, so their retention matters as much as that of the ciphertext.
- `email_messages.body_text` holds the full text of every message, including single-use
  links. The links expire and work once, but the content should still be blanked early.

## 7. Running the schedule

- A daily job in `alder worker`, queued through `jobs`, one step per row of the schedule,
  safe to repeat, with a dry-run mode that reports what it would remove.
- For a file: delete it from storage first, then set `purged_at`, so that `purged_at` never
  claims a deletion that did not happen. Deleting a file that is already gone must succeed.
- Before deleting anything tied to a settlement, case or account, check for a hold
  (principle 5).
- Write one `audit_log` entry per run and category with the count removed.
- A report of records that are past their period and still present, for the owner of each
  row.
- Closing an account (section 3.3) is a staff action with a reason, like every other staff
  action that changes something.

## 8. Questions for counsel and the business

1. Which data protection and privacy rules apply to this business in Pakistan today, which
   are expected, and what do they require on retention and deletion?
2. What is the minimum period for accounting and tax records, and is 6 years after the end of
   the financial year the right proposal for settlements, invoices and payment records?
3. Does any customer identification or anti-money-laundering rule apply to sales of this
   value? If so, what is the minimum period for identity records, and is there any limit on
   keeping copies of national identity documents?
4. What limitation periods apply to claims arising from a sale (payment, description,
   ownership)? The 3-year proposals for ownership documents, handover evidence and cases
   depend on the answer.
5. Is it permitted to keep unchangeable records (bids, audit log, acceptances, invoices, case
   history) after a person asks for deletion, and is the anonymisation in section 3
   sufficient?
6. May IP addresses in the audit log and in acceptance records be kept for the life of the
   service (gap G5)?
7. How long may a lot page and its photographs stay public after the auction, and what right
   does a seller have to ask for removal?
8. May the blind index of an identity number be kept after closure, to notice a new
   registration by a person who was suspended for cause?
9. Are there restrictions on storing personal data, including backups, outside Pakistan?
10. Must this schedule, or a summary of it, be published with the Privacy Notice?
11. What time limit and process apply to a request for a copy of data or for deletion?
12. Who owns each row once the organisation exists, and who signs off the schedule?
