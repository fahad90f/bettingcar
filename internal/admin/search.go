package admin

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/admin/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

const (
	actionRecordsSearched = "records.searched"
	// The audit entry of a search is about the search itself, not about a record.
	targetRecords  = "records"
	targetIDSearch = "search"

	minQueryLength = 2
	// A chassis number is longer than the six characters shown of it, and a
	// suffix must never be the whole value (see secrets.Last6).
	chassisSuffixLength = 6
)

// The kinds of record a search covers, in the order results are grouped.
const (
	searchUser       = "user"
	searchListing    = "listing"
	searchAuction    = "auction"
	searchSettlement = "settlement"
	searchCase       = "case"
)

var searchTypes = []string{searchUser, searchListing, searchAuction, searchSettlement, searchCase}

// The kinds of query, which is all the audit log is told about what was typed.
const (
	queryEmail      = "email"
	queryPhone      = "phone"
	queryNumber     = "number"
	queryIdentifier = "identifier"
	queryText       = "text"
)

// searchResult is the contract's AdminSearchResult: it names a record and nothing
// more, whatever the query matched on.
type searchResult struct {
	Type       string    `json:"type"`
	ID         uuid.UUID `json:"id"`
	Title      string    `json:"title"`
	Detail     *string   `json:"detail"`
	Status     string    `json:"status"`
	LotNumber  *int32    `json:"lot_number"`
	CaseNumber *int32    `json:"case_number"`
	// LinkPath is the console page of the record. The page reads the record through
	// its own endpoint, so following the link grants nothing the session lacks.
	LinkPath string `json:"link_path"`
}

// consolePages are the staff console's pages for one record of each kind (the
// routes are listed in docs/ARCHITECTURE.md).
var consolePages = map[string]string{
	searchUser:       "/admin/users/",
	searchListing:    "/admin/reviews/listings/",
	searchAuction:    "/admin/auctions/",
	searchSettlement: "/admin/settlements/",
	searchCase:       "/admin/cases/",
}

// searchScope is what a session's search may reach.
type searchScope struct {
	users, listings, auctions, settlements bool
	// caseTypes are the types of case it may find; none means no cases at all.
	caseTypes []string
}

// types lists the record types the scope covers, for the audit entry.
func (s searchScope) types() []string {
	var covered []string
	for _, entry := range []struct {
		name string
		in   bool
	}{
		{searchUser, s.users}, {searchListing, s.listings}, {searchAuction, s.auctions},
		{searchSettlement, s.settlements}, {searchCase, len(s.caseTypes) > 0},
	} {
		if entry.in {
			covered = append(covered, entry.name)
		}
	}
	return covered
}

// scopeFor narrows what was asked for to what the session's permissions open: a
// result must never name a record whose own endpoint would refuse the session.
// Listings, auctions and settlements open with records.view, which the route
// requires. Accounts need users.view as well, and a case needs the permission of
// its type. requested is the types parameter; empty means every type.
func scopeFor(can func(authz.Permission) bool, requested []string) searchScope {
	asked := func(recordType string) bool {
		return len(requested) == 0 || contains(requested, recordType)
	}
	scope := searchScope{
		users:       asked(searchUser) && can(authz.ViewUsers),
		listings:    asked(searchListing),
		auctions:    asked(searchAuction),
		settlements: asked(searchSettlement),
	}
	if asked(searchCase) {
		for _, caseType := range caseTypeOrder {
			if can(casePermissions[caseType]) {
				scope.caseTypes = append(scope.caseTypes, string(caseType))
			}
		}
	}
	return scope
}

// searchQuery is what was typed, sorted into the ways it can match. Each way is an
// argument of the query; one that is nil matches nothing.
type searchQuery struct {
	kind string
	// email and phones are compared whole, and vinHMAC is the keyed index of a
	// chassis number: none of the three can be found by a fragment.
	email    *string
	phones   []string
	vinHMAC  []byte
	vinLast6 *string
	// number is a lot or case number, document an invoice or statement number.
	number   *int32
	document *string
	// pattern finds words in names and titles.
	pattern *string
}

