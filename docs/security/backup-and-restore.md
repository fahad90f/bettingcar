# Backup and restore

> **Proposal for review.** Nothing is deployed yet. Section 6 says exactly what was rehearsed and
> what was not. The periods in section 2 are proposals for the owner to confirm.

## 1. What has to be backed up

| What | Holds | Lost without it |
|---|---|---|
| PostgreSQL database | Accounts, listings, bids, results, payments, audit log, queued messages | Everything |
| Roles of the database cluster | `alder` (owner of the tables), the group `alder_app` and the login the service uses. **`pg_dump` leaves them out.** | The restore stops at the first statement that names a role |
| Private files in the object store | Originals, identity and ownership documents, evidence | Documents and originals; the database holds only their names |
| Public files in the object store | Pictures made from the originals | Lot pages show no pictures. They can be made again from the originals, but no command does that yet |
| `DATA_ENCRYPTION_KEYS` with all old ids, `DATA_ENCRYPTION_ACTIVE_KEY` | | National ids, account numbers, chassis and registration numbers and authenticators cannot be read by anybody, ever |
| `BLIND_INDEX_KEY` | | Recovery codes stop working, and duplicates are no longer found |
| The other settings of the deployment | See `.env.example` | Time |

Keep the keys in the secrets store and in one more place, **never next to the database backup.** Whoever
has both has everything. `URL_SIGNING_KEY` and passwords can be replaced instead of restored.

Not needed: Redis (counters of the rate limits only) and the web server (no data).

## 2. How often, how long, how protected

| | Proposal |
|---|---|
| Continuous archive of the write-ahead log | Always on, to be able to go back to any second. **Needed, not optional, for live auctions**: see section 5. With `archive_timeout` at one minute, no more than that is lost |
| Full backup | Nightly, and before every schema migration |
| Kept for | 35 days. A backup keeps what has been deleted since, so a longer period has to agree with `docs/policies/data-retention.md` |
| Files | Versioning in the object store, with old versions kept as long as the backups, and a copy with another provider |
| Encryption | Before it leaves the machine, for a public key. The private key stays offline with two people |
| Access | The machine that writes backups can add but not delete or overwrite |
| Watch | An alarm if the newest backup is older than 26 hours or much smaller than the last |
| Rehearsal | A full restore every quarter and after every change of this document, with the time it took |

## 3. Taking a backup

The fingerprints are one line for each append-only table: how many rows, and a digest of all of them. They
and the dump are read from one snapshot, so they agree even while bids arrive.

`ledgers.sql` finds the append-only tables by their trigger, so a new one is covered by itself:

```sql
SELECT format(
  'SELECT %L, count(*), md5(coalesce(string_agg(t::text, E''\n'' ORDER BY t::text), '''')) FROM %s t;',
  c.relname, c.oid::regclass)
FROM pg_trigger g JOIN pg_class c ON c.oid = g.tgrelid JOIN pg_proc p ON p.oid = g.tgfoid
WHERE p.proname = 'forbid_mutation' AND NOT g.tgisinternal
GROUP BY c.relname, c.oid ORDER BY c.relname
\gexec
SELECT 'auctions', count(*), md5(coalesce(string_agg(t::text, E'\n' ORDER BY t::text), '')) FROM auctions t;
SELECT 'settlements', count(*), md5(coalesce(string_agg(t::text, E'\n' ORDER BY t::text), '')) FROM settlements t;
```

`backup.sql`:

```sql
\set ON_ERROR_STOP on
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SELECT pg_export_snapshot() AS snapshot \gset
\o :out.txt
\i ledgers.sql
\o
\setenv SNAPSHOT :snapshot
\setenv OUT :out
\! bash -c 'set -o pipefail; pg_dump --format=custom --snapshot="$SNAPSHOT" "$DATABASE_URL" | age -r "$RECIPIENT" > "$OUT.dump.age"' || echo FAILED
COMMIT;
```

