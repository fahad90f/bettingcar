# Incident response

> **Proposal for review.** No operating company exists yet, so the roles below are functions
> to be given to people, and the legal duties are for counsel to confirm. The statements and
> the behaviour of the service described here were run against a database built from the
> migrations up to 00012, holding one finished sale, on 24 December 2026.

This guide is for the person who has just noticed something. Read section 3, then the part of
section 5 that fits.

## 1. Roles

One person may hold several roles, except that the lead does not also do the technical work.

| Role | Does |
|---|---|
| Lead | Decides, keeps the timeline, calls people in, declares the end. First choice: whoever is on duty; replaced by the head of operations for severity 1. |
| Technical lead | Contains, keeps the evidence, repairs. Has access to the database, the secrets store, the object store and the edge. |
| Auction lead | Decides about lots, results and bidders. Holds `compliance` or `auction_manager`. |
| Finance lead | Stops payouts and refunds, talks to the payment provider and the bank. Holds `finance`. |
| Privacy and legal | Decides who has to be told, and by when. Outside counsel until there is somebody inside. |
| Communications | The only one who writes to customers or the press about the incident. |

To be filled in before launch: names, telephone numbers that do not depend on our own systems,
and the emergency contacts of the hosting, mail and payment providers.

## 2. Severity

| | Meaning | Examples | Answer | Told at once |
|---|---|---|---|---|
| 1 | Money, results or personal data are in danger now | A staff account or a key in the wrong hands; private documents readable by others; a wrong result; the ledger does not add up | At any hour, within 15 minutes | Every role in section 1 |
| 2 | Real harm, but limited or stopped | One member's account taken over; payments that disagree; one photograph showing a number plate | Within an hour in the day, before the next lot closes in any case | Lead, the role concerned |
| 3 | A weakness or an attempt without harm | A wave of failed sign-ins; a vulnerable component that is not reachable | Next working day | Lead |

When unsure, take the higher one. A lot that closes within the next hours raises any incident
that touches bidding to severity 1: **a closing cannot be undone by the application.**

## 3. The first hour

1. **Write down the time and what you saw.** Start the timeline: who did what, when, in UTC.
2. **Name the lead and the severity.**
3. **Look at the lots that close soon.** Statement Q1. If their result cannot be trusted, decide
   now whether to stop. See section 5.3 for what stopping does.
4. **Contain with the smallest step that works** (section 5). Do not delete anything. Do not
   restart a machine before its memory and logs are saved, if somebody may be inside it.
5. **Keep the evidence** (section 4) before repairing.
6. **Tell the people named in section 2.** Use a channel that does not run on our own systems.
7. **Decide what customers are told, and when.** Say what is known, never guess.

```sql
-- Q1. Lots that close within six hours, and lots already past their deadline.
SELECT lot_number, status, ends_at, ends_at - clock_timestamp() AS remaining, bid_count
FROM auctions
WHERE status IN ('scheduled', 'live') AND ends_at < clock_timestamp() + interval '6 hours'
ORDER BY ends_at;
```

There is no switch in the application that stops all bidding. The means are:

- **One lot:** a cancellation by two people, `POST /v1/admin/auctions/{auction_id}/cancel` and
  `POST /v1/admin/approvals/{id}/approve`, only before its deadline.
- **All bidding:** refuse `POST /api/v1/auctions/*/bids` at the edge, or stop the API. Clocks run
  on: deadlines are not moved, and lots end with the bids they had.
- **All closing:** stop the worker (and the API, where `RUN_WORKERS_IN_API=true`). Lots past
  their deadline accept no more bids and wait. They close as soon as a worker runs again.

## 4. What to preserve

