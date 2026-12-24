# Conventions for page authors

These rules keep eight people's pages looking and behaving like one product. Most are
enforced by `pnpm lint`, `pnpm typecheck`, `pnpm test` or the Playwright fixtures; the
rest are checked in review. `docs/ARCHITECTURE.md` remains the reference for the system
as a whole.

## 1. Files and names

- `src/app` holds routes and nothing else: `page.tsx`, `layout.tsx`, `loading.tsx`,
  `error.tsx`, metadata files. Helpers used by one route only go in a folder that starts
  with an underscore (`_sections`, `_components`), which the router ignores.
- `src/components/<feature>` holds components for one area (`catalogue`, `lot`, `bidding`,
  `account`, `selling`, `admin`). `src/components/ui` holds primitives that know nothing
  about the domain. `src/components/layout` is the shell.
- File names are kebab-case; components are PascalCase named exports (pages and other
  framework files use the default export Next.js requires). One component per file,
  plus its small private helpers.
- Logic worth testing on its own sits beside the component as `<name>.logic.ts`; tests
  are `<name>.test.ts(x)` next to what they test.
- Import with the `@/` alias. Import primitives from their own file, not from an index.
- Every internal URL comes from `src/lib/routes.ts`. Add new routes there.

## 2. Server first

- Pages, layouts and most components are server components. They fetch data, check the
  session and render HTML.
- Add `'use client'` only where the browser is needed: state, effects, event handlers,
  Radix primitives, browser APIs. Keep that file small and pass it data as props; do not
  turn a page into a client component to make one button work.
- Server components cannot pass functions to client components. Pass data and elements:
  `<Button iconStart={<Icon icon={Gavel} />}>`, never a callback from a page.
- Do not call `Date.now()` or `new Date()` while rendering. On the server use
  `requestTime()` (one instant per request); in the browser use `serverNow()` from
  `lib/clock`, which follows the server's clock.

## 3. Status codes and loading

- A page's HTTP status is decided before its first byte is sent. `notFound()`,
  `redirect()`, `requireUser()`, `requireStaff()` and `unwrapOrNotFound()` answer 404 or
  307 only while nothing has been sent, so call them at the top of the page, before any
  `<Suspense>` boundary.
- There is no `loading.tsx` at the root (a test guards that), and a public route must
  not add one. A `loading.tsx` sends its placeholder first, with status 200. Whatever
  the page decides afterwards travels inside that response: a missing lot becomes a
  "soft 404" and a redirect becomes a refresh in the browser.
- Stream what is slow and secondary from inside the page, after those calls:

  ```tsx
  const lot = await unwrapOrNotFound(api.GET('/v1/lots/{lot_number}', { params }));
  return (
    <>
      <LotSummary lot={lot} />
      <Suspense
        fallback={
          <LoadingRegion label="Loading bid history">
            <SkeletonText lines={5} />
          </LoadingRegion>
        }
      >
        <BidHistory lot={lot} />
      </Suspense>
    </>
  );
  ```

- Inside a signed-in area a `loading.tsx` (use `<PageLoading>`) is acceptable when the
  area's layout also calls `requireUser()`, so that a signed-out visitor still gets a
  real redirect. Every page keeps its own call: see "Metadata, privacy and headers".
- Following a link shows a fine line of progress along the top edge if the next page
  takes more than a moment; nothing needs to be done for it. For a navigation started
  in code (applying filters, moving on after a form), wrap `router.push()` in
  `useTransition` and show the pending state where the change will appear.

## 4. Data

- Server: `const api = await serverApi()` from `@/lib/api/server`. It forwards the
  visitor's cookie and never caches. Use `unwrap()` to get the body or an `ApiError`,
  `unwrapOrNotFound()` on detail pages.
- `cachedServerApi(seconds)` is for public reference data only. Never use it for anything
  priced, personal or live.
- Browser: `api` from `@/lib/api/client`. It adds the CSRF token. Never call `fetch('/api/...')`
  by hand for a state-changing request.
