// Package apperr defines the one error type that crosses the HTTP boundary.
//
// An [Error] carries a stable machine-readable code from the API contract, the HTTP
// status to answer with and a message that is safe to show to the person using the
// product. Everything else (a wrapped cause, a database error, a panic) stays in the
// logs: package httpx renders an Error as an RFC 9457 problem document and turns any
// other error into an opaque 500.
//
// Domain packages usually declare their rejections once and return them, adding
// request-specific detail where needed:
//
//	var ErrBidTooLow = apperr.Unprocessable("bid_too_low", "Your bid is below the minimum.")
//
//	return ErrBidTooLow.WithExtra("min_next_bid", money.FromMinor(minimum, currency))
//
// WithExtra and Wrap return copies, so shared values like ErrBidTooLow are never
// modified, and errors.Is(err, ErrBidTooLow) still holds for the copy because two
// Errors match when their codes match.
package apperr