| What | How | Why now |
|---|---|---|
| Database | `pg_dump` as in `docs/security/backup-and-restore.md`, and the write-ahead log if it is archived | Sessions, sign-in records and jobs are cleaned up: spent links after 7 days, ended sessions after 90, sign-in records after 180 |
| Request logs of the API and the web server, logs of the edge | Copy from the log system, for 30 days before the first sign | Usually kept briefly. The request id joins them to `audit_log.request_id` |
| Object store | Turn on versioning, or copy what is concerned. Never open a suspicious file on a work computer | Files of refused uploads go after 30 days |
| Configuration and version | `alder version`, names (not values) of the settings, history of the secrets store | To know what ran |
| The machine | Snapshot of disk and memory if somebody may have been inside | Lost at a restart |

Copies go to a place that the people and systems concerned cannot write to. Note the SHA-256 of
each file and who has held it.

`audit_log`, `bids`, `bid_commands`, `auction_events`, `auction_outcomes`, `payment_events` and
the other ledgers refuse changes, also by the role the service runs as. Their owner in the
database can switch that off, so if the owner's password may be known, compare the ledgers with
the last backup (`docs/security/backup-and-restore.md`, section 5).

`email_messages` holds the text of every message, including links that may still be valid. Treat
every copy of the database as confidential.

## 5. What to do

The statements use variables of `psql`. Set them first, for example
`\set email 'person@example.com'`. Those marked **changes data** are for the technical lead, after
the evidence is safe. Run them inside `BEGIN; … COMMIT;` and look at the number of rows first.
They leave no entry in the audit log, so write them into the timeline.

### 5.1 A leaked session or a member's account taken over

Signs: the member reports bids or changes that are not theirs; an address changed; a sign-in from
an unusual place.

```sql
-- Q2. The sessions of an account, and how each was opened.
SELECT s.id, s.auth_method, s.mfa_method, s.ip, left(s.user_agent, 60) AS device,
       s.created_at, s.last_seen_at, s.revoked_at, s.revoked_reason
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE u.email = :'email'
ORDER BY s.created_at DESC;

-- Q3. What happened to its credentials.
SELECT e.occurred_at, e.kind, e.email, e.ip, e.detail
FROM auth_events e JOIN users u ON u.id = e.user_id
WHERE u.email = :'email'
ORDER BY e.id DESC LIMIT 100;

-- Q4. Second factors that may have been added by somebody else.
SELECT 'passkey' AS factor, w.id, w.name, w.created_at, w.last_used_at
FROM webauthn_credentials w JOIN users u ON u.id = w.user_id WHERE u.email = :'email'
UNION ALL
SELECT 'authenticator', t.user_id, NULL, t.confirmed_at, NULL
FROM totp_factors t JOIN users u ON u.id = t.user_id WHERE u.email = :'email';

-- Q5. Bids placed since the time in question.
SELECT a.lot_number, b.seq, b.amount_minor, b.accepted_at
FROM bids b JOIN auctions a ON a.id = b.auction_id JOIN users u ON u.id = b.bidder_user_id
WHERE u.email = :'email' AND b.accepted_at >= :'since'
ORDER BY b.accepted_at;
```

1. **End the sessions.** Suspending the account does it and is on the record:
   `POST /v1/admin/users/{user_id}/suspend` (permission `users.suspend`). The service has no staff
   function that ends sessions without suspending. If a suspension is wrong, for example because
   a lot is about to close, use Q6.
2. Have the member recover through the email address, if that address is still theirs. Recovery
   ends every session but **does not remove passkeys or authenticators**: have them delete
   the ones they do not know (Q4).
3. If the email address was changed, look the account up by its id. The entries of Q3 before
   `email_changed` show the earlier address, which was also told when the change was asked for. Prove
   who the person is by the documents of their approval before anything is changed back.
4. Bids stay in the ledger. If they are not the member's, treat the lot as in 5.3.

```sql
-- Q6. changes data: ends every session and open link of one account.
UPDATE sessions SET revoked_at = clock_timestamp(), revoked_reason = 'incident'
WHERE revoked_at IS NULL AND user_id = (SELECT id FROM users WHERE email = :'email');
UPDATE auth_tokens SET consumed_at = clock_timestamp()
WHERE consumed_at IS NULL AND user_id = (SELECT id FROM users WHERE email = :'email');

-- Q7. changes data: the same for everybody. Every person has to sign in again.
UPDATE sessions SET revoked_at = clock_timestamp(), revoked_reason = 'incident' WHERE revoked_at IS NULL;
UPDATE auth_tokens SET consumed_at = clock_timestamp() WHERE consumed_at IS NULL;
```

