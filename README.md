# Alder Motor Auctions

A car auction marketplace for Pakistan: owners submit vehicles, staff review them, approved
buyers bid in real time, and buyer and seller complete a documented handover. "Alder" is a
working name; it lives in `config/market.json` with the market, currency, fees and legal text.

- **Web:** Next.js App Router, React, TypeScript, Tailwind (`web/`)
- **API and workers:** one Go binary, PostgreSQL 16 (`cmd/alder`, `internal/`)
- **Contract:** OpenAPI in `api/src`, bundled to `api/openapi.yaml`

Payments run against a local sandbox. No real money can move: the application refuses to
start with live payments until a provider has been chosen, integrated and reviewed.

## Run it

You need Go 1.27, Node 22 with pnpm 10, and PostgreSQL 16. Docker is optional; it provides
PostgreSQL and, if you want to try the production drivers, MinIO, Mailpit, Redis and ClamAV.

1. Install dependencies and create `.env` with fresh keys:

   ```bash
   make setup
   ```

2. Start PostgreSQL. With Docker:

   ```bash
   make up
   ```

   Or use your own server: create a role `alder` with password `alder_local_only` that owns a
   database `alder_dev`, or change `DATABASE_URL` in `.env`. The tests also need the role to
   create databases (`CREATEDB`) and a server with `max_connections` of at least 200.

3. Create the schema and publish the fee schedule and legal drafts:

   ```bash
   make migrate bootstrap
   ```

4. Load the demo data (local demo mode only):

   ```bash
   make seed
   ```

5. Start the API with its workers, on port 8080:

   ```bash
   make dev-api
   ```

6. In a second terminal, start the web application on port 3000:

   ```bash
   make dev-web
   ```

Open <http://localhost:3000>. The page <http://localhost:3000/dev> lists the local tools: the
demo accounts (one click to sign in as a buyer, seller or member of staff), the mailbox that
holds every email and text message, and the styleguide. None of them exists outside the local
environment.

### Try the main path

1. Open `/dev/accounts` and sign in as **Ayesha Khan**. Open Lot 024 and choose **Use
   minimum**, then **Review bid**: PKR 8,475,000, a fee of PKR 84,750, a total of
   PKR 8,559,750. Confirm.
2. In a private window, sign in as **Bilal Ahmed**, open the same lot and bid higher. The
   first window says "You've been outbid" by itself.
3. As **Ayesha**, open Account, Wins: Lot 023 is waiting for payment. Pay it in the sandbox
   and choose what the pretend provider reports.
4. As **Rabia (Review)**, open the staff area: a submitted car is waiting for review.

To start over with fresh demo data:

```bash
make demo-reset
```

## Check it

| What | Command |
|---|---|
| Everything CI runs except the browser suite | `make check` |
| Go tests, against real PostgreSQL | `make test-go` |
| Web unit and component tests | `make test-web` |
| Browser suite: starts the stack, seeds it, runs Playwright and accessibility checks | `make e2e` |

`make` alone lists every target. Recorded results are in [docs/test-results.md](docs/test-results.md).

## Where things are

| Path | What |
|---|---|
| `cmd/alder` | the binary: `api`, `worker`, `migrate`, `bootstrap`, `seed`, `version` |
| `internal/bidding` | the auction engine: quotes, bids, closing, live updates |
| `internal/{identity,media,vehicles,auctions,settlement,notifications,admin}` | the other domains |
| `internal/lotview` | the only code that builds public lot data |
| `internal/fees` | every fee and tax calculation, for reviews and statements alike |
| `internal/platform` | configuration, sessions, storage, mail, jobs, audit, two-person approvals |
| `db/migrations` | the schema, including the triggers that protect the auction rules |
| `config` | market, fees, verification labels, legal drafts |
| `seed/demo` | the demo inventory and its illustrations |

## Documents

- [Architecture and conventions](docs/ARCHITECTURE.md)
- [API contract](api/README.md)
- [Deployment and rollback](docs/deployment.md)
- [Decisions still needed before production](docs/production-decisions.md)
- [Security checklist, OWASP ASVS 5.0 Level 2](docs/security/asvs-5.0-level-2.md)
- [Incident response](docs/security/incident-response.md) and
  [backup and restore](docs/security/backup-and-restore.md)
- [Data retention proposal](docs/policies/data-retention.md)
- [Web conventions](web/CONVENTIONS.md)

The legal texts in `config/legal` are drafts for a lawyer to review. All demo vehicles are
invented and their pictures are illustrations, labelled as such.
