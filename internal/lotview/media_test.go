package lotview_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
)

// publicBucket is object storage reduced to the one thing a Reader asks of it: the
// address of a key in the public bucket.
type publicBucket struct{ storage.Blob }

const mediaBase = "https://media.test"

func (publicBucket) PublicURL(key string) string {
	if storage.ValidateKey(key) != nil {
		return ""
	}
	return mediaBase + "/" + key
}

// offlineReader builds a Reader that needs no database.
func offlineReader(t *testing.T) *lotview.Reader {
	t.Helper()
	config, err := market.Load()
	if err != nil {
		t.Fatal(err)
	}
	return lotview.New(platform.Deps{Blob: publicBucket{}, Market: config})
}

// publishedAsset is a media row that may be shown.
func publishedAsset() lotview.Asset {
	return lotview.Asset{
		ID:         uuid.MustParse("7a1d2c3b-4e5f-4a6b-8c7d-9e0f1a2b3c01"),
		Status:     "published",
		Visibility: "public_after_review",
		Category:   strPtr("exterior"),
		Derivatives: []byte(`[{"w":1600,"h":1200,"key":"listings/l/a/1600.jpg","bytes":210000,"format":"jpeg"},
		                      {"w":640,"h":480,"key":"listings/l/a/640.jpg","bytes":48000,"format":"jpeg"}]`),
	}
}

func TestImageFromAssetShowsPublishedImagesOnly(t *testing.T) {
	t.Parallel()
	r := offlineReader(t)

	image, ok := r.ImageFromAsset(publishedAsset())
	if !ok {
		t.Fatal("a published asset with renditions was refused")
	}
	conform(t, "MediaImage", image)
	want := []lotview.MediaSource{
		{URL: mediaBase + "/listings/l/a/640.jpg", Width: 640, Height: 480},
		{URL: mediaBase + "/listings/l/a/1600.jpg", Width: 1600, Height: 1200},
	}
	if !reflect.DeepEqual(image.Sources, want) || image.Width != 1600 || image.Height != 1200 {
		t.Errorf("sources = %+v (%dx%d), want ascending by width and the size of the largest", image.Sources, image.Width, image.Height)
	}

	for _, status := range []string{"pending_upload", "quarantined", "processing", "ready", "rejected", "removed", ""} {
		a := publishedAsset()
		a.Status = status
		if _, ok := r.ImageFromAsset(a); ok {
			t.Errorf("an asset with status %q was shown", status)
		}
	}
	for name, change := range map[string]func(*lotview.Asset){
		"a private asset":                       func(a *lotview.Asset) { a.Visibility = "private" },
		"an asset without a category":           func(a *lotview.Asset) { a.Category = nil },
		"an asset in an unknown category":       func(a *lotview.Asset) { a.Category = strPtr("identity") },
		"an asset without renditions":           func(a *lotview.Asset) { a.Derivatives = []byte(`[]`) },
		"an asset whose renditions are null":    func(a *lotview.Asset) { a.Derivatives = nil },
		"an asset whose renditions are garbage": func(a *lotview.Asset) { a.Derivatives = []byte(`{"w":1600}`) },
		"an asset whose keys are not keys": func(a *lotview.Asset) {
			a.Derivatives = []byte(`[{"w":800,"h":600,"key":"../private/originals/a.jpg"},{"w":400,"h":300,"key":""},
			                         {"w":200,"h":150,"key":"https://elsewhere.example/a.jpg"},{"w":100,"h":75}]`)
		},
		"an asset whose renditions have no size": func(a *lotview.Asset) {
			a.Derivatives = []byte(`[{"w":0,"h":600,"key":"listings/l/a/0.jpg"},{"w":800,"h":-1,"key":"listings/l/a/800.jpg"}]`)
		},
	} {
		a := publishedAsset()
		change(&a)
		if image, ok := r.ImageFromAsset(a); ok {
			t.Errorf("%s was shown: %+v", name, image)
		}
	}

	// A Reader without storage has no address to give, so it shows nothing.
	if _, ok := lotview.New(platform.Deps{}).ImageFromAsset(publishedAsset()); ok {
		t.Error("a Reader without object storage produced an image")
	}
}

