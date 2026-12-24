package bidding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/bidding/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// Suspicious bidding.
//
// After a bid has been accepted and committed, a job looks at it for the patterns
// the stored data can show: a network address or device description shared with
// another bidder on the lot or with the seller's side, two accounts trading the
// lead over and over, a burst of bids from accounts made days ago, and an
// identity number or bank account shared between accounts on the lot.
//
// A match raises a flag with its evidence and opens a suspicious_bidding case for
// a person to look at. That is all it does. No check rejects a bid, touches an
// auction or acts on an account: the bid transaction never waits for them and
// never reads their result. Addresses and device descriptions are compared through
// keyed hashes and never written into a flag.

// Rules, as stored in bidding_flags.rule_code.
const (
	ruleSharedAddress       = "shared_address"
	ruleSharedDevice        = "shared_device"
	ruleSellerSharedAddress = "seller_shared_address"
	ruleSellerSharedDevice  = "seller_shared_device"
	ruleAlternatingBidders  = "alternating_bidders"
	ruleNewAccountBurst     = "new_account_burst"
	ruleSharedIdentity      = "shared_identity"
	ruleSharedPayout        = "shared_payout"
)

const (
	// alternatingRun is how many consecutive bids two accounts must trade, one
	// each in turn, before it is worth a look. Two people bidding against each
	// other do this too; that is why a flag is a prompt and not a finding.
	alternatingRun = 6

	// A burst is at least burstBids bids on one lot within burstWindow from
	// accounts created less than newAccountAge before.
	burstBids     = 4
	burstWindow   = 10 * time.Minute
	newAccountAge = 7 * 24 * time.Hour

	// A device description that more than commonDeviceAccounts accounts have bid
	// with recently is a popular browser, not a shared device.
	commonDeviceAccounts = 3
	deviceLookback       = 90 * 24 * time.Hour

	// How far back the seller side's sign-ins are compared, and how many.
	sessionLookback = 180 * 24 * time.Hour
	maxSessionRows  = 500

	flagOpen     = "open"
	flagReviewed = "reviewed"

	// Resolution codes of a suspicious_bidding case, as the contract lists them.
	resolutionNoAction        = "no_action"
	resolutionWarn            = "warn"
	resolutionSuspendAccounts = "suspend_accounts"

	templateBiddingWarning = "bidding_warning"
)

// analyseBidJob is the payload of the job that examines one accepted bid.
type analyseBidJob struct {
	BidID uuid.UUID `json:"bid_id"`
}

// AccountSuspender suspends accounts as the outcome of a suspicious-bidding case.
// Accounts belong to the identity domain, which implements it; internal/app
// connects the two. It is called inside the transaction that resolves the case,
// so the suspension and the case commit together or not at all.
type AccountSuspender interface {
	SuspendAccounts(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID, by uuid.UUID, reason string) error
}

// finding is one rule's match on a bid.
type finding struct {
	rule     string
	subjects []uuid.UUID
	evidence map[string]any
	// wholeLot marks a pattern of the lot rather than of particular accounts:
	// while a flag for it waits for review, more of the same is no news, whoever
	// has joined in.
	wholeLot bool
}

// analyseBid is the handler of jobAnalyseBid. It is idempotent: the flags it
// raises are keyed by rule, lot and accounts, so running it again adds nothing.
func (m *Module) analyseBid(ctx context.Context, job jobs.Job) error {
	var payload analyseBidJob
	if err := job.Decode(&payload); err != nil {
		return err
	}
	return m.AnalyseBid(ctx, payload.BidID)
}

// AnalyseBid examines one accepted bid for signs of coordinated bidding and
// records a flag, with a case for review, for each pattern it finds.
func (m *Module) AnalyseBid(ctx context.Context, bidID uuid.UUID) error {
	q := store.New(m.deps.Pool)
	bid, err := q.GetBidForAnalysis(ctx, bidID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("bidding: reading bid %s: %w", bidID, err)
	}
	findings, err := m.findPatterns(ctx, q, bid)
	if err != nil {
		return err
	}
	for _, f := range findings {
		if err := m.raiseFlag(ctx, bid, f); err != nil {
			return err
		}
	}
	return nil
}