Both take effect with the next request; an open personal live channel ends with its next heartbeat.

### 5.2 A staff account in the wrong hands

Severity 1. Assume that everything the roles of the account allow has been done.

1. **Take the account out.** Another administrator suspends it, or removes its roles with
   `PUT /v1/admin/staff/{user_id}/roles`. If it was the only administrator, use Q6 and Q12.
2. **Stop money.** Finance holds open payouts, `POST /v1/admin/settlements/{id}/payout` with
   `hold`, for every settlement in Q10, and makes no bank transfer until it is cleared.
3. **Read what it did** (Q8), what it saw (Q9), and what it helped to decide (Q10, Q11).
4. **Undo with other people.** Roles it granted, approvals it took part in, payout destinations
   it asked for, listings and bidders it approved.
5. Close the way in: replace the person's second factors, look at their computer, and look for the
   same address in the sessions of other staff.

```sql
-- Q8. Everything the account did, newest first.
SELECT occurred_at, action, target_type, target_id, reason, ip, request_id
FROM audit_log
WHERE actor_user_id = (SELECT id FROM users WHERE email = :'email') AND occurred_at >= :'since'
ORDER BY id DESC;

-- Q9. The private records and documents it opened.
SELECT occurred_at, action, target_type, target_id, metadata, ip
FROM audit_log
WHERE actor_user_id = (SELECT id FROM users WHERE email = :'email')
  AND action IN ('document.accessed', 'record.viewed', 'records.searched')
  AND occurred_at >= :'since'
ORDER BY id DESC;

-- Q10. Two-person decisions it took part in, and payouts recorded by it or not yet made.
SELECT id, action, target_type, target_id, status, requested_at, decided_at
FROM dual_approvals
WHERE (SELECT id FROM users WHERE email = :'email') IN (requested_by, decided_by)
ORDER BY requested_at DESC;
SELECT s.id, a.lot_number, s.status, s.payout_status, s.payout_released_at, s.payout_reference
FROM settlements s JOIN auctions a ON a.id = s.auction_id
WHERE s.payout_released_by = (SELECT id FROM users WHERE email = :'email')
   OR s.payout_status = 'due'
ORDER BY a.lot_number;

-- Q11. Roles it gave to others.
SELECT u.email, r.role, r.granted_at
FROM staff_roles r JOIN users u ON u.id = r.user_id
WHERE r.granted_by = (SELECT id FROM users WHERE email = :'email');

-- Q12. changes data: takes every role from the account without another administrator.
DELETE FROM staff_roles WHERE user_id = (SELECT id FROM users WHERE email = :'email');
```

Two staff accounts that belong to one person get past every two-person rule, and one administrator
can create the second account alone. Always ask who the accounts in Q11 belong to.

### 5.3 A wrong or disputed result

The ledger decides, not the page somebody saw. Never change a row by hand.

