# Web application

The Next.js App Router front end. The browser talks to this application and, through its
`/api/*` rewrite, to the Go API on the same origin. Server components call the API
directly at `API_INTERNAL_URL`.

Read [CONVENTIONS.md](CONVENTIONS.md) before adding a page. The rules there are short and
the lint, type and test tooling enforces most of them.

## Run it

```bash
pnpm install
cp .env.example .env.local     # optional; the defaults suit local development
pnpm dev                       # http://localhost:3000
```

The shell works without the API: it renders signed out and says that sign-in is
unavailable. `/dev/styleguide` shows every token and component and exists only when
`APP_ENV=local`.

| Script                         | What it does                                                                              |
| ------------------------------ | ----------------------------------------------------------------------------------------- |
| `pnpm dev` / `build` / `start` | Next.js development server, production build, production server                           |
| `pnpm lint`                    | ESLint: Next.js rules, typescript-eslint, the strict jsx-a11y set, project rules          |
| `pnpm typecheck`               | Generates route types, then `tsc --noEmit`                                                |
| `pnpm format` / `format:check` | Prettier, including Tailwind class order                                                  |
| `pnpm test` / `test:watch`     | Vitest unit and component tests (jsdom, Testing Library)                                  |
| `pnpm e2e`                     | Playwright against a running app (`PLAYWRIGHT_BASE_URL`, default `http://localhost:3000`) |
| `pnpm api:types`               | Regenerates `src/lib/api/schema.d.ts` from `../api/openapi.yaml`                          |
| `pnpm brand:generate`          | Rebuilds the wordmark paths and app icons from `config/market.json`                       |
| `pnpm fonts:sync`              | Copies the font files and licences from the pinned packages into `src/fonts`              |

Environment variables are documented in [.env.example](.env.example).

## Structure

```
src/
  app/                    routes only: page, layout, loading, error, metadata files
    dev/                  local-only tools; styleguide/_sections holds its chapters
  components/
    ui/                   design-system primitives (no data fetching, no business rules)
    brand/                Wordmark, Monogram, generated brand-paths.ts
    layout/               the shell: header, footer, navigation, progress, page header, error view
    <feature>/            components for one area: catalogue, lot, bidding, selling ...
  config/market.ts        typed view of ../config/market.json (brand, market, fees)
  fonts/                  self-hosted Inter and Source Serif 4 (OFL), loaded by next/font
  lib/
    api/                  typed API clients, ApiError, generated schema.d.ts
    format/               the only place money, dates, numbers and lots are formatted
    security/headers.ts   Content Security Policy and security headers
    amount.ts             exact decimal arithmetic for money (bigint, never floats)
    clock.ts              server-synchronised clock for countdowns
    env.ts                server-side environment
    metadata.ts           pageMetadata(): title, description, canonical, Open Graph
    request-time.ts       requestTime(): one "now" per server render
    routes.ts             every internal URL, and safeNextPath()
    session.ts            getSession(), requireUser(), requireStaff()
  proxy.ts                per-request CSP nonce, security headers, private areas, /dev gate
  styles/                 tokens.css (the design tokens), base, utilities, prose, print
  test/                   Vitest setup
e2e/                      Playwright specs and fixtures (axe, overflow, hydration)
scripts/                  brand and font generators
```

## Design system

Everything visual comes from `src/styles/tokens.css`. Tailwind's default palette, type
scale, radii and shadows are removed, so only these exist:

- **Colour**: `page`, `surface`, `sunken`, `ink`, `graphite`, `subtle`, `mineral`
  (decoration only), `control` (boundaries of anything operable), `green` and its states,
  `amber` (attention) and `red` (errors) each with `-border` and `-tint`, and `inverse`
  with `on-inverse` for dark surfaces. `src/styles/palette.ts` lists every text/background
  pair; a unit test measures them against WCAG 2.2 AA and the styleguide prints the ratios.
- **Type**: `font-serif` (Source Serif 4) for titles, `font-sans` (Inter) for everything
  else. Sizes: `text-display`, `text-title-1`, `text-title-2`, `text-title-3`, `text-lead`,
  `text-body`, `text-small`, `text-micro`. Use `tabular` for money, times and counts and
  `eyebrow` for small uppercase labels.
- **Space**: multiples of 4px, plus `margin` (page margin), `gutter` (gap between columns)
  and `section` (between page sections), usable with any spacing utility: `px-margin`,
  `gap-gutter`, `py-section`.
- **Shape and depth**: `rounded-sm` 4px, `rounded-md` 6px, `rounded-lg` 8px; 1px rules;
  one shadow, `shadow-overlay`, for floating layers only.
- **Motion**: `duration-fast` 120ms, `duration-base` 160ms, `duration-slow` 200ms; plain
  `transition-*` utilities default to 160ms ease-out. Reduced motion is honoured globally.
- **Layers**: `z-sticky`, `z-header`, `z-overlay`, `z-dialog`, `z-popover`, `z-toast`,
  `z-tooltip`.
- **Focus**: one global ring (2px, 2px offset) on every focusable element. Do not remove
  it. Put `data-surface="inverse"` on dark containers to switch to the light ring.

