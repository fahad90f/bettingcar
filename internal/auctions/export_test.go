package auctions

import "context"

// Internals the tests in package auctions_test reach: the kit they use imports
// internal/app, which imports this package.

// ContainsContactDetails is containsContactDetails.
var ContainsContactDetails = containsContactDetails

// MaxSavedSearches is the number of saved searches one account can hold.
const MaxSavedSearches = maxSavedSearches

// The job kinds of the watchlist reminders.
const (
	JobClosingSoon  = jobClosingSoon
	JobStartingSoon = jobStartingSoon
)

// ScheduleWatchlistReminders runs the periodic task once, as a worker would.
func (m *Module) ScheduleWatchlistReminders(ctx context.Context) error {
	return m.scheduleWatchlistReminders(ctx)
}
