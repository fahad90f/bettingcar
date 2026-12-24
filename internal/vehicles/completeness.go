package vehicles

import (
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/vehicles/store"
)

// The sections of a listing, as the listing form and the contract's ListingSection
// name them. "terms" is the ninth: it is accepted by the act of submitting and is
// never something a draft is missing.
const (
	sectionAuthority      = "authority"
	sectionIdentification = "identification"
	sectionSpecification  = "specification"
	sectionHistory        = "history"
	sectionPhotos         = "photos"
	sectionCondition      = "condition"
	sectionCollection     = "collection"
	sectionReserve        = "reserve"
	sectionTerms          = "terms"
)

var listingSections = []string{
	sectionAuthority, sectionIdentification, sectionSpecification, sectionHistory,
	sectionPhotos, sectionCondition, sectionCollection, sectionReserve, sectionTerms,
}

// sectionState is the contract's SectionCompleteness.
type sectionState struct {
	Complete bool     `json:"complete"`
	Missing  []string `json:"missing"`
}

// completeness is the contract's ListingCompleteness.
type completeness struct {
	Complete bool `json:"complete"`
	Sections struct {
		Authority      sectionState `json:"authority"`
		Identification sectionState `json:"identification"`
		Specification  sectionState `json:"specification"`
		History        sectionState `json:"history"`
		Photos         sectionState `json:"photos"`
		Condition      sectionState `json:"condition"`
		Collection     sectionState `json:"collection"`
		Reserve        sectionState `json:"reserve"`
	} `json:"sections"`
}

// assessment is what a listing still needs before it can be submitted: by section
// for the form, and as one field error per thing to correct for the refusal.
type assessment struct {
	completeness completeness
	errors       []apperr.FieldError
}

// assessor collects what is missing while the rules run.
type assessor struct {
	missing map[string][]string
	errors  []apperr.FieldError
}

// need records one thing a section lacks. name is the property or photo slot, as
// it appears in a field error after the section.
func (a *assessor) need(section, name, code, message string) {
	a.missing[section] = append(a.missing[section], name)
	a.errors = append(a.errors, apperr.Field(section+"."+name, code, message))
}

func (a *assessor) section(name string) sectionState {
	missing := a.missing[name]
	if missing == nil {
		missing = []string{}
	}
	return sectionState{Complete: len(missing) == 0, Missing: missing}
}

func (a *assessor) result() assessment {
	var c completeness
	c.Sections.Authority = a.section(sectionAuthority)
	c.Sections.Identification = a.section(sectionIdentification)
	c.Sections.Specification = a.section(sectionSpecification)
	c.Sections.History = a.section(sectionHistory)
	c.Sections.Photos = a.section(sectionPhotos)
	c.Sections.Condition = a.section(sectionCondition)
	c.Sections.Collection = a.section(sectionCollection)
	c.Sections.Reserve = a.section(sectionReserve)
	c.Complete = len(a.errors) == 0
	return assessment{completeness: c, errors: a.errors}
}

// publicTextsOf lists the free texts of a listing that the lot page publishes.
func publicTextsOf(l store.Listing) []publicText {
	return []publicText{
		{sectionAuthority, "ownership_notes", "The ownership notes", l.OwnershipNotes},
		{sectionHistory, "service_history_summary", "The service history", l.ServiceHistorySummary},
		{sectionHistory, "seller_description", "Your description", l.SellerDescription},
		{sectionHistory, "known_faults_summary", "The known faults", l.KnownFaultsSummary},
		{sectionCollection, "viewing_notes", "The viewing notes", l.ViewingNotes},
	}
}

// evidenceTextsOf lists the free texts of what is attached to a listing: its
// findings, disclosures and service records, which the lot page publishes too. The
// field of each is its place in the list the seller sends, such as
// "findings.0.description".
func evidenceTextsOf(rel *related) []publicText {
	var texts []publicText
	add := func(section, list string, i int, field, label string, value *string) {
		texts = append(texts, publicText{section, fmt.Sprintf("%s.%d.%s", list, i, field), label, value})
	}
	for i := range rel.disclosures {
		d := &rel.disclosures[i]
		add(sectionHistory, "disclosures", i, "description", fmt.Sprintf("Disclosure %d", i+1), &d.Description)
	}
	for i := range rel.records {
		r := &rel.records[i]
		label := fmt.Sprintf("Service record %d", i+1)
		add(sectionHistory, "service_records", i, "summary", label, &r.Summary)
		add(sectionHistory, "service_records", i, "provider", label, r.Provider)
	}
	for i := range rel.findings {
		f := &rel.findings[i]
		label := fmt.Sprintf("Finding %d", f.Seq)
		add(sectionCondition, "findings", i, "area", label, &f.Area)
		add(sectionCondition, "findings", i, "finding", label, &f.Finding)
		add(sectionCondition, "findings", i, "description", label, f.Description)
	}
	return texts
}

