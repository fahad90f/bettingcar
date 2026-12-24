package settlement

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

// The refusals of this domain, with the codes and statuses of the API contract.
var (
	errNotFound        = apperr.NotFound("settlement")
	errInvoiceNotFound = apperr.NotFound("invoice")
	errForbidden       = apperr.Forbidden(apperr.CodeForbidden, "You do not have permission to do this.")

	// Checkout.
	errPaymentsUnavailable  = apperr.Conflict("payments_unavailable", "Online payment is not available here yet. Nothing has been charged.")
	errAlreadyPaid          = apperr.Conflict("already_paid", "The payment for this sale has already been confirmed.")
	errSettlementNotPayable = apperr.Conflict("settlement_not_payable", "This sale cannot be paid for at the moment.")

	// Handover.
	errPickupNotAvailable  = apperr.Conflict("pickup_not_available", "The pickup cannot be arranged or changed at the moment.")
	errStepNotConfirmable  = apperr.Conflict("step_not_confirmable", "This step is not confirmed by the buyer or the seller.")
	errStepNotReady        = apperr.Conflict("step_not_ready", "This step cannot be confirmed yet.")
	errSettlementOnHold    = apperr.Conflict("settlement_on_hold", "This sale is on hold.")
	errEvidenceRequired    = apperr.Unprocessable("evidence_required", "This step needs evidence. Upload it and send its identifier.")
	errDisputeAlreadyOpen  = apperr.Conflict("dispute_already_open", "A dispute about this sale is already open.")
	errDisputeNotAvailable = apperr.Conflict("dispute_not_available", "A dispute can no longer be raised on this sale. Contact support instead.")
	errCaseClosed          = apperr.Conflict("case_closed", "This case is closed. Contact support instead.")

	// Webhook.
	errWebhookSignature = apperr.New("webhook_signature_invalid", http.StatusBadRequest, "The signature does not match this request.")
	errWebhookStale     = apperr.New("webhook_timestamp_stale", http.StatusBadRequest, "The timestamp is more than five minutes away from the server clock.")
	errWebhookNotJSON   = apperr.New("invalid_json", http.StatusBadRequest, "The request body is not valid JSON.")
	errPayloadTooLarge  = apperr.New("payload_too_large", http.StatusRequestEntityTooLarge, "The request is too large.")

	// Staff operations.
	errOwnSale                  = apperr.Forbidden(apperr.CodeForbidden, "You are a party to this sale, so another member of staff has to decide about it.")
	errPaymentNotConfirmed      = apperr.Unprocessable("payment_not_confirmed", "The buyer's payment has not been confirmed.")
	errPayoutDestinationMissing = apperr.Unprocessable("payout_destination_missing", "The seller has no active payout destination.")
	errPayoutNotDue             = apperr.Conflict("payout_not_due", "The proceeds are not due: the handover is not complete.")
	errPayoutAlreadyReleased    = apperr.Conflict("payout_already_released", "The seller's proceeds have already been released.")
	errNoRefundablePayment      = apperr.Conflict("no_refundable_payment", "This sale has no payment that succeeded.")
	errRefundExceedsPayment     = apperr.Unprocessable("refund_exceeds_payment", "The amount is more than was paid and not yet refunded.")

	// Case outcomes.
	errResolutionNotApplicable = apperr.Unprocessable("resolution_not_applicable", "This outcome does not apply to this type of case.")

	// The sandbox's hosted page.
	errSandboxAlreadyDecided = apperr.Conflict("sandbox_payment_already_decided", "This sandbox payment has already been completed.")
)

// resolutionBlocked says what stands in the way of an outcome.
func resolutionBlocked(detail string) *apperr.Error {
	return apperr.Unprocessable("resolution_blocked", detail)
}

// invalidField is a validation failure on one property of the request.
func invalidField(field, code, message string) *apperr.Error {
	return apperr.Validation(apperr.Field(field, code, message))
}

// storable reports whether text can be kept in the database as it is: valid UTF-8
// without a NUL character. It is checked with the rest of the input, before
// anything is done: text that only the audit log refuses would fail a request
// whose effect may already have happened elsewhere.
func storable(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}

func unstorable(field string) *apperr.Error {
	return invalidField(field, "invalid", "The text contains a character that cannot be stored.")
}