func TestImageSources(t *testing.T) {
	t.Parallel()
	r := offlineReader(t)
	widths := func(image lotview.MediaImage) (out []int) {
		for _, source := range image.Sources {
			out = append(out, source.Width)
		}
		return out
	}

	t.Run("one format is served, the format of the widest rendition", func(t *testing.T) {
		a := publishedAsset()
		a.Derivatives = []byte(`[
			{"w":1920,"h":1280,"key":"listings/l/a/1920.webp","format":"webp"},
			{"w":1920,"h":1280,"key":"listings/l/a/1920.jpg","format":"jpeg"},
			{"w":1280,"h":853,"key":"listings/l/a/1280.jpg","format":"jpeg"},
			{"w":640,"h":427,"key":"listings/l/a/640.webp","format":"webp"},
			{"w":640,"h":427,"key":"listings/l/a/640.jpg","format":"jpeg"}]`)
		image, ok := r.ImageFromAsset(a)
		if !ok {
			t.Fatal("refused")
		}
		conform(t, "MediaImage", image)
		if !reflect.DeepEqual(widths(image), []int{640, 1920}) {
			t.Errorf("widths = %v, want the two webp renditions", widths(image))
		}
		for _, source := range image.Sources {
			if !strings.HasSuffix(source.URL, ".webp") {
				t.Errorf("source %s is not of the chosen format", source.URL)
			}
		}
	})

	t.Run("unusable entries are dropped and the rest is sorted", func(t *testing.T) {
		a := publishedAsset()
		a.Derivatives = []byte(`[
			{"w":320,"h":240,"key":"listings/l/a/320.jpg","format":"jpeg"},
			"not an object",
			{"w":"wide","h":1,"key":"listings/l/a/x.jpg","format":"jpeg"},
			{"w":2400,"h":1800,"key":"/absolute/2400.jpg","format":"jpeg"},
			{"w":1600,"h":1200,"key":"listings/l/a/1600.jpg","format":"jpeg","unexpected":"member"},
			{"w":1600,"h":1200,"key":"listings/l/a/1600-again.jpg","format":"jpeg"},
			{"w":800,"h":600,"key":"listings/l/a/800.jpg","format":"jpeg"}]`)
		image, ok := r.ImageFromAsset(a)
		if !ok {
			t.Fatal("refused")
		}
		conform(t, "MediaImage", image)
		if !reflect.DeepEqual(widths(image), []int{320, 800, 1600}) || image.Width != 1600 || image.Height != 1200 {
			t.Errorf("widths = %v (%dx%d), want 320, 800, 1600", widths(image), image.Width, image.Height)
		}
		if image.Sources[2].URL != mediaBase+"/listings/l/a/1600.jpg" {
			t.Errorf("of two renditions of one width the first listed is served; got %s", image.Sources[2].URL)
		}
	})
}

func TestImageTextAndCredit(t *testing.T) {
	t.Parallel()
	r := offlineReader(t)
	build := func(change func(*lotview.Asset)) lotview.MediaImage {
		t.Helper()
		a := publishedAsset()
		change(&a)
		image, ok := r.ImageFromAsset(a)
		if !ok {
			t.Fatal("refused")
		}
		conform(t, "MediaImage", image)
		return image
	}

	// The text alternative: the uploader's, else the slot's label, else the category's.
	for name, tt := range map[string]struct {
		change func(*lotview.Asset)
		want   string
	}{
		"the uploader's text":         {func(a *lotview.Asset) { a.AltText = strPtr("  Front of the car in daylight ") }, "Front of the car in daylight"},
		"a guided slot":               {func(a *lotview.Asset) { a.Slot = strPtr("odometer"); a.Category = strPtr("interior") }, "Odometer"},
		"blank text and a slot":       {func(a *lotview.Asset) { a.AltText = strPtr(" "); a.Slot = strPtr("left_side") }, "Left side"},
		"a slot the market forgot":    {func(a *lotview.Asset) { a.Slot = strPtr("sunroof") }, "Exterior photograph"},
		"an extra interior image":     {func(a *lotview.Asset) { a.Category = strPtr("interior") }, "Interior photograph"},
		"an extra mechanical image":   {func(a *lotview.Asset) { a.Category = strPtr("mechanical") }, "Mechanical photograph"},
		"a public document":           {func(a *lotview.Asset) { a.Category = strPtr("documents") }, "Document"},
		"the photograph of a finding": {func(a *lotview.Asset) { a.Category = strPtr("faults") }, "Photograph of a fault"},
	} {
		if image := build(tt.change); image.Alt != tt.want {
			t.Errorf("%s: alt = %q, want %q", name, image.Alt, tt.want)
		}
	}

	// Optional presentation: kept when it has the contract's form, null otherwise.
	image := build(func(a *lotview.Asset) {
		a.Slot, a.PlaceholderColor, a.Caption = strPtr("front_three_quarter"), strPtr("#5b6064"), strPtr(" Taken at noon. ")
		a.IsIllustrative = true
	})
	if image.Slot == nil || *image.Slot != "front_three_quarter" || image.PlaceholderColor == nil || *image.PlaceholderColor != "#5b6064" ||
		image.Caption == nil || *image.Caption != "Taken at noon." || !image.IsIllustrative || image.Credit != nil {
		t.Errorf("image = %s", encode(t, image))
	}
	image = build(func(a *lotview.Asset) {
		a.Slot, a.PlaceholderColor, a.Caption = strPtr("Front Three Quarter"), strPtr("grey"), strPtr("")
	})
	if image.Slot != nil || image.PlaceholderColor != nil || image.Caption != nil || image.IsIllustrative {
		t.Errorf("malformed presentation was passed on: %s", encode(t, image))
	}

	// Attribution.
	for name, tt := range map[string]struct {
		author, license, source *string
		want                    *lotview.MediaCredit
	}{
		"the seller's own photograph": {nil, nil, nil, nil},
		"blank columns":               {strPtr(" "), strPtr(""), strPtr("https://example.org/x"), nil},
		"a full credit": {strPtr("A. Photographer"), strPtr("CC BY 4.0"), strPtr("https://commons.example.org/wiki/File:X.jpg"),
			&lotview.MediaCredit{Author: "A. Photographer", License: "CC BY 4.0", SourceURL: strPtr("https://commons.example.org/wiki/File:X.jpg")}},
		"no source":         {strPtr("A. Photographer"), strPtr("CC BY 4.0"), nil, &lotview.MediaCredit{Author: "A. Photographer", License: "CC BY 4.0"}},
		"an author alone":   {strPtr("A. Photographer"), nil, nil, &lotview.MediaCredit{Author: "A. Photographer"}},
		"a licence alone":   {nil, strPtr("CC0 1.0"), nil, &lotview.MediaCredit{License: "CC0 1.0"}},
		"a relative source": {strPtr("A"), strPtr("B"), strPtr("/wiki/File:X.jpg"), &lotview.MediaCredit{Author: "A", License: "B"}},
		"a script source":   {strPtr("A"), strPtr("B"), strPtr("javascript:alert(1)"), &lotview.MediaCredit{Author: "A", License: "B"}},
		"a mail source":     {strPtr("A"), strPtr("B"), strPtr("mailto:someone@example.org"), &lotview.MediaCredit{Author: "A", License: "B"}},
	} {
		image := build(func(a *lotview.Asset) {
			a.CreditAuthor, a.CreditLicense, a.CreditSourceURL = tt.author, tt.license, tt.source
		})
		if !reflect.DeepEqual(image.Credit, tt.want) {
			t.Errorf("%s: credit = %s, want %s", name, encode(t, image.Credit), encode(t, tt.want))
		}
	}
}

