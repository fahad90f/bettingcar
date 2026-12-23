# Legal documents

The four policy documents of the marketplace live here as Markdown. They are embedded in the
Go binary together with `config/market.json` (`config.Files`), loaded into the database by
`alder bootstrap`, and shown on the site under `/legal`.

**All four are drafts. None has been reviewed by counsel, and none may be relied on.** Each
begins with a banner line saying so, and each is flagged `needs_legal_review` in
`config/market.json`.

## Review status

| Document | Kind | File | Version | Status | Main points open for counsel |
|---|---|---|---|---|---|
| Buyer Terms | `buyer_terms` | `buyer-terms.md` | 0.1-draft | Draft. Not reviewed by counsel. | Operating entity and licensing; who the contract of sale is between and when it forms; how buyer funds are held; tax on the buyer fee; remedies on default; deposits; transfer and excise rules; effect of "as described"; governing law; the liability clauses. |
| Seller Terms | `seller_terms` | `seller-terms.md` | 0.1-draft | Draft. Not reviewed by counsel. | Authority to sell, financed vehicles and open transfer letters; keeping copies of identity documents; tax on commission and proceeds; how proceeds are held and paid; handover documents by province; liability for misdescription and for cancelling; the liability clauses. |
| Auction Rules | `auction_rules` | `auction-rules.md` | 0.1-draft | Draft. Not reviewed by counsel. | Whether the rules may replace the default law on sales by auction; the system record and clock as evidence; liability for cancellations and outages. |
| Privacy Notice | `privacy_notice` | `privacy-notice.md` | 0.1-draft | Draft. Not reviewed by counsel. | Which data protection rules apply; lawful basis and consent, especially for identity numbers and documents; storage outside Pakistan; retention periods; individual rights and deadlines; breach notification. |

Each point is raised in the text as a paragraph that starts with `[For counsel:`. To list
them all:

```sh
grep -n '^\[For counsel:' config/legal/*.md
```

The documents describe what the product does, as defined by `docs/ARCHITECTURE.md`, the
migrations and `config/market.json`. Three parts of them are placeholders rather than
drafted terms, and say so in the text: the limits on our responsibility (Buyer Terms 19,
Seller Terms 20), the identity of the operating company, and the payment provider. The
Privacy Notice promises no retention periods; it points to the proposed schedule in
`docs/policies/data-retention.md`.

## How versioning works

1. **Declaration.** `config/market.json` lists every document under `legal_documents` with
   its `kind`, `version`, `title`, `file` and `needs_legal_review`.
2. **Bootstrap.** `alder bootstrap` reads that list. For a kind and version the database does
   not have yet, it inserts the text as a new row in `terms_versions`, publishes it, and
   marks the previously published version of that kind as superseded.
3. **Immutability.** The database enforces the following for every role:
   - a kind and version can exist only once;
   - at most one version of a kind is published at a time;
   - a published or superseded row cannot be edited (title, text, hash and review flag are
     fixed) and cannot be deleted. The only change allowed is published to superseded;
   - the text is stored with its SHA-256 hash.
4. **Acceptance.** Every acceptance is a row in `terms_acceptances` with the account, the
   version and the time, and the IP address and browser when the request supplies them. Rows
   cannot be edited or deleted, and an account accepts a given version once.

### Where each document is used

| Kind | How it binds |
|---|---|
| `buyer_terms` | Frozen on each auction at publication (`auctions.terms_version_id`). The database refuses to publish an auction against any other kind, and refuses a bid from an account that has not accepted that exact version. A bidder accepts it when first asking to review a bid. |
| `seller_terms` | The version a seller accepts on submitting a listing is recorded on the listing (`listings.seller_terms_version_id`, `seller_terms_accepted_at`). |
| `auction_rules` | Published for reference. No auction or listing records a version of it, so the Buyer Terms restate the binding mechanics and say that they prevail if the two differ. |
| `privacy_notice` | Published for reference. |

A revision therefore never changes an auction that is already published: it keeps the Buyer
Terms version it was published with, and bidding continues under that version even after it
is superseded.

## Publishing a revision

1. Edit the Markdown file and change its `Version` line.
2. In `config/market.json`, set the same `version` for that kind. Use a version that has
   never been published for that kind. A version is at most 32 characters: letters, digits,
   dots, hyphens and underscores, starting with a letter or digit.
3. Check the text (see the list below) and run `go build ./config/...`.
4. Deploy, then run `alder bootstrap`. The new version is published and the previous one is
   superseded. Earlier versions stay readable at `/legal/<kind>/<version>`.