// findPatterns runs every check on one bid.
func (m *Module) findPatterns(ctx context.Context, q *store.Queries, bid store.GetBidForAnalysisRow) ([]finding, error) {
	var findings []finding
	pair := func(rule string, other uuid.UUID, evidence map[string]any) {
		findings = append(findings, finding{rule: rule, subjects: []uuid.UUID{bid.BidderUserID, other}, evidence: evidence})
	}

	// The same address as another bidder on the lot.
	if bid.IPHash != nil {
		others, err := q.ListBiddersSharingAddress(ctx, store.ListBiddersSharingAddressParams{
			AuctionID: bid.AuctionID, BidderUserID: bid.BidderUserID, IPHash: bid.IPHash,
		})
		if err != nil {
			return nil, fmt.Errorf("bidding: comparing addresses: %w", err)
		}
		own, err := q.CountBidsFromOrigin(ctx, store.CountBidsFromOriginParams{
			AuctionID: bid.AuctionID, BidderUserID: bid.BidderUserID, IPHash: bid.IPHash,
		})
		if err != nil {
			return nil, fmt.Errorf("bidding: comparing addresses: %w", err)
		}
		for _, other := range others {
			pair(ruleSharedAddress, other.BidderUserID, map[string]any{
				"bids_from_same_address":  other.Bids + own,
				"first_seen_together_at":  laterOf(other.FirstAt, bid.AcceptedAt).UTC().Format(time.RFC3339),
				"triggering_bid_sequence": bid.Seq,
			})
		}
	}

	// The same device description as another bidder, when it is not simply a
	// browser many accounts use.
	if bid.UserAgentHash != nil {
		accounts, err := q.CountAccountsWithDevice(ctx, store.CountAccountsWithDeviceParams{
			UserAgentHash: bid.UserAgentHash, Since: bid.AcceptedAt.Add(-deviceLookback),
		})
		if err != nil {
			return nil, fmt.Errorf("bidding: comparing devices: %w", err)
		}
		if accounts <= commonDeviceAccounts {
			others, err := q.ListBiddersSharingDevice(ctx, store.ListBiddersSharingDeviceParams{
				AuctionID: bid.AuctionID, BidderUserID: bid.BidderUserID, UserAgentHash: bid.UserAgentHash,
			})
			if err != nil {
				return nil, fmt.Errorf("bidding: comparing devices: %w", err)
			}
			own, err := q.CountBidsFromOrigin(ctx, store.CountBidsFromOriginParams{
				AuctionID: bid.AuctionID, BidderUserID: bid.BidderUserID, UserAgentHash: bid.UserAgentHash,
			})
			if err != nil {
				return nil, fmt.Errorf("bidding: comparing devices: %w", err)
			}
			for _, other := range others {
				pair(ruleSharedDevice, other.BidderUserID, map[string]any{
					"bids_from_same_device":       other.Bids + own,
					"first_seen_together_at":      laterOf(other.FirstAt, bid.AcceptedAt).UTC().Format(time.RFC3339),
					"accounts_using_this_browser": accounts,
				})
			}
		}
	}

	sellerSide, err := m.sellerSideMatches(ctx, q, bid)
	if err != nil {
		return nil, err
	}
	findings = append(findings, sellerSide...)

	// Two accounts trading the lead, bid for bid.
	recent, err := q.ListRecentBidders(ctx, store.ListRecentBiddersParams{AuctionID: bid.AuctionID, Limit: alternatingRun})
	if err != nil {
		return nil, fmt.Errorf("bidding: reading recent bids: %w", err)
	}
	if other, ok := alternatingPair(recent, bid.BidderUserID); ok {
		pair(ruleAlternatingBidders, other, map[string]any{
			"alternating_bids": len(recent),
			"first_bid_at":     recent[len(recent)-1].AcceptedAt.UTC().Format(time.RFC3339),
			"last_bid_at":      recent[0].AcceptedAt.UTC().Format(time.RFC3339),
		})
	}

	// A burst from new accounts.
	burst, err := q.ListNewAccountBids(ctx, store.ListNewAccountBidsParams{
		AuctionID:    bid.AuctionID,
		WindowStart:  bid.AcceptedAt.Add(-burstWindow),
		WindowEnd:    bid.AcceptedAt,
		CreatedAfter: bid.AcceptedAt.Add(-newAccountAge),
	})
	if err != nil {
		return nil, fmt.Errorf("bidding: counting bids from new accounts: %w", err)
	}
	var (
		burstTotal int64
		accounts   []uuid.UUID
	)
	for _, row := range burst {
		burstTotal += row.Bids
		accounts = append(accounts, row.BidderUserID)
	}
	if burstTotal >= burstBids && slices.Contains(accounts, bid.BidderUserID) {
		findings = append(findings, finding{rule: ruleNewAccountBurst, subjects: accounts, wholeLot: true, evidence: map[string]any{
			"bids_in_window":       burstTotal,
			"window_minutes":       int(burstWindow / time.Minute),
			"new_accounts":         len(accounts),
			"account_age_max_days": int(newAccountAge / (24 * time.Hour)),
		}})
	}

	// The same identity number, or the same bank account, as another account
	// on the lot. Only the fact of the match is recorded.
	identities, err := q.ListIdentityMatches(ctx, store.ListIdentityMatchesParams{
		BidderUserID: bid.BidderUserID, AuctionID: bid.AuctionID, SellerUserID: bid.SellerUserID,
	})
	if err != nil {
		return nil, fmt.Errorf("bidding: comparing identity indexes: %w", err)
	}
	for _, other := range identities {
		pair(ruleSharedIdentity, other, map[string]any{
			"shared":             "national identity number",
			"other_account_role": relationOf(other, bid.SellerUserID),
		})
	}
	payouts, err := q.ListPayoutMatches(ctx, store.ListPayoutMatchesParams{
		BidderUserID: bid.BidderUserID, AuctionID: bid.AuctionID, SellerUserID: bid.SellerUserID,
	})
	if err != nil {
		return nil, fmt.Errorf("bidding: comparing payout indexes: %w", err)
	}
	for _, other := range payouts {
		pair(ruleSharedPayout, other, map[string]any{
			"shared":             "payout bank account",
			"other_account_role": relationOf(other, bid.SellerUserID),
		})
	}
	return findings, nil
}

