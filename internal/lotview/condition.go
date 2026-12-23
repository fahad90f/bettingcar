package lotview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/lotview/store"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// checklistResults are the results a checklist line may carry in the contract.
var checklistResults = map[string]bool{"pass": true, "advisory": true, "fail": true, "not_inspected": true}

// condition builds the Condition index of a listing and the records around it.
// images are the listing's published images: a finding can show nothing else.
func (r *Reader) condition(ctx context.Context, q pg.DBTX, listingID uuid.UUID, images []MediaImage) (LotCondition, error) {
	queries := store.New(q)
	condition := LotCondition{
		Findings:       []ConditionFinding{},
		Disclosures:    []Disclosure{},
		ServiceRecords: []ServiceRecord{},
	}

	findings, err := queries.ListFindings(ctx, listingID)
	if err != nil {
		return LotCondition{}, fmt.Errorf("lotview: reading findings: %w", err)
	}
	published := make(map[uuid.UUID]MediaImage, len(images))
	for _, image := range images {
		published[image.ID] = image
	}
	for _, row := range findings {
		condition.Findings = append(condition.Findings, findingFromRow(row, published))
	}

	inspection, err := queries.GetLatestInspection(ctx, listingID)
	switch {
	case err == nil:
		condition.Inspection = inspectionFromRow(inspection)
	case !errors.Is(err, pgx.ErrNoRows):
		return LotCondition{}, fmt.Errorf("lotview: reading the inspection: %w", err)
	}

	disclosures, err := queries.ListDisclosures(ctx, listingID)
	if err != nil {
		return LotCondition{}, fmt.Errorf("lotview: reading disclosures: %w", err)
	}
	for _, row := range disclosures {
		d := Disclosure{Kind: row.Kind, Description: row.Description, Source: row.Source}
		if row.OccurredOn != nil {
			on := DateOf(*row.OccurredOn)
			d.OccurredOn = &on
		}
		condition.Disclosures = append(condition.Disclosures, d)
	}

	records, err := queries.ListServiceRecords(ctx, listingID)
	if err != nil {
		return LotCondition{}, fmt.Errorf("lotview: reading service records: %w", err)
	}
	for _, row := range records {
		s := ServiceRecord{
			OdometerKM: number(row.OdometerKm),
			Provider:   text(row.Provider),
			Summary:    row.Summary,
			Source:     row.Source,
		}
		if row.ServicedOn != nil {
			on := DateOf(*row.ServicedOn)
			s.ServicedOn = &on
		}
		condition.ServiceRecords = append(condition.ServiceRecords, s)
	}
	return condition, nil
}

// findingFromRow resolves a finding's photographs against the published images of
// its own listing. A close-up that is not among them (awaiting review, taken down,
// or not this listing's) is not shown, and the finding then says that no
// photograph is provided rather than leaving a gap the reader has to interpret.
func findingFromRow(row store.ListFindingsRow, published map[uuid.UUID]MediaImage) ConditionFinding {
	finding := ConditionFinding{
		Seq:            int(row.Seq),
		Area:           row.Area,
		Finding:        row.Finding,
		Severity:       row.Severity,
		Description:    text(row.Description),
		Source:         row.Source,
		EvidenceStatus: EvidenceNotProvided,
	}
	if image, ok := lookup(published, row.CloseupAssetID); ok {
		finding.Closeup = &image
		finding.EvidenceStatus = EvidencePhotographed
	}
	if image, ok := lookup(published, row.ContextAssetID); ok {
		finding.Context = &image
		// A marker is a place on the context image; without the image it points
		// at nothing.
		if row.MarkerX != nil && row.MarkerY != nil {
			finding.Marker = &FindingMarker{X: unit(*row.MarkerX), Y: unit(*row.MarkerY)}
		}
	}
	return finding
}

func lookup(published map[uuid.UUID]MediaImage, id *uuid.UUID) (MediaImage, bool) {
	if id == nil {
		return MediaImage{}, false
	}
	image, ok := published[*id]
	return image, ok
}

// unit keeps a fraction of an image inside the image.
func unit(v float64) float64 {
	return min(max(v, 0), 1)
}

// inspectionFromRow publishes an inspection: the organisation, the date, the
// summary and the checklist. The row has no inspector's name to publish.
func inspectionFromRow(row store.GetLatestInspectionRow) *Inspection {
	return &Inspection{
		Source:       row.Source,
		InspectorOrg: text(row.InspectorOrg),
		InspectedOn:  DateOf(row.InspectedOn),
		Summary:      text(row.Summary),
		OverallGrade: text(row.OverallGrade),
		Checklist:    checklistFrom(row.Checklist),
	}
}

// checklistFrom decodes the stored checklist. Only the four members the contract
// names are read, so a key someone adds to the column later is not published by
// accident, and a line that could not be shown as the contract describes it (no
// section, no item, an unknown result) is left out.
func checklistFrom(raw []byte) []ChecklistItem {
	items := []ChecklistItem{}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return items
	}
	for _, entry := range entries {
		var line struct {
			Section string  `json:"section"`
			Item    string  `json:"item"`
			Result  string  `json:"result"`
			Note    *string `json:"note"`
		}
		if err := json.Unmarshal(entry, &line); err != nil {
			continue
		}
		line.Section, line.Item = strings.TrimSpace(line.Section), strings.TrimSpace(line.Item)
		if line.Section == "" || line.Item == "" || !checklistResults[line.Result] {
			continue
		}
		items = append(items, ChecklistItem{Section: line.Section, Item: line.Item, Result: line.Result, Note: text(line.Note)})
	}
	return items
}

// verificationLabels returns the checks completed for a listing with their
// published definitions, in the order of the market configuration. A check without
// a definition is not shown: a label means only what its definition says.
func (r *Reader) verificationLabels(ctx context.Context, q pg.DBTX, listingID uuid.UUID) ([]VerificationLabel, error) {
	rows, err := store.New(q).ListVerifications(ctx, listingID)
	if err != nil {
		return nil, fmt.Errorf("lotview: reading verifications: %w", err)
	}
	labels := make([]VerificationLabel, 0, len(rows))
	for _, definition := range r.market.VerificationLabels {
		for _, row := range rows {
			if row.Code == definition.Code {
				labels = append(labels, VerificationLabel{
					Code:         definition.Code,
					Label:        definition.Label,
					Covers:       definition.Covers,
					DoesNotCover: definition.DoesNotCover,
					VerifiedAt:   row.VerifiedAt.UTC(),
				})
			}
		}
	}
	return labels, nil
}
