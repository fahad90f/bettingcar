package seed

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

// inventory is seed/demo/inventory.json: who and what the demo consists of.
type inventory struct {
	Comment  string `json:"$comment"`
	Accounts struct {
		Buyers  []buyerSpec  `json:"buyers"`
		Sellers []sellerSpec `json:"sellers"`
		Staff   []staffSpec  `json:"staff"`
	} `json:"accounts"`
	Lots        []lotSpec        `json:"lots"`
	Submissions []submissionSpec `json:"submissions"`
}

type buyerSpec struct {
	Key         string `json:"key"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	City        string `json:"city"`
	// Bidder is the status of the application to bid, or "none".
	Bidder string `json:"bidder"`
}

type sellerSpec struct {
	Key         string `json:"key"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	City        string `json:"city"`
	SellerType  string `json:"seller_type"`
	Status      string `json:"status"`
	// Payout is "active" or "none".
	Payout string      `json:"payout"`
	Team   []buyerSpec `json:"team"`
}

type staffSpec struct {
	Key         string   `json:"key"`
	Email       string   `json:"email"`
	DisplayName string   `json:"display_name"`
	Roles       []string `json:"roles"`
}

type vehicleSpec struct {
	Year               int    `json:"year"`
	Make               string `json:"make"`
	Model              string `json:"model"`
	Trim               string `json:"trim"`
	BodyType           string `json:"body_type"`
	FuelType           string `json:"fuel_type"`
	Transmission       string `json:"transmission"`
	Drivetrain         string `json:"drivetrain"`
	EngineCC           int    `json:"engine_cc"`
	ExteriorColor      string `json:"exterior_color"`
	PaintHex           string `json:"paint_hex"`
	InteriorColor      string `json:"interior_color"`
	Seats              int    `json:"seats"`
	Assembly           string `json:"assembly"`
	MileageKM          int    `json:"mileage_km"`
	City               string `json:"city"`
	RegistrationRegion string `json:"registration_region"`
	RegistrationYear   int    `json:"registration_year"`
	OwnersCount        *int   `json:"owners_count"`
}

// Lot states of the inventory.
const (
	stateSold             = "sold"
	stateUnsoldReserve    = "unsold_reserve_not_met"
	stateUnsoldNoBids     = "unsold_no_bids"
	stateLive             = "live"
	stateUpcoming         = "upcoming"
	settlementAwaiting    = "awaiting_payment"
	settlementInHandover  = "in_handover"
	settlementCompleted   = "completed"
	settlementDisputed    = "disputed"
	settlementDefaultOpen = "default_review"
)

// lotSpec is one auction. Prices are whole units of the market's currency.
type lotSpec struct {
	Lot      int         `json:"lot"`
	State    string      `json:"state"`
	Featured bool        `json:"featured"`
	Seller   string      `json:"seller"`
	Vehicle  vehicleSpec `json:"vehicle"`
	Terms    struct {
		Opening   int64  `json:"opening"`
		Increment int64  `json:"increment"`
		Reserve   *int64 `json:"reserve"`
	} `json:"terms"`
	Timing struct {
		Starts       isoDuration `json:"starts"`
		ScheduledEnd isoDuration `json:"scheduled_end"`
	} `json:"timing"`
	History struct {
		// Final is the highest bid of a closed lot, Current that of a live one.
		Final      *int64   `json:"final"`
		Current    *int64   `json:"current"`
		Bids       int      `json:"bids"`
		Winner     string   `json:"winner"`
		Leader     string   `json:"leader"`
		Bidders    []string `json:"bidders"`
		Extensions int      `json:"extensions"`
		Note       string   `json:"note"`
	} `json:"history"`
	Settlement string        `json:"settlement"`
	Findings   []findingSpec `json:"findings"`
}

// highest is the amount the last bid reaches, in whole currency units, or zero
// for a lot without bids.
func (l lotSpec) highest() int64 {
	switch {
	case l.History.Final != nil:
		return *l.History.Final
	case l.History.Current != nil:
		return *l.History.Current
	}
	return 0
}

// lastBidder is the key of the account that placed the last bid.
func (l lotSpec) lastBidder() string {
	if l.History.Winner != "" {
		return l.History.Winner
	}
	return l.History.Leader
}

func (l lotSpec) closed() bool {
	return l.State == stateSold || l.State == stateUnsoldNoBids || l.State == stateUnsoldReserve
}

type findingSpec struct {
	Area     string `json:"area"`
	Finding  string `json:"finding"`
	Severity string `json:"severity"`
	Source   string `json:"source"`
	Detail   string `json:"detail"`
	// Evidence is "none" for a finding without a close-up.
	Evidence string `json:"evidence"`
}

