// Package wakeup tells subscribers which topics may have changed. A service
// whose data lives outside the entity graph, such as records, comments or
// piles, wakes its hub after each successful write with the topics the
// write touched, so the live views worker replays only the subscriptions
// that show them. A topic names what changed, never its content; the
// subscriber reads again what it shows.
package wakeup

import "sync"

// Hub fans topics out to its subscribers. The zero value is ready to use and
// safe for concurrent use.
type Hub struct {
	mu   sync.Mutex
	subs map[*Sub]struct{}
}

// Sub is one subscription to a Hub: topics collect until Take, and C
// receives a value after any number of wakes.
type Sub struct {
	hub    *Hub
	ch     chan struct{}
	mu     sync.Mutex
	topics map[string]bool
}

// Subscribe returns a new subscription.
func (h *Hub) Subscribe() *Sub {
	s := &Sub{hub: h, ch: make(chan struct{}, 1), topics: map[string]bool{}}
	h.mu.Lock()
	if h.subs == nil {
		h.subs = map[*Sub]struct{}{}
	}
	h.subs[s] = struct{}{}
	h.mu.Unlock()
	return s
}

// Wake adds topics to every subscription and signals it. It never blocks.
// A nil hub, or no topics, wakes nobody.
func (h *Hub) Wake(topics ...string) {
	if h == nil || len(topics) == 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		s.add(topics)
	}
}

func (s *Sub) add(topics []string) {
	s.mu.Lock()
	for _, t := range topics {
		s.topics[t] = true
	}
	s.mu.Unlock()
	select {
	case s.ch <- struct{}{}:
	default:
	}
}

// C receives a value after one or more wakes. It is never closed.
func (s *Sub) C() <-chan struct{} { return s.ch }

// Take returns the topics woken since the last Take, in no order.
func (s *Sub) Take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.topics))
	for t := range s.topics {
		out = append(out, t)
	}
	clear(s.topics)
	return out
}

// Cancel stops further wakes. It may be called more than once.
func (s *Sub) Cancel() {
	s.hub.mu.Lock()
	delete(s.hub.subs, s)
	s.hub.mu.Unlock()
}