func relationOf(account, seller uuid.UUID) string {
	if account == seller {
		return "seller"
	}
	return "bidder"
}

func laterOf(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// sellerSideMatches compares where the bid came from with where the seller, and
// the accounts on the seller's team, have signed in from.
func (m *Module) sellerSideMatches(ctx context.Context, q *store.Queries, bid store.GetBidForAnalysisRow) ([]finding, error) {
	if bid.IPHash == nil && bid.UserAgentHash == nil {
		return nil, nil
	}
	accounts, err := q.ListSellerSideAccounts(ctx, bid.SellerUserID)
	if err != nil {
		return nil, fmt.Errorf("bidding: listing the seller's side: %w", err)
	}
	origins, err := q.ListSessionOrigins(ctx, store.ListSessionOriginsParams{
		UserIds: accounts, Since: bid.AcceptedAt.Add(-sessionLookback), MaxRows: maxSessionRows,
	})
	if err != nil {
		return nil, fmt.Errorf("bidding: reading the seller side's sign-ins: %w", err)
	}
	sameAddress, sameDevice := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
	for _, origin := range origins {
		if origin.UserID == bid.BidderUserID {
			continue
		}
		if addr, err := netip.ParseAddr(origin.Address); err == nil && bid.IPHash != nil &&
			bytes.Equal(m.addressHash(addr), bid.IPHash) {
			sameAddress[origin.UserID] = true
		}
		if origin.UserAgent != "" && bid.UserAgentHash != nil && bytes.Equal(m.deviceHash(origin.UserAgent), bid.UserAgentHash) {
			sameDevice[origin.UserID] = true
		}
	}
	var findings []finding
	for _, account := range accounts {
		role := "seller"
		if account != bid.SellerUserID {
			role = "seller_team"
		}
		switch {
		case sameAddress[account]:
			findings = append(findings, finding{
				rule:     ruleSellerSharedAddress,
				subjects: []uuid.UUID{bid.BidderUserID, account},
				evidence: map[string]any{
					"bid_address_matches_sign_in_of": role,
					"same_device_description":        sameDevice[account],
					"triggering_bid_sequence":        bid.Seq,
				},
			})
		case sameDevice[account]:
			// On its own a matching browser says little, so it is raised only
			// together with the address above or when the browser is unusual.
			count, err := q.CountAccountsWithDevice(ctx, store.CountAccountsWithDeviceParams{
				UserAgentHash: bid.UserAgentHash, Since: bid.AcceptedAt.Add(-deviceLookback),
			})
			if err != nil {
				return nil, fmt.Errorf("bidding: comparing devices: %w", err)
			}
			if count <= commonDeviceAccounts {
				findings = append(findings, finding{
					rule:     ruleSellerSharedDevice,
					subjects: []uuid.UUID{bid.BidderUserID, account},
					evidence: map[string]any{
						"bid_device_matches_sign_in_of": role,
						"accounts_using_this_browser":   count,
						"triggering_bid_sequence":       bid.Seq,
					},
				})
			}
		}
	}
	return findings, nil
}

// alternatingPair reports whether the given bids, newest first, are a full run of
// two accounts taking turns, one of them the bidder, and names the other.
func alternatingPair(recent []store.ListRecentBiddersRow, bidder uuid.UUID) (uuid.UUID, bool) {
	if len(recent) < alternatingRun || recent[0].BidderUserID != bidder {
		return uuid.Nil, false
	}
	other := recent[1].BidderUserID
	if other == bidder {
		return uuid.Nil, false
	}
	for i, row := range recent {
		want := bidder
		if i%2 == 1 {
			want = other
		}
		if row.BidderUserID != want {
			return uuid.Nil, false
		}
	}
	return other, true
}

// raiseFlag records a finding once per rule, lot and set of accounts, and puts
// it in a case for review: the open case about the same accounts on the same lot
// when there is one, a new case otherwise.
//
// Findings about one lot are recorded one at a time, and everything that may take
// a while is waited for before anything of the auction is touched: a suspension
// of the account, before the transaction and without holding on to it, and the
// decision of the case. No bid ever waits behind a review.
func (m *Module) raiseFlag(ctx context.Context, bid store.GetBidForAnalysisRow, f finding) error {
	subjects := slices.Clone(f.subjects)
	slices.SortFunc(subjects, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	subjects = slices.Compact(subjects)
	names := make([]string, len(subjects))
	for i, id := range subjects {
		names[i] = id.String()
	}
	subjectKey := strings.Join(names, ",")
	flagID, flagKey := uuid.New(), f.rule+":"+bid.AuctionID.String()+":"+subjectKey

	evidence, err := json.Marshal(f.evidence)
	if err != nil {
		return fmt.Errorf("bidding: encoding the evidence of a %s flag: %w", f.rule, err)
	}
	if err := store.New(m.deps.Pool).AwaitAccount(ctx, bid.BidderUserID); err != nil {
		return fmt.Errorf("bidding: waiting for the bidder's account: %w", err)
	}
	return pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.SerialiseFlags(ctx, bid.AuctionID); err != nil {
			return fmt.Errorf("bidding: serialising the flags of a lot: %w", err)
		}
		known, err := q.HasBiddingFlag(ctx, store.HasBiddingFlagParams{
			DedupeKey: flagKey, WholeLot: f.wholeLot, AuctionID: bid.AuctionID, RuleCode: f.rule,
		})
		if err != nil {
			return fmt.Errorf("bidding: looking for an earlier %s flag: %w", f.rule, err)
		}
		if known {
			return nil
		}

		caseID, err := q.HoldOpenCase(ctx, store.HoldOpenCaseParams{AuctionID: &bid.AuctionID, SubjectUserIds: subjects})
		if errors.Is(err, pgx.ErrNoRows) {
			caseID, err = m.openFlagCase(ctx, tx, bid, f.rule, subjects, subjectKey, flagID)
		}
		if err != nil {
			return fmt.Errorf("bidding: finding the review case of a %s flag: %w", f.rule, err)
		}
		err = q.InsertBiddingFlag(ctx, store.InsertBiddingFlagParams{
			ID:             flagID,
			AuctionID:      bid.AuctionID,
			RuleCode:       f.rule,
			SubjectUserIds: subjects,
			Evidence:       evidence,
			DedupeKey:      flagKey,
			CaseID:         &caseID,
		})
		if err != nil {
			return fmt.Errorf("bidding: recording a %s flag: %w", f.rule, err)
		}
		return nil
	})
}