### Primitives (`src/components/ui`)

Import each from its own file: `import { Button } from '@/components/ui/button'`.

| Area       | Components                                                                                                                                                                                                                   |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Layout     | `container` Container · `grid` Grid, Col · `stack` Stack · `rule` Rule · `panel` Panel                                                                                                                                       |
| Text       | `typography` Heading, Text, Eyebrow · `prose` Prose · `visually-hidden` VisuallyHidden                                                                                                                                       |
| Actions    | `button` Button · `link` LinkButton, TextLink · `icon-button` IconButton · `icon` Icon                                                                                                                                       |
| Forms      | `form` Form · `field` Field, Fieldset · `input` Input, Textarea · `select` Select, SelectItem, SelectGroup · `choice` Checkbox, RadioGroup, Radio, Switch · `money-input` MoneyInput · `form-error-summary` FormErrorSummary |
| Overlays   | `dialog` Dialog, AlertDialog and their parts · `sheet` Sheet · `popover` Popover · `dropdown-menu` DropdownMenu · `tooltip` Tooltip · `toast` toast(), ToastRegion · `announcer` announce()                                  |
| Status     | `status-label` StatusLabel · `badge` Badge · `notice` Notice · `empty-state` EmptyState · `skeleton` Skeleton, SkeletonText, LoadingRegion · `spinner` Spinner                                                               |
| Navigation | `breadcrumbs` Breadcrumbs · `pagination` Pagination · `tabs` Tabs, TabNav · `accordion` Accordion · `stepper` Stepper · `skip-link` SkipLink                                                                                 |
| Data       | `description-list` DescriptionList, DescriptionItem · `data-table` DataTable · `checklist` Checklist, ChecklistItem · `money` Money · `date-time` DateTime · `countdown` Countdown · `vehicle-image` VehicleImage            |

Shell pieces live in `src/components/layout`: `page-header` (PageHeader, Section),
`page-loading` (PageLoading), `error-view` (ErrorView), `navigation-progress`
(NavigationProgress, already mounted in the root layout). Brand: `brand/wordmark` and
`brand/monogram`. Beside text in a baseline-aligned row, give the wordmark
`alignBaseline` so that its lettering, not the tip of the leaf's stem, sits on the line.

### Vehicle page (`src/components/lot`)

The parts of the lot page that show the car, each driven by the contract's `LotDetail`.
`/dev/lot` composes them from fixture data (`src/test/fixtures`) in every state that
matters: no photographs, a finding without evidence, missing facts, no independent
inspection, long text.

| Part     | Components                                                                                                                                                                                                            |
| -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Layout   | `lot-page-layout` LotPageLayout (eight columns of content, four for the pinned bidding panel, a bottom bar on small screens) · `lot-section-nav` LotSectionNav · `lot-section` LotSection                             |
| Evidence | `lot-gallery` LotGallery (with `gallery-thumbnails`, `gallery-zoom`) · `condition-index` ConditionIndex · `inspection-summary` InspectionSummary                                                                      |
| Facts    | `specification-table` SpecificationTable · `ownership-history` OwnershipHistory · `service-records` ServiceRecords · `disclosures` Disclosures · `seller-statement` SellerStatement                                   |
| Trust    | `source-label` SourceLabel: the one label that says whether the seller, an independent inspector, a document or staff stands behind a fact · `verification-labels` VerificationLabels                                 |
| Requests | `collection-and-viewing` CollectionAndViewing · `questions` Questions. Each takes its submit handler as a prop (`submissions.ts`) and the viewer's state from `lotViewer(session)`; neither calls the API on its own. |

Anything a page pins below the site's own pinned bar reads its height from
`--sticky-chrome`, which `LotSectionNav` measures from `[data-sticky-chrome]` in the root
layout.

## How to

### Add a page

1. Create `src/app/<route>/page.tsx` as a server component.
2. Export metadata: `export const metadata = pageMetadata({ title, description, path })`.
3. Start the markup with `<PageHeader>` and put each band of content in a `<Section>`
   or a `<Container>`; lay out with `<Grid>` and `<Col>`.
4. Private page: call `await requireUser()` first (staff pages: `requireStaff()`, or
   `requireStaff(['finance'])` to ask for particular roles) and pass `noindex: true` to
   `pageMetadata`. The proxy already marks `/account`, `/selling`, `/admin`,
   `/watchlist` and `/dev` as uncacheable and unindexed.
