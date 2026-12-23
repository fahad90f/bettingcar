# demo-plates

Draws the demo imagery in `seed/demo/media`: original, clearly labelled illustrations
("plates") that stand in for photographs in the local demo, plus the manifest that
tells the seed which plate belongs to which lot, slot and condition finding.

The product must never pass stock or generated pictures off as evidence of a real car's
condition. So nothing here imitates a photograph: every plate is a flat technical drawing
with the words "Illustration — demo vehicle, not a photograph" inside the image, and
every manifest entry has `is_illustrative: true`. No manufacturer's design, badge or
grille is reproduced, and number plates are always blank.

## Use

```sh
cd tools/demo-plates
pnpm install        # playwright 1.63.0 and @fontsource/inter 5.3.2, both pinned
pnpm generate       # rewrites seed/demo/media and validates the result
pnpm validate       # checks seed/demo/media against seed/demo/inventory.json
pnpm test           # unit tests (no browser needed)
```

`generate` needs the Chromium build that belongs to the pinned Playwright version. In
the project sandbox it is already installed (`PLAYWRIGHT_BROWSERS_PATH`); elsewhere run
`pnpm exec playwright install chromium` once.

Options (`pnpm generate --out /tmp/plates`; with npm put `--` before them):

| Option | Effect |
|---|---|
| `--out <dir>` | Write to (or validate) another directory. Useful for looking at changes before committing them. |
| `--only lot-024,lot-038` | Redraw only those entries. The manifest is left alone, so finish with a full `generate`. |

`generate` deletes and recreates the `lot-NNN` and `submission-*` directories it owns and
rewrites `manifest.json`. It never touches `README.md`, `photographs.json` or
`photographs/` (see `seed/demo/media/README.md` for adding licensed photographs).

## What is drawn

For every lot and submission in `seed/demo/inventory.json`:

- the base set: cover (left side elevation), front, rear, dashboard (right-hand drive),
  odometer (instrument cluster showing `mileage_km`, with gauges for the fuel type) and
  engine bay (plan view laid out for petrol, diesel or hybrid);
- for the lot marked `"featured": true` the full set: additionally a two-view sheet
  (rear and right side, in place of a rear three-quarter view), right side, front seats,
  rear seats, boot, wheels and tyres, and a registration book page with every personal
  detail redacted;
- for every condition finding that has evidence, a fault close-up: a circular detail
  view of the affected part in the lot's own colours with the defect drawn plainly and
  ringed. Findings marked `"evidence": "none"` get no close-up, so the interface can say
  "No photograph provided";
- whatever wider plate a finding needs so that it can be located: the right side for
  right-hand parts, the seats for upholstery, the soft top raised for a roadster's roof.

Plates are 1600 x 1200 JPEG, sRGB, about 45 to 110 KB each.

## How it works

```
inventory.json ─┐
market.json ────┼─> plan.js ──> views/* build SVG ──> raster.js (Chromium) ──> JPEG
profiles.js ────┘      └─> manifest.js ──> manifest.json ──> validate.js
```

| Path | Role |
|---|---|
| `src/plan.js`, `src/plates.js` | Which plates each entry gets, their file names, slots, alt text and captions. |
| `src/findings.js` | Ordered rules that turn a finding's wording into a context plate, a marker anchor and a defect to draw. An unrecognised finding is an error that names the file to edit. |
| `src/vehicle/profiles.js`, `spec.js` | Approximate published proportions per model and design ratios per body style. One resolved spec feeds every view, which is what keeps a lot's side, front and rear in agreement. |
| `src/vehicle/bodies/` | Side elevations: closed bodies (saloon, hatchback, crossover, SUV), double-cab pickup, roadster. |
| `src/vehicle/ends/` | Front and rear elevations. |
| `src/views/` | One module per plate kind; `closeups/` holds the fault details. |
| `src/parts/` | Wheels, gauges, defect marks, the ring marker. |
| `src/lib/` | Drawing primitives: rounded outlines, the millimetre-to-pixel `Sketch`, colours, the plate frame and caption, a seeded random source. |
| `src/raster.js` | Renders SVG in headless Chromium and encodes JPEG. |
| `src/validate.js`, `src/jpeg.js` | Consistency checks; reads JPEG sizes without an image library. |

Geometry is written in millimetres and mapped to pixels by a view, so a fault close-up
is the same drawing as its context plate at a larger scale and line weights never
change with zoom.

### Reproducibility

- No clock, no unseeded randomness: scattered marks (chips, scuffs, rust) come from a
  generator seeded with the entry and finding number.
- Text is set in Inter, embedded from `@fontsource/inter`, so installed fonts do not
  matter.
- Chromium is pinned through the exact Playwright version. On one machine two runs give
  byte-identical files. A different Chromium build or operating system can differ in
  anti-aliasing, so regenerate everything rather than a few files when the pin changes.

### Extending

- **New model:** add a row to `MODELS` in `src/vehicle/profiles.js`. Without one, the
  body style's generic proportions are used.
- **New finding wording:** add a rule to `AREAS` or `DEFECTS` in `src/findings.js`; the
  error message of a failed run quotes the wording that had no rule.
- **New defect drawing:** add the mark to `src/parts/blemishes.js` and register it in
  `DEFECTS` in `src/views/closeups/index.js`.
- **New plate kind:** add the view under `src/views/` and an entry in `src/plates.js`.

Source is formatted with Prettier using `.prettierrc.json` (the web app's settings).
