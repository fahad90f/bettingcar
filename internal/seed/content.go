package seed

// What the inventory does not say: the seller's words, the service history, the
// disclosures and the inspections of each demo vehicle. The rules for this text
// are those of the product: plain and specific, a fact is stated by whoever knows
// it, and what nobody knows is said to be unknown. Every organisation named here is
// invented.

// vehicleText is what is written about one vehicle.
type vehicleText struct {
	// statement, faults, service and ownership are the seller's words.
	statement string
	faults    string
	service   string
	ownership string
	// viewing says when the vehicle can be seen; "" means it cannot be viewed.
	viewing string
	// accident and lien are the two declarations ("none_declared", "declared",
	// "unknown").
	accident string
	lien     string

	disclosures []disclosureText
	services    []serviceText
	inspection  *inspectionText
	// chassisMatched and registrationNote add the two optional labels.
	chassisMatched   bool
	registrationNote string
}

type disclosureText struct {
	kind string
	// on is the day it happened, "2024-08-14", or "" when it is not known.
	on     string
	text   string
	source string
}

type serviceText struct {
	// daysAgo is counted back from the day the listing was submitted.
	daysAgo  int
	km       int
	provider string
	summary  string
	source   string
}

type inspectionText struct {
	summary string
	grade   string
	// notes changes lines of the standard checklist, by item.
	notes map[string]checkResult
}

type checkResult struct {
	result string
	note   string
}

const (
	bySeller     = "seller_statement"
	byInspection = "independent_inspection"
	byDocument   = "document_seen"

	inspectionOrg = "Demo Vehicle Inspections"
	inspectorName = "Demo inspector"
)

// checklistTemplate is what the invented inspector examines on every vehicle.
var checklistTemplate = []struct{ section, item string }{
	{"Exterior", "Body panels and gaps"},
	{"Exterior", "Paint depth, all panels"},
	{"Exterior", "Glass and mirrors"},
	{"Exterior", "Lights and indicators"},
	{"Wheels and brakes", "Tyre tread and age"},
	{"Wheels and brakes", "Wheel rims"},
	{"Wheels and brakes", "Brake pads and discs"},
	{"Engine bay", "Cold start and idle"},
	{"Engine bay", "Oil and coolant leaks"},
	{"Engine bay", "Battery and charging"},
	{"Underbody", "Structure and sills"},
	{"Underbody", "Suspension and steering joints"},
	{"Interior", "Seats and seat belts"},
	{"Interior", "Air conditioning"},
	{"Interior", "Warning lights and electrics"},
	{"Road test", "Gearbox and clutch"},
	{"Road test", "Braking in a straight line"},
	{"Road test", "Noises and vibration"},
}

