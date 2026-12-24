// Package fees is the one place where auction charges are calculated.
//
// Every figure a buyer or seller sees (the bid review quote, the invoice, the
// seller's proceeds estimate and statement) comes from [Buyer] or [Seller] applied
// to the fee schedule frozen on the auction, so the numbers shown before a bid and
// the numbers charged afterwards cannot drift apart. No other package multiplies a
// price by a rate.
//
// A [Schedule] mirrors a row of fee_schedules. The rules are:
//
//	fee = clamp(round_half_up(hammer × rate ÷ 10,000, rounding unit), minimum, maximum)
//	tax = round_half_up(base × rate ÷ 10,000, rounding unit)
//
// where a tax's base is the buyer fee, the seller commission or the hammer price,
// and fixed seller fees are taken as configured. All arithmetic is in integer minor
// units with half-up rounding; there are no floating point values.
//
// The result is a breakdown of [Line]s in the order they are presented. Each line
// has a code that is stable within a party's statement ("hammer", "buyer_fee",
// "seller_commission", "tax:<code>", "fee:<code>"), a direction, an amount that is
// never negative and a short explanation such as "1% of the winning bid". The
// totals always equal the sum of the lines, and costs the platform does not collect
// (transfer fees, transport) are listed separately as excluded.
//
// The package is pure: it reads nothing and stores nothing. Package market loads
// schedules from the database.
package fees
