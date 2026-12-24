package seed

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// questionText is a question on a lot. One without an answer waits for its seller;
// one that is pending waits for staff.
type questionText struct {
	lot     int
	asker   string
	ago     time.Duration
	pending bool
	body    string
	answer  string
}

var questions = []questionText{
	{lot: 24, asker: "bilal", ago: 98 * time.Hour,
		body:   "Was the rear bumper replaced or only repainted after the parking scrape in 2024?",
		answer: "Only the right corner was filled and repainted. The bumper is the original one and its clips are intact."},
	{lot: 24, asker: "zainab", ago: 71 * time.Hour,
		body:   "Which parts of the tool kit are missing?",
		answer: "The tyre inflator is missing. The jack, the wheel spanner and the towing eye are in the boot."},
	{lot: 24, asker: "newcomer", ago: 30 * time.Hour,
		body:   "When were the front brake pads last changed?",
		answer: "They are the original pads. The dealership measured about half of their thickness left at the last service."},
	{lot: 33, asker: "ayesha", ago: 52 * time.Hour,
		body:   "Does the roof blind close fully, even if slowly?",
		answer: "Yes. It opens and closes fully and takes about twice as long as it should."},
	{lot: 38, asker: "omar", ago: 44 * time.Hour,
		body:   "Is a replacement soft top included in the sale?",
		answer: "No. The car is sold with the soft top that is on it."},
	{lot: 40, asker: "hina", ago: 3 * time.Hour,
		body: "Are the tyres the ones the car was delivered with?"},
	{lot: 36, asker: "bilal", ago: 27 * time.Hour,
		body: "Has the hybrid battery ever been repaired or replaced?"},
	{lot: 37, asker: "hina", ago: 95 * time.Minute, pending: true,
		body: "Has the vehicle been used for towing, and is a tow bar included?"},
}

// viewingText is a request to view a vehicle, with the seller's reply if there is
// one.
type viewingText struct {
	lot     int
	buyer   string
	ago     time.Duration
	window  string
	message string
	status  string
	reply   string
}

var viewings = []viewingText{
	{lot: 24, buyer: "hina", ago: 80 * time.Hour, window: "Thursday between 14:00 and 16:00",
		message: "I would like to look at the rear bumper and start the engine cold.", status: "confirmed",
		reply: "Thursday at 14:30 works. The car will not have been started that day."},
	{lot: 38, buyer: "usman", ago: 50 * time.Hour, window: "Any weekday morning",
		message: "", status: "declined", reply: "Sorry, I can only show the car on Sundays."},
	{lot: 36, buyer: "ayesha", ago: 5 * time.Hour, window: "Saturday between 11:00 and 13:00",
		message: "I would like to see the service invoices and drive the car once around the block.", status: "requested"},
}

// watching says who watches which lots.
var watching = map[string][]int{
	"ayesha":      {24, 33, 36, 40, 42},
	"bilal":       {24, 31, 38},
	"hina":        {33, 40, 21},
	"omar":        {24, 37, 42},
	"zainab":      {31, 43},
	"usman":       {36, 37},
	"indus_agent": {40, 42},
	"newcomer":    {43, 24},
	"kamran":      {24},
}

// searchText is a saved search as its owner filled it in.
type searchText struct {
	owner string
	name  string
	ago   time.Duration
	// filters are the contract's CatalogueFiltersInput.
	filters map[string]any
	email   bool
	// matched is a lot the owner was told about when it was published.
	matched int
}

var searches = []searchText{
	{owner: "ayesha", name: "Automatic SUVs up to 9 million", ago: 12 * day, email: true, matched: 40,
		filters: map[string]any{"view": "upcoming", "body_type": []string{"suv", "crossover"}, "transmission": "automatic", "price_max": "9000000"}},
	{owner: "ayesha", name: "Hondas in Lahore", ago: 20 * day,
		filters: map[string]any{"view": "live", "make": []string{"Honda"}, "city": []string{"Lahore"}}},
	{owner: "omar", name: "Diesel four-wheel drives", ago: 15 * day, email: true, matched: 42,
		filters: map[string]any{"view": "upcoming", "fuel_type": []string{"diesel"}}},
	{owner: "newcomer", name: "Small cars without a reserve", ago: 21 * time.Hour,
		filters: map[string]any{"view": "live", "body_type": []string{"hatchback"}, "reserve": "no_reserve"}},
}