Before publishing, check that:

- the banner, the title and the version line match `config/market.json`;
- sections and clauses are numbered in order and every cross-reference points at a clause
  that exists;
- every figure in "Figures quoted in the documents" still matches its source;
- the worked examples in the Auction Rules still follow from the bidding settings and the
  migrations, and the fee examples from the fee schedule;
- the file renders as headings, paragraphs, flat lists and bold, and nothing else.

Nothing in the repository automates these checks yet.

Never edit the text of a version that has already been published in any database. The stored
row cannot be rewritten, so the repository and the database would disagree about what
people accepted. Change the version instead. While the documents are still drafts, a local
database that was bootstrapped with an earlier text of `0.1-draft` has to be recreated to
pick up the current text.

### When counsel approves a document

- Remove the banner line and every `[For counsel: ...]` paragraph.
- Replace the placeholder sections with the approved wording.
- Give it a release version such as `1.0` and set `needs_legal_review` to `false`.

## Figures quoted in the documents

A published version is immutable, but configuration is not. When one of these values
changes, the documents that quote it need a new version.

| Figure | Source | Quoted in |
|---|---|---|
| Extension window and extension length, 120 seconds each | `bidding.extension_window_seconds`, `bidding.extension_seconds` | Buyer Terms 9; Auction Rules 7 |
| Bid review valid for 120 seconds | `bidding.quote_ttl_seconds` | Buyer Terms 8.2; Auction Rules 5.2 |
| Bids in whole rupees | `bidding.bid_unit_minor` | Buyer Terms 6.3; Auction Rules 3.2 and 4.2 |
| Sample buyer fee 1%, no minimum or maximum, no tax | `fee_schedules[0].buyer_fee`, `buyer_taxes` | Buyer Terms 8.5 |
| Sample seller commission 2%, minimum PKR 20,000, maximum PKR 250,000; documentation and handover fee PKR 3,000; no tax | `fee_schedules[0].seller_commission`, `seller_fixed_fees`, `seller_taxes` | Seller Terms 11.2 and 11.3 |
| Rounding to the nearest rupee | `fee_schedules[0].rounding` | Buyer Terms 8.5; Seller Terms 11.2 |
| Payment window, 72 hours | `fee_schedules[0].payment_window_hours` | Buyer Terms 12.2 |
| Deposits switched off | `fee_schedules[0].deposit` | Buyer Terms 14.1 |
| Costs outside the total | `fee_schedules[0].excluded_costs` | Buyer Terms 8.6 |
| Collection within 7 days, transfer within 30 days | `settlement.pickup_window_days`, `settlement.transfer_window_days` | Buyer Terms 15.2 |
| Handover steps and who is responsible | `settlement.handover_steps` | Buyer Terms 15.1; Seller Terms 15.1 |
| Verification label definitions | `verification_labels` | Buyer Terms 16.4 |
| Required photographs | `photo_slots` | Seller Terms 6.1 |
| Pakistan Standard Time (PKT), UTC+5 | `market.time_zone`, `time_zone_label`, `utc_offset_label` | Auction Rules 11 |
| Brand name and contact addresses | `brand` | All four documents |
| Session cookie name | `api/src/_root.yaml` (`sessionCookie`) | Privacy Notice 9.1 |

The fee rates are labelled in the text as sample rates, because the only fee schedule today
is the sample one (`is_sample: true`).

## Writing conventions

The documents use a deliberately small Markdown subset, so that any renderer shows them the
same way. Keep to it:

- Line 1 is exactly the banner:
  `> **Draft for legal review.** This text has not been approved by counsel and must not be relied on.`
- Then a level-one title equal to the `title` in `config/market.json`, then a line
  `Version <version>` equal to its `version`.
- Sections are level-two headings numbered from 1. Clauses start with their number in bold
  (`**4.2**`) and are numbered in order within the section.
- One block per line: do not wrap a paragraph or a list item across lines.
- Use only headings, paragraphs, flat bullet lists (`- `) and bold. No tables, links, images,
  code, HTML, nested lists or numbered lists. Keep to plain ASCII characters.
- A note for counsel is a paragraph of its own that starts with `[For counsel:` and ends
  with `]`.

On content:

- Describe what the product does. Do not promise anything it does not do.
- Do not cite a statute and do not claim compliance with any law. Where local law matters,
  add a note for counsel listing what must be confirmed.
- Never claim escrow, insurance, a warranty, guaranteed delivery, or verified ownership
  beyond the published verification labels.
- Plain English, short sentences, "you" and "we".
