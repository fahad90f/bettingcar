package auctions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/auctions/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// Moderation statuses of a question and of its answer.
const (
	statusPending   = "pending"
	statusPublished = "published"
	statusRejected  = "rejected"
)

// Bounds of the texts, which equal the CHECK constraints of lot_questions.
const (
	minQuestionLength = 5
	maxQuestionLength = 1000
	minAnswerLength   = 1
	maxAnswerLength   = 2000
	minReasonLength   = 10
	maxReasonLength   = 1000
)

// Audit names of the moderation decisions.
const (
	targetQuestion               = "lot_question"
	actionQuestionPublished      = "question.published"
	actionQuestionRejected       = "question.rejected"
	actionQuestionAnswerApproved = "question_answer.published"
	actionQuestionAnswerRejected = "question_answer.rejected"
)

// ---------------------------------------------------------------------------
// The public list and asking
// ---------------------------------------------------------------------------

// The contract's PublicQuestion.
type (
	publicQuestion struct {
		ID      uuid.UUID     `json:"id"`
		Body    string        `json:"body"`
		AskedBy string        `json:"asked_by"`
		AskedAt time.Time     `json:"asked_at"`
		Answer  *publicAnswer `json:"answer"`
	}
	publicAnswer struct {
		Body           string    `json:"body"`
		AnsweredByRole string    `json:"answered_by_role"`
		AnsweredAt     time.Time `json:"answered_at"`
	}
)

