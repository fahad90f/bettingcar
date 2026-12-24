> **Draft for legal review.** This text has not been approved by counsel and must not be relied on.

# Auction Rules

Version 0.1-draft

These rules explain exactly how an auction on Alder Motor Auctions runs, with worked examples. The amounts and times in the examples are illustrations. Notes in square brackets beginning "For counsel" mark points that a lawyer must confirm before these rules are used; they are not part of the rules.

## 1. How these rules fit with the terms

**1.1** These rules apply to every auction. Bidders also accept the Buyer Terms, and sellers accept the Seller Terms. If these rules and the Buyer Terms that apply to an auction differ, the Buyer Terms apply.

**1.2** A "lot" is one vehicle offered in one auction, and the "lot page" is its public page. "We" means the operator of Alder Motor Auctions.

## 2. The kind of auction

**2.1** Every auction is a timed auction with rising bids. It has a start time and a deadline, and the price can only go up.

**2.2** Bids are direct. The amount a bidder submits is the amount the bidder offers. There is no automatic or proxy bidding: the system does not bid for anyone, does not raise a bid in steps and does not hold a maximum.

**2.3** These things are fixed when an auction is published and cannot be changed afterwards by anyone: the currency, the opening price, the minimum increment, the reserve if there is one, the start time, the scheduled end time, the extension rule, the fee schedule and the version of the Buyer Terms. The listing of the vehicle is frozen at the same moment.

## 3. Opening price and increments

**3.1** The opening price is the lowest amount the first bid can be. The minimum increment is the smallest step by which a new bid must beat the current bid. Both are shown on the lot page, and neither changes during the auction.

**3.2** Bids are made in whole rupees. A bid does not have to be an exact multiple of the increment.

## 4. The minimum next bid

**4.1** Before any bid has been accepted, the minimum next bid is the opening price. After that it is the current bid plus the minimum increment. The lot page shows it.

**4.2** Example. A lot has an opening price of PKR 7,900,000 and a minimum increment of PKR 25,000.

- No bid has been accepted yet. The minimum next bid is PKR 7,900,000. A bid of PKR 7,899,999 is not accepted. A bid of PKR 7,900,000 is accepted.
- The current bid is PKR 7,900,000. The minimum next bid is PKR 7,925,000.
- A bidder submits PKR 8,450,000, far above the minimum. It is accepted in full: the current bid becomes PKR 8,450,000 at once, not PKR 7,925,000.
- The current bid is PKR 8,450,000. The minimum next bid is PKR 8,475,000. A bid of PKR 8,470,000 is not accepted.
- A bidder submits PKR 8,480,500. It is accepted, although it is not a multiple of PKR 25,000. The minimum next bid becomes PKR 8,505,500.
- A bid of PKR 8,505,500.50 is not accepted, because it is not a whole number of rupees.

**4.3** The bidder who holds the current bid cannot place a higher bid against themselves. They can bid again once another bidder has outbid them.

## 5. Placing a bid

**5.1** A bidder enters an amount and is shown a review of the bid, the buyer fee, any tax and the total. The bid is placed only when the bidder confirms.

**5.2** A review is valid for 120 seconds, and only while the auction is unchanged. If another bid is accepted first, or the review expires, the confirmation is not accepted and no bid is placed. The bidder is shown the current state and can review a new amount.

**5.3** Each confirmation is processed once, even if it is sent twice.

**5.4** A bid that is accepted is added to the record of the auction with its amount and the time our system accepted it. It cannot then be withdrawn, edited or removed.

## 6. Equal and simultaneous bids

**6.1** Our system decides on the bids for a lot one at a time. Two bids are never accepted at the same amount.

**6.2** If two bidders submit the same amount, the one our system accepts first holds that amount. The order is the order in which our system processes the confirmations, which may differ from the order in which the buttons were pressed.

**6.3** Example. The current bid is PKR 8,450,000 and the minimum next bid is PKR 8,475,000. Bidder 3 and Bidder 5 both confirm PKR 8,475,000 in the same second.

- The system processes the confirmation from Bidder 3 first and accepts it. The current bid is PKR 8,475,000, held by Bidder 3, and the minimum next bid is PKR 8,500,000.
- The system then processes the confirmation from Bidder 5 and does not accept it. The auction has changed since Bidder 5 saw the review, and PKR 8,475,000 is now below the minimum. No bid is recorded for Bidder 5.
- Bidder 5 is shown the new state and can review a bid of PKR 8,500,000 or more.