```sql
-- Q13. The bids of a lot in order, with the alias shown on the page.
SELECT b.seq, ab.alias_no, u.email, b.amount_minor, b.accepted_at, b.ends_at_after
FROM bids b
JOIN auctions a ON a.id = b.auction_id
JOIN auction_bidders ab ON ab.auction_id = b.auction_id AND ab.user_id = b.bidder_user_id
JOIN users u ON u.id = b.bidder_user_id
WHERE a.lot_number = :lot ORDER BY b.seq;

-- Q14. The decision, checked against the ledger. All three checks must be true.
SELECT a.status, a.ends_at, o.result, o.final_amount_minor, o.decided_at,
       o.decided_at >= a.ends_at AS decided_after_the_end,
       o.winning_bid_id IS NOT DISTINCT FROM CASE WHEN o.result = 'sold' THEN top.id END AS winner_is_highest,
       coalesce(top.accepted_at < a.ends_at, true) AS last_bid_in_time
FROM auctions a
JOIN auction_outcomes o ON o.auction_id = a.id
LEFT JOIN LATERAL (SELECT id, accepted_at FROM bids WHERE auction_id = a.id
                   ORDER BY amount_minor DESC, seq LIMIT 1) top ON true
WHERE a.lot_number = :lot;

-- Q15. Every confirmed attempt to bid, with the reason of a refusal.
SELECT c.decided_at, u.email, c.amount_minor, c.status, c.rejection_code
FROM bid_commands c
JOIN auctions a ON a.id = c.auction_id JOIN users u ON u.id = c.user_id
WHERE a.lot_number = :lot ORDER BY c.decided_at;

-- Q16. The history of the lot: start, extensions, close.
SELECT e.version, e.type, e.occurred_at FROM auction_events e
JOIN auctions a ON a.id = e.auction_id WHERE a.lot_number = :lot ORDER BY e.version;
```

- **"I bid in time and was refused."** Q15 has the attempt, if it reached the service, with the
  database's time and the reason. If it is not there, look for it in the request logs. The rule is
  that a bid counts when the database accepts it before the deadline.
- **The lot is still open and must not be sold:** cancel it with two people. It is the only way,
  and it ends at the deadline. Neither person may have a part in the lot.
- **The lot has closed and the result is wrong:** the outcome cannot be changed. Finance holds the
  payout (as in 5.2), one of the parties raises a dispute, and the settlement is cancelled as the
  outcome of that case. Staff cannot raise a dispute themselves, so a party has to be asked to.
  The refund, if one is due, is a separate step with its own permission. The runner-up is not
  promoted by the service; a new sale is a new lot.
- **Bidders acting together, or for the seller:** `GET /v1/admin/bidding-flags` and the case behind
  each. A flag is a reason to look, not a proof.
- Tell both parties the same facts, in writing, once they are established.

### 5.4 Payments that do not agree

Severity 1 if a payout has been made on it, otherwise 2. No live payment provider is connected
yet; with one, its records count for what was paid and ours for what was owed.

```sql
-- Q17. Open disagreements found by the service.
SELECT d.detected_at, d.kind, d.detail, d.provider_status, d.source, o.provider_ref, o.status, c.case_number
FROM payment_discrepancies d
LEFT JOIN payment_orders o ON o.id = d.order_id LEFT JOIN cases c ON c.id = d.case_id
WHERE d.cleared_at IS NULL ORDER BY d.detected_at;

-- Q18. What was owed and what was ordered for a lot.
SELECT s.id, s.status, s.buyer_total_minor, s.seller_net_minor, s.payout_status,
       o.provider_ref, o.kind, o.amount_minor, o.refunded_minor, o.status AS order_status, o.last_reconciled_at
FROM settlements s JOIN auctions a ON a.id = s.auction_id
LEFT JOIN payment_orders o ON o.settlement_id = s.id
WHERE a.lot_number = :lot;

-- Q19. Every message of the provider about it, and what the service made of it.
SELECT e.received_at, e.provider_event_id, e.event_type, e.amount_minor, e.outcome, e.note
FROM payment_events e JOIN payment_orders o ON o.id = e.order_id
JOIN settlements s ON s.id = o.settlement_id JOIN auctions a ON a.id = s.auction_id
WHERE a.lot_number = :lot ORDER BY e.id;

-- Q20. Paid orders whose amount is not what the buyer owes.
SELECT a.lot_number, s.buyer_total_minor, sum(o.amount_minor) AS paid, sum(o.refunded_minor) AS refunded
FROM payment_orders o JOIN settlements s ON s.id = o.settlement_id JOIN auctions a ON a.id = s.auction_id
WHERE o.status IN ('succeeded', 'partially_refunded', 'refunded')
GROUP BY 1, 2 HAVING sum(o.amount_minor) <> s.buyer_total_minor;
```