```sh
export DATABASE_URL=…            # as the owner of the tables
export RECIPIENT=age1…           # public key; the private one is offline
name=alder-$(date -u +%Y%m%dT%H%MZ)
psql "$DATABASE_URL" -v out="$name" -qAtf backup.sql      # must not print FAILED
pg_dumpall --roles-only --no-role-passwords -d "$DATABASE_URL" > "$name.roles.sql"
sha256sum "$name.dump.age" "$name.txt" "$name.roles.sql" > "$name.sha256"
```

`md5` serves here to compare two copies, not to protect against a forger. Keep the fingerprint file and
the checksums where the machine that writes the backup cannot change them, and they show whether
the ledgers were altered between two backups: a ledger only grows.

## 4. Restoring

**Nothing of the application may run until step 7.** Before all else, turn away traffic at the edge and
stop every API and worker process. The first worker that starts closes overdue lots within seconds.

1. **Decide the point in time.** Later is better. Write down what lies between it and now.
2. **Make a new, empty database server.** Never restore over the damaged one: it is evidence, and may
   hold bids that are not in the backup.
3. **Roles first**, then the database, then the data. Set the passwords afresh.

   ```sh
   sha256sum -c "$name.sha256"
   psql "$NEW/postgres" -f "$name.roles.sql"            # "already exists" for the role you connect as is fine
   psql "$NEW/postgres" -c 'CREATE DATABASE alder OWNER alder'
   set -o pipefail
   age -d -i backup.key "$name.dump.age" | pg_restore --exit-on-error -d "$NEW/alder"
   ```

4. **Check the ledgers.** No output means that every append-only table is the same as in the backup.

   ```sh
   psql "$NEW/alder" -qAtf ledgers.sql | diff "$name.txt" -
   ```

5. **Check the rest.** The first query must return no rows and the second a zero.

   ```sql
   SELECT 'price or count does not follow the bids' AS problem, a.lot_number FROM auctions a
   LEFT JOIN LATERAL (SELECT count(*) AS n, max(amount_minor) AS top FROM bids WHERE auction_id = a.id) b ON true
   WHERE a.bid_count <> b.n OR a.current_bid_minor IS DISTINCT FROM b.top
   UNION ALL
   SELECT 'closed without an outcome', a.lot_number FROM auctions a
   LEFT JOIN auction_outcomes o ON o.auction_id = a.id WHERE a.status = 'closed' AND o.auction_id IS NULL
   UNION ALL
   SELECT 'sold without a settlement', a.lot_number FROM auctions a
   JOIN auction_outcomes o ON o.auction_id = a.id LEFT JOIN settlements s ON s.auction_id = a.id
   WHERE o.result = 'sold' AND s.id IS NULL;

   SELECT count(*) AS triggers_switched_off FROM pg_trigger WHERE NOT tgisinternal AND tgenabled = 'D';
   ```

   Then connect **as the login of the service** and try to change history. Each statement has to be refused
   with `permission denied`:

   ```sql
   UPDATE bids SET amount_minor = amount_minor;
   DELETE FROM audit_log;
   TRUNCATE bids;
   UPDATE auction_outcomes SET result = result;
   ```

   `alder migrate status` has to show every migration of the version you are about to start. The keys
   are right if `Q23` of `docs/security/incident-response.md` names only ids that are in
   `DATA_ENCRYPTION_KEYS`.

6. **Undo what the restore brought back.** Sessions that were ended after the backup are open again, and
   links used since then work again. End them all:

   ```sql
   UPDATE sessions SET revoked_at = now(), revoked_reason = 'restore' WHERE revoked_at IS NULL;
   UPDATE auth_tokens SET consumed_at = now() WHERE consumed_at IS NULL;
   ```

   Suspensions, removed staff roles, changed passwords and withdrawn approvals since the backup are undone
   as well. Do them again, from the logs and from memory, before opening.

7. **Decide about every overdue lot** (section 5), then start one worker and watch it, then the API, then
   open the edge.
