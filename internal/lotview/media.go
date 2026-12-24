package lotview

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/lotview/store"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

const (
	// CoverSlot is the guided photo slot whose photograph leads a lot.
	CoverSlot = "front_three_quarter"
	// DrawingCoverSlot leads a lot that is shown in drawings: no drawing is a
	// three-quarter view, and the side of the car shows all of it at once.
	DrawingCoverSlot = "left_side"

	assetPublished   = "published"
	visibilityPublic = "public_after_review"
	categoryExterior = "exterior"
)

// mediaCategories is the gallery's categories in display order, with the heading
// of each and the text alternative of an image in it that has neither alt text
// nor a slot.
var mediaCategories = []struct{ code, label, alt string }{
	{categoryExterior, "Exterior", "Exterior photograph"},
	{"interior", "Interior", "Interior photograph"},
	{"mechanical", "Mechanical", "Mechanical photograph"},
	{"documents", "Documents", "Document"},
	{"faults", "Faults", "Photograph of a fault"},
}

var (
	slotPattern  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	colorPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

// Asset is the part of a media_assets row a published image is built from. It has
// no field for the original's key, file name, hash or review: what is not here
// cannot be published by mistake. Fill it from the columns of the same name.
type Asset struct {
	ID         uuid.UUID
	Status     string
	Visibility string
	Category   *string
	Slot       *string
	// Derivatives is the derivatives column as stored:
	// [{"w":1600,"h":1200,"key":"...","bytes":123456,"format":"jpeg"}].
	Derivatives      []byte
	PlaceholderColor *string
	AltText          *string
	Caption          *string
	IsIllustrative   bool
	CreditAuthor     *string
	CreditLicense    *string
	CreditSourceURL  *string
}

// ImageFromAsset builds the public image of a media asset. ok is false, and
// nothing is returned, unless the asset is published, was uploaded for
// publication, has a gallery category and has at least one rendition that the
// public bucket can address. The schema allows the status 'published' only after
// scanning, re-encoding without metadata and a redaction review, so that status is
// the one test of what may be shown.
//
// The addresses come from Blob.PublicURL, which serves the public bucket only: a
// key of the private bucket yields an address at which nothing exists.
func (r *Reader) ImageFromAsset(a Asset) (image MediaImage, ok bool) {
	if a.Status != assetPublished || a.Visibility != visibilityPublic || a.Category == nil {
		return MediaImage{}, false
	}
	category, known := categoryOf(*a.Category)
	if !known {
		return MediaImage{}, false
	}
	sources := r.sources(a.Derivatives)
	if len(sources) == 0 {
		return MediaImage{}, false
	}
	widest := sources[len(sources)-1]
	image = MediaImage{
		ID:             a.ID,
		Caption:        text(a.Caption),
		Category:       category.code,
		Width:          widest.Width,
		Height:         widest.Height,
		IsIllustrative: a.IsIllustrative,
		Credit:         CreditFrom(a.CreditAuthor, a.CreditLicense, a.CreditSourceURL),
		Sources:        sources,
	}
	if slot := text(a.Slot); slot != nil && slotPattern.MatchString(*slot) {
		image.Slot = slot
	}
	if color := text(a.PlaceholderColor); color != nil && colorPattern.MatchString(*color) {
		image.PlaceholderColor = color
	}
	// The text alternative is required. Without one from the uploader the image
	// is described by what it shows: its slot, or its category. The file name
	// is never used; it is private and may name a person or a number plate.
	switch alt := text(a.AltText); {
	case alt != nil:
		image.Alt = *alt
	case image.Slot != nil && r.slotLabels[*image.Slot] != "":
		image.Alt = r.slotLabels[*image.Slot]
	default:
		image.Alt = category.alt
	}
	return image, true
}

// GroupMedia arranges images into the gallery of a lot: the five categories in
// their fixed order, empty ones left out, each keeping the order of images. The
// cover is the photograph of the cover slot, or the drawing of the car's side where
// the lot is shown in drawings, or, failing both, the first exterior image.
//
// The cover comes first in its category, so that a gallery opens on it.
func GroupMedia(images []MediaImage) LotMedia {
	media := LotMedia{Groups: []MediaGroup{}, Cover: coverOf(images)}
	for _, category := range mediaCategories {
		group := MediaGroup{Category: category.code, Label: category.label}
		for _, image := range images {
			switch {
			case image.Category != category.code:
			case media.Cover != nil && image.ID == media.Cover.ID:
				group.Images = slices.Insert(group.Images, 0, image)
			default:
				group.Images = append(group.Images, image)
			}
		}
		if len(group.Images) > 0 {
			media.Groups = append(media.Groups, group)
			media.Total += len(group.Images)
		}
	}
	return media
}

// coverOf applies the cover rule to images in gallery order. ListCoverAssets
// applies the same rule in SQL for the cards.
func coverOf(images []MediaImage) *MediaImage {
	var firstExterior, drawing *MediaImage
	for _, image := range images {
		if _, known := categoryOf(image.Category); !known {
			continue
		}
		if image.Slot != nil {
			switch {
			case *image.Slot == CoverSlot && !image.IsIllustrative:
				return &image
			case *image.Slot == DrawingCoverSlot && image.IsIllustrative && drawing == nil:
				drawing = &image
			}
		}
		if firstExterior == nil && image.Category == categoryExterior {
			firstExterior = &image
		}
	}
	if drawing != nil {
		return drawing
	}
	return firstExterior
}

// publishedImages returns the published images of a listing in gallery order.
func (r *Reader) publishedImages(ctx context.Context, q pg.DBTX, listingID uuid.UUID) ([]MediaImage, error) {
	rows, err := store.New(q).ListPublishedAssets(ctx, store.ListPublishedAssetsParams{
		ListingID: listingID,
		SlotOrder: r.slotOrder,
	})
	if err != nil {
		return nil, fmt.Errorf("lotview: reading published images: %w", err)
	}
	images := make([]MediaImage, 0, len(rows))
	for _, row := range rows {
		// The row and Asset have the same fields in the same order; a column
		// added to the query without a place in Asset stops this compiling.
		if image, ok := r.ImageFromAsset(Asset(row)); ok {
			images = append(images, image)
		}
	}
	return images, nil
}

// covers returns the cover image of each listing that has one.
func (r *Reader) covers(ctx context.Context, q pg.DBTX, listingIDs []uuid.UUID) (map[uuid.UUID]MediaImage, error) {
	covers := make(map[uuid.UUID]MediaImage, len(listingIDs))
	if len(listingIDs) == 0 {
		return covers, nil
	}
	rows, err := store.New(q).ListCoverAssets(ctx, store.ListCoverAssetsParams{
		ListingIds:       listingIDs,
		CoverSlot:        CoverSlot,
		DrawingCoverSlot: DrawingCoverSlot,
		SlotOrder:        r.slotOrder,
	})
	if err != nil {
		return nil, fmt.Errorf("lotview: reading cover images: %w", err)
	}
	for _, row := range rows {
		if row.ListingID == nil {
			continue
		}
		image, ok := r.ImageFromAsset(Asset{
			ID:               row.ID,
			Status:           row.Status,
			Visibility:       row.Visibility,
			Category:         row.Category,
			Slot:             row.Slot,
			Derivatives:      row.Derivatives,
			PlaceholderColor: row.PlaceholderColor,
			AltText:          row.AltText,
			Caption:          row.Caption,
			IsIllustrative:   row.IsIllustrative,
			CreditAuthor:     row.CreditAuthor,
			CreditLicense:    row.CreditLicense,
			CreditSourceURL:  row.CreditSourceURL,
		})
		if ok {
			covers[*row.ListingID] = image
		}
	}
	return covers, nil
}

// rendition is one entry of media_assets.derivatives.
type rendition struct {
	Width  int    `json:"w"`
	Height int    `json:"h"`
	Key    string `json:"key"`
	Format string `json:"format"`
}

// sources turns the stored renditions into the contract's sources: one format,
// ascending by width. The column lists them widest first and may hold several
// formats; the format of the widest rendition is the one served. An entry that is
// malformed, or whose key the public bucket cannot address, is dropped.
func (r *Reader) sources(derivatives []byte) []MediaSource {
	if r.blob == nil {
		return nil
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(derivatives, &entries); err != nil {
		return nil
	}
	type candidate struct {
		source MediaSource
		format string
	}
	var candidates []candidate
	for _, entry := range entries {
		var d rendition
		if err := json.Unmarshal(entry, &d); err != nil || d.Width < 1 || d.Height < 1 {
			continue
		}
		address := r.blob.PublicURL(d.Key)
		if address == "" {
			continue
		}
		candidates = append(candidates, candidate{
			source: MediaSource{URL: address, Width: d.Width, Height: d.Height},
			format: d.Format,
		})
	}
	if len(candidates) == 0 {
		return nil
	}
	// Stable, so that of two renditions of one width the first listed wins.
	slices.SortStableFunc(candidates, func(a, b candidate) int { return cmp.Compare(a.source.Width, b.source.Width) })
	widest := candidates[len(candidates)-1].source.Width
	format := candidates[slices.IndexFunc(candidates, func(c candidate) bool { return c.source.Width == widest })].format
	sources := make([]MediaSource, 0, len(candidates))
	for _, c := range candidates {
		if c.format != format {
			continue
		}
		if n := len(sources); n > 0 && sources[n-1].Width == c.source.Width {
			continue
		}
		sources = append(sources, c.source)
	}
	return sources
}

// CreditFrom builds the attribution of an image from the credit_author,
// credit_license and credit_source_url columns of its media asset. It returns nil
// for an image that needs none, which is what a seller's own photograph is. An
// author or a licence alone is still a credit: dropping half an attribution would
// break the licence it exists for. The source is kept only when it is an absolute
// web address, the one kind a reader can follow and the contract accepts.
func CreditFrom(author, license, sourceURL *string) *MediaCredit {
	author, license = text(author), text(license)
	if author == nil && license == nil {
		return nil
	}
	credit := &MediaCredit{}
	if author != nil {
		credit.Author = *author
	}
	if license != nil {
		credit.License = *license
	}
	if source := text(sourceURL); source != nil {
		if u, err := url.Parse(*source); err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") {
			credit.SourceURL = source
		}
	}
	return credit
}

func categoryOf(code string) (category struct{ code, label, alt string }, known bool) {
	for _, c := range mediaCategories {
		if c.code == code {
			return c, true
		}
	}
	return category, false
}