- Types come from the contract: `Schema<'LotCard'>` from `@/lib/api/types`. Do not
  redeclare API shapes by hand, and do not rename fields: API data keeps its snake_case
  names all the way to the component that renders it.
- Handle failure deliberately. `ApiError.code` is the stable code from the contract;
  `detail` is safe to show. A rejected promise in a server component reaches the nearest
  `error.tsx`, which is right for "the service is down" and wrong for "your bid was too
  low": catch the codes a user can act on.
- The browser never decides an outcome. At countdown zero show "Confirming result" and
  wait for the server; never infer a winner, a price or a status locally.

## 5. Money, time and other facts

- Money is a decimal **string** plus a currency (`{ amount: '8475000.00', currency }`)
  from the API to the screen. Never `Number()`, `parseFloat()` or arithmetic on amounts.
  To compare or add, use `compareAmounts`, `sumMoney`, `toMinorUnits` from
  `@/lib/amount` (bigint). Fee arithmetic belongs to the API.
- Render money with `<Money value={...} />`; take it as input with `<MoneyInput>`.
- Render times with `<DateTime value={...} />` and deadlines with
  `<Countdown endsAt={...} now={requestTime()} />`. Times are always in the market time
  zone, with its label.
- All formatting goes through `@/lib/format`: `formatMoney`, `formatDateTime`,
  `formatDate`, `formatTime`, `formatDistance`, `formatLot`, `vehicleTitle`,
  `formatDuration`, `formatRelative`, `formatCount`, `formatNumber`, `formatFixed`,
  `formatBasisPoints`. `Intl`, `toLocaleString` and `toFixed` fail lint everywhere else;
  if a format is missing, add it there with a test.
- A missing fact is shown as `Unknown` (`UNKNOWN`, or leave a `<DescriptionItem>` empty).
  Never blank, never a dash, never a guess.
- Brand, currency, locale, time zone, cities and fee rules come from `@/config/market`.
  A literal "Alder", "PKR", "PKT" or "Asia/Karachi" in source fails lint.

## 6. Design

- Use the tokens. No hex colours (a `[#...]` class fails lint), no arbitrary pixel values
  for spacing or type, no shadows other than `shadow-overlay`, no gradients, no new font
  sizes. If a design needs something the tokens lack, raise it and extend `tokens.css`
  and the styleguide; do not work around it with `[...]` classes.
- Lay pages out with `<PageHeader>`, `<Section>`, `<Container>`, `<Grid>` and `<Col>`.
  Never set horizontal page padding or a maximum page width by hand.
- Titles are serif (`<Heading>`), everything else is Inter. One `display` title per page
  at most. Body text is never smaller than `text-body` (16px); `text-small` is for labels
  and supporting detail, `text-micro` for eyebrows and badges only.
- A status is a word. Use `<StatusLabel>` or `<Badge>`; colour alone never carries
  meaning. Amber is for attention and red for errors, nowhere else.
- `mineral` rules are decoration. The edge of anything a person operates or must find
  uses `control`.
- Icons are lucide icons through `<Icon>`, in its four sizes. Do not render a lucide
  component directly or change the stroke width.
- Photographs go through `<VehicleImage>` only. It reserves space, shows the placeholder
  colour, labels demo imagery and handles missing files. Pass a truthful `sizes`.
- Motion is `duration-fast`, `-base` or `-slow` with the default easing, and only for
  focus, hover, filters, galleries and overlays. Nothing loops, flashes, bounces or
  counts up.
- Do not add: sales slogans, testimonials, urgency devices ("3 people are looking"),
  invented activity, hero banners without content, emoji.

## 7. Forms

- Use `<Form onSubmit>` rather than a bare `<form>`. It submits with POST, so values
  never reach the URL if the browser submits before the page is interactive.