func TestGroupMedia(t *testing.T) {
	t.Parallel()
	r := offlineReader(t)
	picture := func(category, slot string) lotview.MediaImage {
		t.Helper()
		a := publishedAsset()
		a.ID, a.Category = uuid.New(), &category
		if slot != "" {
			a.Slot = &slot
		}
		image, ok := r.ImageFromAsset(a)
		if !ok {
			t.Fatal("refused")
		}
		return image
	}

	empty := lotview.GroupMedia(nil)
	conform(t, "LotMedia", empty)
	if empty.Cover != nil || empty.Total != 0 || string(encode(t, empty)) != `{"cover":null,"groups":[],"total":0}` {
		t.Errorf("an empty gallery = %s", encode(t, empty))
	}

	// Given in no particular order of category; the cover slot is not first.
	fault, engine := picture("faults", ""), picture("mechanical", "engine_bay")
	side, rear, front := picture("exterior", "left_side"), picture("exterior", "rear"), picture("exterior", "front_three_quarter")
	dash, paper := picture("interior", "dashboard"), picture("documents", "")
	stray := lotview.MediaImage{ID: uuid.New(), Category: "identity", Alt: "Not a gallery category"}
	media := lotview.GroupMedia([]lotview.MediaImage{fault, engine, stray, side, rear, front, dash, paper})
	conform(t, "LotMedia", media)

	var categories []string
	for _, group := range media.Groups {
		categories = append(categories, group.Category+"="+group.Label)
	}
	if want := []string{"exterior=Exterior", "interior=Interior", "mechanical=Mechanical", "documents=Documents", "faults=Faults"}; !reflect.DeepEqual(categories, want) {
		t.Errorf("groups = %v, want %v", categories, want)
	}
	if media.Total != 7 {
		t.Errorf("total = %d, want 7: an image outside the five categories is not shown", media.Total)
	}
	if exterior := media.Groups[0].Images; len(exterior) != 3 || exterior[0].ID != front.ID || exterior[1].ID != side.ID || exterior[2].ID != rear.ID {
		t.Errorf("the cover leads its group and the others keep the order they were given: %s", encode(t, exterior))
	}
	if media.Cover == nil || media.Cover.ID != front.ID {
		t.Errorf("cover = %v, want the cover slot's image wherever it stands", media.Cover)
	}

	// Without the cover slot, the first exterior image; without one, nothing.
	if media := lotview.GroupMedia([]lotview.MediaImage{dash, side, fault}); media.Cover == nil || media.Cover.ID != side.ID {
		t.Errorf("cover = %v, want the first exterior image", media.Cover)
	}
	if media := lotview.GroupMedia([]lotview.MediaImage{dash, fault, stray}); media.Cover != nil || len(media.Groups) != 2 {
		t.Errorf("without an exterior image: cover %v in %d groups", media.Cover, len(media.Groups))
	}
}
