package notifications

import (
	"strconv"
	"strings"
)

// wording is what one notification says, before it is laid out for a channel.
// Every text states what happened and what, if anything, the reader can do next.
// None of them presses: there are no countdowns, no capitals and no exclamation
// marks, and a deadline is given as a time, not as a warning.
type wording struct {
	Title string
	Body  string
	// Link is where the notification leads when the notice names no link.
	Link string
	// Action says what the link is for, in an email: "View the lot".
	Action string
}

// Destinations in the web application (docs/ARCHITECTURE.md, "Routes").
const (
	pathAccount        = "/account"
	pathWatchlist      = "/watchlist"
	pathBids           = "/account/bids"
	pathWins           = "/account/wins"
	pathSavedSearches  = "/account/saved-searches"
	pathSecurity       = "/account/security"
	pathBidderApproval = "/account/bidder-approval"
	pathAuctions       = "/auctions"
	pathSelling        = "/selling"
	pathSellerProfile  = "/selling/profile"
	pathSellerPayout   = "/selling/payout"
	pathSellerListings = "/selling/listings/"
	pathSellerSales    = "/selling/sales/"
)

// lotPath is the lot's page, or fallback while the lot has none.
func (f facts) lotPath(fallback string) string {
	if f.lot.Path != "" {
		return f.lot.Path
	}
	return fallback
}

// winPath is the buyer's page for the sale the notice is about.
func (f facts) winPath() string {
	if id := f.id("settlement_id"); id != "" {
		return pathWins + "/" + id
	}
	return pathWins
}

// salePath is the seller's page for the sale the notice is about.
func (f facts) salePath() string {
	if id := f.id("settlement_id"); id != "" {
		return pathSellerSales + id
	}
	return pathSelling
}

// partyPath is the page of the sale for whichever side the recipient is on.
func (f facts) partyPath() string {
	switch f.role {
	case roleBuyer:
		return f.winPath()
	case roleSeller:
		return f.salePath()
	}
	return pathAccount
}

// listingPath is the seller's page for the listing the notice is about.
func (f facts) listingPath() string {
	if id := f.id("listing_id"); id != "" {
		return pathSellerListings + id
	}
	return pathSelling
}

// listed names the vehicle of a listing that may not have a lot yet.
func (f facts) listed() string {
	if title := f.text("vehicle_title"); title != "" {
		return "the " + title
	}
	return "your vehicle"
}

func outbid(f facts) wording {
	lead := "Another bidder now leads " + f.lot.full("this lot")
	if bid := f.amount("current_bid_minor"); bid != "" {
		lead += " at " + bid
	}
	var closing string
	if at := f.when("ends_at"); at != "" {
		closing = "Bidding is due to close " + at + "."
	}
	return wording{
		Title:  "You've been outbid on " + f.lot.short("a lot"),
		Body:   sentences(lead+".", closing),
		Link:   f.lotPath(pathBids),
		Action: "View the lot",
	}
}

func closingSoon(f facts) wording {
	closing := "Bidding on " + f.lot.full("a lot you follow") + " is closing soon."
	if at := f.when("ends_at"); at != "" {
		closing = "Bidding on " + f.lot.full("a lot you follow") + " is due to close " + at + "."
	}
	var current string
	if bid := f.amount("current_bid_minor"); bid != "" {
		current = "The current bid is " + bid + "."
	}
	return wording{
		Title:  upperFirst(f.lot.short("a lot you follow")) + " closes soon",
		Body:   sentences(closing, current, "A bid in the final minutes moves the closing time back."),
		Link:   f.lotPath(pathBids),
		Action: "View the lot",
	}
}

