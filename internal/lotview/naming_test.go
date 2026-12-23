package lotview_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/lotview"
)

// The patterns the contract gives for an alias, a slug and a canonical path.
var (
	aliasPattern = regexp.MustCompile(`^Bidder [1-9][0-9]*$`)
	slugPattern  = regexp.MustCompile(`^[0-9]{3,}(-[a-z0-9]+)+$`)
	pathPattern  = regexp.MustCompile(`^/lots/[0-9]{3,}(-[a-z0-9]+)+$`)
)

func TestAlias(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{1: "Bidder 1", 3: "Bidder 3", 12: "Bidder 12", 1048: "Bidder 1048"} {
		got := lotview.Alias(n)
		if got != want || !aliasPattern.MatchString(got) {
			t.Errorf("Alias(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestTitle(t *testing.T) {
	t.Parallel()
	tests := []struct {
		year              int
		make, model, trim string
		want              string
	}{
		{2022, "Honda", "Civic", "RS", "2022 Honda Civic RS"},
		{2020, "Toyota", "Corolla", "Altis 1.6 Automatic", "2020 Toyota Corolla Altis 1.6 Automatic"},
		{2019, "Suzuki", "Alto", "", "2019 Suzuki Alto"},
		{2019, "Suzuki", "Alto", "   ", "2019 Suzuki Alto"},
		{0, "Suzuki", "Alto", "VXL", "Suzuki Alto VXL"},
		{2021, "", "Sportage", "AWD", "2021 Sportage AWD"},
		{2021, "  Kia ", " Sportage\t", " Alpha  AWD ", "2021 Kia Sportage Alpha AWD"},
		{0, "", "", "", ""},
	}
	for _, tt := range tests {
		if got := lotview.Title(tt.year, tt.make, tt.model, tt.trim); got != tt.want {
			t.Errorf("Title(%d, %q, %q, %q) = %q, want %q", tt.year, tt.make, tt.model, tt.trim, got, tt.want)
		}
	}
}

func TestSlug(t *testing.T) {
	t.Parallel()
	tests := []struct {
		lot, year         int
		make, model, trim string
		want              string
	}{
		{24, 2022, "Honda", "Civic", "RS", "024-2022-honda-civic-rs"},
		{7, 2020, "Toyota", "Corolla", "Altis 1.6 Automatic", "007-2020-toyota-corolla-altis-1-6-automatic"},
		{1234, 2018, "Mercedes-Benz", "C 180", "", "1234-2018-mercedes-benz-c-180"},
		{100, 2015, "Citroën", "C4 Picasso", "Éxclusive+", "100-2015-citroen-c4-picasso-exclusive"},
		{3, 2012, "ŠKODA", "Octavia", "Größe/ß", "003-2012-skoda-octavia-grosse-ss"},
		{5, 2021, "MG", "HS", "  1.5T  (Essence)  ", "005-2021-mg-hs-1-5t-essence"},
		{9, 0, "Suzuki", "Mehran", "VX", "009-suzuki-mehran-vx"},
		// Nothing of the name survives in ASCII: the year still names the lot,
		// and without it the word "lot" does.
		{12, 2019, "ٹویوٹا", "کرولا", "", "012-2019"},
		{12, 0, "ٹویوٹا", "", "--", "012-lot"},
		{12, 0, "", "", "", "012-lot"},
	}
	for _, tt := range tests {
		got := lotview.Slug(tt.lot, tt.year, tt.make, tt.model, tt.trim)
		if got != tt.want {
			t.Errorf("Slug(%d, %d, %q, %q, %q) = %q, want %q", tt.lot, tt.year, tt.make, tt.model, tt.trim, got, tt.want)
		}
		if !slugPattern.MatchString(got) {
			t.Errorf("Slug(...) = %q does not have the contract's form", got)
		}
		// The same lot always gets the same slug.
		if again := lotview.Slug(tt.lot, tt.year, tt.make, tt.model, tt.trim); again != got {
			t.Errorf("Slug is not stable: %q then %q", got, again)
		}
	}

	// A long name is cut at a word, and one endless word is cut to fit.
	long := lotview.Slug(24, 2022, "Honda", "Civic", strings.Repeat("Special Edition ", 30))
	if len(long) > 80 || !slugPattern.MatchString(long) || !strings.HasPrefix(long, "024-2022-honda-civic-special-edition") || strings.HasSuffix(long, "-") {
		t.Errorf("a long name gives %q (%d characters)", long, len(long))
	}
	endless := lotview.Slug(24, 0, strings.Repeat("x", 500), "", "")
	if len(endless) != 80 || !slugPattern.MatchString(endless) {
		t.Errorf("an endless word gives a slug of %d characters: %q", len(endless), endless)
	}
}

func TestCanonicalPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		lot    int
		stored string
		want   string
	}{
		{24, "024-2022-honda-civic-rs", "/lots/024-2022-honda-civic-rs"},
		{1234, "1234-2018-mercedes-benz-c-180", "/lots/1234-2018-mercedes-benz-c-180"},
		// A stored slug that is not one is rebuilt from its words, and the path
		// always starts with the lot's own number: the web route finds the lot
		// by it, so another lot's number would send the visitor there.
		{24, "2022-honda-civic-rs", "/lots/024-2022-honda-civic-rs"},
		{24, "24-2022-honda-civic-rs", "/lots/024-2022-honda-civic-rs"},
		{24, "025-2022-honda-civic-rs", "/lots/024-025-2022-honda-civic-rs"},
		{24, "2022 Honda Civic RS", "/lots/024-2022-honda-civic-rs"},
		{24, "024-Honda_Civic", "/lots/024-honda-civic"},
		{24, "024", "/lots/024-lot"},
		{24, "", "/lots/024-lot"},
		{24, "../../admin", "/lots/024-admin"},
		{24, "024-<script>", "/lots/024-script"},
	}
	for _, tt := range tests {
		got := lotview.CanonicalPath(tt.lot, tt.stored)
		if got != tt.want {
			t.Errorf("CanonicalPath(%d, %q) = %q, want %q", tt.lot, tt.stored, got, tt.want)
		}
		if !pathPattern.MatchString(got) {
			t.Errorf("CanonicalPath(%d, %q) = %q does not have the contract's form", tt.lot, tt.stored, got)
		}
	}
	// What Slug builds is what CanonicalPath keeps.
	slug := lotview.Slug(24, 2022, "Honda", "Civic", "RS")
	if got := lotview.CanonicalPath(24, slug); got != "/lots/"+slug {
		t.Errorf("CanonicalPath(24, %q) = %q", slug, got)
	}
}

func TestDateEncodesAsACalendarDay(t *testing.T) {
	t.Parallel()
	date := lotview.Date{Year: 2026, Month: 9, Day: 4}
	if got := string(encode(t, date)); got != `"2026-09-04"` {
		t.Errorf("a date encodes as %s, want \"2026-09-04\"", got)
	}
	var back lotview.Date
	if err := back.UnmarshalJSON([]byte(`"2026-09-04"`)); err != nil || back != date {
		t.Errorf("decoding gives %v, %v", back, err)
	}
	for _, bad := range []string{`"04/09/2026"`, `"2026-9-4"`, `"2026-13-01"`, `20260904`, `null`, `""`} {
		if err := new(lotview.Date).UnmarshalJSON([]byte(bad)); err == nil {
			t.Errorf("%s was accepted as a date", bad)
		}
	}
}
