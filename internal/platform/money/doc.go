// Package money handles amounts as integer minor units plus an ISO 4217 currency code.
//
// There are no floating point values anywhere in the product. An amount is stored and
// computed as a [Minor] (paisa for PKR), crosses the API as a decimal string in major
// units with exactly the currency's minor digits ("8475000.00"), and is shown to people
// as code, space, grouped integer part and the fraction only when it is not zero
// ("PKR 8,475,000").
//
//   - [Parse] reads an amount supplied by a client. It is strict: digits with an
//     optional fraction, nothing else.
//   - [Format] and [FromMinor] produce the API form; [Display] produces the human form.
//   - [MulBps] applies a rate in basis points with half-up rounding to a rounding unit.
//     It is the only multiplication the fee calculator needs.
//
// Only registered currencies are supported. Format, FromMinor and Display panic for a
// code that is not registered: every currency the application uses is checked when the
// market configuration is loaded, so an unknown code at that point is a programming
// error and must never be rendered with a guessed number of decimal places. Code that
// handles a currency it has not validated should call [Known] first.
package money