func auctionWon(f facts) wording {
	won := "Your bid won " + f.lot.vehicle("the lot") + "."
	if bid := f.amount("amount_minor"); bid != "" {
		won = "Your bid of " + bid + " won " + f.lot.vehicle("the lot") + "."
	}
	total, due := f.amount("total_minor"), f.when("payment_due_at")
	var pay string
	switch {
	case total != "" && due != "":
		pay = "Pay " + total + " by " + due + "."
	case total != "":
		pay = "The total to pay is " + total + "."
	case due != "":
		pay = "Payment is due by " + due + "."
	default:
		pay = "Open your win to see the total and the payment deadline."
	}
	return wording{
		Title:  "You won " + f.lot.short("the lot"),
		Body:   sentences(won, pay),
		Link:   f.winPath(),
		Action: "Review and pay",
	}
}

func auctionLost(f facts) wording {
	var highest string
	if bid := f.amount("final_amount_minor"); bid != "" {
		highest = "The highest bid was " + bid + "."
	}
	return wording{
		Title:  "You did not win " + f.lot.short("the lot"),
		Body:   sentences("Bidding on "+f.lot.full("a lot you bid on")+" has closed and your bid did not win.", highest),
		Link:   f.lotPath(pathBids),
		Action: "View the result",
	}
}

func auctionSoldSeller(f facts) wording {
	sold := upperFirst(f.lot.yours("your lot")) + " has sold."
	if bid := f.amount("amount_minor"); bid != "" {
		sold = upperFirst(f.lot.yours("your lot")) + " sold for " + bid + "."
	}
	return wording{
		Title:  upperFirst(f.lot.short("your lot")) + " sold",
		Body:   sentences(sold, "We will let you know when the buyer's payment is confirmed."),
		Link:   f.salePath(),
		Action: "View the sale",
	}
}

func auctionUnsoldSeller(f facts) wording {
	vehicle := f.lot.yours("your lot")
	var what, highest string
	switch f.code("result") {
	case "unsold_no_bids":
		what = "Bidding on " + vehicle + " closed without any bids."
	case "unsold_reserve_not_met":
		what = "Bidding on " + vehicle + " closed below your reserve, so it did not sell."
		if bid := f.amount("highest_bid_minor"); bid != "" {
			highest = "The highest bid was " + bid + "."
		}
	default:
		what = "Bidding on " + vehicle + " closed without a sale."
	}
	return wording{
		Title:  upperFirst(f.lot.short("your lot")) + " closed without a sale",
		Body:   sentences(what, highest, "You can relist it from your listings."),
		Link:   pathSelling,
		Action: "Open your listings",
	}
}

func auctionCancelled(f facts) wording {
	return wording{
		Title: upperFirst(f.lot.short("an auction")) + " was cancelled",
		Body: sentences("The auction of "+f.lot.full("this lot")+" was cancelled. Bids placed on it no longer stand.",
			reason(f.text("reason"))),
		Link:   f.lotPath(pathAccount),
		Action: "View the lot",
	}
}

func paymentDue(f facts) wording {
	vehicle := f.lot.vehicle("the lot you won")
	total, due := f.amount("total_minor"), f.when("payment_due_at")
	var body string
	switch {
	case total != "" && due != "":
		body = "Please pay " + total + " for " + vehicle + " by " + due + "."
	case due != "":
		body = "Payment for " + vehicle + " is due by " + due + "."
	case total != "":
		body = "Your payment of " + total + " for " + vehicle + " is due."
	default:
		body = "Your payment for " + vehicle + " is due."
	}
	return wording{
		Title:  "Payment due for " + f.lot.short("your win"),
		Body:   body,
		Link:   f.winPath(),
		Action: "Review and pay",
	}
}

func paymentReceived(f facts) wording {
	amount, at := f.amount("amount_minor"), f.when("paid_at")
	var on string
	if at != "" {
		on = " on " + at
	}
	switch f.role {
	case roleSeller:
		paid := "The buyer's payment for " + f.lot.yours("your lot") + " was confirmed" + on + "."
		return wording{
			Title:  "Payment confirmed for " + f.lot.short("your sale"),
			Body:   sentences(paid, "You can now arrange the handover with the buyer."),
			Link:   f.salePath(),
			Action: "Arrange the handover",
		}
	case roleBuyer:
		paid := "We received your payment for " + f.lot.vehicle("the lot you won") + on + "."
		if amount != "" {
			paid = "We received your payment of " + amount + " for " + f.lot.vehicle("the lot you won") + on + "."
		}
		return wording{
			Title:  "Payment received for " + f.lot.short("your win"),
			Body:   sentences(paid, "You can now arrange the handover with the seller."),
			Link:   f.winPath(),
			Action: "Arrange the handover",
		}
	}
	return wording{
		Title:  "Payment confirmed for " + f.lot.short("a sale"),
		Body:   "The payment for " + f.lot.vehicle("the lot") + " was confirmed" + on + ". The handover can now be arranged.",
		Link:   pathAccount,
		Action: "Open your account",
	}
}