// listAuctionQuestions serves GET /v1/auctions/{auction_id}/questions: the
// questions staff have published, each with its answer once that is published too.
func (m *Module) listAuctionQuestions(w http.ResponseWriter, r *http.Request) error {
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	// A draft has no page, and so no questions to list.
	if _, err := m.lots.Ref(ctx, m.deps.Pool, auctionID); err != nil {
		return err
	}
	q := m.queries()
	rows, err := q.ListPublishedQuestions(ctx, store.ListPublishedQuestionsParams{
		AuctionID: auctionID, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("auctions: listing the questions of auction %s: %w", auctionID, err)
	}
	total, err := q.CountPublishedQuestions(ctx, auctionID)
	if err != nil {
		return fmt.Errorf("auctions: counting the questions of auction %s: %w", auctionID, err)
	}
	items := make([]publicQuestion, 0, len(rows))
	for _, row := range rows {
		item := publicQuestion{
			ID: row.ID, Body: row.Body, AskedAt: row.CreatedAt.UTC(),
			AskedBy: publicAlias(row.AskerAliasNo, row.AskerIsBidder),
		}
		if row.AnswerBody != nil && row.AnsweredByRole != nil && row.AnsweredAt != nil {
			item.Answer = &publicAnswer{Body: *row.AnswerBody, AnsweredByRole: *row.AnsweredByRole, AnsweredAt: row.AnsweredAt.UTC()}
		}
		items = append(items, item)
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// questionInput is the contract's QuestionInput.
type questionInput struct {
	Body *string `json:"body"`
}

// submittedQuestion is the contract's SubmittedQuestion: the caller's own question.
type submittedQuestion struct {
	ID        uuid.UUID `json:"id"`
	AuctionID uuid.UUID `json:"auction_id"`
	Body      string    `json:"body"`
	Status    string    `json:"status"`
	AskedAt   time.Time `json:"asked_at"`
}

// askAuctionQuestion serves POST /v1/auctions/{auction_id}/questions. The question
// is stored pending: nothing is public until staff publish it.
func (m *Module) askAuctionQuestion(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	var in questionInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	if in.Body == nil {
		return apperr.Validation(apperr.Field("body", "required", "Is required."))
	}
	body, err := publicText("body", *in.Body, minQuestionLength, maxQuestionLength)
	if err != nil {
		return err
	}

	ctx := r.Context()
	var question store.InsertQuestionRow
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		lot, err := participantLot(ctx, q, auctionID, p.UserID)
		if err != nil {
			return err
		}
		if !open(lot.Phase) {
			return errQuestionsClosed
		}
		question, err = q.InsertQuestion(ctx, store.InsertQuestionParams{AuctionID: auctionID, AskerUserID: p.UserID, Body: body})
		if err != nil {
			return fmt.Errorf("auctions: storing a question on auction %s: %w", auctionID, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, submittedQuestion{
		ID: question.ID, AuctionID: question.AuctionID, Body: question.Body,
		Status: question.Status, AskedAt: question.CreatedAt.UTC(),
	})
}

// participantLot reads a published lot for someone who wants to ask about it or
// view it. A lot that is not public is not found; the seller of the lot, and
// anyone on the seller's team, is refused: neither may pose as a buyer on it.
func participantLot(ctx context.Context, q *store.Queries, auctionID, callerID uuid.UUID) (store.GetLotForParticipantRow, error) {
	lot, err := q.GetLotForParticipant(ctx, store.GetLotForParticipantParams{CallerID: callerID, AuctionID: auctionID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return lot, apperr.NotFound("auction")
	case err != nil:
		return lot, fmt.Errorf("auctions: reading auction %s: %w", auctionID, err)
	case lot.CallerSells:
		return lot, errOwnLot
	}
	return lot, nil
}

// ---------------------------------------------------------------------------
// The seller's side
// ---------------------------------------------------------------------------

// The contract's SellerQuestion.
type (
	sellerQuestion struct {
		ID        uuid.UUID      `json:"id"`
		Lot       lotview.LotRef `json:"lot"`
		Body      string         `json:"body"`
		AskedBy   string         `json:"asked_by"`
		AskedAt   time.Time      `json:"asked_at"`
		Answer    *sellerAnswer  `json:"answer"`
		CanAnswer bool           `json:"can_answer"`
	}
	sellerAnswer struct {
		Body           string    `json:"body"`
		Status         string    `json:"status"`
		AnsweredByRole string    `json:"answered_by_role"`
		AnsweredAt     time.Time `json:"answered_at"`
	}
)

// sellerQuestionOf renders a question for the seller of its lot. The row has no
// column that names the person who asked.
func sellerQuestionOf(row store.GetSellerQuestionRow, lot lotview.LotRef, auctionOpen bool) sellerQuestion {
	item := sellerQuestion{
		ID: row.ID, Lot: lot, Body: row.Body, AskedAt: row.CreatedAt.UTC(),
		AskedBy: publicAlias(row.AskerAliasNo, row.AskerIsBidder),
	}
	if row.AnswerBody != nil && row.AnswerStatus != nil && row.AnsweredByRole != nil && row.AnsweredAt != nil {
		item.Answer = &sellerAnswer{
			Body: *row.AnswerBody, Status: *row.AnswerStatus,
			AnsweredByRole: *row.AnsweredByRole, AnsweredAt: row.AnsweredAt.UTC(),
		}
	}
	item.CanAnswer = auctionOpen && answerable(row.AnswerStatus)
	return item
}

// answerable reports whether a question can take an answer: it has none, or only
// one that staff rejected.
func answerable(answerStatus *string) bool {
	return answerStatus == nil || *answerStatus == statusRejected
}

// sellerListing reads a listing the caller may act for: their own, or one of a
// seller whose team they are on. Any other listing is not found.
func sellerListing(ctx context.Context, q *store.Queries, listingID, callerID uuid.UUID) (store.GetListingForSellerRow, error) {
	listing, err := q.GetListingForSeller(ctx, store.GetListingForSellerParams{ListingID: listingID, CallerID: callerID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return listing, apperr.NotFound("listing")
	case err != nil:
		return listing, fmt.Errorf("auctions: reading listing %s: %w", listingID, err)
	}
	return listing, nil
}

// listListingQuestions serves GET /v1/seller/listings/{id}/questions: the published
// questions on the seller's lot, each with the answer given, whatever its
// moderation status.
func (m *Module) listListingQuestions(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	listingID, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	unanswered, err := queryBool(r, "unanswered")
	if err != nil {
		return err
	}
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := m.queries()
	listing, err := sellerListing(ctx, q, listingID, p.UserID)
	if err != nil {
		return err
	}
	// Before its auction is published a listing has no questions.
	if listing.AuctionID == nil || listing.Phase == nil {
		return httpx.JSON(w, http.StatusOK, httpx.NewList([]sellerQuestion{}, page.Info(0)))
	}
	lot, err := m.lots.Ref(ctx, m.deps.Pool, *listing.AuctionID)
	if err != nil {
		return err
	}
	rows, err := q.ListSellerQuestions(ctx, store.ListSellerQuestionsParams{
		AuctionID: *listing.AuctionID, Unanswered: unanswered, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("auctions: listing the questions of listing %s: %w", listingID, err)
	}
	total, err := q.CountSellerQuestions(ctx, store.CountSellerQuestionsParams{AuctionID: *listing.AuctionID, Unanswered: unanswered})
	if err != nil {
		return fmt.Errorf("auctions: counting the questions of listing %s: %w", listingID, err)
	}
	items := make([]sellerQuestion, 0, len(rows))
	for _, row := range rows {
		items = append(items, sellerQuestionOf(store.GetSellerQuestionRow(row), lot, open(*listing.Phase)))
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// queryBool reads an optional boolean query parameter; absent means false.
func queryBool(r *http.Request, name string) (bool, error) {
	switch httpx.QueryString(r, name) {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	}
	return false, apperr.Validation(apperr.Field(name, "invalid_value", "Must be true or false."))
}

// answerInput is the contract's QuestionAnswerInput.
type answerInput struct {
	Body *string `json:"body"`
}

// answerQuestion serves POST /v1/seller/questions/{id}/answer. The answer is
// stored pending and is published only after staff have reviewed it.
func (m *Module) answerQuestion(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	questionID, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in answerInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	if in.Body == nil {
		return apperr.Validation(apperr.Field("body", "required", "Is required."))
	}
	body, err := publicText("body", *in.Body, minAnswerLength, maxAnswerLength)
	if err != nil {
		return err
	}

	ctx := r.Context()
	var (
		answered store.GetSellerQuestionRow
		phase    string
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		// Only a published question on a lot the caller sells exists for them;
		// the row is locked so that two answers cannot both be stored.
		question, err := q.LockQuestionForSeller(ctx, store.LockQuestionForSellerParams{QuestionID: questionID, CallerID: p.UserID})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return apperr.NotFound("question")
		case err != nil:
			return fmt.Errorf("auctions: reading question %s: %w", questionID, err)
		}
		if phase, err = q.GetAuctionPhase(ctx, question.AuctionID); err != nil {
			return fmt.Errorf("auctions: reading the phase of auction %s: %w", question.AuctionID, err)
		}
		switch {
		case !open(phase):
			return errQuestionsClosed
		case !answerable(question.AnswerStatus):
			return errQuestionAnswered
		}
		if err := q.SetQuestionAnswer(ctx, store.SetQuestionAnswerParams{Body: &body, AnsweredBy: &p.UserID, QuestionID: questionID}); err != nil {
			return fmt.Errorf("auctions: storing the answer to question %s: %w", questionID, err)
		}
		if answered, err = q.GetSellerQuestion(ctx, questionID); err != nil {
			return fmt.Errorf("auctions: reading question %s after the answer: %w", questionID, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	lot, err := m.lots.Ref(ctx, m.deps.Pool, answered.AuctionID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, sellerQuestionOf(answered, lot, open(phase)))
}

// ---------------------------------------------------------------------------
// Moderation
// ---------------------------------------------------------------------------

// The contract's AdminQuestion and the references it embeds. Unlike every other
// shape in this file it names the accounts behind a question: it is served to
// moderators only.
type (
	adminQuestion struct {
		ID               uuid.UUID            `json:"id"`
		Auction          adminAuctionRef      `json:"auction"`
		Body             string               `json:"body"`
		Status           string               `json:"status"`
		Asker            adminUserRef         `json:"asker"`
		Answer           *adminQuestionAnswer `json:"answer"`
		ModeratedBy      *adminStaffRef       `json:"moderated_by"`
		ModeratedAt      *time.Time           `json:"moderated_at"`
		ModerationReason *string              `json:"moderation_reason"`
		AskedAt          time.Time            `json:"asked_at"`
	}
	adminQuestionAnswer struct {
		Body           string       `json:"body"`
		Status         string       `json:"status"`
		AnsweredBy     adminUserRef `json:"answered_by"`
		AnsweredByRole string       `json:"answered_by_role"`
		AnsweredAt     time.Time    `json:"answered_at"`
	}
	adminAuctionRef struct {
		AuctionID uuid.UUID `json:"auction_id"`
		LotNumber int       `json:"lot_number"`
		Slug      string    `json:"slug"`
		Title     string    `json:"title"`
		Status    string    `json:"status"`
	}
	adminUserRef struct {
		ID          uuid.UUID `json:"id"`
		DisplayName string    `json:"display_name"`
		Email       string    `json:"email"`
	}
	adminStaffRef struct {
		ID          uuid.UUID `json:"id"`
		DisplayName string    `json:"display_name"`
	}
)

func adminQuestionOf(row store.GetAdminQuestionRow, lot lotview.LotRef) adminQuestion {
	item := adminQuestion{
		ID: row.ID,
		Auction: adminAuctionRef{
			AuctionID: lot.AuctionID, LotNumber: lot.LotNumber, Slug: lot.Slug, Title: lot.Title, Status: row.AuctionStatus,
		},
		Body:             row.Body,
		Status:           row.Status,
		Asker:            adminUserRef{ID: row.AskerUserID, DisplayName: row.AskerName, Email: row.AskerEmail},
		ModerationReason: row.ModerationReason,
		AskedAt:          row.CreatedAt.UTC(),
	}
	if row.ModeratedBy != nil && row.ModeratorName != nil {
		item.ModeratedBy = &adminStaffRef{ID: *row.ModeratedBy, DisplayName: *row.ModeratorName}
	}
	if row.ModeratedAt != nil {
		at := row.ModeratedAt.UTC()
		item.ModeratedAt = &at
	}
	if row.AnswerBody != nil && row.AnswerStatus != nil && row.AnsweredByUserID != nil &&
		row.AnsweredByRole != nil && row.AnsweredAt != nil && row.AnswererName != nil && row.AnswererEmail != nil {
		item.Answer = &adminQuestionAnswer{
			Body:           *row.AnswerBody,
			Status:         *row.AnswerStatus,
			AnsweredBy:     adminUserRef{ID: *row.AnsweredByUserID, DisplayName: *row.AnswererName, Email: *row.AnswererEmail},
			AnsweredByRole: *row.AnsweredByRole,
			AnsweredAt:     row.AnsweredAt.UTC(),
		}
	}
	return item
}

// listAdminQuestions serves GET /v1/admin/questions: the moderation queue and the
// decided questions, with the accounts behind them.
func (m *Module) listAdminQuestions(w http.ResponseWriter, r *http.Request) error {
	var problems []apperr.FieldError
	var status *string
	if raw := httpx.QueryString(r, "status"); raw != "" {
		if !slices.Contains([]string{statusPending, statusPublished, statusRejected}, raw) {
			problems = append(problems, apperr.Field("status", "invalid_value", "Must be one of: pending, published, rejected."))
		}
		status = &raw
	}
	var auctionID *uuid.UUID
	if raw := httpx.QueryString(r, "auction_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || len(raw) != 36 {
			problems = append(problems, apperr.Field("auction_id", "invalid_uuid", "Must be a UUID."))
		}
		auctionID = &id
	}
	page, err := pageOf(r)
	if err != nil {
		problems = append(problems, fieldErrors(err)...)
	}
	if len(problems) > 0 {
		return apperr.Validation(problems...)
	}

	ctx := r.Context()
	q := m.queries()
	rows, err := q.ListAdminQuestions(ctx, store.ListAdminQuestionsParams{
		AuctionID: auctionID, Status: status, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("auctions: listing questions for moderation: %w", err)
	}
	total, err := q.CountAdminQuestions(ctx, store.CountAdminQuestionsParams{AuctionID: auctionID, Status: status})
	if err != nil {
		return fmt.Errorf("auctions: counting questions for moderation: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.AuctionID)
	}
	lots, err := m.lotRefs(r, ids)
	if err != nil {
		return err
	}
	items := make([]adminQuestion, 0, len(rows))
	for _, row := range rows {
		lot, known := lots[row.AuctionID]
		if !known {
			return fmt.Errorf("auctions: question %s is on auction %s, which is not public", row.ID, row.AuctionID)
		}
		items = append(items, adminQuestionOf(store.GetAdminQuestionRow(row), lot))
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// moderationInput is the contract's AdminQuestionModerationInput.
type moderationInput struct {
	Target   *string `json:"target"`
	Decision *string `json:"decision"`
	Reason   *string `json:"reason"`
}

const (
	moderateQuestion = "question"
	moderateAnswer   = "answer"
	decisionPublish  = "publish"
	decisionReject   = "reject"
)

// moderateAdminQuestion serves POST /v1/admin/questions/{id}/moderate: a member
// of staff publishes or rejects a question's text or its answer. The decision, the
// audit entry and the notification it causes commit together.
func (m *Module) moderateAdminQuestion(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	questionID, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in moderationInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	target, decision, reason, err := in.validate()
	if err != nil {
		return err
	}

	ctx := r.Context()
	var decided store.GetAdminQuestionRow
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		question, err := q.LockQuestionForModeration(ctx, store.LockQuestionForModerationParams{QuestionID: questionID, Moderator: p.UserID})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return apperr.NotFound("question")
		case err != nil:
			return fmt.Errorf("auctions: reading question %s: %w", questionID, err)
		case question.IsParty:
			return errPartyToQuestion
		}
		lot, err := m.lots.Ref(ctx, tx, question.AuctionID)
		if err != nil {
			return err
		}
		phase, err := q.GetAuctionPhase(ctx, question.AuctionID)
		if err != nil {
			return fmt.Errorf("auctions: reading the phase of auction %s: %w", question.AuctionID, err)
		}

		status, action := statusPublished, ""
		if decision == decisionReject {
			status = statusRejected
		}
		switch target {
		case moderateQuestion:
			if question.Status != statusPending {
				return errDecisionNotApplicable
			}
			if err := q.DecideQuestion(ctx, store.DecideQuestionParams{
				Status: status, ModeratedBy: &p.UserID, Reason: &reason, QuestionID: questionID,
			}); err != nil {
				return fmt.Errorf("auctions: deciding question %s: %w", questionID, err)
			}
			action = actionQuestionRejected
			if decision == decisionPublish {
				action = actionQuestionPublished
				// The seller is asked to answer while an answer can still be given.
				if open(phase) {
					if err := notify.Enqueue(ctx, tx, notify.Notice{
						UserID:    question.SellerUserID,
						Type:      notify.QuestionReceived,
						DedupeKey: questionID.String(),
						Link:      "/selling/listings/" + question.ListingID.String(),
						Data:      questionNoticeData(lot, questionID),
					}); err != nil {
						return err
					}
				}
			}
		case moderateAnswer:
			// An answer is decided only while it waits, and only under a question
			// that is itself public.
			if question.Status != statusPublished || question.AnswerStatus == nil || *question.AnswerStatus != statusPending {
				return errDecisionNotApplicable
			}
			if err := q.DecideQuestionAnswer(ctx, store.DecideQuestionAnswerParams{AnswerStatus: &status, QuestionID: questionID}); err != nil {
				return fmt.Errorf("auctions: deciding the answer to question %s: %w", questionID, err)
			}
			action = actionQuestionAnswerRejected
			if decision == decisionPublish {
				action = actionQuestionAnswerApproved
				if err := notify.Enqueue(ctx, tx, notify.Notice{
					UserID:    question.AskerUserID,
					Type:      notify.QuestionAnswered,
					DedupeKey: questionID.String(),
					Link:      lotview.CanonicalPath(lot.LotNumber, lot.Slug),
					Data:      questionNoticeData(lot, questionID),
				}); err != nil {
					return err
				}
			}
		}

		// The entry says what was decided and why, never what the text said.
		if err := audit.Record(ctx, tx, audit.Entry{
			ActorUserID: &p.UserID,
			ActorKind:   audit.ActorStaff,
			ActorRoles:  p.Roles,
			Action:      action,
			TargetType:  targetQuestion,
			TargetID:    questionID.String(),
			Reason:      reason,
			Metadata:    map[string]any{"auction_id": question.AuctionID.String(), "lot_number": lot.LotNumber},
			RequestID:   httpx.RequestIDFrom(ctx),
			IP:          httpx.ClientIPFrom(ctx),
		}); err != nil {
			return fmt.Errorf("auctions: recording the decision on question %s: %w", questionID, err)
		}
		if decided, err = q.GetAdminQuestion(ctx, questionID); err != nil {
			return fmt.Errorf("auctions: reading question %s after the decision: %w", questionID, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	lot, err := m.lots.Ref(ctx, m.deps.Pool, decided.AuctionID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, adminQuestionOf(decided, lot))
}

func (in moderationInput) validate() (target, decision, reason string, err error) {
	var problems []apperr.FieldError
	switch {
	case in.Target == nil:
		problems = append(problems, apperr.Field("target", "required", "Is required."))
	case *in.Target != moderateQuestion && *in.Target != moderateAnswer:
		problems = append(problems, apperr.Field("target", "invalid_value", "Must be question or answer."))
	default:
		target = *in.Target
	}
	switch {
	case in.Decision == nil:
		problems = append(problems, apperr.Field("decision", "required", "Is required."))
	case *in.Decision != decisionPublish && *in.Decision != decisionReject:
		problems = append(problems, apperr.Field("decision", "invalid_value", "Must be publish or reject."))
	default:
		decision = *in.Decision
	}
	switch {
	case in.Reason == nil:
		problems = append(problems, apperr.Field("reason", "required", "Is required."))
	default:
		reason = strings.TrimSpace(*in.Reason)
		switch {
		case utf8.RuneCountInString(reason) < minReasonLength:
			problems = append(problems, apperr.Field("reason", "too_short", "Give a reason of at least 10 characters."))
		case utf8.RuneCountInString(*in.Reason) > maxReasonLength:
			problems = append(problems, apperr.Field("reason", "too_long", "Must be at most 1000 characters."))
		case !printable(reason):
			problems = append(problems, apperr.Field("reason", "invalid_characters", "Must be plain text."))
		}
	}
	if len(problems) > 0 {
		return "", "", "", apperr.Validation(problems...)
	}
	return target, decision, reason, nil
}

// questionNoticeData is the data of the two notices about a question. It names the
// lot and the question and carries none of the text.
func questionNoticeData(lot lotview.LotRef, questionID uuid.UUID) map[string]any {
	return map[string]any{
		"auction_id":  lot.AuctionID.String(),
		"question_id": questionID.String(),
		"lot_number":  lot.LotNumber,
		"lot_title":   lot.Title,
	}
}