var lotTexts = map[int]vehicleText{
	15: {
		statement: "Dealer stock, taken in part exchange in Rawalpindi. The engine, gearbox and air conditioning work. The spare wheel and jack are in the boot. There is one key.",
		faults:    "Scuff on the front bumper. Small dent in the right front door.",
		service:   "The previous owner kept receipts for oil and filter changes. No dealership service book came with the car.",
		ownership: "Two registered owners before it became dealer stock.",
		viewing:   "By appointment at the dealer's yard in Rawalpindi, Monday to Saturday.",
		accident:  "none_declared", lien: "none_declared",
		services: []serviceText{
			{daysAgo: 48, km: 84100, provider: "Workshop in Rawalpindi", summary: "Engine oil and oil filter changed.", source: byDocument},
			{daysAgo: 210, km: 79600, provider: "Workshop in Rawalpindi", summary: "Front brake pads replaced.", source: byDocument},
		},
		inspection: &inspectionText{
			summary: "Runs and drives as expected for its age. One small dent and one scuffed bumper were recorded. No repainted panel was found.",
			grade:   "Good for its age",
			notes: map[string]checkResult{
				"Body panels and gaps": {"advisory", "Small dent in the right front door."},
				"Tyre tread and age":   {"advisory", "Tyres are from 2021 with about 4 mm of tread."},
			},
		},
		chassisMatched: true,
	},
	16: {
		statement: "I bought this Swift new in 2018 and have driven it in Gujranwala since. It starts, drives and stops normally. The original toolkit and the spare key are with it.",
		faults:    "Scuff on the rear bumper from a parking wall.",
		service:   "Serviced every 5,000 km, first at the dealership and since 2022 at a local workshop.",
		ownership: "One owner from new.",
		viewing:   "Evenings after 17:00 in Gujranwala, by appointment.",
		accident:  "none_declared", lien: "none_declared",
		services: []serviceText{
			{daysAgo: 35, km: 71500, provider: "Workshop in Gujranwala", summary: "Engine oil, oil filter and air filter changed.", source: bySeller},
			{daysAgo: 160, km: 66400, provider: "Workshop in Gujranwala", summary: "Automatic gearbox fluid changed.", source: bySeller},
		},
		registrationNote: "Looked up in the Punjab excise online record. Make, model and year matched the listing.",
	},
	18: {
		statement: "Used for the daily drive to work in Lahore. I am the first owner and I am selling because I have bought a larger car. Two keys and the owner's manual are with it.",
		faults:    "Stone chips on the front bumper, a small dent in the left front door and a light stain on the rear seat.",
		service:   "Serviced at the authorised dealership up to 50,000 km and at a workshop near my home after that.",
		ownership: "One owner from new.",
		viewing:   "Weekends in Lahore, by appointment.",
		accident:  "none_declared", lien: "none_declared",
		services: []serviceText{
			{daysAgo: 40, km: 57800, provider: "Workshop in Lahore", summary: "Engine oil and filters changed, wheels balanced.", source: bySeller},
			{daysAgo: 250, km: 50100, provider: "Authorised dealership, Lahore", summary: "50,000 km service: transmission fluid, brake fluid and coolant.", source: byDocument},
		},
		inspection: &inspectionText{
			summary: "No structural damage was found. Paint readings were even on every panel. The dent in the left front door does not reach the edge of the panel.",
			grade:   "Good",
			notes: map[string]checkResult{
				"Body panels and gaps": {"advisory", "Small dent in the left front door."},
			},
		},
		chassisMatched:   true,
		registrationNote: "Looked up in the Punjab excise online record. Make, model and year matched the listing.",
	},
	19: {
		statement: "Dealer stock. The truck carried farm supplies near Multan before we bought it. Four-wheel drive engages in high and low range. The load bed has marks from use and no liner.",
		faults:    "Scratches in the load bed. Paint touch-up on the right rear wheel arch.",
		service:   "Invoices from the previous owner cover the last three services. Earlier work is not documented.",
		ownership: "Two registered owners.",
		viewing:   "By appointment in Multan, Monday to Saturday.",
		accident:  "none_declared", lien: "none_declared",
		disclosures: []disclosureText{
			{kind: "repair", text: "The windscreen was replaced with glass that is not from the manufacturer. The inspector saw no sign of a leak around it.", source: byInspection},
		},
		services: []serviceText{
			{daysAgo: 30, km: 109100, provider: "Workshop in Multan", summary: "Engine oil, diesel filter and air filter changed.", source: byDocument},
			{daysAgo: 190, km: 101200, provider: "Workshop in Multan", summary: "Rear brake shoes and front pads replaced.", source: byDocument},
			{daysAgo: 380, km: 93500, provider: "Workshop in Multan", summary: "Transmission and differential oils changed.", source: byDocument},
		},
		inspection: &inspectionText{
			summary: "A working pickup in serviceable order. The touch-up on the right rear arch is cosmetic. The replacement windscreen is not original glass.",
			grade:   "Good for its use",
			notes: map[string]checkResult{
				"Paint depth, all panels": {"advisory", "Touch-up on the right rear wheel arch."},
				"Glass and mirrors":       {"advisory", "Windscreen replaced with non-original glass."},
				"Structure and sills":     {"pass", "Chassis rails straight, surface marks only."},
			},
		},
		chassisMatched:   true,
		registrationNote: "Looked up in the Punjab excise online record. Make, model and year matched the listing.",
	},
	21: {
		statement: "Dealer stock, imported in 2017 and used in Karachi since. The car has its original audio system and both keys. We have not replaced any major part.",
		faults:    "Kerb rash on the front right alloy wheel. The trim on the driver's door card is lifting at the lower edge.",
		service:   "Service invoices from an independent specialist in Karachi are available for 2023 to 2025.",
		ownership: "Two registered owners in Pakistan.",
		viewing:   "By appointment at our Karachi showroom.",
		accident:  "none_declared", lien: "none_declared",
		disclosures: []disclosureText{
			{kind: "import_history", on: "2017-03-01", text: "Imported used and first registered in Sindh in 2017. The import papers are with the car.", source: bySeller},
		},
		services: []serviceText{
			{daysAgo: 60, km: 70400, provider: "Independent specialist, Karachi", summary: "Engine oil, oil filter and cabin filter changed.", source: byDocument},
			{daysAgo: 300, km: 64800, provider: "Independent specialist, Karachi", summary: "Front brake discs and pads replaced.", source: byDocument},
		},
		registrationNote: "Looked up in the Sindh excise online record. Make, model and year matched the listing.",
	},
	22: {
		statement: "An old car that still runs. I used it around Hyderabad for errands. The air conditioning does not cool, the left sill has rust and the bonnet has been repainted. Sold as it stands.",
		faults:    "Air conditioning not cooling. Surface rust on the left sill. Bonnet repainted by an earlier owner.",
		service:   "Oil changed by me about twice a year. I have no invoices.",
		ownership: "Three registered owners. I am the third.",
		viewing:   "Mornings in Hyderabad, by appointment.",
		accident:  "unknown", lien: "none_declared",
		disclosures: []disclosureText{
			{kind: "repaint", text: "The bonnet was repainted before I bought the car. I do not know why.", source: bySeller},
		},
		services: []serviceText{
			{daysAgo: 75, km: 142500, provider: "", summary: "Engine oil changed at home.", source: bySeller},
		},
	},
	23: {
		statement: "Bought new in 2021. My sister and I shared it in Lahore. The reversing camera, both keys and the owner's manual are with the car.",
		faults:    "Scuff on the rear bumper.",
		service:   "Serviced at the authorised dealership every 5,000 to 7,000 km. The service book is stamped.",
		ownership: "One owner from new.",
		viewing:   "Weekday evenings in Lahore, by appointment.",
		accident:  "none_declared", lien: "none_declared",
		services: []serviceText{
			{daysAgo: 25, km: 47100, provider: "Authorised dealership, Lahore", summary: "Engine oil and filter changed, tyres rotated.", source: byDocument},
			{daysAgo: 170, km: 41800, provider: "Authorised dealership, Lahore", summary: "40,000 km service with transmission fluid.", source: byDocument},
		},
		inspection: &inspectionText{
			summary: "No repainted panel and no structural damage. The front left tyre is close to its wear limit and needs replacing.",
			grade:   "Good",
			notes: map[string]checkResult{
				"Tyre tread and age":   {"advisory", "Front left tyre worn to about 3 mm; the others have about 5 mm."},
				"Body panels and gaps": {"advisory", "Scuff on the rear bumper."},
			},
		},
		chassisMatched:   true,
		registrationNote: "Looked up in the Punjab excise online record. Make, model and year matched the listing.",
	},
	24: {
		statement: "I bought this Civic new in Lahore in 2022 and have driven it since, mostly on the motorway. It has never carried commercial loads. Both keys, the owner's manual and the stamped service book are with the car. The tyre inflator is missing from the tool kit.",
		faults:    "Stone chips on the lower lip of the front bumper, kerb rash on the right front wheel and an incomplete tool kit. The rear bumper was repainted on its right corner after a parking scrape in 2024.",
		service:   "Serviced at the authorised dealership in Lahore every 5,000 km. The last service was at 37,900 km.",
		ownership: "One owner from new. The registration book is in my name.",
		viewing:   "Lahore, Tuesday to Saturday between 11:00 and 17:00, by appointment.",
		accident:  "declared", lien: "none_declared",
		disclosures: []disclosureText{
			{kind: "accident", on: "2024-06-18", text: "Another car scraped the right corner of the rear bumper in a parking area. No other panel was damaged and no airbag deployed.", source: bySeller},
			{kind: "repaint", on: "2024-06-27", text: "The right corner of the rear bumper was repaired and repainted. Paint depth readings on the metal panels next to it are original.", source: byInspection},
		},
		services: []serviceText{
			{daysAgo: 28, km: 37900, provider: "Authorised dealership, Lahore", summary: "Engine oil, oil filter and cabin filter changed. Brakes checked.", source: byDocument},
			{daysAgo: 176, km: 33100, provider: "Authorised dealership, Lahore", summary: "Engine oil and filter changed, wheels aligned.", source: byDocument},
			{daysAgo: 341, km: 28000, provider: "Authorised dealership, Lahore", summary: "Transmission fluid and engine oil changed.", source: byDocument},
			{daysAgo: 520, km: 22900, provider: "Authorised dealership, Lahore", summary: "20,000 km service with brake fluid.", source: bySeller},
		},
		inspection: &inspectionText{
			summary: "The car drives without noise or vibration and no fault codes were stored. The right corner of the rear bumper has been refinished. The scratch on the left rear door goes through the clear coat and not to metal. The chip in the windscreen is outside the sweep of the wipers.",
			grade:   "Good",
			notes: map[string]checkResult{
				"Body panels and gaps":         {"advisory", "Paint scratch of about 12 cm on the left rear door."},
				"Paint depth, all panels":      {"advisory", "Rear bumper, right corner: consistent with a refinished panel."},
				"Glass and mirrors":            {"advisory", "Small chip in the windscreen, outside the wiper sweep."},
				"Wheel rims":                   {"advisory", "Kerb rash on the right front wheel."},
				"Seats and seat belts":         {"pass", "Light wear on the driver's seat bolster. All belts retract and lock."},
				"Tyre tread and age":           {"pass", "5 to 6 mm on all four tyres."},
				"Warning lights and electrics": {"pass", "No fault codes stored."},
			},
		},
		chassisMatched:   true,
		registrationNote: "Looked up in the Punjab excise online record. Make, model and year matched the listing.",
	},
	29: {
		statement: "Family car used in Rawalpindi. The automated gearbox changes normally. I am the second owner and have had it since 2021.",
		faults:    "Dent in the rear left door. Front bumper repainted.",
		service:   "Serviced at a workshop in Rawalpindi. I have receipts since 2021.",
		ownership: "Two registered owners.",
		viewing:   "Rawalpindi, evenings and Sundays, by appointment.",
		accident:  "none_declared", lien: "none_declared",
		disclosures: []disclosureText{
			{kind: "repaint", on: "2023-02-11", text: "The front bumper was repainted because its paint had faded and peeled.", source: bySeller},
		},
		services: []serviceText{
			{daysAgo: 33, km: 60900, provider: "Workshop in Rawalpindi", summary: "Engine oil and filter changed.", source: bySeller},
			{daysAgo: 145, km: 56200, provider: "Workshop in Rawalpindi", summary: "Spark plugs and air filter replaced.", source: bySeller},
		},
		registrationNote: "Looked up in the Islamabad excise online record. Make, model and year matched the listing.",
	},
	31: {
		statement: "Dealer stock, bought from its first owner in Karachi. The sunroof, the cruise control and the reversing camera work. Two keys are with the car.",
		faults:    "Hairline scratch on the infotainment screen.",
		service:   "The dealership service book is stamped up to 50,000 km.",
		ownership: "One registered owner before it became dealer stock.",
		viewing:   "By appointment at our Karachi showroom.",
		accident:  "none_declared", lien: "none_declared",
		services: []serviceText{
			{daysAgo: 52, km: 50300, provider: "Authorised dealership, Karachi", summary: "50,000 km service: engine oil, filters and brake fluid.", source: byDocument},
			{daysAgo: 230, km: 44700, provider: "Authorised dealership, Karachi", summary: "Engine oil and filter changed.", source: byDocument},
		},
		inspection: &inspectionText{
			summary: "No repainted panel and no structural damage. The scratch on the right rear quarter panel is in the clear coat.",
			grade:   "Good",
			notes: map[string]checkResult{
				"Body panels and gaps": {"advisory", "Paint scratch on the right rear quarter panel."},
			},
		},
		chassisMatched:   true,
		registrationNote: "Looked up in the Sindh excise online record. Make, model and year matched the listing.",
	},
	33: {
		statement: "Dealer stock. One family used it in Islamabad. The panoramic roof opens and closes; its blind is slow to retract. All-wheel drive works.",
		faults:    "Kerb rash on the left front alloy wheel. The blind of the panoramic roof is slow to retract.",
		service:   "Dealership service book up to 70,000 km.",
		ownership: "One registered owner before it became dealer stock.",
		viewing:   "Islamabad, by appointment, Monday to Saturday.",
		accident:  "none_declared", lien: "none_declared",
		services: []serviceText{
			{daysAgo: 44, km: 74100, provider: "Workshop in Islamabad", summary: "Engine oil and filter changed.", source: bySeller},
			{daysAgo: 150, km: 70200, provider: "Authorised dealership, Islamabad", summary: "70,000 km service: gearbox fluid, spark plugs and filters.", source: byDocument},
		},
		inspection: &inspectionText{
			summary: "In good order for its distance. A small dent in the tailgate was recorded. The all-wheel drive coupling engaged on the road test.",
			grade:   "Good",
			notes: map[string]checkResult{
				"Body panels and gaps": {"advisory", "Small dent in the tailgate."},
				"Wheel rims":           {"advisory", "Kerb rash on the left front wheel."},
				"Tyre tread and age":   {"pass", "Tyres are from 2024 with about 6 mm of tread."},
			},
		},
		chassisMatched:   true,
		registrationNote: "Looked up in the Islamabad excise online record. Make, model and year matched the listing.",
	},
	35: {
		statement: "Dealer stock, imported used and registered in Karachi in 2021. It has had one owner here. The hybrid system shows no warning light. We have no battery health report and say so.",
		faults:    "Scuff on the front bumper. The condition of the hybrid battery has not been measured.",
		service:   "Oil changes are recorded on stickers in the engine bay. There are no invoices.",
		ownership: "One registered owner in Pakistan. Ownership before import is not known to us.",
		viewing:   "By appointment at our Karachi showroom.",
		accident:  "unknown", lien: "none_declared",
		disclosures: []disclosureText{
			{kind: "import_history", on: "2021-05-01", text: "Imported used and first registered in Sindh in 2021. The import papers are with the car.", source: bySeller},
		},
		services: []serviceText{
			{daysAgo: 66, km: 88000, provider: "Workshop in Karachi", summary: "Engine oil and filter changed, hybrid battery fan cleaned.", source: bySeller},
		},
		registrationNote: "Looked up in the Sindh excise online record. Make, model and year matched the listing.",
	},
	36: {
		statement: "Bought new in Lahore in 2023. I am selling because I am moving abroad. The manufacturer's warranty is still running; the buyer should confirm the transfer conditions with the dealership.",
		faults:    "Paint chip on the rear right door.",
		service:   "All services at the authorised dealership in Lahore.",
		ownership: "One owner from new.",
		viewing:   "Lahore, weekends between 10:00 and 16:00, by appointment.",
		accident:  "none_declared", lien: "none_declared",
		services: []serviceText{
			{daysAgo: 58, km: 20100, provider: "Authorised dealership, Lahore", summary: "20,000 km service. Hybrid battery check passed.", source: byDocument},
			{daysAgo: 300, km: 10200, provider: "Authorised dealership, Lahore", summary: "10,000 km service.", source: byDocument},
		},
		registrationNote: "Looked up in the Punjab excise online record. Make, model and year matched the listing.",
	},
	37: {
		statement: "Dealer stock from Peshawar. The previous owner used it for family travel to the northern areas. Low range and the rear differential lock engage. The third row folds.",
		faults:    "Torn stitching on the third-row seat.",
		service:   "Invoices are available for the last four services. Earlier work is not documented.",
		ownership: "Two registered owners.",
		viewing:   "Peshawar, by appointment, Monday to Saturday.",
		accident:  "none_declared", lien: "none_declared",
		services: []serviceText{
			{daysAgo: 38, km: 131700, provider: "Workshop in Peshawar", summary: "Engine oil, diesel filter and air filter changed.", source: byDocument},
			{daysAgo: 175, km: 124900, provider: "Workshop in Peshawar", summary: "Front shock absorbers replaced.", source: byDocument},
			{daysAgo: 330, km: 117300, provider: "Workshop in Peshawar", summary: "Transmission fluid changed.", source: byDocument},
		},
		inspection: &inspectionText{
			summary: "Mechanically sound for its distance. Surface corrosion on the skid plate has not reached the chassis rails.",
			grade:   "Good for its age",
			notes: map[string]checkResult{
				"Body panels and gaps": {"advisory", "Stone chips on the bonnet."},
				"Structure and sills":  {"advisory", "Surface corrosion on the skid plate; chassis rails are clean."},
				"Seats and seat belts": {"advisory", "Torn stitching on the third-row seat. All belts lock."},
			},
		},
		chassisMatched:   true,
		registrationNote: "Looked up in the Khyber Pakhtunkhwa excise online record. Make, model and year matched the listing.",
	},
	38: {
		statement: "A two-seat roadster I have kept for weekend drives in Lahore since 2019. The soft top closes and locks. It is worn at the fold line and will need replacing at some point.",
		faults:    "Soft top worn at the fold line. Driver's seat bolster worn. Front bumper repainted.",
		service:   "Looked after by one independent mechanic since 2019. I have most of the receipts.",
		ownership: "The number of owners before me is not recorded in the papers I hold.",
		viewing:   "Lahore, Sundays, by appointment.",
		accident:  "none_declared", lien: "none_declared",
		disclosures: []disclosureText{
			{kind: "import_history", on: "2009-04-01", text: "Imported used and first registered in Punjab in 2009.", source: bySeller},
			{kind: "repaint", on: "2020-11-05", text: "The front bumper was repainted to cover stone chips.", source: bySeller},
		},
		services: []serviceText{
			{daysAgo: 90, km: 95900, provider: "Independent mechanic, Lahore", summary: "Engine oil, coolant and drive belt changed.", source: bySeller},
			{daysAgo: 420, km: 93100, provider: "Independent mechanic, Lahore", summary: "Clutch replaced.", source: byDocument},
		},
		inspection: &inspectionText{
			summary: "The body is free of corrosion at the rear arches, which is where this model usually rusts. The soft top is watertight today but worn at the fold line.",
			grade:   "Good for its age",
			notes: map[string]checkResult{
				"Paint depth, all panels": {"advisory", "Front bumper repainted; metal panels read as original."},
				"Structure and sills":     {"pass", "No corrosion found at the rear arches or sills."},
				"Seats and seat belts":    {"advisory", "Bolster wear on the driver's seat. Both belts lock."},
				"Glass and mirrors":       {"advisory", "Soft top worn at the fold line; rear window clear."},
			},
		},
		chassisMatched:   true,
		registrationNote: "Looked up in the Punjab excise online record. Make, model and year matched the listing.",
	},
	40: {
		statement: "Bought new in Islamabad in 2022. Used by one driver. The panoramic roof, the heated seats and the parking sensors work. Both keys are with the car.",
		faults:    "Stone chips on the front bumper.",
		service:   "Serviced at the authorised dealership in Islamabad. The service book is stamped.",
		ownership: "One owner from new.",
		viewing:   "Islamabad, weekday evenings, by appointment.",
		accident:  "none_declared", lien: "none_declared",
		services: []serviceText{
			{daysAgo: 31, km: 40400, provider: "Authorised dealership, Islamabad", summary: "40,000 km service: gearbox fluid, filters and brake fluid.", source: byDocument},
			{daysAgo: 220, km: 34900, provider: "Authorised dealership, Islamabad", summary: "Engine oil and filter changed.", source: byDocument},
		},
		registrationNote: "Looked up in the Islamabad excise online record. Make, model and year matched the listing.",
	},
	41: {
		statement: "Dealer stock, imported used and registered in Karachi in 2018. The previous owner told us the clutch pack of the gearbox was replaced in 2025 and gave us the invoice.",
		faults:    "Left front wing repainted.",
		service:   "Invoices from 2022 onwards, including the gearbox work.",
		ownership: "Two registered owners in Pakistan. Ownership before import is not known to us.",
		viewing:   "By appointment at our Karachi showroom.",
		accident:  "unknown", lien: "none_declared",
		disclosures: []disclosureText{
			{kind: "import_history", on: "2018-08-01", text: "Imported used and first registered in Sindh in 2018.", source: bySeller},
			{kind: "repair", on: "2025-03-20", text: "Gearbox clutch pack replaced. The invoice is with the car.", source: byDocument},
			{kind: "repaint", text: "The left front wing has been repainted. The seller does not know when or why.", source: byInspection},
		},
		services: []serviceText{
			{daysAgo: 70, km: 96300, provider: "Workshop in Karachi", summary: "Engine oil and gearbox fluid changed.", source: byDocument},
			{daysAgo: 270, km: 90800, provider: "Workshop in Karachi", summary: "Gearbox clutch pack replaced.", source: byDocument},
		},
		inspection: &inspectionText{
			summary: "The left front wing has been repainted; the structure behind it is straight. The gearbox engaged smoothly on the road test.",
			grade:   "Good for its age",
			notes: map[string]checkResult{
				"Paint depth, all panels": {"advisory", "Left front wing repainted."},
				"Structure and sills":     {"pass", "Inner wing and chassis leg are straight."},
			},
		},
		chassisMatched:   true,
		registrationNote: "Looked up in the Sindh excise online record. Make, model and year matched the listing.",
	},
	42: {
		statement: "I have owned this Land Cruiser in Quetta since 2015. It starts on the first turn, drives in all gears and the transfer case engages. The odometer has been replaced at some time, so the reading cannot be relied on.",
		faults:    "Corrosion on the lower edge of the tailgate. The whole body has been resprayed in its original colour. The odometer reading cannot be verified.",
		service:   "Maintained by a diesel mechanic in Quetta. I have receipts for work since 2018.",
		ownership: "The number of owners before me is not recorded in the papers I hold.",
		viewing:   "Quetta, by appointment, any day before noon.",
		accident:  "unknown", lien: "none_declared",
		disclosures: []disclosureText{
			{kind: "import_history", on: "1996-02-01", text: "Imported used and first registered in Balochistan in 1996.", source: bySeller},
			{kind: "repaint", on: "2019-09-15", text: "The whole body was resprayed in its original colour.", source: bySeller},
			{kind: "other", text: "The instrument cluster is not the original one, so the distance shown cannot be verified.", source: byInspection},
		},
		services: []serviceText{
			{daysAgo: 85, km: 247200, provider: "Diesel mechanic, Quetta", summary: "Engine oil, diesel filters and front differential oil changed.", source: byDocument},
			{daysAgo: 400, km: 241000, provider: "Diesel mechanic, Quetta", summary: "Injectors serviced and glow plugs replaced.", source: byDocument},
		},
		inspection: &inspectionText{
			summary: "A mechanically strong vehicle with an unverifiable distance. The chassis rails are solid. The tailgate has corrosion along its lower edge that has started to lift the paint.",
			grade:   "Fair to good for its age",
			notes: map[string]checkResult{
				"Body panels and gaps":         {"advisory", "Corrosion on the lower edge of the tailgate."},
				"Paint depth, all panels":      {"advisory", "Every panel has been resprayed."},
				"Warning lights and electrics": {"advisory", "Instrument cluster replaced; the distance shown cannot be verified."},
				"Oil and coolant leaks":        {"advisory", "Light oil mist at the rear of the engine, not dripping."},
				"Structure and sills":          {"pass", "Chassis rails solid when tapped along their length."},
			},
		},
	},
	43: {
		statement: "Bought new in Faisalabad in 2022. Used for short trips in the city. I know of no fault. Both keys, the owner's manual and the stamped service book are with the car.",
		faults:    "",
		service:   "Serviced at the authorised dealership in Faisalabad every 5,000 km.",
		ownership: "One owner from new.",
		viewing:   "Faisalabad, Saturdays and Sundays, by appointment.",
		accident:  "none_declared", lien: "none_declared",
		services: []serviceText{
			{daysAgo: 22, km: 33500, provider: "Authorised dealership, Faisalabad", summary: "Engine oil and filter changed.", source: byDocument},
			{daysAgo: 165, km: 28700, provider: "Authorised dealership, Faisalabad", summary: "Engine oil changed, brakes cleaned.", source: byDocument},
		},
		registrationNote: "Looked up in the Punjab excise online record. Make, model and year matched the listing.",
	},
}