func paymentFailed(f facts) wording {
	vehicle := f.lot.vehicle("the lot you won")
	total, due := f.amount("total_minor"), f.when("payment_due_at")
	var owed string
	switch {
	case total != "" && due != "":
		owed = total + " is still due by " + due + "."
	case total != "":
		owed = total + " is still due."
	case due != "":
		owed = "The amount is still due by " + due + "."
	default:
		owed = "The amount is still due."
	}
	return wording{
		Title: "Payment for " + f.lot.short("your win") + " did not go through",
		Body: sentences("Your payment for "+vehicle+" was not completed. "+owed,
			reason(f.text("failure_reason")), "You can try again from your win."),
		Link:   f.winPath(),
		Action: "Try the payment again",
	}
}

func paymentOverdue(f facts) wording {
	vehicle := f.lot.vehicle("the lot you won")
	passed := "The payment deadline for " + vehicle + " has passed"
	if due := f.when("payment_due_at"); due != "" {
		passed = "The payment deadline for " + vehicle + " passed on " + due
	}
	if total := f.amount("total_minor"); total != "" {
		passed += " and " + total + " is unpaid"
	}
	return wording{
		Title: "Payment for " + f.lot.short("your win") + " is overdue",
		Body: sentences(passed+".", "Unpaid wins are reviewed under the buyer terms.",
			"If something has gone wrong, write to "+f.style.supportEmail+"."),
		Link:   f.winPath(),
		Action: "Review and pay",
	}
}

// Handover step statuses, as handover_steps.status stores them, in words.
var handoverStatus = map[string]string{
	"pending":     "is waiting to be done",
	"in_progress": "is in progress",
	"done":        "is done",
	"waived":      "was waived",
	"blocked":     "is on hold",
}

func handoverUpdate(f facts) wording {
	sale := "the sale of " + f.lot.vehicle("your lot")
	step := "A handover step"
	if definition, ok := f.style.steps[f.code("step")]; ok {
		step = "The step “" + definition + "”"
	}
	status := f.code("status")
	state := "was updated"
	if words, ok := handoverStatus[status]; ok {
		state = words
	}
	// A step that is finished has no deadline left to mention.
	var due string
	if at := f.when("due_at"); at != "" && status != "done" && status != "waived" {
		due = "It is due by " + at + "."
	}
	return wording{
		Title:  "Handover update for " + f.lot.short("your sale"),
		Body:   sentences(step+" in "+sale+" "+state+".", due, "Open the sale to see what is next."),
		Link:   f.partyPath(),
		Action: "Open the sale",
	}
}

func listingSubmitted(f facts) wording {
	return wording{
		Title: "We received your listing",
		Body: "Your listing for " + f.listed() + " is with our review team. " +
			"We will tell you when it has been reviewed.",
		Link:   f.listingPath(),
		Action: "View the listing",
	}
}

func listingChangesRequested(f facts) wording {
	asked := "A reviewer asked for changes to your listing for " + f.listed() + " before it can be approved."
	switch n := f.count("items_count"); {
	case n == 1:
		asked = "A reviewer asked for one change to your listing for " + f.listed() + " before it can be approved."
	case n > 1:
		asked = "A reviewer asked for " + strconv.FormatInt(n, 10) + " changes to your listing for " + f.listed() +
			" before it can be approved."
	}
	return wording{
		Title:  "Changes requested for your listing",
		Body:   sentences(asked, labelled("Reviewer's note", f.text("reason"))),
		Link:   f.listingPath(),
		Action: "See what to change",
	}
}

