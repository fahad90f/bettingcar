# Deployment and rollback

The product is two images and a database:

| Process | Image | Command | Instances |
|---|---|---|---|
| Web | `deploy/web.Dockerfile` | default | 2 or more |
| API | `deploy/api.Dockerfile` | `api` | 2 or more |
| Worker | `deploy/api.Dockerfile` | `worker` | 1 or more; several may run at once |

It also needs PostgreSQL 16, an S3-compatible store with a private and a public bucket, a
CDN or web server in front of the public bucket, an SMTP relay, ClamAV, and Redis if more
than one API instance should share rate limits.

The images have been written and their build steps run by hand on this repository, but they
have not been built or started with Docker: no Docker daemon was available. Build and start
them in a staging environment first.

## Before the first deployment

1. **Database roles.** Create an owner for migrations and a restricted login for the service.
   The service role cannot change the schema or rewrite the append-only records.

   ```sql
   CREATE ROLE alder_app NOLOGIN;
   CREATE ROLE alder_owner LOGIN PASSWORD '…';
   CREATE ROLE alder_service LOGIN PASSWORD '…' IN ROLE alder_app;
   CREATE DATABASE alder OWNER alder_owner;
   ```

   Then, in that database, an administrator creates the extensions `citext`, `pgcrypto`,
   `pg_trgm` and `btree_gist`. `alder_app` must exist before the migrations run; if it was
   added later, run `SELECT alder_apply_app_grants();` as the owner.
2. **Buckets.** Two different buckets. The private one is closed to the public and encrypted
   at rest. The public one is readable through the CDN only. Turn on versioning for the
   private bucket.
3. **Keys.** Generate each with `openssl rand -base64 32` and keep them in the platform's
   secret store, never in the repository or an image:
   `DATA_ENCRYPTION_KEYS` (`id:key` pairs), `BLIND_INDEX_KEY`, `URL_SIGNING_KEY`.
   Back up `DATA_ENCRYPTION_KEYS` and `BLIND_INDEX_KEY` separately from the database: without
   them the encrypted columns cannot be read. The blind index key cannot be rotated without
   recomputing the indexes.
4. **Configuration.** `.env.example` documents every variable. `alder api` lists everything
   that is wrong at once and exits with status 3. Production requires https origins, a
   `__Host-` session cookie, S3 storage, ClamAV, a mail relay over TLS and separate workers.
   It refuses demo mode, the payment sandbox, a database marked as demo, photographs served
   over plain http, and a list of trusted proxies that covers every address.

   | Variable | Production value |
   |---|---|
   | `APP_ENV` | `production` (web and API) |
   | `PUBLIC_WEB_ORIGIN`, `API_PUBLIC_URL` | the public https addresses |
   | `TRUSTED_PROXY_CIDRS` | the addresses of the edge proxy and the web instances |
   | `SESSION_COOKIE_NAME`, `COOKIE_SECURE` | `__Host-alder_session`, `true` |
   | `STORAGE_DRIVER`, `MEDIA_PUBLIC_BASE_URL` | `s3`, the CDN address of the public bucket |
   | `S3_PRESIGN_ENDPOINT` | a browser-reachable address of the private bucket, if different |
   | `MAIL_DRIVER`, `SCANNER` | `smtp`, `clamav` |
   | `SMS_DRIVER`, `PAYMENTS_PROVIDER` | `none` until a provider is integrated |
   | `RUN_WORKERS_IN_API` | `false` |

   For the web image, `API_INTERNAL_URL` and `NEXT_PUBLIC_SITE_URL` are fixed when it is
   built. At run time it also reads `APP_ENV`, `API_INTERNAL_URL`, `MEDIA_PUBLIC_BASE_URL`
   and `MEDIA_PRIVATE_ORIGIN`.
5. **Edge.** TLS 1.2 or later, http redirected to https, a request limit of 32 MB, and
   `X-Forwarded-For` **set**, not appended, from the real client address. Do not buffer or
   time out `/api/v1/auctions/*/events` and `/api/v1/me/events`: they are long-lived streams
   with a heartbeat every 15 seconds. Do not cache anything except `/_next/static/` and the
   public media domain. The web server compresses its own answers and leaves the streams
   alone; an edge that compresses must do the same. The API itself needs no public address; the browser reaches it
   through `/api`.
6. **First member of staff.** Sign up in the browser, then grant the role once, as the
   database owner. Every later role is granted in the staff area, with an audit entry.

   ```sql
   INSERT INTO staff_roles (user_id, role) SELECT id, 'admin' FROM users WHERE email = '…';
   ```

   The account must add a passkey or an authenticator app before the staff area opens. Create
   a second admin at once: approvals need two people.

## Each release

1. Merge only with CI green: formatting, vet, type checks, unit and integration tests,
   contract and generated code up to date, end-to-end suite, vulnerability checks.
2. Take a database backup and note the running version (`alder version`).
3. Run migrations as the owner, once, before the new version starts:

   ```bash
   alder migrate status
   ```

   ```bash
   alder migrate up
   ```

   ```bash
   alder bootstrap
   ```

   `bootstrap` publishes fee schedules and legal documents that are new in
   `config/market.json`. It refuses to change one that is already published: raise its version.
4. Deploy the worker, then the API, then the web. Instances may overlap: the closing worker
   and the bid transaction are safe with any number of processes, and `/readyz` keeps an
   instance out of rotation until the database has every migration it needs.
5. Check: `/readyz` on each API instance; the start-up log has no line about an unconnected
   action; `/admin` shows no stalled auction and no failed jobs; a lot page updates by itself.

Avoid releasing in the last ten minutes of a busy closing hour. A restart loses no bid and
no deadline, but every viewer reconnects.

**Schema changes are additive.** A release may add tables, columns and indexes. Dropping or
renaming happens in a later release, once no running version uses the old name. This is what
makes the rollback below safe.

## Rollback

1. Deploy the previous images of web, API and worker, in that order. The schema stays: the
   previous version runs on it, and `/readyz` accepts a database that is ahead.
2. If a migration itself is at fault, and only then, step back as the owner after a backup:

   ```bash
   alder migrate down -force 1
   ```

   A `down` can drop data written since. Never step back over a migration while auctions are
   live; cancel or let them close first.
3. Published fee schedules and terms are not rolled back. Publish a corrected version.
4. Restoring a backup is the last resort, because it forgets accepted bids. Follow
   `docs/security/backup-and-restore.md`.

A wrong bid, price, deadline or winner is never corrected in the database. The triggers
refuse it. A live auction is cancelled by two members of staff, with a reason.

## What to watch

| Signal | Where | Act when |
|---|---|---|
| Auctions past their deadline and not closed | `/admin` | more than one minute |
| Failed or dead jobs | `/admin`, `jobs.status IN ('failed','dead')` | any dead job |
| Payment mismatches, unknown payments | `/admin/reconciliation`, case type `settlement_exception` | any |
| Suspicious bidding | `/admin/flags` | daily |
| Sign-in refusals and 429s | access log | a sharp rise |
| Database locks on `auctions` | `pg_stat_activity` | waits over one second |