// assess applies the rules of a complete listing to a draft and what is attached
// to it. It decides nothing that is only known at the moment of submission, such
// as a second active listing of the same vehicle.
func (m *Module) assess(l store.Listing, rel *related) assessment {
	a := &assessor{missing: map[string][]string{}}
	contacts := map[string]contactFinding{}
	for _, finding := range findContactDetails(publicTextsOf(l)) {
		contacts[finding.field] = finding
	}
	// A published text must not carry a way to deal outside the platform.
	refuse := func(finding contactFinding) {
		a.need(finding.section, finding.field, "contact_details",
			finding.label+" contains "+finding.kind+". Contact details cannot be published: buyers reach you through the platform.")
	}
	contact := func(field string) {
		if finding, found := contacts[field]; found {
			refuse(finding)
		}
	}
	evidence := findContactDetails(evidenceTextsOf(rel.fromSeller()))
	contactInEvidence := func(section string) {
		for _, finding := range evidence {
			if finding.section == section {
				refuse(finding)
			}
		}
	}

	// Authority: who sells, by what right, and the document that shows it.
	if l.AuthorityToSell == nil {
		a.need(sectionAuthority, "authority_to_sell", "required", "Say in what capacity you are selling the vehicle.")
	}
	contact("ownership_notes")
	m.needDocument(a, rel, purposeOwnershipDocument, "ownership_document",
		"Upload the ownership document: the registration book, smart card or transfer letter.",
		"The ownership document is still being checked. Try again in a moment.")
	if l.AuthorityToSell != nil && *l.AuthorityToSell == "authorised_agent" {
		m.needDocument(a, rel, purposeAuthorityDocument, "authority_document",
			"Upload the owner's written authority for you to sell the vehicle.",
			"The owner's authority is still being checked. Try again in a moment.")
	}

	// Identification.
	if l.VINHmac == nil {
		a.need(sectionIdentification, "chassis_number", "required", "Enter the chassis number. Only its last six characters are published.")
	}
	if l.RegistrationStatus == nil {
		a.need(sectionIdentification, "registration_status", "required", "Say whether the vehicle is registered.")
	} else if *l.RegistrationStatus == "registered" && l.RegistrationNoHmac == nil {
		a.need(sectionIdentification, "registration_number", "required", "Enter the registration number. It is never published.")
	}

	// Specification: what the lot page never shows as unknown.
	specification := []struct {
		name    string
		present bool
		message string
	}{
		{"make", l.Make != nil, "Enter the make."},
		{"model", l.Model != nil, "Enter the model."},
		{"year", l.ModelYear != nil, "Enter the model year."},
		{"body_type", l.BodyType != nil, "Choose the body type."},
		{"fuel_type", l.FuelType != nil, "Choose the fuel type."},
		{"transmission", l.Transmission != nil, "Choose the transmission."},
		{"exterior_color", l.ExteriorColor != nil, "Enter the exterior colour."},
		{"mileage_km", l.MileageKm != nil, "Enter the odometer reading in kilometres."},
	}
	for _, fact := range specification {
		if !fact.present {
			a.need(sectionSpecification, fact.name, "required", fact.message)
		}
	}

	// History: the two declarations, and a disclosure behind each "declared".
	if l.AccidentHistory == nil {
		a.need(sectionHistory, "accident_history", "required", "Declare the accident history, or say that you do not know it.")
	} else if *l.AccidentHistory == "declared" && !rel.hasDisclosure("accident") {
		a.need(sectionHistory, "disclosures.accident", "required", "You declared an accident. Describe it in a disclosure of that kind.")
	}
	if l.LienStatus == nil {
		a.need(sectionHistory, "lien_status", "required", "Declare whether the vehicle is under a lien, or say that you do not know.")
	} else if *l.LienStatus == "declared" && !rel.hasDisclosure("lien") {
		a.need(sectionHistory, "disclosures.lien", "required", "You declared a lien. Describe it in a disclosure of that kind.")
	}
	contact("service_history_summary")
	contact("seller_description")
	contact("known_faults_summary")
	contactInEvidence(sectionHistory)

	// Photos: a processed photograph in every required slot.
	reported := map[uuid.UUID]bool{}
	for _, slot := range m.deps.Market.RequiredPhotoSlots() {
		usable, inFlight := false, false
		for _, row := range rel.assets {
			asset := row.MediaAsset
			if asset.Purpose != purposeListingPhoto || asset.Slot == nil || *asset.Slot != slot.Code || assetGone(asset) {
				continue
			}
			switch {
			case assetUsable(asset):
				usable = true
			case assetInFlight(asset):
				inFlight = true
				reported[asset.ID] = true
			}
		}
		switch {
		case usable:
		case inFlight:
			a.need(sectionPhotos, slot.Code, "processing", "The photograph \""+slot.Label+"\" is still being processed. Try again in a moment.")
		default:
			a.need(sectionPhotos, slot.Code, "required", "Add the photograph \""+slot.Label+"\". "+slot.Guidance)
		}
	}
	// Nothing is reviewed while a file is still being checked.
	for _, row := range rel.assets {
		asset := row.MediaAsset
		if assetInFlight(asset) && !reported[asset.ID] &&
			asset.Purpose != purposeOwnershipDocument && asset.Purpose != purposeAuthorityDocument {
			a.need(sectionPhotos, "uploads", "processing", "An upload is still being checked. Try again in a moment.")
			break
		}
	}

	// Condition: every photograph a finding of the seller's points at must be usable.
	assets := rel.assetsByID()
	for i, finding := range rel.findings {
		if finding.Source != sourceSellerStatement {
			continue
		}
		for _, reference := range []struct {
			name string
			id   *uuid.UUID
		}{{"closeup_asset_id", finding.CloseupAssetID}, {"context_asset_id", finding.ContextAssetID}} {
			if reference.id == nil {
				continue
			}
			name := fmt.Sprintf("findings.%d.%s", i, reference.name)
			asset, found := assets[*reference.id]
			switch {
			case !found || assetGone(asset):
				a.need(sectionCondition, name, "asset_not_usable", "The photograph of finding "+fmt.Sprint(finding.Seq)+" was removed or refused. Choose another, or leave it out.")
			case !assetUsable(asset):
				a.need(sectionCondition, name, "processing", "The photograph of finding "+fmt.Sprint(finding.Seq)+" is still being processed. Try again in a moment.")
			}
		}
	}
	contactInEvidence(sectionCondition)

	// Collection.
	if l.PickupCity == nil {
		a.need(sectionCollection, "pickup_city", "required", "Enter the city where the vehicle is collected.")
	}
	if l.PickupAddressPrivate == nil {
		a.need(sectionCollection, "pickup_address", "required", "Enter the pickup address. It is shared with the buyer only after payment.")
	}
	contact("viewing_notes")

	// Reserve.
	switch {
	case l.ReserveChoice == nil:
		a.need(sectionReserve, "reserve_choice", "required", "Choose whether the vehicle sells with or without a reserve.")
	case *l.ReserveChoice == "reserve" && l.ReserveMinor == nil:
		a.need(sectionReserve, "reserve", "required", "Enter the reserve, or choose to sell without one.")
	case *l.ReserveChoice == "reserve" && l.ProposedOpeningMinor != nil && *l.ReserveMinor < *l.ProposedOpeningMinor:
		a.need(sectionReserve, "reserve", "below_opening_bid", "The reserve cannot be lower than the opening bid you propose.")
	}
	return a.result()
}

