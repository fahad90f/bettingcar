# Demo media

Everything in this directory is **illustration, not photography**. These pictures are
not evidence of the condition of any real vehicle and must never be presented as such.

## What these images are

- 272 plates for the 19 lots and 4 submissions in `seed/demo/inventory.json` (271 in
  the entries' image lists and one retake kept beside them): flat technical drawings of
  generic cars in each lot's body style and `paint_hex`.
- JPEG, 1600 x 1200 (4:3), sRGB, 45 to 110 KB each, about 20 MB in total (the whole
  directory is kept under 21 MB).
- Every plate carries the caption "Illustration — demo vehicle, not a photograph"
  inside the image (the registration book plate says "demo document, not a real
  registration book"), so a plate is honest even when it is opened on its own. The same
  words are stored in each file as its JPEG comment. In `manifest.json` every one of
  them has `is_illustrative: true`, and its alt text begins "Illustration:".
- The drawings are generic. They follow each model's approximate proportions (length,
  wheelbase, height, wheel size) but reproduce no manufacturer's design, badge or grille.
  Number plates are blank. Every car is right-hand drive. The registration book plate
  shows only particulars the listing already publishes; every personal detail and
  identifier is a redaction bar, under the caption "Published with personal details
  redacted".
- They go through the same media pipeline and interface as real photographs will.

### One plate for every required slot

The application will not approve or publish a listing until every required photo slot of
`config/market.json` is filled. Every lot, and every submission that is past the draft
stage, therefore has exactly one plate in each of the eight required slots, and no two
of them are the same drawing:

| Slot | What fills it |
|---|---|
| `left_side` | The clean left side elevation. This is the **cover**: always the first image, `sort_order` 1, file `01-cover.jpg`. |
| `front_three_quarter` | A sheet of two elevations, the front and the left side, at one scale on a common ground line. |
| `rear_three_quarter` | A sheet of two elevations, the rear and the right side. |
| `right_side` | The right side elevation. It is not the left side mirrored: the fuel filler is on the left only, and the driver's door, on the right, has the key cylinder. |
| `dashboard`, `odometer`, `front_seats`, `engine_bay` | The dashboard (right-hand drive), the instrument cluster with the lot's mileage, the front seats through the driver's door, the engine bay from above. |

An elevation cannot honestly imitate a three-quarter photograph. The two three-quarter
slots are therefore filled by a two-view sheet that says so three times: inside the image
("Front and left side, two elevations"), in the caption ("Front and left side, two
elevations (illustration)") and in the alt text ("… drawn as two elevations side by side
in place of a front three-quarter view …"). Do not present these sheets as
three-quarter views.

**The cover rule.** The first image of every entry is an exterior image, and for the
illustrated entries it is the left side elevation in the `left_side` slot. Take the
first exterior image as the cover; do not look for a particular slot. (Earlier
versions of this manifest stored the cover under `front_three_quarter`; nothing should
depend on that.)

What else an entry has:

| Plates | Who gets them |
|---|---|
| Front and rear, square-on (optional slots `front`, `rear`) | Every lot and every submission past the draft stage |
| Rear seats, boot, wheels and tyres, registration book page | Lot 24, the acceptance lot (`"featured": true`) |
| Rear seats | Lots where a finding has to be located on them (18 and 37) |
| Left side with the soft top raised | Lot 38, to locate the finding on the roadster's roof. An extra exterior image outside the guided set: its `slot` is `null`, because the cover fills `left_side`. |
| Fault close-up, one per finding | Every finding that has evidence (40 of 46) |

Six findings are marked `"evidence": "none"` in the inventory. They deliberately have no
close-up (`closeup_file` is `null`) so the interface can show "No photograph provided";
they still have a context plate and a marker. A finding is always located on a single
view (a side, an end, an interior plate), never on a two-view sheet.

### The two submissions that are not complete or not clean

- **`draft_corolla`** (`"status": "draft"`, at the photos step of the guided upload) is
  deliberately half-finished: it has the cover, the front, the dashboard and the
  odometer and nothing else. Its record lists the required slots it still lacks under
  `missing_required_slots`. It is the only entry that may be incomplete.
- **`changes_brv`** (`"status": "changes_requested"`) has a review note saying that its
  odometer photograph is out of focus. So that the note is true, its odometer plate
  (`08-odometer.jpg`) is drawn through a blur that makes the reading illegible; the
  caption and alt text say "out of focus" and do not state the reading. The notice in
  the image stays sharp. The sharp plate exists as well, as `08-odometer-retake.jpg`.
  It is **not** in the entry's `images`; it is listed under `replacements`, for showing
  the seller's resubmission.

## How they were made

By code, in this repository: `tools/demo-plates` builds each plate as SVG from
parametric geometry and renders it with headless Chromium. No photograph, stock image,
third-party artwork or image-generating model was used. Captions are set in Inter
(SIL Open Font License), which is rendered into the pixels and not redistributed here.

Regenerate with:

```sh
cd tools/demo-plates
pnpm install
pnpm generate     # rewrites lot-*/, submission-*/ and manifest.json, then validates
pnpm validate     # validation only
```

Output is deterministic: the same inventory gives the same file names and, on one
machine, the same bytes. Do not edit the plates or `manifest.json` by hand; change the
inventory or the generator and run it again.

## Licence

Original illustrations created for this repository. They contain no third-party material
and are covered by the repository's own licence terms. Each manifest entry records this:

```json
"credit": {
  "author": "Alder demo illustration",
  "license": "Original illustration created for this repository",
  "source_url": null
}
```

## manifest.json

Paths are relative to this directory. Lots are keyed by lot number, submissions by
their inventory `key`, both in inventory order.

```json
{
  "lots": {
    "24": {
      "images": [
        {
          "file": "lot-024/01-cover.jpg",
          "category": "exterior",
          "slot": "left_side",
          "alt": "Illustration: left side of a grey 2022 Honda Civic RS",
          "caption": "Left side (illustration)",
          "width": 1600,
          "height": 1200,
          "is_illustrative": true,
          "credit": { "author": "…", "license": "…", "source_url": null },
          "sort_order": 1
        }
      ],
      "findings": [
        {
          "seq": 3,
          "closeup_file": "lot-024/17-fault-03-left-rear-door.jpg",
          "context_file": "lot-024/01-cover.jpg",
          "marker_x": 0.6001,
          "marker_y": 0.5101
        }
      ]
    }
  },
  "submissions": {
    "draft_corolla": {
      "images": [],
      "findings": [],
      "missing_required_slots": [
        "front_three_quarter",
        "rear_three_quarter",
        "right_side",
        "front_seats",
        "engine_bay"
      ]
    },
    "changes_brv": {
      "images": [],
      "findings": [],
      "replacements": [
        {
          "replaces": "submission-changes-brv/08-odometer.jpg",
          "file": "submission-changes-brv/08-odometer-retake.jpg",
          "category": "interior",
          "slot": "odometer",
          "alt": "Illustration: instrument cluster of a 2017 Honda BR-V i-VTEC S in focus, …",
          "caption": "Odometer reading 92,800 km, retaken in focus (illustration)",
          "width": 1600,
          "height": 1200,
          "is_illustrative": true,
          "credit": { "author": "…", "license": "…", "source_url": null },
          "sort_order": 8
        }
      ]
    }
  }
}
```

(The `images` arrays of the two submissions are shortened to `[]` here.)

| Field | Meaning |
|---|---|
| `images` | The entry's pictures in display order. |
| `category` | `exterior`, `interior`, `mechanical`, `documents` or `faults`. Within an entry the images are in that order. |
| `slot` | A code from `photo_slots` in `config/market.json`, or `null` for a picture outside the guided set: documents, fault close-ups and the roadster's roof-raised side. In an illustrated entry no two images share a slot. |
| `sort_order` | Display order, starting at 1 and without gaps. The first image is the cover and is always an exterior image. Files are numbered to match. |
| `findings[].seq` | 1-based position of the finding in the inventory. |
| `closeup_file` | The fault close-up, or `null` when the inventory says no evidence was provided. |
| `context_file` | The wider plate on which the finding is located. Always one of the entry's images. |
| `marker_x`, `marker_y` | Where to place the numbered marker on the context plate, as fractions of its width and height from the top-left corner. |
| `missing_required_slots` | Only on a draft: the required slots that none of its images fills, in the order of `photo_slots`. Absent on every other entry, which means that nothing is missing. |
| `replacements` | Only where a picture has been retaken: pictures that are **not** among `images` but stand ready to take the place of one. Each has every field of an image plus `replaces`, the `file` of the image it supersedes, and shares that image's `slot`, `category` and `sort_order`. Absent where there are none. |

Every file in the `lot-*` and `submission-*` directories is referenced exactly once,
either from `images` or from `replacements`.

## Adding licensed photographs later

A lot is either illustrated or photographed, never both: mixing would put illustrations
beside evidence. To replace a lot's illustrations with real photographs:

1. Put the files under `photographs/`, for example `photographs/lot-024/left-side.jpg`.
   The generator never deletes or rewrites anything there.
2. Describe the lot in `photographs.json` in this directory, using exactly the manifest
   shape above, keyed the same way:

   ```json
   {
     "lots": {
       "24": {
         "images": [
           {
             "file": "photographs/lot-024/front-three-quarter.jpg",
             "category": "exterior",
             "slot": "front_three_quarter",
             "alt": "Front three-quarter view of a grey 2022 Honda Civic RS in daylight",
             "caption": "Front three-quarter",
             "width": 2400,
             "height": 1600,
             "is_illustrative": false,
             "credit": {
               "author": "Name of the photographer or rights holder",
               "license": "The licence the photograph is used under",
               "source_url": "https://where-the-licence-can-be-checked.example/photo"
             },
             "sort_order": 1
           }
         ],
         "findings": []
       }
     }
   }
   ```

   Give every image its true pixel size, `is_illustrative: false`, alt text that does
   not call it an illustration, and a complete credit (`source_url` may be `null` only
   when the photograph was supplied directly and has no public source). List one
   `findings` entry per finding in the inventory, with `closeup_file: null` wherever the
   inventory says `"evidence": "none"`. A photographed lot needs a photograph in every
   required slot of `config/market.json`, as an illustrated one does; a slot may hold
   more than one. Order the images exterior, interior, mechanical, documents, faults.
   The first one must be an exterior photograph, because it is shown as the cover.
3. Run `pnpm generate` in `tools/demo-plates`. The listed lot is no longer drawn, its
   record is copied into `manifest.json` in inventory order, and validation checks that
   every file exists at the stated size, that every required slot is filled, that
   credits are complete, that every finding is located, and that no file under
   `photographs/` is left unreferenced.

Only add photographs you hold a licence for, and blur or crop registration numbers and
anything that identifies a person before committing them.