func listingApproved(f facts) wording {
	return wording{
		Title: "Your listing was approved",
		Body: "Your listing for " + f.listed() + " passed review. " +
			"We will tell you when its auction is scheduled.",
		Link:   f.listingPath(),
		Action: "View the listing",
	}
}

func listingRejected(f facts) wording {
	return wording{
		Title:  "Your listing was not accepted",
		Body:   sentences("Your listing for "+f.listed()+" was not accepted for auction.", reason(f.text("reason"))),
		Link:   f.listingPath(),
		Action: "View the listing",
	}
}

func listingScheduled(f facts) wording {
	scheduled := upperFirst(f.lot.yours("your vehicle")) + " is scheduled for auction."
	if label := f.lot.label(); label != "" && f.lot.Title != "" {
		scheduled = "Your " + f.lot.Title + " is scheduled for auction as " + label + "."
	}
	var times string
	opens, closes := f.when("starts_at"), f.when("ends_at")
	switch {
	case opens != "" && closes != "":
		times = "Bidding opens " + opens + " and is due to close " + closes + "."
	case opens != "":
		times = "Bidding opens " + opens + "."
	}
	return wording{
		Title:  upperFirst(f.lot.short("your lot")) + " is scheduled",
		Body:   sentences(scheduled, times),
		Link:   f.lotPath(f.listingPath()),
		Action: "View the lot",
	}
}

func questionReceived(f facts) wording {
	return wording{
		Title: "A question about " + f.lot.short("your lot"),
		Body: "A buyer asked a question about " + f.lot.yours("your lot") + ". " +
			"Your answer will appear on the lot page for every bidder.",
		Link:   pathSelling,
		Action: "Answer the question",
	}
}

func questionAnswered(f facts) wording {
	return wording{
		Title:  "Your question about " + f.lot.short("a lot") + " was answered",
		Body:   "The seller answered your question about " + f.lot.vehicle("the lot") + ". You can read the answer on the lot page.",
		Link:   f.lotPath(pathAccount),
		Action: "Read the answer",
	}
}

func viewingRequestReceived(f facts) wording {
	var proposed string
	if window := f.text("preferred_window"); window != "" {
		proposed = labelled("They suggested", window)
	}
	return wording{
		Title: "Viewing request for " + f.lot.short("your vehicle"),
		Body: sentences("A buyer asked to view "+f.lot.yours("your vehicle")+".", proposed,
			"You can confirm or decline the request."),
		Link:   pathSelling,
		Action: "Reply to the request",
	}
}

func viewingRequestUpdated(f facts) wording {
	vehicle := f.lot.vehicle("the vehicle")
	var title, body string
	switch f.code("status") {
	case "confirmed":
		title = "Your viewing was confirmed"
		body = "The seller confirmed your request to view " + vehicle + "."
	case "declined":
		title = "Your viewing request was declined"
		body = "The seller declined your request to view " + vehicle + "."
	case "cancelled":
		title = "Your viewing was cancelled"
		body = "Your viewing of " + vehicle + " was cancelled."
	default:
		title = "Your viewing request was updated"
		body = "Your request to view " + vehicle + " was updated."
	}
	return wording{
		Title:  title,
		Body:   sentences(body, "Open your account to see the details."),
		Link:   pathAccount,
		Action: "View your requests",
	}
}

func bidderApproved(f facts) wording {
	var limit string
	if amount := f.amount("bid_limit_minor"); amount != "" {
		limit = "Your personal bid limit is " + amount + "."
	}
	return wording{
		Title:  "You are approved to bid",
		Body:   sentences("Your bidder application was approved. You can now bid on live lots.", limit),
		Link:   pathAuctions,
		Action: "See live auctions",
	}
}

func bidderRejected(f facts) wording {
	return wording{
		Title: "Your bidder application was not approved",
		Body: sentences("We could not approve your bidder application.", reason(f.text("reason")),
			"You can review your details on the bidder approval page."),
		Link:   pathBidderApproval,
		Action: "Review your application",
	}
}