// needDocument requires a private document of the given purpose that has passed
// its checks.
func (m *Module) needDocument(a *assessor, rel *related, purpose, name, missing, processing string) {
	usable, inFlight := false, false
	for _, row := range rel.assets {
		asset := row.MediaAsset
		if asset.Purpose != purpose || assetGone(asset) {
			continue
		}
		switch {
		case assetUsable(asset):
			usable = true
		case assetInFlight(asset):
			inFlight = true
		}
	}
	switch {
	case usable:
	case inFlight:
		a.need(sectionAuthority, name, "processing", processing)
	default:
		a.need(sectionAuthority, name, "required", missing)
	}
}

// incompleteDetail is the sentence of a listing_incomplete problem.
func incompleteDetail(count int) string {
	if count == 1 {
		return "One thing needs your attention before this listing can go ahead."
	}
	return strings.ToUpper(numberWord(count)[:1]) + numberWord(count)[1:] + " things need your attention before this listing can go ahead."
}

func numberWord(n int) string {
	words := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}
	if n >= 0 && n < len(words) {
		return words[n]
	}
	return fmt.Sprint(n)
}

// incomplete builds the listing_incomplete problem: 422 on submission, 409 on the
// preview, the one code the contract lets travel under two statuses.
func incomplete(status int, result assessment) *apperr.Error {
	problem := apperr.New(codeListingIncomplete, status, incompleteDetail(len(result.errors)))
	problem.Fields = result.errors
	return problem.WithExtra("completeness", result.completeness)
}