8. **Reconcile payments.** Compare every open or recent order with the provider, because messages that came
   after the backup are gone: `POST /v1/admin/settlements/{id}/reconcile`.
9. **Compare the files.** Every name in `SELECT original_key FROM media_assets WHERE original_key IS NOT NULL AND
   status IN ('ready', 'published')` must exist in the private bucket. Files newer than the backup
   have no record any more: keep them, they may be evidence.
10. **Tell people.** Members have to sign in again and may receive a message twice, because messages
    queued at the time of the backup are sent again.

## 5. Lots whose deadline passed in the meantime

Deadlines are fixed times. A restore does not move them, and the time without service is not added.

```sql
-- What the first worker will close, before anybody can stop it.
SELECT a.lot_number, a.status, a.ends_at, a.bid_count, a.current_bid_minor,
       a.reserve_minor IS NULL OR a.current_bid_minor >= a.reserve_minor AS would_sell
FROM auctions a
WHERE a.status IN ('scheduled', 'live') AND a.ends_at <= clock_timestamp()
ORDER BY a.ends_at;
```

What the first worker did in the rehearsal, within one second of its start:

- A lot with bids was **sold to the highest bidder in the backup**, at that amount, though another person
  had bid more after the backup was taken. The result cannot be changed. The settlement, invoices and
  the emails to winner, seller and other bidders followed at once.
- A lot that should have opened and closed entirely while the service was down was closed as unsold without
  bids. Nobody had been able to bid.
- A lot still within its time stayed open, with the bids of the backup. Later bids were gone without a trace
  in the database.

So, before step 7:

1. **Find the lost bids.** Bids after the backup may be in the damaged database, in the request logs (who, which
   lot, when, but not the amount), and in emails already sent ("you have been outbid").
2. **If the last bids of a lot are complete**, let it close.
3. **If they are not, do not start a worker while that lot is overdue.** The application has no way to stop it: a
   cancellation is refused after the deadline, by the service and, without a decision by two people, by the
   database as well. What remains is to go back to a later point with the archived log, or to accept the
   result and undo the sale in the settlement: hold the payout, a dispute raised by one of the parties,
   cancellation, and a new listing. The auction lead decides, and both parties are told why.

This is why a nightly dump is not enough here. With the write-ahead log archived, the database can be brought
back to the last minute, and the question hardly arises. What is missing in the application is a staff function
that puts a lot on hold and gives it a new deadline after an outage.

## 6. What was rehearsed

On 24 December 2026, on one machine, with PostgreSQL 16.16 and `age` 1.3.2, between two separate database
clusters, the second one new and empty.

| Step | Result |
|---|---|
| Source | Schema up to migration 00012 (00010 and 00011 did not exist yet); one finished sale; a live lot with two bids that ended about two minutes after the backup; a lot that began and ended during the outage; a lot open for longer; two sessions; two queued messages |
| Backup, encrypted | 292,878 bytes, under one second |
| After the backup | A higher bid on two lots, one session ended |
| Restore without the roles | Failed as expected: `role "alder" does not exist` |
| Roles, then restore | One second, no error |
| Ledgers | All 14 fingerprints equal; 42 triggers, none switched off |
| Consistency queries | No rows |
| History as the login of the service | `UPDATE`, `DELETE` and `TRUNCATE` on the ledgers and an insert into the migration table all refused |
| Sessions | The session ended after the backup was open again; both were then ended by the statement in step 6 |
| Worker after the deadline, as the login of the service | As described in section 5. It also sent the messages queued at the time of the backup |
| Backup and fingerprints from one snapshot, with a row written in between | 320,954 bytes for a second database, restored with equal fingerprints and without that row |
| Files | For a finished sale with files on disk, all 18 originals named in the database were present |

**Not rehearsed:** a database of realistic size, so the times above say nothing about a real restore; the
write-ahead log archive and recovery to a point in time; the object store's versioning and its restore;
fetching the keys from a secrets store; a change of the address of the database under a running deployment;
reconciliation with a real payment provider.