func sellerVerified(facts) wording {
	return wording{
		Title:  "Your seller profile is verified",
		Body:   "Your seller profile was verified. You can now submit vehicles for review.",
		Link:   pathSelling,
		Action: "Start a listing",
	}
}

func sellerRejected(f facts) wording {
	return wording{
		Title: "Your seller profile was not verified",
		Body: sentences("We could not verify your seller profile.", reason(f.text("reason")),
			"You can review your details on your seller profile."),
		Link:   pathSellerProfile,
		Action: "Review your profile",
	}
}

func watchlistStarting(f facts) wording {
	watched := "a lot on your watchlist"
	if f.lot.Number > 0 || f.lot.Title != "" {
		watched = f.lot.full("") + ", which is on your watchlist,"
	}
	opens := "Bidding on " + watched + " is about to open."
	if at := f.when("starts_at"); at != "" {
		opens = "Bidding on " + watched + " opens " + at + "."
	}
	return wording{
		Title:  upperFirst(f.lot.short("a lot you are watching")) + " opens for bidding soon",
		Body:   opens,
		Link:   f.lotPath(pathWatchlist),
		Action: "View the lot",
	}
}

func savedSearchMatch(f facts) wording {
	search := "your saved search"
	if name := f.text("search_name"); name != "" {
		search = "your saved search “" + name + "”"
	}
	n := f.count("match_count")
	switch {
	case n > 1:
		return wording{
			Title:  "New lots match your saved search",
			Body:   strconv.FormatInt(n, 10) + " new lots match " + search + ".",
			Link:   pathSavedSearches,
			Action: "See the matches",
		}
	case f.lot.Title != "" || f.lot.Number > 0:
		return wording{
			Title:  "A new lot matches your saved search",
			Body:   upperFirst(f.lot.full("a new lot")) + " matches " + search + ".",
			Link:   f.lotPath(pathSavedSearches),
			Action: "View the lot",
		}
	}
	return wording{
		Title:  "A new lot matches your saved search",
		Body:   "A new lot matches " + search + ".",
		Link:   pathSavedSearches,
		Action: "See the match",
	}
}

// caseRef is " (case 1042)", or "" without a case number.
func (f facts) caseRef() string {
	if n := f.count("case_number"); n > 0 {
		return " (case " + strconv.FormatInt(n, 10) + ")"
	}
	return ""
}

func disputeOpened(f facts) wording {
	sale := "the sale of " + f.lot.vehicle("your lot") + f.caseRef()
	opened := "A dispute was opened on " + sale + "."
	switch by := f.code("opened_by"); {
	case by != "" && by == f.role:
		opened = "You opened a dispute on " + sale + "."
	case by == roleBuyer:
		opened = "The buyer opened a dispute on " + sale + "."
	case by == roleSeller:
		opened = "The seller opened a dispute on " + sale + "."
	case by == "staff":
		opened = "Our team opened a dispute on " + sale + "."
	}
	return wording{
		Title:  "A dispute was opened for " + f.lot.short("your sale"),
		Body:   sentences(opened, "Our team will review it and may ask you for information."),
		Link:   f.partyPath(),
		Action: "Open the sale",
	}
}

func disputeResolved(f facts) wording {
	sale := "the sale of " + f.lot.vehicle("your lot") + f.caseRef()
	return wording{
		Title: "The dispute for " + f.lot.short("your sale") + " was decided",
		Body: sentences("The dispute on "+sale+" has been decided.", labelled("Decision", f.text("outcome")),
			"Open the sale for the details."),
		Link:   f.partyPath(),
		Action: "Open the sale",
	}
}

