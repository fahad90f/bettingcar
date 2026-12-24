package bidding

import "context"

// What the external tests (package bidding_test, which is where the test kit can
// be used) need from inside the package.

// RoutePatterns lists the ServeMux pattern of every route the module registers.
func (m *Module) RoutePatterns() []string {
	routes := m.routes()
	patterns := make([]string, 0, len(routes))
	for _, route := range routes {
		patterns = append(patterns, route.pattern)
	}
	return patterns
}

// ListenFeed is the LISTEN bridge alone, without the fallback poll.
func (m *Module) ListenFeed(ctx context.Context) error { return m.feed.listen(ctx) }

// DeliverAnnounced delivers the announcements ListenFeed has queued, without
// ever polling, until ctx ends.
func (m *Module) DeliverAnnounced(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case note := <-m.feed.notes:
			m.feed.announce(ctx, note)
		}
	}
}

// PollFeed runs the fallback poll once.
func (m *Module) PollFeed(ctx context.Context) { m.feed.poll(ctx) }

// SetBatch makes the start and closing passes read n lots at a time.
func (m *Module) SetBatch(n int32) { m.batch = n }

// Job and task names.
const (
	JobAnalyseBid = jobAnalyseBid
	TaskSweep     = taskSweep
)

// HeartbeatInterval is how often a stream sends a heartbeat.
const HeartbeatInterval = heartbeatInterval