1. Hold the payout of every settlement concerned.
2. Ask the provider again: `POST /v1/admin/settlements/{id}/reconcile`. The answer is recorded, and a
   lost message is made good this way.
3. Compare the provider's own list for the period with Q18 and Q19. Money we do not know opens a case
   of its own.
4. Refund only through `POST /v1/admin/settlements/{id}/refund`, never in the provider's own console, so
   that both sides know of it. No staff function marks a sale as paid, and none should be added by hand.
5. If messages arrive that the provider did not send, replace the webhook secret (section 6).

### 5.5 Personal data seen by others

Severity 1 until it is known what was seen, by whom, and how many people it concerns.

1. **Close it.** A published photograph: `POST /v1/admin/media/{asset_id}/reject` takes it down and its
   public files are deleted. **Published pictures may be kept for a year by browsers and by the edge,
   so clear them there as well.** A private file: its links end after an hour at most; replace
   `URL_SIGNING_KEY` to end them now (with the object store, replace its access key). A page or
   an answer of the API: take that route out at the edge.
2. **Find out what was read** (Q21, Q22, and Q9 for one account). Requests by other means are in the
   logs of the edge and of the object store.
3. **List the people concerned and the kinds of data**: name, contact, national id, documents, bank
   details, address of the vehicle, chassis and registration number.
4. Privacy and legal decide who is told and by when. Counsel has to establish beforehand which
   authority is to be told in Pakistan and within which period, and what the contracts with the
   providers ask for. This guide makes no statement about it.
5. Tell those concerned what was seen, since when, what was done, and what they should do.

```sql
-- Q21. Who opened a private file.
SELECT l.occurred_at, u.email, l.actor_roles, l.metadata->>'basis' AS basis, l.ip
FROM audit_log l LEFT JOIN users u ON u.id = l.actor_user_id
WHERE l.action = 'document.accessed' AND l.target_id = :'asset_id' ORDER BY l.id;

-- Q22. Everybody whose private documents were opened by somebody else since a given time.
SELECT owner.email AS owner, l.metadata->>'purpose' AS purpose, reader.email AS reader, count(*) AS times
FROM audit_log l
JOIN users owner ON owner.id = (l.metadata->>'owner_user_id')::uuid
JOIN users reader ON reader.id = l.actor_user_id
WHERE l.action = 'document.accessed' AND l.occurred_at >= :'since' AND owner.id <> reader.id
GROUP BY 1, 2, 3 ORDER BY 1;
```

An entry says that a link was handed out, not how often the file was then downloaded.

### 5.6 A leaked key, password or backup

Find the secret in section 6, replace it, then do what its row says about what was already exposed.
If it is unclear which one leaked, replace all of them: the order is database, object store, mail,
payment provider, `URL_SIGNING_KEY`, then the two that take planning.

A leaked **database dump** exposes names, contact details, texts of messages and password hashes
(Argon2id). National ids, account numbers, chassis and registration numbers and authenticator seeds are
encrypted in it, and stay so as long as `DATA_ENCRYPTION_KEYS` did not leak with it. Session tokens and
links are hashed in their own tables, but links still valid can be read in `email_messages`: run Q7.

## 6. Keys and how to replace them

Settings are read once, at the start. A replacement takes effect when every process, API and worker,
has been started again with the new value. The service refuses to start with a key that is not 32
bytes, is used for two purposes, or is one of the published test keys. Make one with
`openssl rand -base64 32`.