## 7. The extension rule

**7.1** Every auction has a deadline. A bid is in time only if our system accepts it before the deadline. A bid at the exact moment of the deadline is late.

**7.2** If a bid is accepted when 120 seconds or less remain, the deadline moves to 120 seconds after the moment that bid was accepted. The deadline never moves earlier.

**7.3** There is no limit on the number of extensions. Each bid accepted in the last 120 seconds pushes the deadline back again, and the auction ends when the deadline passes.

**7.4** A bid accepted with more than 120 seconds remaining does not move the deadline. A bid that is not accepted never moves it.

**7.5** Example. The deadline is 18:00:00.

- A bid is accepted at 17:57:30. More than 120 seconds remain, so the deadline stays at 18:00:00.
- A bid is accepted at 17:59:45, with 15 seconds remaining. The deadline moves to 18:01:45.
- A bid is accepted at 18:01:30, with 15 seconds remaining. The deadline moves to 18:03:30.
- A bid reaches our system at exactly 18:03:30. It is late and is not accepted.
- No further bid is accepted, so the auction ends at 18:03:30. It was extended twice.

**7.6** The scheduled end time, 18:00:00 in the example, stays on record alongside the current deadline.

## 8. Reserve met and not met

**8.1** A seller may set a reserve, the lowest price at which the vehicle will be sold. It is never lower than the opening price. Its amount is confidential and is never shown to bidders or on a public page, during the auction or after it. The examples below state a reserve only to show how the rule works.

**8.2** The lot page shows one of three statuses:

- "No reserve": the seller set no reserve.
- "Reserve not met": there is a reserve and no accepted bid has reached it. This is also the status before the first bid.
- "Reserve met": a bid equal to or above the reserve has been accepted.

**8.3** Example of a reserve being met. The reserve is PKR 8,400,000.

- The current bid is PKR 8,375,000. The status is "Reserve not met".
- A bid of PKR 8,400,000 is accepted. It equals the reserve, so the status becomes "Reserve met".
- Bidding continues, and the highest accepted bid at the deadline is PKR 8,450,000. The lot is sold for PKR 8,450,000 to the bidder who placed that bid.

**8.4** Example of a reserve not being met. The opening price is PKR 7,000,000 and the reserve is PKR 8,500,000.

- The highest accepted bid at the deadline is PKR 8,450,000.
- The lot is unsold. Nobody has bought it, and nobody is bound to buy or sell it.

## 9. Sold and unsold

**9.1** When the deadline has passed, our system records the outcome once, from the record of accepted bids:

- No bid was accepted: the lot is unsold.
- The highest accepted bid is below the reserve: the lot is unsold.
- Otherwise the lot is sold to the bidder who placed the highest accepted bid, for the amount of that bid.

**9.2** Example of a lot with no reserve. The opening price is PKR 1,900,000 and a single bid of PKR 1,900,000 is accepted. The lot is sold for PKR 1,900,000.

**9.3** Example of a lot with no bids. The opening price is PKR 650,000 and no bid is accepted. The lot is unsold, and the results show no amount.

**9.4** For an unsold lot that had bids, the results may show the highest offer, which is PKR 8,450,000 in the example in 8.4. It is marked as an offer. A final offer on an unsold lot is not a sale price: no sale took place at that figure, and it does not bind the bidder or the seller.

**9.5** Between the deadline passing and the outcome being recorded, the lot page shows "Confirming result". The countdown in a browser is a display aid. It does not decide whether a bid was in time, and it does not decide who won.

**9.6** A sold lot leads to one settlement record, for the recorded winner at the recorded price. The system cannot open a settlement for any other bidder. If the winner does not pay, the next-highest bidder is not charged and is not bound.

**9.7** A closed auction cannot be reopened, and its outcome cannot be edited.

## 10. Cancelling an auction

**10.1** Before the start time, an authorised member of our auction staff may cancel a published auction. A reason must be recorded.

**10.2** Once the start time has passed, whether or not any bid has been placed, cancelling is exceptional and needs two authorised members of staff:

- One requests the cancellation and gives written reasons.
- A different one approves it. The system refuses the same person in both roles.
- A request that is not approved in time expires.
- The request, the approval and the cancellation are recorded.