5. Call `notFound()`, `redirect()` and the session helpers at the top of the page, then
   wrap anything slow and secondary in `<Suspense>` with a `<LoadingRegion>` of
   `<Skeleton>`s as its fallback. Do not add a `loading.tsx` to a public route: it would
   turn every 404 and redirect beneath it into a 200 (CONVENTIONS.md, "Status codes and
   loading").
6. Add the path to `src/lib/routes.ts` and link to it through that file.
7. Add a Playwright spec that visits it and calls `expectAccessible()` and
   `expectNoHorizontalOverflow(320)`.

### Add a component

- A reusable, presentation-only piece belongs in `src/components/ui`, built from tokens
  only, with a JSDoc comment on the component and on every non-obvious prop. Add it to
  the styleguide in the same change: if it is not there, it is not part of the system.
- A piece that knows about lots, bids or sellers belongs in `src/components/<feature>`
  and composes primitives.
- Add `'use client'` only when the component needs state, effects, browser APIs or a
  Radix primitive, and keep that file small.

### Call the API

On the server (pages, layouts, server functions):

```tsx
import { serverApi, unwrapOrNotFound } from '@/lib/api/server';

const api = await serverApi(); // forwards the session cookie; never cached
const lot = await unwrapOrNotFound(
  api.GET('/v1/lots/{lot_number}', { params: { path: { lot_number: 24 } } }),
);
```

Use `cachedServerApi(seconds)` only for public reference data that is the same for every
visitor (market metadata, legal documents, fee schedules).

In the browser (client components):

```tsx
import { api, isApiError, unwrap } from '@/lib/api/client';

try {
  const quote = await unwrap(api.POST('/v1/auctions/{auction_id}/bid-quotes', { params, body }));
} catch (error) {
  if (isApiError(error, 'bid_too_low')) setError(error.detail);
  else throw error;
}
```

The browser client adds the CSRF token and retries once if the token was stale. Both
clients reject with `ApiError` (`status`, `code`, `detail`, `fieldErrors`,
`fieldErrorMap()`); call `resetCsrfToken()` after signing in or out.

After the contract changes, bundle it in the repository root (`go run ./tools/apibundle`,
which writes `api/openapi.yaml`) and then run `pnpm api:types` here.

## Rendering, status codes and loading

Every page is rendered on demand (the nonce below makes that unavoidable) and is sent
complete: there is no `loading.tsx` at the root. That keeps HTTP honest, a missing lot
answers 404 and a signed-out visitor to a private page gets a 307, and it means a page
arrives as finished HTML, with nothing to reveal by script. The price is that a slow
page delays its first byte, so slow, secondary content is streamed deliberately with
`<Suspense>` inside the page. While a link's destination is being prepared the shell
shows a fine progress line (`NavigationProgress`), after 200ms and without looping.

`/dev` exists only when `APP_ENV=local`. `src/proxy.ts` answers "not found" for it
everywhere else before any page runs.

## Security headers

`src/proxy.ts` issues a nonce per request and sends the policy built in
`src/lib/security/headers.ts`: scripts run only with the nonce (`'strict-dynamic'`), no
inline `<style>` without it, images from this origin, `data:`, `blob:` and
`MEDIA_PUBLIC_BASE_URL`, connections to this origin only, no framing. Because the nonce
changes per request, every page is rendered dynamically.

`style-src-attr 'unsafe-inline'` is the one relaxation. `next/image`, Radix positioning
and the image placeholder colour render `style=""` attributes on the server, and a nonce
cannot cover an attribute. An injected attribute cannot contain selectors, and whatever
it loads is still limited by `img-src` and `font-src`. Development additionally allows
`'unsafe-eval'` (React rebuilds server stack traces with it), un-nonced style elements
(hot reloading) and the hot-reload WebSocket.

Libraries that create `<style>` elements in the browser need the nonce:
`src/lib/nonce.ts` hands it to the scroll lock behind Radix dialogs and to the Radix
select. A new dependency that injects styles must be wired up the same way, or its styles
are blocked in production (and only there: test with `pnpm build && pnpm start`).

## Versions

Every dependency is pinned to an exact version. Three pins are deliberate:

- **TypeScript 6.0.3**, not 7. typescript-eslint (and so `eslint-config-next`) needs the
  TypeScript 6 compiler API, and openapi-typescript needs the JavaScript API that
  TypeScript 7 no longer ships. Next.js 16.5 type-checks with the project's `tsc`, so the
  whole toolchain shares this one version.
- **`@types/node` 22**, matching the Node.js 22 runtime rather than the newest major.
- **`@playwright/test` 1.63.0**, whose Chromium build is the one installed on the
  development machines. Do not run `playwright install`.

`pnpm-workspace.yaml` records two peer ranges that lag behind what works, each verified:
`eslint-plugin-import`, `eslint-plugin-jsx-a11y` and `eslint-plugin-react` do not yet list
ESLint 10 (the Next.js documentation states that `eslint-config-next` 16.4 and later
supports it, and the rules were exercised under it), and openapi-typescript lists
TypeScript 5 only (its output for this contract is byte-identical under 5.9.3 and 6.0.3).
Remove an entry when the package widens its range.

## Fonts and brand artwork

Inter and Source Serif 4 are self-hosted from `src/fonts` under the SIL Open Font
License; the licence texts sit beside the files. Nothing is requested from a font CDN at
build time or at run time. The basic-latin files are preloaded; the extended-latin files
share the same family names and are fetched only when a page needs one of their
characters.

The wordmark is vector outlines generated from the brand name with the same font files,
so it never depends on a font having loaded. After changing `brand.short_name` or
`brand.descriptor` in `config/market.json`, run `pnpm brand:generate`
(`--preview <dir>` also writes PNG proofs). The leaf symbol is drawn in that script and is
specific to the current working name.