- Wrap each control in `<Field label hint error>`; groups of radios or checkboxes in
  `<Fieldset legend>`. Labels are always visible; placeholders are examples, not labels.
- Validate with zod on submit. Put messages on the fields and in a `<FormErrorSummary>`
  at the top, which takes focus. Messages say what to do ("Enter the mileage shown on
  the odometer"), not what went wrong ("Invalid input").
- Map API field errors with `error.fieldErrorMap()`.
- The submit button shows `loading` while the request is in flight; do not disable it
  beforehand to signal an incomplete form.
- Confirm destructive or irreversible actions (placing a bid, withdrawing a listing) in a
  `<Dialog>` or `<AlertDialog>` that restates the consequence and the amount.

## 8. Accessibility checklist

Every page, before review:

- One `h1`; heading levels in order (`<Heading level>` sets the level, `size` the look).
- Every control has a visible label or, for icon buttons, a `label`. Links say where
  they go; no "click here".
- Everything works with the keyboard alone, in a sensible order, and the focus ring is
  always visible. Overlays trap focus and return it to their trigger (the primitives do).
- Targets are at least 24 by 24 CSS pixels and primary actions 44 on touch screens (the
  `md` and `lg` button sizes do this).
- Text and boundaries use pairs listed in `palette.ts`. A new pairing is added there
  first, so the contrast test covers it.
- Images have a text alternative that describes the photograph; decorative ones use
  `alt=""`.
- Changes that move no focus are announced: `announce('12 lots match')`, `<Notice live>`
  or `toast()`. Errors are never toast-only.
- Nothing depends on hover, on colour, or on motion. The page works at 320px wide and
  at 200% zoom without horizontal scrolling.
- `expectAccessible()` passes in the page's Playwright spec, including with its dialogs
  open.

## 9. Metadata, privacy and headers

- Every page exports `pageMetadata({ title, description, path })`. Titles are specific
  ("Lot 024: 2022 Honda Civic RS"), without the site name.
- Private pages call `requireUser()` or `requireStaff()` before anything else and set
  `noindex: true`. Those helpers choose what to render; the API still authorises every
  request.
- A check in a layout protects nothing by itself. A page is rendered alongside its
  layouts, and what it renders is sent to the browser even when a layout answers
  "not found" or redirects. Every private page makes its own call.
- `/dev` pages are local tools. The proxy answers "not found" for them in every other
  environment before any page runs; a new tool needs no check of its own, but it must
  live under `/dev`.
- Never render reserve values, bidder identities, full chassis or registration numbers,
  documents or payout details in a public page, including in props passed to client
  components: props are serialised into the HTML.
- The Content Security Policy allows no inline scripts and no third-party origins. Do
  not add `<script>` tags, analytics snippets, external fonts or embeds. If a real need
  appears, change `src/lib/security/headers.ts` and its tests in the same change.
- `style={{...}}` is allowed for values that only exist at run time (a placeholder
  colour, a measured size). Everything else is a class.

## 10. Tests

- Unit-test logic (formatting, parsing, state machines) with Vitest. Component tests use
  Testing Library and query by role and label, as a user would.
- Each page has a Playwright spec built on `e2e/fixtures.ts`: `visit()` (waits for
  hydration), `expectAccessible()`, `expectNoHorizontalOverflow(320)`, and
  `browserErrors` asserted empty. With a Radix select open, pass
  `disableRules: ['aria-hidden-focus']`: Radix hides the page behind the list while
  keeping focus inside it, which axe cannot see.
- `visit()` returns when the page is hydrated and any streamed content has replaced
  its placeholder; `expectAccessible()` and `expectNoHorizontalOverflow()` wait for the
  same, so they never measure a loading state. After a navigation inside a test, wait
  for the new page's heading before measuring.
- Assert the status of pages that can be missing: `expect(response?.status()).toBe(404)`.
- Verify against a production build (`pnpm build && pnpm start`) before calling work
  done. The Content Security Policy and link prefetching differ from `pnpm dev`.
