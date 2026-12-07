package httpapi

import (
	"context"
	"strings"
	"sync"

	"github.com/Sourcehaven-BV/rela/internal/piles"
	"github.com/Sourcehaven-BV/rela/internal/wakeup"
)

// Writes outside the entity graph wake route subscriptions by topic: the
// records, comments and piles services wake their hubs after a write
// succeeds, and a git sync wakes "g". A tick then runs a topic round over
// the route subscriptions whose topic was woken, not a full round. A record
// route's topic comes from its path (the type), a comments route's from its
// path (the entity), and a pile route's from its own replay, which records
// the reader's owner key, as a channel route records its topic. So a topic
// never comes from the client, and a write moves only the subscriptions it
// can move.
//
// The hubs are in-process: a write on another rela-server node does not
// wake this one. A route subscription with a wake topic is eligible for the
// safety turns (see liveHub.safetyDue), so it catches up within the safety
// period, about 14 seconds; a heavy one (an ownerless records aggregate)
// does not, and waits for its next wake or full round. A pile or comments
// route shows entity titles too: an entity edit reaches it on the full
// round the graph write starts.

// gitTopic is the wake topic of git status.
const gitTopic = "g"

// liveWakes collects woken topics until the next tick takes them.
type liveWakes struct {
	signal chan struct{} // cap 1
	mu     sync.Mutex
	topics map[string]bool
}

// add adds topics and signals the worker. It never blocks.
func (w *liveWakes) add(topics []string) {
	if len(topics) == 0 {
		return
	}
	w.mu.Lock()
	for _, t := range topics {
		w.topics[t] = true
	}
	w.mu.Unlock()
	select {
	case w.signal <- struct{}{}:
	default:
	}
}

// take returns the topics added since the last take, nil for none.
func (w *liveWakes) take() map[string]bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.topics) == 0 {
		return nil
	}
	out := w.topics
	w.topics = map[string]bool{}
	return out
}

// wake adds topics, as a source outside the services does (a git sync).
func (h *liveHub) wake(topics ...string) { h.wakes.add(topics) }

// follow forwards the topics of sub to the hub until ctx ends, then cancels
// sub.
func (h *liveHub) follow(ctx context.Context, sub *wakeup.Sub) {
	defer sub.Cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sub.C():
			h.wakes.add(sub.Take())
		}
	}
}

// selectsWake reports whether a woken topic moves the route subscription s:
// its path's topic, or the topic its replay recorded, or for a pile route
// the topic that wakes every owner's piles.
func (f *roundFilter) selectsWake(s *liveSub) bool {
	if len(f.wakes) == 0 {
		return false
	}
	if s.wakeTopic != "" && f.wakes[s.wakeTopic] {
		return true
	}
	if s.learnedWake == "" {
		return false
	}
	return f.wakes[s.learnedWake] || strings.HasPrefix(s.learnedWake, "p:") && f.wakes[piles.AnyTopic]
}

// recordWake fills the replay's probe with the wake topic a route resolved,
// when it has a probe. The piles routes call it on a successful read.
func recordWake(ctx context.Context, topic string) {
	if p, _ := ctx.Value(topicProbeKey{}).(*topicProbe); p != nil {
		p.wakeOn = topic
	}
}

// liveWakeSources subscribes to the wake hubs of the records, comments and
// piles services that are wired; a feature that is not wired is left out.
func liveWakeSources(a *App) []*wakeup.Sub {
	var out []*wakeup.Sub
	if a.records != nil && a.records.svc != nil {
		out = append(out, a.records.svc.Subscribe())
	}
	if a.comments != nil && a.comments.svc != nil {
		out = append(out, a.comments.svc.Subscribe())
	}
	if a.piles != nil && a.piles.svc != nil {
		out = append(out, a.piles.svc.Subscribe())
	}
	return out
}
