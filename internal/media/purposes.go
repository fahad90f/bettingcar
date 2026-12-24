package media

import (
	"net/http"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
)

// Purposes of an upload, as stored in media_assets.purpose.
const (
	PurposeListingPhoto          = "listing_photo"
	PurposeListingDocumentPublic = "listing_document_public"
	PurposeOwnershipDocument     = "ownership_document"
	PurposeAuthorityDocument     = "authority_document"
	PurposeIdentityDocument      = "identity_document"
	PurposeInspectionReport      = "inspection_report"
	PurposeServiceEvidence       = "service_evidence"
	PurposeHandoverEvidence      = "handover_evidence"
	PurposeTransferEvidence      = "transfer_evidence"
	PurposeDisputeEvidence       = "dispute_evidence"
	PurposePaymentReceipt        = "payment_receipt"
)

// Asset statuses, as stored in media_assets.status.
const (
	StatusPendingUpload = "pending_upload"
	StatusQuarantined   = "quarantined"
	StatusProcessing    = "processing"
	StatusReady         = "ready"
	StatusPublished     = "published"
	StatusRejected      = "rejected"
	StatusRemoved       = "removed"
)

// Redaction review outcomes, as stored in media_assets.redaction_status.
const (
	RedactionNotReviewed = "not_reviewed"
	RedactionNotRequired = "not_required"
	RedactionRequired    = "required"
	RedactionRedacted    = "redacted"
)

const (
	visibilityPrivate = "private"
	visibilityPublic  = "public_after_review"
)

const (
	mebibyte = 1 << 20

	// reservationTTL is how long a reserved upload waits for its file.
	reservationTTL = 30 * time.Minute

	// accessTTL is how long a signed link to a private file works. The link is
	// the permission, so it lasts just long enough to be followed.
	accessTTL = 5 * time.Minute

	// maxListingFiles caps what one listing holds across every purpose.
	maxListingFiles = 120
	// maxSettlementFilesPerParty caps what one party attaches to one settlement.
	maxSettlementFilesPerParty = 50
)

// targetKind is what an upload is attached to.
type targetKind int

const (
	targetAccount targetKind = iota // the uploader's own account: nothing else
	targetListing
	targetSettlement
)

// purposeRule is everything the server derives from the purpose of an upload.
// The client chooses the purpose and nothing else: who may ever see the file, how
// large it may be and what it may contain follow from it.
type purposeRule struct {
	target targetKind
	// public marks the two purposes that can be published after review.
	public bool
	// types are the accepted content types.
	types []string
	// maxBytes is the largest file accepted.
	maxBytes int64
	// limit is how many files of this purpose one target holds (per party, for a
	// settlement; per account, for an account's own documents).
	limit int
	// staff lists the permissions any one of which lets staff open the original.
	staff []authz.Permission
}

var (
	imageTypes    = []string{TypeJPEG, TypePNG, TypeWebP}
	documentTypes = []string{TypeJPEG, TypePNG, TypeWebP, TypePDF}

	listingMediaStaff = []authz.Permission{authz.ReviewMedia, authz.ReviewListings}
	privateDocsStaff  = []authz.Permission{authz.ViewPrivateDocuments}
	settlementStaff   = []authz.Permission{authz.ManageSettlements, authz.HandleDisputes}
)

// purposes is the table of api/src/media.yaml (createUpload) joined with that of
// api/src/admin-reviews.yaml (getAdminMediaAccess).
var purposes = map[string]purposeRule{
	PurposeListingPhoto:          {target: targetListing, public: true, types: imageTypes, maxBytes: 15 * mebibyte, limit: 60, staff: listingMediaStaff},
	PurposeListingDocumentPublic: {target: targetListing, public: true, types: imageTypes, maxBytes: 15 * mebibyte, limit: 15, staff: listingMediaStaff},
	PurposeOwnershipDocument:     {target: targetListing, types: documentTypes, maxBytes: 25 * mebibyte, limit: 10, staff: privateDocsStaff},
	PurposeAuthorityDocument:     {target: targetListing, types: documentTypes, maxBytes: 25 * mebibyte, limit: 10, staff: privateDocsStaff},
	PurposeInspectionReport:      {target: targetListing, types: documentTypes, maxBytes: 25 * mebibyte, limit: 10, staff: listingMediaStaff},
	PurposeServiceEvidence:       {target: targetListing, types: documentTypes, maxBytes: 25 * mebibyte, limit: 30, staff: listingMediaStaff},
	PurposeIdentityDocument:      {target: targetAccount, types: documentTypes, maxBytes: 10 * mebibyte, limit: 6, staff: privateDocsStaff},
	PurposeHandoverEvidence:      {target: targetSettlement, types: documentTypes, maxBytes: 15 * mebibyte, limit: 20, staff: settlementStaff},
	PurposeTransferEvidence:      {target: targetSettlement, types: documentTypes, maxBytes: 15 * mebibyte, limit: 20, staff: settlementStaff},
	PurposeDisputeEvidence:       {target: targetSettlement, types: documentTypes, maxBytes: 15 * mebibyte, limit: 20, staff: settlementStaff},
	PurposePaymentReceipt:        {target: targetSettlement, types: documentTypes, maxBytes: 15 * mebibyte, limit: 10, staff: settlementStaff},
}

