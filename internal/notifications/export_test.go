package notifications

import (
	"context"
	"strings"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
)

// What the tests of package notifications_test need from inside the package.

// HeartbeatEvery is the heartbeat interval of a running process.
const HeartbeatEvery = heartbeatEvery

// MaxStreamsPerUser is the cap on one person's open streams.
const MaxStreamsPerUser = maxStreamsPerUser

// RetentionMonths is how long a read notification is kept.
const RetentionMonths = retentionMonths

// AbandonedAfter is how long a queued notification email may lack a delivery job.
const AbandonedAfter = abandonedAfterMinutes * time.Minute

// PreferencesPath is the page every email links to for its settings.
const PreferencesPath = preferencesPath

// ChannelFailed is what the delivery follow-up writes on a notification.
const ChannelFailed = channelFailed

// SetTestHeartbeat shortens the stream heartbeat. Call it from TestMain, before
// any application is built.
func SetTestHeartbeat(d time.Duration) { testHeartbeat = d }

// TypeRow is one row of the table in the package documentation.
type TypeRow struct {
	Type     notify.Type
	Producer string
	Uses     []string
	Channels []string
	Group    string
	Label    string
	// Described is false for a catalogue type this package has no entry for.
	Described bool
}

// Table returns the package's entry for every type of the catalogue, in catalogue
// order.
func Table() []TypeRow {
	var rows []TypeRow
	for _, spec := range notify.Catalogue() {
		info, ok := types[spec.Type]
		rows = append(rows, TypeRow{
			Type: spec.Type, Producer: info.Producer, Uses: info.Uses, Channels: info.channelNames(),
			Group: info.Group, Label: info.Label, Described: ok,
		})
	}
	return rows
}

// DocRow renders a row the way the package documentation writes it.
func (r TypeRow) DocRow() string {
	uses := "-"
	if len(r.Uses) > 0 {
		uses = strings.Join(r.Uses, ", ")
	}
	return string(r.Type) + " | " + r.Producer + " | " + uses + " | " + strings.Join(r.Channels, ", ")
}

// Rendered is a notification laid out for every channel.
type Rendered struct {
	Title, Body, LinkPath, Subject, Text, HTML, SMS string
}

// Render words a notice for a recipient called name, as dispatch would, with the
// lot and the side of the sale that dispatch looks up given directly.
func (m *Module) Render(notice notify.Notice, name string, lotNumber int, lotTitle, lotPath, role string) Rendered {
	info := types[notice.Type]
	f := m.factsOf(notice, info)
	f.lot, f.role = lot{Number: lotNumber, Title: lotTitle, Path: lotPath}, role
	msg := m.word(f, info, name)
	return Rendered{msg.Title, msg.Body, msg.LinkPath, msg.Subject, msg.Text, msg.HTML, msg.SMS}
}

// Dispatch runs the dispatch of one notice, as the job handler does.
func (m *Module) Dispatch(ctx context.Context, notice notify.Notice) error {
	return m.dispatch(ctx, notice)
}

// NewWithSMS builds a module that also sends the given types as text messages,
// to exercise the path no type of the catalogue takes yet.
func NewWithSMS(deps platform.Deps, sms ...notify.Type) *Module {
	m := New(deps)
	enabled := make(map[notify.Type]bool, len(sms))
	for _, t := range sms {
		enabled[t] = true
	}
	m.textsBySMS = func(t notify.Type) bool { return enabled[t] }
	return m
}

// PruneRead runs the daily prune once.
func (m *Module) PruneRead(ctx context.Context) error { return m.pruneRead(ctx) }

// FollowUpDeliveries runs the delivery follow-up once.
func (m *Module) FollowUpDeliveries(ctx context.Context) error { return m.followUpDeliveries(ctx) }

// SafeToRepeat reports whether free text may be repeated in a notification.
func (m *Module) SafeToRepeat(text string) bool { return safeToRepeat(text, m.style) }