**10.3** Reasons that may justify cancelling a live auction include a material error in the frozen listing, evidence that the vehicle cannot lawfully be sold, a failure of our systems that prevented bidding, or bidding that was not genuine.

**10.4** A cancelled auction has no winner. No bidder is bound and no sale results. The bids already accepted stay in the record, and the lot page shows that the auction was cancelled.

**10.5** An auction that has closed cannot be cancelled. A problem found after the close is dealt with in the settlement, under the Buyer Terms and the Seller Terms.

[For counsel: confirm our liability to the leading bidder and to the seller when a live auction is cancelled, and whether these rules may lawfully replace the default rules on sales by auction, including any rule that a bid can be withdrawn before the sale is complete.]

## 11. Time and time zone

**11.1** Times on the site are shown in Pakistan Standard Time (PKT), which is five hours ahead of Coordinated Universal Time (UTC), whatever time zone your device is set to. A time is written like this: Thu 24 Dec 2026, 18:00 PKT.

**11.2** Our system stores every time in UTC. A deadline shown as 18:00:00 PKT is stored as 13:00:00 UTC. They are the same moment.

**11.3** Whether a bid is in time is decided by the clock of our system at the moment it decides on the bid. The clock on a bidder's device plays no part.

[For counsel: confirm that the parties may agree that the clock and record of our system decide whether a bid was in time, and the weight that record carries as evidence.]

## 12. System outages

**12.1** If the service is unavailable, no bid can be accepted and the deadline does not move. A deadline moves only when a bid is accepted. Nobody, including our staff, can pause an auction or move its deadline by hand.

**12.2** When the service recovers, an auction whose deadline has passed is closed on the bids accepted before the deadline.

**12.3** A problem with a bidder's own device or connection does not change an outcome.

**12.4** If a failure of our systems during the closing period prevented bidding in a way that mattered:

- while the auction is still open, we may cancel it under section 10;
- once it has closed, the outcome cannot be changed. If the lot was sold, the buyer or the seller may ask us to review the settlement, and the settlement may be cancelled if we find that the failure affected the result.

**12.5** The lot page updates live, but an update can be delayed and the connection can drop. When the page detects that its connection is stale it shows a notice and refreshes at intervals instead. The review step always uses the current state held by our system.

[For counsel: confirm our liability for an outage, and whether we may cancel an auction or set aside a sale after a failure of our systems.]

## 13. What our staff can and cannot do

**13.1** Our staff cannot do any of the following. The system gives them no means to do it, and the database that holds the auction record refuses it:

- Edit, remove, reorder or back-date a bid.
- Add a bid. Every bid must come from an approved bidder who is not staff, is not the seller and is not linked to the seller, at the current time of the system.
- Bid. An account that holds a staff role cannot bid on any lot.
- Choose a winner or a price. The outcome must follow from the accepted bids, the winner must be the bidder with the highest accepted bid, and the price must be that bid.
- Move a deadline, pause an auction or reopen a closed one.
- Change the opening price, increment, reserve, times, fee schedule or terms of a published auction.
- Edit a frozen listing.

**13.2** Our staff can do the following:

- Review sellers, bidders and listings before anything is published.
- Prepare and publish an auction.
- Cancel an auction under section 10.
- Review questions and answers before they are published.
- Remove a photograph from public view for privacy reasons.
- Suspend an account, which stops it bidding from then on. It does not remove bids already accepted.
- Handle disputes, defaults and other cases about a settlement.

**13.3** Every action by a member of staff that changes something is written to an audit log with the person, the time and the reason. Entries in the audit log cannot be edited or deleted.

**13.4** Our system looks for patterns that suggest bidding that is coordinated or not genuine. What it finds is reviewed by a member of staff. It never changes a bid or an outcome by itself.

## 14. The record of an auction

**14.1** The record of bids can only be added to. Each accepted bid is stored with its place in the sequence, its amount, the time our system accepted it, and the deadline before and after it.

**14.2** The public bid history shows, for each bid, an alias such as "Bidder 3", the amount, the time, and whether the bid extended the deadline. It never shows who the bidder is.

**14.3** A bidder keeps the same alias throughout one auction. Aliases are given out separately in each auction, so an alias in one auction says nothing about who holds it in another.

**14.4** If what a browser showed and the record of our system differ, the record of our system decides.
