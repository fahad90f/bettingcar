package auctions

import "github.com/fahad90f/bettingcar/internal/platform/apperr"

// The refusals of this domain, with the codes the contract gives them.
var (
	errOwnLot = apperr.Forbidden(apperr.CodeForbidden,
		"You cannot do this on a lot you are selling.")
	errPartyToQuestion = apperr.Forbidden(apperr.CodeForbidden,
		"You asked this question or act for the seller of the lot, so another member of staff has to decide about it.")
	errQuestionsClosed = apperr.Conflict("questions_closed",
		"Questions on this lot are closed: the auction has ended.")
	errQuestionAnswered = apperr.Conflict("question_already_answered",
		"This question already has an answer that is published or awaiting review.")
	errDecisionNotApplicable = apperr.Conflict("decision_not_applicable",
		"There is nothing to decide: this text is not awaiting moderation.")
	errViewingNotAvailable = apperr.Conflict("viewing_not_available",
		"This lot cannot be viewed: the seller offers no viewings, or the auction has ended.")
	errViewingRequestExists = apperr.Conflict("viewing_request_exists",
		"You already have an open viewing request for this lot.")
	errViewingRequestClosed = apperr.Conflict("viewing_request_closed",
		"This viewing request can no longer be changed that way.")
	errSavedSearchLimit = apperr.Conflict("saved_search_limit_reached",
		"You have reached the number of saved searches an account can hold. Delete one to save another.")
)
