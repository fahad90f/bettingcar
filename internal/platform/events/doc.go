// Package events carries committed changes from PostgreSQL to connected browsers.
//
// It has three independent parts:
//
//   - [Hub] fans events out to in-process subscribers by topic. Publishing never
//     blocks: every subscriber has a bounded buffer, and a subscriber that falls
//     behind receives one [TypeResync] event in place of what it missed and is
//     expected to refetch current state.
//   - [Stream] writes Server-Sent Events to one HTTP response: headers, framing,
//     flushing, heartbeats and client-disconnect detection.
//   - [PGListener] holds a dedicated connection that LISTENs on one PostgreSQL
//     channel, reconnects with backoff and tells the caller when it has
//     (re)subscribed so missed notifications can be recovered from tables.
//
// A typical live endpoint subscribes to a topic, sends a snapshot, then forwards
// hub events until the client goes away:
//
//	stream, err := events.NewStream(w, r)
//	if err != nil {
//		return err
//	}
//	updates, cancel := hub.Subscribe(topic)
//	defer cancel()
//	heartbeat := time.NewTicker(15 * time.Second)
//	defer heartbeat.Stop()
//	for {
//		select {
//		case <-stream.Done():
//			return nil
//		case e, open := <-updates:
//			if !open {
//				return nil // the hub was closed: the server is shutting down
//			}
//			if e.Type == events.TypeResync {
//				// load and send a fresh snapshot instead
//			}
//			if err := stream.Send(e); err != nil {
//				return nil
//			}
//		case now := <-heartbeat.C:
//			if err := stream.Heartbeat(now); err != nil {
//				return nil
//			}
//		}
//	}
//
// Nothing here decides anything: the database owns every outcome, and events are
// only a faster way for clients to learn about rows that are already committed.
package events
