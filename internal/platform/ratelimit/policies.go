package ratelimit

import "time"

// Default policies. Each allows a burst of Limit and then one request every
// Window/Limit. The key each is meant for is noted; pass the same key everywhere a
// policy is applied so that the routes share one bucket.
var (
	// AuthIP: sign-in and second-factor attempts, per client address.
	AuthIP = Policy{Name: "auth_ip", Limit: 30, Window: 5 * time.Minute}
	// AuthAccount: sign-in and second-factor attempts against one account, from
	// any address. Keyed by the normalised email address or the user id.
	AuthAccount = Policy{Name: "auth_account", Limit: 10, Window: 15 * time.Minute}
	// Signup: account creation, per client address.
	Signup = Policy{Name: "signup", Limit: 10, Window: time.Hour}
	// Recovery: password recovery requests, per client address and per account.
	Recovery = Policy{Name: "recovery", Limit: 5, Window: time.Hour}
	// Verification: sending and checking email or phone codes, per user.
	Verification = Policy{Name: "verification", Limit: 6, Window: 10 * time.Minute}
	// Upload: starting an upload, per user. A full listing is about forty files.
	Upload = Policy{Name: "upload", Limit: 120, Window: 10 * time.Minute}
	// Bid: placing a bid, per user. Deliberately generous: it stops a runaway
	// client, never a person bidding in the closing minutes.
	Bid = Policy{Name: "bid", Limit: 30, Window: time.Minute}
	// Quote: requesting a bid quote, per user.
	Quote = Policy{Name: "quote", Limit: 60, Window: time.Minute}
	// SSEConnect: opening an event stream, per client address.
	SSEConnect = Policy{Name: "sse_connect", Limit: 60, Window: time.Minute}
	// SupportForm: public contact and report forms, per client address.
	SupportForm = Policy{Name: "support_form", Limit: 5, Window: time.Hour}
	// APIDefault: everything else, per client address.
	APIDefault = Policy{Name: "api_default", Limit: 600, Window: time.Minute}
)

// Policies returns the default policies.
func Policies() []Policy {
	return []Policy{
		AuthIP, AuthAccount, Signup, Recovery, Verification, Upload,
		Bid, Quote, SSEConnect, SupportForm, APIDefault,
	}
}
