package vehicles

import "github.com/fahad90f/bettingcar/internal/platform/apperr"

// The refusals of this domain, with the codes and statuses of the API contract
// (api/src/seller.yaml, admin-reviews.yaml, admin-operations.yaml).
var (
	errForbidden = apperr.Forbidden(apperr.CodeForbidden, "You do not have permission to do this.")

	// Seller profile.
	errSellerProfileLocked = apperr.Conflict("seller_profile_locked",
		"Your seller profile has been submitted and can no longer be edited.")
	errProfileIncomplete = apperr.Unprocessable("profile_incomplete",
		"Your seller profile is not complete yet.")
	errSellerProfileRequired = apperr.Conflict("seller_profile_required",
		"Submit your seller profile first.")
	errSellerSuspended = apperr.Forbidden(apperr.CodeForbidden,
		"Your seller profile is suspended. Contact support to find out more.")

	// Team.
	errTeamMemberNotFound = apperr.Unprocessable("team_member_not_found",
		"No account uses this email address.")
	errCannotAddSelf    = apperr.Unprocessable("cannot_add_self", "You cannot add your own account to your team.")
	errTeamMemberExists = apperr.Conflict("team_member_exists", "This account is already on your team.")
	errTeamLimitReached = apperr.Conflict("team_limit_reached", "Your team has reached the largest size allowed.")

	// Payout destination.
	errPayoutChangePending = apperr.Conflict("payout_change_pending",
		"A bank account is already waiting for approval. Wait for the decision before requesting another.")
	errApprovalAlreadyPending = apperr.Conflict("approval_already_pending",
		"A request for this destination is already waiting for its second approval.")
	errApprovalNotExecutable = apperr.Conflict("approval_not_executable",
		"This payout destination can no longer be activated.")

	// Listings.
	errListingNotEditable = apperr.Conflict("listing_not_editable", "This listing can no longer be changed.")
	errVersionConflict    = apperr.Conflict("version_conflict",
		"This listing has changed since you opened it. Nothing was saved.")
	errDraftLimitReached = apperr.Conflict("draft_limit_reached",
		"You have reached the largest number of drafts allowed. Submit or delete one first.")
	errListingNotDeletable = apperr.Conflict("listing_not_deletable",
		"Only a draft that was never submitted can be deleted. Withdraw this listing instead.")
	errListingNotWithdrawable = apperr.Conflict("listing_not_withdrawable",
		"This listing cannot be withdrawn. Once an auction is published, only staff can cancel it.")
	errListingNotRelistable = apperr.Conflict("listing_not_relistable",
		"Only a listing that has ended without a standing sale can be relisted.")
	errDuplicateVehicle = apperr.Conflict("duplicate_vehicle",
		"A vehicle with this chassis number already has an active listing. A vehicle can be listed once at a time.")
	errTermsAcceptanceRequired = apperr.Unprocessable("terms_acceptance_required",
		"Accept the current seller terms to submit this listing.")
	errTermsVersionMismatch = apperr.Unprocessable("terms_version_mismatch",
		"The seller terms have changed. Read the current version and accept it.")

	// Staff decisions.
	errDecisionNotApplicable = apperr.Conflict("decision_not_applicable",
		"This decision does not apply to the record as it stands.")
	errIdentityDocumentMissing = apperr.Unprocessable("identity_document_missing",
		"Verification needs an identity document on file that has passed the malware scan.")
	errListingNotApprovable = apperr.Unprocessable("listing_not_approvable",
		"This listing cannot be approved yet.")
	errVerificationEvidenceMissing = apperr.Unprocessable("verification_evidence_missing",
		"A verification label needs its evidence on record.")
	errAssetNotUsable = apperr.Unprocessable("asset_not_usable",
		"The file named cannot be used here.")
	errInspectionRequired = apperr.Unprocessable("inspection_required",
		"Record the independent inspection before entering its findings.")
	errOwnRecord = apperr.Forbidden(apperr.CodeForbidden,
		"You cannot review a record of your own, or of a seller whose team you are on.")
)

const (
	codeListingIncomplete = "listing_incomplete"
)
