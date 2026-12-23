// Package market loads the market configuration (config/market.json and the legal
// documents next to it) and keeps the database's fee schedules and terms in step
// with it.
//
// The configuration is the single source of truth for the brand, the market (locale,
// currency, time zone, cities), the bidding rules, the fee schedules, the legal
// documents, the verification labels, the guided photo slots and the settlement
// steps. [Load] reads the files embedded in the binary, rejects unknown keys and
// validates every section, so a typo stops the process at start-up instead of
// surfacing as a wrong fee. Replacing the files rebrands the product or opens
// another market.
//
// Fee schedules and terms are also rows in PostgreSQL, because auctions freeze a
// reference to the exact versions they were published under. [Config.Bootstrap]
// copies new versions from the configuration into those tables and never rewrites
// a published one: the database refuses such a change, and Bootstrap explains what
// to do instead, which is to bump the version. It is idempotent and safe to run
// from several processes at once.
//
// At run time, code reads the frozen rows through [CurrentFeeSchedule],
// [FeeScheduleByID], [CurrentTerms] and [TermsByID], not the configuration, so that
// a lot published last week is still settled under last week's schedule.
package market
