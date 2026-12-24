# Decisions needed before production

What the product cannot decide for itself. Until each is settled the software either refuses
to do the thing or marks it as a draft or a sample.

## Must be settled first

| # | Decision | Today | Who |
|---|---|---|---|
| 1 | **Operating entity, name and domain.** Licence or registration needed to run an online vehicle auction in Pakistan. | "Alder" is a working name with no company behind it | Owner, counsel |
| 2 | **Legal texts.** 44 questions for counsel are marked in `config/legal`; limitation of liability is left open. Governing law, whether an Urdu version is required, whether a bid can be irrevocable. | Drafts, labelled as such on every page | Counsel |
| 3 | **Payment provider.** Country support, methods and limits for sums of this size, fees, chargebacks, how money is held between payment and release and what authorisation that needs. | Sandbox only; live payments are refused at start-up | Owner, finance, counsel |
| 4 | **Escrow.** Nothing in the product claims escrow. Do not add the word without an approved escrow service. | Not offered | Counsel |
| 5 | **Fees and taxes.** Buyer fee, commission, fixed fees, sales tax on services, withholding. | Sample schedule `PK-SAMPLE` | Finance |
| 6 | **Text messages.** Bidding needs a verified mobile number, and no provider is integrated. | Captured locally; `SMS_DRIVER=none` in production means nobody can be approved to bid | Owner |
| 7 | **Identity checks.** Which documents are accepted, for people and companies; any anti-money-laundering duty. | Staff compare a document with the details given | Compliance, counsel |
| 8 | **Retention periods.** The proposal is in `docs/policies/data-retention.md`, with the places where the schema cannot yet erase what it proposes to erase. | Only short-lived uploads and notifications are deleted automatically | Counsel, compliance |

## Should be settled before launch

| # | Decision | Today |
|---|---|---|
| 9 | **Deposits.** The schema has room for them; there is no way to hold or release one. | Disabled; the configuration refuses to enable them |
| 10 | **Partial refunds.** Does a partial refund to the buyer reduce the seller's proceeds, and who decides by how much? | A release records the full net proceeds |
| 11 | **Consequences of not paying.** A charge, a suspension, how often a deadline may be extended. | A review case; nobody is charged, least of all the runner-up |
| 12 | **Number plates and personal details in photographs.** | Covered by hand by the seller or a reviewer; there is no automatic detection |
| 13 | **Breached passwords.** An online check against known breaches would catch more than the built-in list. | List of common passwords, including padded ones |
| 14 | **Rate limits and stream limits.** The numbers are engineering defaults. | See `internal/platform/ratelimit/policies.go` |
| 15 | **Photographs.** Real listings need real photographs. The demo uses drawings. | Labelled illustrations |
| 16 | **Support hours and response times** for disputes and overdue payments. | Not stated anywhere |
| 17 | **Closing an account.** Terms 18.5 promise it; there is no self-service for it yet. | By support request |
| 18 | **Monitoring and on-call.** Where logs and metrics go and who is woken. | JSON logs, health endpoints and the signals on `/admin` |
| 19 | **Lots that end during an outage.** Deadlines are fixed. A lot whose deadline passes while the service is down closes with the bids it had as soon as a worker runs, and staff cannot hold it or give it a new deadline. Decide what is fair, put it in the auction rules, then build it with two-person approval. | Closes on the recorded bids; `docs/security/backup-and-restore.md`, section 5 |
| 20 | **High bids.** From which amount a bidder proves again who they are, how recent that has to be, and whether a second factor or a deposit is required as well. | Password or passkey from PKR 10,000,000, at most an hour old: `bidding.high_bid` in `config/market.json` |

## Needs an independent review

- A penetration test of the deployed system, including the edge configuration.
- The auction engine and settlement by somebody who did not build them.
- The legal drafts, the privacy notice and the retention schedule by counsel in Pakistan.
- Accessibility with people who use assistive technology. The automated checks and keyboard
  tests here find only part of what matters.
- Load at the scale you expect: the tests prove correctness under contention on one machine,
  not capacity.