type submissionSpec struct {
	Key         string      `json:"key"`
	Status      string      `json:"status"`
	Seller      string      `json:"seller"`
	DraftStep   string      `json:"draft_step"`
	Vehicle     vehicleSpec `json:"vehicle"`
	ReviewItems []struct {
		Section string `json:"section"`
		Message string `json:"message"`
	} `json:"review_items"`
}

// manifest is seed/demo/media/manifest.json: the images of the inventory.
type manifest struct {
	Lots        map[string]mediaEntry `json:"lots"`
	Submissions map[string]mediaEntry `json:"submissions"`
}

type mediaEntry struct {
	Images   []imageSpec    `json:"images"`
	Findings []findingMedia `json:"findings"`
	// MissingRequiredSlots is what a draft still lacks. Replacements are retakes
	// that are not part of the entry; the seed has no use for them.
	MissingRequiredSlots []string          `json:"missing_required_slots"`
	Replacements         []json.RawMessage `json:"replacements"`
}

type imageSpec struct {
	File           string `json:"file"`
	Category       string `json:"category"`
	Slot           string `json:"slot"` // "" where the manifest says null
	Alt            string `json:"alt"`
	Caption        string `json:"caption"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
	IsIllustrative bool   `json:"is_illustrative"`
	Credit         struct {
		Author    string  `json:"author"`
		License   string  `json:"license"`
		SourceURL *string `json:"source_url"`
	} `json:"credit"`
	SortOrder int `json:"sort_order"`
}

type findingMedia struct {
	Seq         int     `json:"seq"`
	CloseupFile *string `json:"closeup_file"`
	ContextFile string  `json:"context_file"`
	MarkerX     float64 `json:"marker_x"`
	MarkerY     float64 `json:"marker_y"`
}

// loadInventory reads the inventory and the manifest from dir (seed/demo) and
// checks that they belong together: every entry has its images and one located
// record per finding.
func loadInventory(dir string) (inventory, manifest, error) {
	var (
		inv    inventory
		images manifest
	)
	if err := readJSON(filepath.Join(dir, "inventory.json"), &inv); err != nil {
		return inv, images, err
	}
	if err := readJSON(filepath.Join(dir, "media", "manifest.json"), &images); err != nil {
		return inv, images, err
	}
	for _, lot := range inv.Lots {
		entry, ok := images.Lots[strconv.Itoa(lot.Lot)]
		if !ok || len(entry.Images) == 0 {
			return inv, images, fmt.Errorf("seed: the media manifest has no images for lot %d", lot.Lot)
		}
		if len(entry.Findings) != len(lot.Findings) {
			return inv, images, fmt.Errorf("seed: lot %d has %d findings and the media manifest locates %d",
				lot.Lot, len(lot.Findings), len(entry.Findings))
		}
	}
	for _, submission := range inv.Submissions {
		if entry, ok := images.Submissions[submission.Key]; !ok || len(entry.Images) == 0 {
			return inv, images, fmt.Errorf("seed: the media manifest has no images for the submission %s", submission.Key)
		}
	}
	return inv, images, nil
}

// readJSON decodes a file strictly: a property the seed does not know is a
// property it would silently leave out.
func readJSON(path string, into any) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("seed: opening the demo inventory (run the command from the root of the repository): %w", err)
	}
	defer func() { _ = file.Close() }()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return fmt.Errorf("seed: %s: %w", path, err)
	}
	return nil
}

// isoDuration is an ISO 8601 duration of days, hours, minutes and seconds with an
// optional leading minus, as the inventory writes its offsets: "-P6DT23H25M".
type isoDuration time.Duration

var durationPattern = regexp.MustCompile(`^(-)?P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)

func parseISODuration(text string) (time.Duration, error) {
	parts := durationPattern.FindStringSubmatch(text)
	if parts == nil || (parts[2] == "" && parts[3] == "" && parts[4] == "" && parts[5] == "") {
		return 0, fmt.Errorf("%q is not an ISO 8601 duration of days, hours, minutes and seconds", text)
	}
	var total time.Duration
	for i, unit := range []time.Duration{24 * time.Hour, time.Hour, time.Minute, time.Second} {
		if digits := parts[i+2]; digits != "" {
			n, err := strconv.Atoi(digits)
			if err != nil {
				return 0, fmt.Errorf("%q: %w", text, err)
			}
			total += time.Duration(n) * unit
		}
	}
	if parts[1] == "-" {
		total = -total
	}
	return total, nil
}

// UnmarshalJSON reads the textual form.
func (d *isoDuration) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	parsed, err := parseISODuration(text)
	if err != nil {
		return err
	}
	*d = isoDuration(parsed)
	return nil
}