// seedActivity writes what people have done around the lots besides bidding.
func (s *seeder) seedActivity(ctx context.Context) error {
	err := pg.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		for _, question := range questions {
			if err := s.insertQuestion(ctx, tx, question); err != nil {
				return fmt.Errorf("a question on lot %d: %w", question.lot, err)
			}
		}
		for _, viewing := range viewings {
			if err := s.insertViewing(ctx, tx, viewing); err != nil {
				return fmt.Errorf("a viewing of lot %d: %w", viewing.lot, err)
			}
		}
		return s.insertWatchlists(ctx, tx)
	})
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	for _, search := range searches {
		if err := s.saveSearch(ctx, search); err != nil {
			return err
		}
	}
	return nil
}

func (s *seeder) lot(number int) (*auction, error) {
	a, ok := s.auctions[number]
	if !ok {
		return nil, fmt.Errorf("the inventory has no lot %d", number)
	}
	return a, nil
}

const (
	questionReason = "The question is about the vehicle and contains no contact details."
	answerReason   = "The answer replies to the question and contains no contact details."
)

func (s *seeder) insertQuestion(ctx context.Context, tx pgx.Tx, question questionText) error {
	a, err := s.lot(question.lot)
	if err != nil {
		return err
	}
	asker, seller, support := s.accounts[question.asker], a.listing.seller, s.accounts["support"]
	id, askedAt := uuid.New(), s.ago(question.ago)
	moderatedAt := askedAt.Add(38 * time.Minute)
	answeredAt := moderatedAt.Add(2*time.Hour + 10*time.Minute)
	answered := question.answer != ""
	_, err = tx.Exec(ctx, `
		INSERT INTO lot_questions (id, auction_id, asker_user_id, body, status, moderated_by, moderated_at, moderation_reason,
		                           answer_body, answer_status, answered_by_user_id, answered_by_role, answered_at, created_at)
		VALUES ($1, $2, $3, $4, CASE WHEN $5::boolean THEN 'pending' ELSE 'published' END,
		        CASE WHEN NOT $5::boolean THEN $6::uuid END, CASE WHEN NOT $5::boolean THEN $7::timestamptz END,
		        CASE WHEN NOT $5::boolean THEN $8::text END,
		        CASE WHEN $9::boolean THEN $10::text END, CASE WHEN $9::boolean THEN 'published' END,
		        CASE WHEN $9::boolean THEN $11::uuid END, CASE WHEN $9::boolean THEN 'seller' END,
		        CASE WHEN $9::boolean THEN $12::timestamptz END, $13)`,
		id, a.id, asker.id, question.body, question.pending, support.id, moderatedAt, questionReason,
		answered, question.answer, seller.id, answeredAt, askedAt)
	if err != nil || question.pending {
		return err
	}
	facts := map[string]any{"auction_id": a.id.String(), "lot_number": question.lot}
	data := func() map[string]any { return a.lotData(map[string]any{"question_id": id.String()}) }
	s.audit(moderatedAt, byStaff(support, "question.published", "lot_question", id.String(), questionReason, facts))
	s.notice(moderatedAt, notify.Notice{UserID: seller.id, Type: notify.QuestionReceived, DedupeKey: id.String(),
		Link: a.listing.sellerPath(), Data: data()})
	if answered {
		publishedAt := answeredAt.Add(25 * time.Minute)
		s.audit(publishedAt, byStaff(support, "question_answer.published", "lot_question", id.String(), answerReason, facts))
		s.notice(publishedAt, notify.Notice{UserID: asker.id, Type: notify.QuestionAnswered, DedupeKey: id.String(),
			Link: a.path(), Data: data()})
	}
	return nil
}