// openFlagCase opens a case about the given accounts on the bid's lot. The caller
// has made sure that none is open.
func (m *Module) openFlagCase(ctx context.Context, tx pgx.Tx, bid store.GetBidForAnalysisRow, rule string,
	subjects []uuid.UUID, subjectKey string, flagID uuid.UUID) (uuid.UUID, error) {
	auctionID, bidder := bid.AuctionID, bid.BidderUserID
	open := casework.OpenInput{
		Type:          casework.TypeSuspiciousBidding,
		Title:         fmt.Sprintf("Possible coordinated bidding on Lot %03d", bid.LotNumber),
		Summary:       "An automatic check found a pattern of bidding that is worth a look. It proves nothing by itself.",
		Details:       map[string]any{"first_rule": rule, "accounts": len(subjects)},
		Priority:      casework.PriorityNormal,
		SubjectUserID: &bidder,
		AuctionID:     &auctionID,
		OpenedByKind:  casework.ActorSystem,
		DedupeKey:     "suspicious_bidding:" + bid.AuctionID.String() + ":" + subjectKey,
	}
	reviewCase, created, err := m.deps.Cases.Open(ctx, tx, open)
	if err != nil || created {
		return reviewCase.ID, err
	}
	// The earlier case about these accounts was decided. A new pattern is a new
	// occurrence and gets a case of its own.
	open.DedupeKey += ":" + flagID.String()
	reviewCase, _, err = m.deps.Cases.Open(ctx, tx, open)
	return reviewCase.ID, err
}