// payoutReleased names no bank, account or transfer reference: where the money
// went is shown on the sale's own page, to the seller, after signing in.
func payoutReleased(f facts) wording {
	released := "The proceeds of " + f.lot.yours("your sale") + " were released to your payout destination."
	if amount := f.amount("amount_minor"); amount != "" {
		released = "Proceeds of " + amount + " for " + f.lot.yours("your sale") + " were released to your payout destination."
	}
	return wording{
		Title:  "Your proceeds were released",
		Body:   sentences(released, "A bank transfer can take a few working days to arrive."),
		Link:   f.salePath(),
		Action: "View the sale",
	}
}

func payoutDestinationDecided(f facts) wording {
	const unexpected = "If you did not ask for this change, write to "
	switch f.code("decision") {
	case "activated":
		return wording{
			Title: "Your new payout destination is active",
			Body: sentences("Your new payout destination was approved and is now active. "+
				"Proceeds of your sales will be paid there.", unexpected+f.style.supportEmail+" straight away."),
			Link:   pathSellerPayout,
			Action: "Review your payout destination",
		}
	case "rejected":
		return wording{
			Title: "Your new payout destination was not approved",
			Body: sentences("The payout destination you asked for was not approved, so nothing has changed.",
				reason(f.text("reason")), unexpected+f.style.supportEmail+"."),
			Link:   pathSellerPayout,
			Action: "Review your payout destination",
		}
	}
	return wording{
		Title:  "Your payout destination request was decided",
		Body:   sentences("A decision was made on the payout destination you asked for.", unexpected+f.style.supportEmail+"."),
		Link:   pathSellerPayout,
		Action: "Review your payout destination",
	}
}

// securityEvents words the events identity reports. An event that is not listed
// gets a general sentence: an internal code is never shown to a person.
var securityEvents = map[string][2]string{
	"password_changed":           {"Your password was changed", "The password of your account was changed"},
	"password_reset":             {"Your password was reset", "The password of your account was reset through account recovery"},
	"new_sign_in":                {"New sign-in to your account", "There was a new sign-in to your account"},
	"mfa_enabled":                {"Two-step sign-in was switched on", "Two-step sign-in was switched on for your account"},
	"mfa_disabled":               {"Two-step sign-in was switched off", "Two-step sign-in was switched off for your account"},
	"totp_enabled":               {"Two-step sign-in was switched on", "An authenticator app was added to your account"},
	"totp_disabled":              {"Two-step sign-in was switched off", "The authenticator app was removed from your account"},
	"passkey_added":              {"A passkey was added", "A passkey was added to your account"},
	"passkey_removed":            {"A passkey was removed", "A passkey was removed from your account"},
	"recovery_codes_regenerated": {"New recovery codes were issued", "New recovery codes were issued for your account, and the old ones no longer work"},
	"recovery_code_used":         {"A recovery code was used", "A recovery code was used to sign in to your account"},
	"email_changed":              {"Your email address was changed", "The email address of your account was changed"},
	"email_change_requested":     {"A change of email address was requested", "A change of the email address of your account was requested"},
	"phone_changed":              {"Your mobile number was changed", "The mobile number of your account was changed"},
	"sessions_revoked":           {"You were signed out on other devices", "Your account was signed out on other devices"},
	"account_suspended":          {"Your account was suspended", "Your account was suspended"},
	"account_reinstated":         {"Your account was reinstated", "Your account was reinstated"},
}

func accountSecurity(f facts) wording {
	words, known := securityEvents[f.code("event")]
	if !known {
		words = [2]string{"A security setting of your account changed", "A security setting of your account was changed"}
	}
	what := words[1]
	if at := f.when("occurred_at"); at != "" {
		what += " on " + at
	}
	var from []string
	if device := f.text("device"); device != "" {
		from = append(from, device)
	}
	if address := f.address("ip"); address != "" {
		from = append(from, "network address "+address)
	}
	if len(from) > 0 {
		what += ", from " + strings.Join(from, ", ")
	}
	return wording{
		Title: words[0],
		Body: sentences(what+".", "If this was you, there is nothing to do.",
			"If it was not, change your password, review your sessions on the security page and write to "+
				f.style.supportEmail+"."),
		Link:   pathSecurity,
		Action: "Review your security settings",
	}
}