// sharedWithCounterparty reports whether the other party of a settlement may open
// files of this purpose: what was handed over and the transfer papers, and
// nothing else. Dispute evidence and receipts are between their uploader and staff.
func sharedWithCounterparty(purpose string) bool {
	return purpose == PurposeHandoverEvidence || purpose == PurposeTransferEvidence
}

var mediaCategories = []string{"exterior", "interior", "mechanical", "documents", "faults"}

// Refusals of this domain. The codes are the contract's; api/src/media.yaml and
// api/src/admin-reviews.yaml say which operation answers with which.
var (
	errListingNotEditable = apperr.Conflict("listing_not_editable",
		"This listing can no longer be changed, so nothing can be added to it.")
	errSettlementNotOpen = apperr.Conflict("settlement_not_open",
		"This sale was cancelled or refunded, so nothing more can be attached to it.")
	errMediaLimitReached = apperr.Conflict("media_limit_reached",
		"This has as many files as it can hold. Remove one before adding another.")
	errUploadAlreadyReceived = apperr.Conflict("upload_already_received",
		"This upload already has its file. Reserve a new upload to replace it.")
	errMediaLocked = apperr.Conflict("media_locked",
		"The auction is published, so its photographs and documents can no longer be changed.")
	errAssetRemoved = apperr.Conflict("media_locked",
		"This file was removed and can no longer be changed.")
	errMediaInUse = apperr.Conflict("media_in_use",
		"This file supports a check that is under way or complete, so it cannot be withdrawn.")
	errMediaNotAvailable = apperr.Conflict("media_not_available",
		"There is no file to open: it has not arrived, did not pass its checks, or was removed.")
	errRedactionReviewed = apperr.Conflict("redaction_reviewed",
		"Staff have already reviewed what this photograph shows. Replace the photograph to change what is hidden.")
	errMediaNotReady = apperr.Conflict("media_not_ready",
		"This file has not finished processing yet.")
	errDecisionNotApplicable = apperr.Conflict("decision_not_applicable",
		"This file was already rejected or removed, or its upload never completed.")
	errRedactionNotApplicable = apperr.Unprocessable("redaction_not_applicable",
		"Only photographs and documents meant for the public are reviewed for redaction.")

	errPayloadTooLarge = apperr.New("payload_too_large", http.StatusRequestEntityTooLarge,
		"The file is larger than this upload accepts.")
	errUnsupportedMediaType = apperr.New("unsupported_media_type", http.StatusUnsupportedMediaType,
		"This upload does not accept that type of file.")
	errUploadIncomplete = apperr.New("upload_incomplete", http.StatusBadRequest,
		"The file did not arrive completely. Please send it again.")
	errFileTypeMismatch = apperr.Unprocessable("file_type_mismatch",
		"The file is not what it was declared to be, or is not a type this upload accepts.")
	errFileUnreadable = apperr.Unprocessable("file_unreadable",
		"The file is damaged or incomplete. Export it again and upload the new copy.")
	errImageTooLarge = apperr.Unprocessable("image_too_large",
		"The image has more pixels than can be processed. Upload a smaller version, up to 50 megapixels.")
	errForbidden   = apperr.Forbidden(apperr.CodeForbidden, "You do not have permission to do this.")
	errOwnRecord   = apperr.Forbidden(apperr.CodeForbidden, "This file is yours or belongs to a seller you act for, so another member of staff has to decide about it.")
	errMFARequired = apperr.Forbidden("mfa_required", "Verify your second factor to use the staff console.")
)

// Reasons written for the uploader when the pipeline refuses a file.
const (
	reasonInfected    = "This file was identified as malware and has been deleted. Scan your device, then upload a clean copy."
	reasonUndecodable = "We could not read this image. It may be damaged or in an unusual format. Export it again as a JPEG and upload the new copy."
	reasonTooLarge    = "This image has more pixels than we can process. Upload a smaller version, up to 50 megapixels."
	reasonMissing     = "The file could not be found after it was received. Please upload it again."
	reasonWithdrawn   = "Withdrawn by the uploader."
)