// adminFlagSubject and adminBiddingFlag are the contract's AdminFlagSubject and
// AdminBiddingFlag.
type adminFlagSubject struct {
	Alias *string      `json:"alias"`
	User  adminUserRef `json:"user"`
}

type adminBiddingFlag struct {
	ID        uuid.UUID          `json:"id"`
	Auction   adminAuctionRef    `json:"auction"`
	RuleCode  string             `json:"rule_code"`
	Subjects  []adminFlagSubject `json:"subjects"`
	Evidence  json.RawMessage    `json:"evidence"`
	Status    string             `json:"status"`
	Case      *adminCaseRef      `json:"case"`
	CreatedAt time.Time          `json:"created_at"`
}

// flagViews turns flag rows into the staff view, loading the auctions, accounts
// and cases they name.
func (m *Module) flagViews(ctx context.Context, db pg.DBTX, rows []store.ListBiddingFlagsRow) ([]adminBiddingFlag, error) {
	views := make([]adminBiddingFlag, 0, len(rows))
	if len(rows) == 0 {
		return views, nil
	}
	q := store.New(db)
	var auctionIDs, userIDs, caseIDs []uuid.UUID
	for _, row := range rows {
		auctionIDs = append(auctionIDs, row.AuctionID)
		userIDs = append(userIDs, row.SubjectUserIds...)
		if row.CaseID != nil {
			caseIDs = append(caseIDs, *row.CaseID)
		}
	}
	auctionRows, err := q.ListAuctionRefs(ctx, auctionIDs)
	if err != nil {
		return nil, fmt.Errorf("bidding: reading the flagged auctions: %w", err)
	}
	auctions := make(map[uuid.UUID]adminAuctionRef, len(auctionRows))
	for _, row := range auctionRows {
		auctions[row.ID] = auctionRefOf(row)
	}
	userRows, err := q.ListUserRefs(ctx, userIDs)
	if err != nil {
		return nil, fmt.Errorf("bidding: reading the flagged accounts: %w", err)
	}
	users := make(map[uuid.UUID]adminUserRef, len(userRows))
	for _, row := range userRows {
		users[row.ID] = adminUserRef{ID: row.ID, DisplayName: row.DisplayName, Email: row.Email}
	}
	cases := map[uuid.UUID]adminCaseRef{}
	if len(caseIDs) > 0 {
		caseRows, err := q.ListCaseRefs(ctx, caseIDs)
		if err != nil {
			return nil, fmt.Errorf("bidding: reading the review cases: %w", err)
		}
		for _, row := range caseRows {
			cases[row.ID] = adminCaseRef{ID: row.ID, CaseNumber: int(row.CaseNumber), Type: row.Type, Status: row.Status}
		}
	}

	for _, row := range rows {
		aliasRows, err := q.ListFlagSubjectAliases(ctx, store.ListFlagSubjectAliasesParams{AuctionID: row.AuctionID, UserIds: row.SubjectUserIds})
		if err != nil {
			return nil, fmt.Errorf("bidding: reading the aliases of flagged accounts: %w", err)
		}
		aliases := make(map[uuid.UUID]string, len(aliasRows))
		for _, alias := range aliasRows {
			aliases[alias.UserID] = lotview.Alias(int(alias.AliasNo))
		}
		view := adminBiddingFlag{
			ID:        row.ID,
			Auction:   auctions[row.AuctionID],
			RuleCode:  row.RuleCode,
			Subjects:  make([]adminFlagSubject, 0, len(row.SubjectUserIds)),
			Evidence:  json.RawMessage(row.Evidence),
			Status:    row.Status,
			CreatedAt: utc(row.CreatedAt),
		}
		for _, id := range row.SubjectUserIds {
			user, known := users[id]
			if !known {
				continue
			}
			subject := adminFlagSubject{User: user}
			if alias, has := aliases[id]; has {
				subject.Alias = &alias
			}
			view.Subjects = append(view.Subjects, subject)
		}
		if row.CaseID != nil {
			if ref, known := cases[*row.CaseID]; known {
				view.Case = &ref
			}
		}
		views = append(views, view)
	}
	return views, nil
}