func (s *seeder) insertViewing(ctx context.Context, tx pgx.Tx, viewing viewingText) error {
	a, err := s.lot(viewing.lot)
	if err != nil {
		return err
	}
	if a.listing.text.viewing == "" {
		return errors.New("the vehicle cannot be viewed")
	}
	id, buyer, askedAt := uuid.New(), s.accounts[viewing.buyer], s.ago(viewing.ago)
	var respondedAt *time.Time
	if viewing.status != "requested" {
		respondedAt = ptr(askedAt.Add(3*time.Hour + 5*time.Minute))
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO viewing_requests (id, auction_id, user_id, preferred_window, message, status, response_note, responded_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		id, a.id, buyer.id, viewing.window, orNil(viewing.message), viewing.status, orNil(viewing.reply), respondedAt, askedAt)
	if err != nil {
		return err
	}
	s.notice(askedAt, notify.Notice{UserID: a.listing.seller.id, Type: notify.ViewingRequestReceived, DedupeKey: id.String(),
		Link: a.listing.sellerPath(), Data: a.lotData(map[string]any{"viewing_request_id": id.String()})})
	if respondedAt != nil {
		s.notice(*respondedAt, notify.Notice{UserID: buyer.id, Type: notify.ViewingRequestUpdated, DedupeKey: id.String() + ":" + viewing.status,
			Link: a.path(), Data: a.lotData(map[string]any{"viewing_request_id": id.String(), "status": viewing.status})})
	}
	return nil
}

func (s *seeder) insertWatchlists(ctx context.Context, tx pgx.Tx) error {
	for _, key := range s.order {
		who := s.accounts[key]
		for i, number := range watching[key] {
			a, err := s.lot(number)
			if err != nil {
				return fmt.Errorf("the watchlist of %s: %w", key, err)
			}
			since := s.publishedAt(a.spec).Add(time.Duration(50+17*i+7*who.number) * time.Minute)
			if since.Before(who.createdAt) {
				since = who.createdAt.Add(time.Duration(i+1) * time.Hour)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO watchlist (user_id, auction_id, created_at) VALUES ($1, $2, $3)`,
				who.id, a.id, since); err != nil {
				return fmt.Errorf("the watchlist of %s: %w", key, err)
			}
		}
	}
	return nil
}

// saveSearch saves a search through the application, which stores the filters in its
// own normalised form, and then gives it its age.
func (s *seeder) saveSearch(ctx context.Context, search searchText) error {
	owner := s.accounts[search.owner]
	var saved struct {
		ID uuid.UUID `json:"id"`
	}
	err := s.actAs(ctx, owner, http.MethodPost, "/v1/me/saved-searches", map[string]any{
		"name": search.name, "filters": search.filters, "notify_in_app": true, "notify_email": search.email,
	}, &saved)
	if err != nil {
		return err
	}
	var notifiedAt *time.Time
	if search.matched != 0 {
		a, err := s.lot(search.matched)
		if err != nil {
			return fmt.Errorf("seed: the saved search of %s: %w", search.owner, err)
		}
		at := s.publishedAt(a.spec).Add(8 * time.Second)
		notifiedAt = &at
		s.notice(at, notify.Notice{
			UserID: owner.id, Type: notify.SavedSearchMatch, DedupeKey: saved.ID.String() + ":" + a.id.String(), Link: a.path(),
			Data: a.lotData(map[string]any{"saved_search_id": saved.ID.String(), "search_name": search.name, "match_count": 1}),
		})
	}
	_, err = s.deps.Pool.Exec(ctx, `UPDATE saved_searches SET created_at = $2, last_notified_at = $3 WHERE id = $1`,
		saved.ID, s.ago(search.ago), notifiedAt)
	if err != nil {
		return fmt.Errorf("seed: dating the saved search of %s: %w", search.owner, err)
	}
	return nil
}