var (
	phoneSeparators = strings.NewReplacer(" ", "", "-", "", ".", "", "(", "", ")", "")
	phonePattern    = regexp.MustCompile(`^(\+[0-9]{8,15}|0[0-9]{9,14}|[0-9]{10,15})$`)
	digitsOnly      = regexp.MustCompile(`^[0-9]+$`)
	// tokenPattern is one unbroken word of letters and digits: what a chassis
	// number, its suffix or a document number looks like.
	tokenPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9/-]*$`)
)

// classifyQuery decides how q may match. The blind index is computed here, so the
// chassis number itself goes no further than this function.
func classifyQuery(q string, keyring *secrets.Keyring, phoneCountryCode string) searchQuery {
	q = strings.TrimSpace(q)

	if strings.Contains(q, "@") && sendableAddress(q) {
		return searchQuery{kind: queryEmail, email: &q}
	}
	if digits := phoneSeparators.Replace(q); phonePattern.MatchString(digits) {
		return searchQuery{kind: queryPhone, phones: phoneCandidates(digits, phoneCountryCode), document: &q}
	}

	query := searchQuery{kind: queryText, document: &q}
	// A chassis number is one word. Its last six characters are shown on the lot
	// page and are matched as they are; anything longer is matched whole, through
	// the keyed index.
	if tokenPattern.MatchString(q) {
		normalised := secrets.Normalize(q)
		switch n := utf8.RuneCountInString(normalised); {
		case n == chassisSuffixLength:
			query.vinLast6 = &normalised
		case n > chassisSuffixLength:
			query.vinHMAC = keyring.BlindIndex(secrets.PurposeVIN, q)
		}
		if strings.ContainsFunc(q, unicode.IsDigit) {
			query.kind = queryIdentifier
		}
	}
	// Digits, or digits behind "Lot", "case" or "#", are a lot or case number and
	// never words.
	if number := recordNumber(q); number != nil || digitsOnly.MatchString(q) {
		query.kind, query.number = queryNumber, number
		return query
	}
	pattern := strings.ToLower(likePattern(q))
	query.pattern = &pattern
	return query
}

// phoneCandidates returns the E.164 forms a typed phone number can stand for: as
// written with its plus, with an international 00 prefix, in the market's national
// form with a leading 0, or as bare digits with or without the country code.
func phoneCandidates(digits, countryCode string) []string {
	switch {
	case strings.HasPrefix(digits, "+"):
		return []string{digits}
	case strings.HasPrefix(digits, "00"):
		return []string{"+" + digits[2:]}
	case strings.HasPrefix(digits, "0"):
		return []string{countryCode + digits[1:]}
	}
	return []string{"+" + digits, countryCode + digits}
}

func (m *Module) searchRecords(w http.ResponseWriter, r *http.Request) error {
	p, err := staff(r)
	if err != nil {
		return err
	}
	var problems []apperr.FieldError
	// The upper bound counts what was sent, as the contract does; the lower bound
	// counts what is left once the space around it is gone.
	q := httpx.QueryString(r, "q")
	switch {
	case utf8.RuneCountInString(q) < minQueryLength:
		problems = append(problems, apperr.Field("q", "too_short", "Search for at least 2 characters."))
	case utf8.RuneCountInString(r.URL.Query().Get("q")) > maxQueryLength:
		problems = append(problems, apperr.Field("q", "too_long", "Search for 80 characters or fewer."))
	case !storable(q) || strings.ContainsFunc(q, unicode.IsControl):
		// Refused before it can reach a statement, and with it an error message.
		problems = append(problems, apperr.Field("q", "invalid_value", "Search for letters, digits and punctuation."))
	}
	requested := httpx.QueryCSV(r, "types")
	for _, recordType := range requested {
		if !contains(searchTypes, recordType) {
			problems = append(problems, apperr.Field("types", "invalid_value", "Choose from user, listing, auction, settlement and case."))
			break
		}
	}
	if len(requested) > len(searchTypes) {
		problems = append(problems, apperr.Field("types", "too_many", "Name each kind of record once."))
	}
	if err := validation(problems); err != nil {
		return err
	}
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}

	scope := scopeFor(p.Can, requested)
	query := classifyQuery(q, m.deps.Keyring, m.deps.Market.Market.PhoneCountryCode)
	params := store.SearchRecordsParams{
		PageLimit:          page.Limit(),
		PageOffset:         page.Offset(),
		IncludeUsers:       scope.users,
		IncludeListings:    scope.listings,
		IncludeAuctions:    scope.auctions,
		IncludeSettlements: scope.settlements,
		CaseTypes:          emptyNotNil(scope.caseTypes),
		Email:              query.email,
		Phones:             emptyNotNil(query.phones),
		Pattern:            query.pattern,
		Number:             query.number,
		VINHmac:            query.vinHMAC,
		VINLast6:           query.vinLast6,
		DocumentNumber:     query.document,
	}

	ctx := r.Context()
	// Errors from here on are reported without q: the wrapped database error names
	// the statement, never its arguments.
	rows, err := m.queries.SearchRecords(ctx, params)
	if err != nil {
		return fmt.Errorf("admin: searching records: %w", err)
	}
	var total int64
	switch {
	case len(rows) > 0:
		total = rows[0].Total
	case page.Number > 1:
		// A page past the end has no row to carry the total.
		params.PageLimit, params.PageOffset = 1, 0
		first, err := m.queries.SearchRecords(ctx, params)
		if err != nil {
			return fmt.Errorf("admin: counting search results: %w", err)
		}
		if len(first) > 0 {
			total = first[0].Total
		}
	}

	// What is recorded is that a search of this kind was made, never its text: a
	// chassis number or an address typed here must not end up in the audit log.
	entry := staffEntry(ctx, p, actionRecordsSearched, targetRecords, targetIDSearch)
	entry.Metadata = map[string]any{
		"query_kind": query.kind,
		"types":      scope.types(),
		"page":       page.Number,
		"matches":    total,
	}
	if err := audit.Record(ctx, m.deps.Pool, entry); err != nil {
		return err
	}

	items := make([]searchResult, len(rows))
	for i, row := range rows {
		items[i] = renderSearchResult(row)
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// renderSearchResult names a matched record. The second line tells similar records
// apart with what is already on the record's first screen: the account's address,
// the seller and city of a vehicle, the buyer of a sale, the type of a case.
func renderSearchResult(row store.SearchRecordsRow) searchResult {
	result := searchResult{
		Type:       row.RecordType,
		ID:         row.RecordID,
		Status:     row.RecordStatus,
		LotNumber:  row.LotNumber,
		CaseNumber: row.CaseNumber,
		LinkPath:   consolePages[row.RecordType] + row.RecordID.String(),
	}
	var detail string
	switch row.RecordType {
	case searchUser:
		result.Title, detail = row.Label, row.Party
	case searchCase:
		result.Title, detail = row.Label, sentenceCase(row.Party)
	case searchSettlement:
		result.Title = vehicleTitle(row.ModelYear, row.Make, row.Model, row.Trim)
		detail = "Buyer " + row.Party
	default:
		result.Title = vehicleTitle(row.ModelYear, row.Make, row.Model, row.Trim)
		detail = "Seller " + row.Party
		if place := deref(row.Place); place != "" {
			detail += ", " + place
		}
	}
	result.Detail = textOrNull(detail)
	return result
}

// sentenceCase turns a code such as "support_request" into "Support request".
func sentenceCase(code string) string {
	words := strings.ReplaceAll(code, "_", " ")
	if words == "" {
		return ""
	}
	return strings.ToUpper(words[:1]) + words[1:]
}

// emptyNotNil makes sure a list is sent to the database as an empty array rather
// than NULL, which would turn "= ANY(list)" into "unknown" instead of "no".
func emptyNotNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}