var submissionTexts = map[string]vehicleText{
	"draft_corolla": {
		statement: "Family car, bought new in 2020 and used in Lahore.",
		service:   "Serviced at the authorised dealership.",
		accident:  "none_declared", lien: "none_declared",
	},
	"submitted_picanto": {
		statement: "I bought this Picanto new in 2019 and use it in Sialkot. The air conditioning works and there is no warning light. One key is missing.",
		faults:    "One of the two keys has been lost.",
		service:   "Serviced at a workshop in Sialkot twice a year. I have receipts for the last three services.",
		ownership: "One owner from new.",
		viewing:   "Sialkot, evenings after 18:00, by appointment.",
		accident:  "none_declared", lien: "none_declared",
		services: []serviceText{
			{daysAgo: 45, km: 53800, provider: "Workshop in Sialkot", summary: "Engine oil and filter changed.", source: bySeller},
		},
	},
	"changes_brv": {
		statement: "Seven-seat family car used in Gujranwala. The bumper was repaired in 2023. Everything works.",
		faults:    "Small marks on the rear bumper.",
		service:   "Serviced at the dealership up to 60,000 km and at a local workshop since.",
		ownership: "One owner from new.",
		viewing:   "Gujranwala, weekends, by appointment.",
		accident:  "none_declared", lien: "none_declared",
		disclosures: []disclosureText{
			{kind: "repair", on: "2023-04-10", text: "The front bumper was repaired in 2023.", source: bySeller},
		},
		services: []serviceText{
			{daysAgo: 60, km: 92100, provider: "Workshop in Gujranwala", summary: "Engine oil and gearbox fluid changed.", source: bySeller},
		},
	},
	"approved_mghs": {
		statement: "Dealer stock, bought from its first owner in Islamabad. The panoramic roof and the driver assistance systems work. Two keys are with the car.",
		faults:    "",
		service:   "Dealership service book up to 35,000 km.",
		ownership: "One registered owner before it became dealer stock.",
		viewing:   "Islamabad, by appointment, Monday to Saturday.",
		accident:  "none_declared", lien: "none_declared",
		services: []serviceText{
			{daysAgo: 50, km: 35200, provider: "Authorised dealership, Islamabad", summary: "35,000 km service: engine oil, filters and brake check.", source: byDocument},
		},
	},
}

// checklist is the standard checklist with the notes of one inspection applied.
func (t inspectionText) checklist() []checklistLine {
	lines := make([]checklistLine, 0, len(checklistTemplate))
	for _, entry := range checklistTemplate {
		line := checklistLine{Section: entry.section, Item: entry.item, Result: "pass"}
		if special, ok := t.notes[entry.item]; ok {
			line.Result = special.result
			if special.note != "" {
				note := special.note
				line.Note = &note
			}
		}
		lines = append(lines, line)
	}
	return lines
}

// checklistLine is one element of inspections.checklist.
type checklistLine struct {
	Section string  `json:"section"`
	Item    string  `json:"item"`
	Result  string  `json:"result"`
	Note    *string `json:"note"`
}
