package media

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"
)

// What the tests in package media_test reach of the package's internals.

var (
	ErrUnknownType   = errUnknownType
	ErrDamaged       = errDamaged
	ErrTooManyPixels = errTooManyPixels
	ErrAnimated      = errAnimated
	ErrUndecodable   = errUndecodable

	EICARSignature    = eicarSignature
	JPEGOrientation   = jpegOrientation
	SanitiseFilename  = sanitiseFilename
	WithExtension     = withExtension
	ContainsContact   = containsContactDetails
	ParseClamReply    = parseClamReply
	RenditionWidths   = renditionWidths
	QuarantinePrefix  = quarantinePrefix
	OriginalsPrefix   = originalsPrefix
	MaxImagePixels    = maxImagePixels
	MaxImageSide      = maxImageSide
	ReservationTTL    = reservationTTL
	ReservationGrace  = reservationGrace
	RefusedRetention  = refusedRetention
	AccessTTL         = accessTTL
	ActionRetention   = actionRetentionPurged
	MaxListingFiles   = maxListingFiles
	ReasonInfected    = reasonInfected
	ReasonUndecodable = reasonUndecodable
)

// Inspect is inspect with its result spread out.
func Inspect(r io.Reader) (contentType string, width, height int, err error) {
	found, err := inspect(r, nil)
	return found.contentType, found.width, found.height, err
}

// Rendition is one rendition of RenderImage.
type Rendition struct {
	Width, Height int
	Data          []byte
}

// RenderImage is renderImage with exported results, narrowest rendition first.
func RenderImage(data []byte, contentType string, boxes []Box) (width, height int, placeholder string, renditions []Rendition, err error) {
	out, err := renderImage(data, contentType, boxes)
	for _, r := range out.renditions {
		renditions = append(renditions, Rendition{Width: r.width, Height: r.height, Data: r.data})
	}
	return out.width, out.height, out.placeholder, renditions, err
}

// PlanRenditions returns the sizes of planRenditions as pairs.
func PlanRenditions(width, height int) [][2]int {
	var plan [][2]int
	for _, s := range planRenditions(width, height) {
		plan = append(plan, [2]int{s.width, s.height})
	}
	return plan
}

// PurposeLimits returns what the table of purposes says about one of them.
func PurposeLimits(purpose string) (maxBytes int64, limit int, types []string) {
	rule := purposes[purpose]
	return rule.maxBytes, rule.limit, rule.types
}

// Sweep runs the periodic sweep once.
func (m *Module) Sweep(ctx context.Context) (SweepResult, error) { return m.sweep(ctx) }

// ProcessAsset runs the processing job of one asset.
func (m *Module) ProcessAsset(ctx context.Context, id uuid.UUID) error {
	return m.processAsset(ctx, id)
}

// ScannerEngine names the scanner the module was built with.
func (m *Module) ScannerEngine() string { return m.scanner.Engine() }

// ClamScanTimeout is the bound of one clamd scan.
const ClamScanTimeout time.Duration = clamScanTimeout