| Setting | Protects | Algorithm | Replacing it | What happens then |
|---|---|---|---|---|
| `DATA_ENCRYPTION_KEYS`, `DATA_ENCRYPTION_ACTIVE_KEY` | National ids, IBANs, chassis and registration numbers, authenticator seeds | AES-256-GCM, bound to table, column and row | Add a pair with a **new id** to the list and make it the active one. Keep the old pair. | New values use the new key, old ones stay readable. Rehearsed. |
| `BLIND_INDEX_KEY` | Finding equal chassis numbers, ids and accounts; staff search by chassis number; codes sent by text message; recovery codes; the address and device of bids | HMAC-SHA-256 | One value only. Needs planning, see below. | Old and new values no longer match. |
| `URL_SIGNING_KEY` | Signed links to files kept on disk; the form token of visitors | HMAC-SHA-256, one derived key per use | Replace. | Open links answer 403 and a visitor's open form asks for a reload. Signed-in people notice nothing. Rehearsed. |
| Database password in `DATABASE_URL` | Everything | | `ALTER ROLE … PASSWORD …`, then the setting. Better: a second role in `alder_app`, change over, drop the first. | Open connections live on until the processes start again. |
| Password of the owner of the tables | The ledgers themselves | | As above. Used for migrations only and never given to the service. | Compare the ledgers with a backup. |
| `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY` | Every file, and links to private files | | Make a second pair at the provider, change over, delete the first. | Links signed with the old pair end when it is deleted. |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | Sending in our name | | At the mail provider. | Look at what was sent in the meantime. |
| `REDIS_URL` | Counters of the rate limits, nothing else | | At the server. | If Redis cannot be reached, each process counts for itself. |
| Payment provider key and webhook secret | Orders, refunds, what we believe was paid | | At the provider, once one is connected. `SANDBOX_WEBHOOK_SECRET` exists for demonstrations only. | Reconcile every open order. |

Session tokens need no key. They are random, stored as SHA-256, and ended with Q6 or Q7.

**If `DATA_ENCRYPTION_KEYS` leaked together with a dump,** a new key protects only what is stored from now
on. What was in the dump has to be treated as known. Q23 shows which key each value uses. There is no
job yet that encrypts old values again, and the chassis and registration numbers of published listings
and the account numbers of payout destinations cannot be changed at all, by rule of the database.
Never take an old pair out of the list while Q23 shows its id: those values, authenticators included, can
then not be read by anybody. The service starts without complaint in that state, so nothing but Q23
warns you.

```sql
-- Q23. The key each encrypted value uses.
WITH v(kind, value) AS (
    SELECT 'authenticator', secret_encrypted FROM totp_factors
    UNION ALL SELECT 'bidder national id', national_id_encrypted FROM bidder_profiles
    UNION ALL SELECT 'seller national id', national_id_encrypted FROM seller_profiles
    UNION ALL SELECT 'account number', iban_encrypted FROM payout_destinations
    UNION ALL SELECT 'chassis number', vin_encrypted FROM listings
    UNION ALL SELECT 'registration number', registration_no_encrypted FROM listings)
SELECT kind, convert_from(substring(value FROM 3 FOR get_byte(value, 1)), 'UTF8') AS key_id, count(*)
FROM v WHERE value IS NOT NULL GROUP BY 1, 2 ORDER BY 1, 2;
```

**If `BLIND_INDEX_KEY` leaked,** national ids and account numbers in a dump can be found by trying them all,
because their number is limited. Replacing the key has a price that needs a decision: duplicates are no
longer recognised between old and new records, staff search by chassis number does not find old
listings, everybody's recovery codes and open text message codes stop working. A job that reads
each encrypted value and writes its index again has to be written first, and tell people to make new
recovery codes.

## 7. Afterwards

- The lead ends the incident when the cause is closed, the evidence is safe, and nothing new has been
  seen for a day.
- Within a week: what happened, how it was noticed, what worked, what did not, and what changes, each with
  a name and a date. No blame.
- Correct this guide. Rehearse one of the cases of section 5 every quarter, with the people in section 1.

What would make the next incident shorter, and does not exist yet: a staff function that ends the sessions
of an account without suspending it, one that stops a sale after its close without waiting for a party, a
switch that stops bidding and moves the deadlines, an alarm on unusual refusals, sign-ins and payouts, a job that encrypts old values again, and a second person for
giving somebody the `admin` role.
