# Demo media

Everything in this directory is **illustration, not photography**. These pictures are
not evidence of the condition of any real vehicle and must never be presented as such.

## What these images are

- 178 plates for the 17 lots and 4 submissions in `seed/demo/inventory.json`: flat
  technical drawings of generic cars in each lot's body style and `paint_hex`.
- JPEG, 1600 x 1200 (4:3), sRGB, 45 to 110 KB each, about 12.5 MB in total.
- Every plate carries the caption "Illustration — demo vehicle, not a photograph"
  inside the image (the registration book plate says "demo document, not a real
  registration book"), so a plate is honest even when it is opened on its own. In
  `manifest.json` every one of them has `is_illustrative: true`, and its alt text begins
  "Illustration:".
- The drawings are generic. They follow each model's approximate proportions (length,
  wheelbase, height, wheel size) but reproduce no manufacturer's design, badge or grille.
  Number plates are blank. The registration book plate shows only particulars the
  listing already publishes; every personal detail and identifier is a redaction bar,
  under the caption "Published with personal details redacted".
- They go through the same media pipeline and interface as real photographs will.

Per entry:

| Plates | Who gets them |
|---|---|
| Cover (left side elevation), front, rear, dashboard, odometer, engine bay | Every lot and submission |
| Rear and right side two-view, right side, front seats, rear seats, boot, wheels and tyres, registration book page | Lot 24, the acceptance lot (`"featured": true`) |
| Right side, front seats, rear seats, or left side with the soft top raised | Lots where a finding has to be located on that view |
| Fault close-up, one per finding | Every finding that has evidence (37 of 43) |

Six findings are marked `"evidence": "none"` in the inventory. They deliberately have no
close-up (`closeup_file` is `null`) so the interface can show "No photograph provided";
they still have a context plate and a marker.

The cover fills the `front_three_quarter` slot with a left side elevation, and the
two-view sheet fills `rear_three_quarter`: an elevation cannot honestly imitate a
three-quarter photograph, so the substitution is stated in the caption and alt text.
Because the cover already is the left side, illustrated lots have no separate
`left_side` plate (the roadster's roof-raised view is the one exception).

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
          "slot": "front_three_quarter",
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
          "closeup_file": "lot-024/16-fault-03-left-rear-door.jpg",
          "context_file": "lot-024/01-cover.jpg",
          "marker_x": 0.6001,
          "marker_y": 0.5101
        }
      ]
    }
  },
  "submissions": { "draft_corolla": { "images": [], "findings": [] } }
}
```

| Field | Meaning |
|---|---|
| `category` | `exterior`, `interior`, `mechanical`, `documents` or `faults`. |
| `slot` | A code from `photo_slots` in `config/market.json`, or `null` for documents and fault close-ups. |
| `sort_order` | Display order, starting at 1; the cover is first. Files are numbered to match. |
| `findings[].seq` | 1-based position of the finding in the inventory. |
| `closeup_file` | The fault close-up, or `null` when the inventory says no evidence was provided. |
| `context_file` | The wider plate on which the finding is located. Always one of the entry's images. |
| `marker_x`, `marker_y` | Where to place the numbered marker on the context plate, as fractions of its width and height from the top-left corner. |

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
   inventory says `"evidence": "none"`. The first image must fill `front_three_quarter`.
3. Run `pnpm generate` in `tools/demo-plates`. The listed lot is no longer drawn, its
   record is copied into `manifest.json` in inventory order, and validation checks that
   every file exists at the stated size, that credits are complete, that every finding is
   located, and that no file under `photographs/` is left unreferenced.

Only add photographs you hold a licence for, and blur or crop registration numbers and
anything that identifies a person before committing them.
