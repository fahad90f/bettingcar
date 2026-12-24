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
pnpm validate       # checks seed/demo/media against the inventory and the market's photo slots
pnpm overlay --to /tmp/markers   # finding markers drawn on their context plates, to look at
pnpm test           # unit tests
```

`generate`, `validate` and `overlay` need the Chromium build that belongs to the pinned
Playwright version. In the project sandbox it is already installed
(`PLAYWRIGHT_BROWSERS_PATH`); elsewhere run `pnpm exec playwright install chromium` once.
The tests in `test/pixels.test.js` use it too and are skipped where it is missing; every
other test runs without a browser.

Options (`pnpm generate --out /tmp/plates`; with npm put `--` before them):

| Option | Effect |
|---|---|
| `--out <dir>` | Write to (or validate, or take the plates for `overlay` from) another directory. Useful for looking at changes before committing them. |
| `--only lot-024,lot-038` | With `generate`: redraw only those entries. The manifest is left alone, so finish with a full `generate`. |
| `--no-pixels` | With `generate` or `validate`: skip the checks that read the files back in the browser (see below). The report says that they were skipped. |
| `--to <dir>` | With `overlay`: where the review pictures go. Required, and never the media directory. |

`generate` deletes and recreates the `lot-NNN` and `submission-*` directories it owns and
rewrites `manifest.json`. It never touches `README.md`, `photographs.json` or
`photographs/` (see `seed/demo/media/README.md` for adding licensed photographs).

## What is drawn

The application refuses to approve or publish a listing whose required photo slots
(`"required": true` in `photo_slots` of `config/market.json`) are not all filled, and the
demo seed creates its lots under the same rule. So every lot, and every submission that
is past the draft stage, gets one plate for each of the eight required slots, each a
different drawing:

| Slot | Plate |
|---|---|
| `left_side` | The **cover**: the clean left side elevation. It is always the first image. |
| `front_three_quarter` | A two-view sheet: the front elevation and the left side elevation at one scale on a common ground line. |
| `rear_three_quarter` | The matching sheet of the rear and the right side. |
| `right_side` | The right side elevation, drawn as the right side (see below). |
| `dashboard` | The dashboard, right-hand drive. |
| `odometer` | The instrument cluster showing `mileage_km`, with gauges for the fuel type. |
| `front_seats` | The front seats through the open driver's door. |
| `engine_bay` | The engine bay in plan view, laid out for petrol, diesel or hybrid. |

A flat elevation cannot honestly imitate a three-quarter photograph, so those two slots
hold a sheet of two elevations that says what it is: in the image ("Front and left side,
two elevations", with "Front" and "Left side" under the views), in the caption and in the
alt text. The view labels are set large enough to be read when the sheet is shown 400
pixels wide. In both sheets the end view is on the left and the side view turns that end
towards it.

On top of the required eight:

- the two optional square-on ends, front and rear, for every complete entry;
- for the lot marked `"featured": true` the rest of the guided set: rear seats, boot,
  wheels and tyres, and a registration book page with every personal detail redacted;
- for every condition finding that has evidence, a fault close-up: a circular detail
  view of the affected part in the lot's own colours with the defect drawn plainly and
  ringed. Findings marked `"evidence": "none"` get no close-up, so the interface can say
  "No photograph provided";
- whatever wider plate a finding needs so that it can be located and that the entry
  does not already have: the rear seats for their upholstery, and the left side with the
  soft top raised for a roadster's roof. That last one is an extra exterior plate
  outside the guided set (`slot: null`), because the cover already fills `left_side`.

Two submissions are deliberately not ordinary:

- The one with `"status": "draft"` has stopped half-way through the photos step of the
  guided upload. It gets the cover, front, dashboard and odometer plates only
  (`DRAFT_SET`), and its manifest record lists the required slots it still lacks under
  `missing_required_slots`.
- A review note in the `photos` section that calls a photograph out of focus (the
  `changes_requested` submission has one about its odometer) makes that slot's plate
  soft: the cluster is drawn through a blur that leaves the reading illegible, while the
  notice under it stays sharp. The sharp plate is drawn too, as `NN-odometer-retake.jpg`
  with the same number. It is not one of the entry's images; the manifest lists it under
  `replacements`, so the demo can show the resubmission. A note this tool cannot draw is
  an error that names `OUT_OF_FOCUS` in `src/plates.js`.

Within an entry the cover comes first, then the rest of the exterior, the interior, the
mechanical plates, the documents and the fault close-ups; within a category the plates
follow the capture order of `photo_slots`. Files are numbered in that order.

Plates are 1600 x 1200 JPEG, sRGB, about 45 to 110 KB each. Each file also carries its
notice as a JPEG comment, so the label travels with the file as text as well as pixels.

### The right side is not the left side mirrored

The side geometry is written once, for the left side, and mirrored for the right. Parts
that exist on one side only are decided by which side is shown (`sideShown` in
`src/vehicle/bodies/common.js`):

- the fuel filler flap is on the left of every demo car, so the right side has none;
- the driver's door, on the right of a right-hand-drive car, carries the key cylinder
  behind its handle; the left front door does not;
- the door mirror, the door handles, the wheels and every anchor a finding can point at
  are mirrored with the body, so a finding on a right-hand part is located, and its
  close-up drawn, on the right side plate.

## How it works

```
inventory.json ─┐
market.json ────┼─> plan.js ──> views/* build SVG ──> raster.js (Chromium) ──> JPEG
profiles.js ────┘      └─> manifest.js ──> manifest.json ──> validate.js, pixels.js
```

| Path | Role |
|---|---|
| `src/plan.js`, `src/plates.js` | Which plates each entry gets, their order, file names, slots, alt text and captions; what a draft lacks; which plate a review note sends back. |
| `src/findings.js` | Ordered rules that turn a finding's wording into a context plate, a marker anchor and a defect to draw. An unrecognised finding is an error that names the file to edit. |
| `src/vehicle/profiles.js`, `spec.js` | Approximate published proportions per model and design ratios per body style. One resolved spec feeds every view, which is what keeps a lot's side, front and rear in agreement. |
| `src/vehicle/bodies/` | Side elevations: closed bodies (saloon, hatchback, crossover, SUV), double-cab pickup, roadster. |
| `src/vehicle/ends/` | Front and rear elevations. |
| `src/views/` | One module per plate kind (`twoView.js` draws both two-view sheets); `closeups/` holds the fault details. |
| `src/parts/` | Wheels, gauges, defect marks, the ring marker. |
| `src/lib/` | Drawing primitives: rounded outlines, the millimetre-to-pixel `Sketch`, colours, the plate frame and caption, a seeded random source. |
| `src/raster.js` | Renders SVG in headless Chromium and encodes JPEG; reads finished files back as pixels. |
| `src/validate.js`, `src/jpeg.js` | Consistency checks on the manifest and the files; reads JPEG sizes and comments without an image library. |
| `src/pixels.js` | The checks that need the picture itself: the notice in every plate, and the paper under every marker. |
| `src/overlay.js` | Draws the markers on their context plates for review by eye. |

Geometry is written in millimetres and mapped to pixels by a view, so a fault close-up
is the same drawing as its context plate at a larger scale and line weights never
change with zoom.

### What validation checks

`validate` (which `generate` runs at the end) fails on any of these:

- an entry of the inventory missing from the manifest, or the other way round;
- a non-draft entry without an image for every required slot of `config/market.json`;
  an illustrated entry without its full plate set, or with two plates in one slot;
- a draft whose `missing_required_slots` is absent or differs from what its images
  actually lack, or that has plates beyond the half-finished set; any other entry that
  has the key at all;
- a first image that is not an exterior image; images out of category order; a
  `sort_order` that does not run 1, 2, 3, …;
- a plate file that is missing, is not 1600 x 1200, does not carry the illustration
  notice as its JPEG comment, or is byte for byte the same picture as another file of
  its entry; a plate whose alt text does not begin "Illustration:";
- a replacement that does not name one of the entry's images, differs from it in slot,
  category or sort order, or is itself one of the images;
- a finding without a context image among its lot's images, with a marker outside the
  image, or with a close-up that contradicts the inventory's `evidence`;
- a file on disk that the manifest does not reference, or one referenced twice;
- photographs mixed with illustrations, or a photograph with an incomplete credit;
- a media directory larger than 21 MB (21,000,000 bytes, everything in it counted).

Then the files are read back as pictures in the browser, because the rule that an
illustration must say so is about what a viewer sees:

- the notice must be legible in the pixels of every plate. The foot of each plate is
  compared with the notice as the generator draws it; a notice that is missing, cut
  short, reworded, covered by the drawing, faint or blurred fails;
- no finding marker may point at empty paper.

A marker can be on the car and still on the wrong part, and no program here can tell.
After changing a side, an end or an interior view, or which plate a finding is located
on, run `pnpm overlay --to <dir>` and look at every picture it writes: one per context
plate, with the numbered markers where the manifest puts them and the findings they
belong to listed in the corner.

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
- **New required slot in `config/market.json`:** the run fails and names the slot until a
  kind that fills it is added to `BASE_SET` in `src/plates.js`.
- **Another slot a reviewer can send back as out of focus:** add its soft and retaken
  kinds to `PLATES` and the slot to `OUT_OF_FOCUS` in `src/plates.js`.

Source is formatted with Prettier using `.prettierrc.json` (the web app's settings).