// flagsOfAuction returns the flags raised on one lot, newest first.
func (m *Module) flagsOfAuction(ctx context.Context, db pg.DBTX, auctionID uuid.UUID) ([]adminBiddingFlag, error) {
	rows, err := store.New(db).ListBiddingFlags(ctx, store.ListBiddingFlagsParams{
		AuctionID: &auctionID, PageLimit: 200, PageOffset: 0,
	})
	if err != nil {
		return nil, fmt.Errorf("bidding: reading the flags of auction %s: %w", auctionID, err)
	}
	return m.flagViews(ctx, db, rows)
}

// listAdminBiddingFlags handles GET /v1/admin/bidding-flags.
func (m *Module) listAdminBiddingFlags(w http.ResponseWriter, r *http.Request) error {
	status, err := enumQuery(r, "status", flagOpen, flagReviewed)
	if err != nil {
		return err
	}
	auctionID, err := uuidQuery(r, "auction_id")
	if err != nil {
		return err
	}
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := store.New(m.deps.Pool)
	total, err := q.CountBiddingFlags(ctx, store.CountBiddingFlagsParams{Status: status, AuctionID: auctionID})
	if err != nil {
		return fmt.Errorf("bidding: counting flags: %w", err)
	}
	rows, err := q.ListBiddingFlags(ctx, store.ListBiddingFlagsParams{
		Status: status, AuctionID: auctionID, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("bidding: listing flags: %w", err)
	}
	views, err := m.flagViews(ctx, m.deps.Pool, rows)
	if err != nil {
		return err
	}
	return writeNoStore(w, http.StatusOK, httpx.NewList(views, page.Info(total)))
}

// getAdminBiddingFlag handles GET /v1/admin/bidding-flags/{id}.
func (m *Module) getAdminBiddingFlag(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	row, err := store.New(m.deps.Pool).GetBiddingFlag(ctx, id)
	if err != nil {
		return notFoundOr(err, "flag")
	}
	views, err := m.flagViews(ctx, m.deps.Pool, []store.ListBiddingFlagsRow{store.ListBiddingFlagsRow(row)})
	if err != nil {
		return err
	}
	return writeNoStore(w, http.StatusOK, views[0])
}

// resolveSuspiciousBidding is the resolver of suspicious_bidding cases. Whatever
// the outcome, the case's flags are marked reviewed; "warn" sends the accounts
// under review a warning, and "suspend_accounts" has them suspended by the domain
// that owns accounts. Bids already accepted stay in the ledger and no auction is
// touched: a lot is cancelled only through its own two-person operation.
func (m *Module) resolveSuspiciousBidding(ctx context.Context, tx pgx.Tx, c casework.Case, in casework.ResolveInput) error {
	q := store.New(tx)
	if !in.Dismiss {
		switch in.Code {
		case resolutionNoAction:
		case resolutionWarn:
			if err := m.warnAccounts(ctx, tx, c); err != nil {
				return err
			}
		case resolutionSuspendAccounts:
			if err := m.suspendAccounts(ctx, tx, c, in); err != nil {
				return err
			}
		default:
			return apperr.Unprocessable(codeResolutionNotApplicable,
				"A suspicious-bidding case is resolved with no_action, warn or suspend_accounts.")
		}
	}
	if _, err := q.MarkCaseFlagsReviewed(ctx, &c.ID); err != nil {
		return fmt.Errorf("bidding: marking the flags of case %d reviewed: %w", c.Number, err)
	}
	return nil
}

// warnAccounts queues a warning to every account the case's flags name. The
// message says that bidding on a lot was reviewed and what the rules are; it names
// no other account and gives no evidence.
func (m *Module) warnAccounts(ctx context.Context, tx pgx.Tx, c casework.Case) error {
	q := store.New(tx)
	subjects, err := q.ListCaseFlagSubjects(ctx, &c.ID)
	if err != nil {
		return fmt.Errorf("bidding: listing the accounts under review: %w", err)
	}
	if len(subjects) == 0 {
		return apperr.Unprocessable(codeResolutionBlocked, "This case has no flagged accounts to warn.")
	}
	contacts, err := q.ListUserContacts(ctx, subjects)
	if err != nil {
		return fmt.Errorf("bidding: reading where to send the warning: %w", err)
	}
	brand := m.deps.Market.Brand
	for _, contact := range contacts {
		userID := contact.ID
		messageID, err := m.deps.Mail.QueueEmail(ctx, tx, mail.Message{
			To:       contact.Email,
			Subject:  "A reminder about the bidding rules",
			Template: templateBiddingWarning,
			UserID:   &userID,
			Text: "Hello " + contact.DisplayName + ",\n\n" +
				"We have reviewed recent bidding activity that involved your account. " +
				"Bids on " + brand.Name + " must be genuine and independent offers to buy. " +
				"Bidding on behalf of a seller, bidding to raise a price without the intention to buy, " +
				"and bidding in coordination with another account are not allowed, and can lead to " +
				"an account being suspended.\n\n" +
				"No action has been taken against your account. If you believe this message reached you in error, " +
				"reply to " + brand.SupportEmail + ".\n\n" +
				brand.Name + "\n",
			DedupeKey: "bidding_warning:" + c.ID.String() + ":" + userID.String(),
		})
		if err != nil {
			return fmt.Errorf("bidding: queueing the warning: %w", err)
		}
		if _, err := jobs.Enqueue(ctx, tx, mail.JobDeliverEmail, mail.DeliverEmailJob{MessageID: messageID},
			jobs.DedupeKey(mail.JobDeliverEmail+":"+messageID.String())); err != nil {
			return fmt.Errorf("bidding: %w", err)
		}
	}
	return nil
}

// suspendAccounts has the accounts under review suspended. The decision needs
// users.suspend as well as the permission to resolve the case, and it is carried
// out by the identity domain: this domain does not write accounts.
func (m *Module) suspendAccounts(ctx context.Context, tx pgx.Tx, c casework.Case, in casework.ResolveInput) error {
	q := store.New(tx)
	roles, err := q.GetStaffRoles(ctx, in.By)
	if err != nil {
		return fmt.Errorf("bidding: reading the roles of the member of staff: %w", err)
	}
	if !authz.Can(roles, authz.SuspendUsers) {
		return errForbidden
	}
	subjects, err := q.ListCaseFlagSubjects(ctx, &c.ID)
	if err != nil {
		return fmt.Errorf("bidding: listing the accounts under review: %w", err)
	}
	if len(subjects) == 0 {
		return apperr.Unprocessable(codeResolutionBlocked, "This case has no flagged accounts to suspend.")
	}
	if m.suspender == nil {
		return apperr.Unprocessable(codeResolutionBlocked,
			"Accounts cannot be suspended from a case yet: account suspension is not connected. Suspend each account from its own record, then resolve this case.")
	}
	if err := m.suspender.SuspendAccounts(ctx, tx, subjects, in.By, in.Reason); err != nil {
		return fmt.Errorf("bidding: suspending the accounts under review: %w", err)
	}
	return nil
}
