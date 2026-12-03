package halyardui

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"sync"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server"

	"github.com/Sourcehaven-BV/rela/internal/halyardui/pages"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// liveBridge turns Host.Watch rounds into wake-ups of one Halyard stream.
type liveBridge struct {
	watch func(ctx context.Context, subs []uihost.LiveSub, round func(ctx context.Context, keys []string)) error
	hub   *server.Hub
}

var errSubsChanged = errors.New("halyardui: the page's live subscriptions changed")

// run watches subs until ctx ends. Each round rebuilds the page with the
// round's context, parks it in s and wakes the stream, which then diffs it
// against the page it sent. started gets nil after the first round, or the
// error of a watch that ends before it. A watch that ends with an error
// parks it, so the stream sends a reload frame.
func (b liveBridge) run(ctx context.Context, s *slot, subs []uihost.LiveSub,
	build func(context.Context) (pages.Built, error), started chan<- error) {
	first := true
	err := b.watch(ctx, subs, func(rctx context.Context, _ []string) {
		built, err := build(rctx)
		if err == nil && !slices.Equal(built.Live, subs) {
			err = errSubsChanged
		}
		s.park(built.Page, err)
		b.hub.Notify(s.topic)
		if first {
			first = false
			started <- nil
		}
	})
	if first {
		if err == nil {
			err = ctx.Err()
		}
		started <- fmt.Errorf("halyardui: live watch: %w", err)
		return
	}
	if err != nil {
		s.park(nil, fmt.Errorf("halyardui: live watch ended: %w", err))
		b.hub.Notify(s.topic)
	}
}

// slot is the live state of one stream. The stream's goroutine reads it
// through provider.Page; the watch goroutine parks rebuilt pages in it.
type slot struct {
	topic string

	mu      sync.Mutex
	started bool
	caps    manifest.Caps
	subs    []uihost.LiveSub
	last    *halyard.Page
	parked  *halyard.Page
	err     error
}

func newSlot() *slot { return &slot{topic: "s:" + rand.Text()} }

type slotKey struct{}

func withSlot(ctx context.Context, s *slot) context.Context {
	return context.WithValue(ctx, slotKey{}, s)
}

func slotFrom(ctx context.Context) *slot {
	s, _ := ctx.Value(slotKey{}).(*slot)
	return s
}

func (s *slot) start(caps manifest.Caps, subs []uihost.LiveSub, page *halyard.Page) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.started, s.caps, s.subs, s.last = true, caps, subs, page
}

func (s *slot) watchArgs() ([]uihost.LiveSub, manifest.Caps) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.subs, s.caps
}

// next returns the parked page or error, else the last page sent. ok is
// false before the first build. An error stays parked: the stream ends on
// it.
func (s *slot) next() (*halyard.Page, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case !s.started:
		return nil, false, nil
	case s.err != nil:
		return nil, true, s.err
	case s.parked != nil:
		s.last, s.parked = s.parked, nil
	}
	return s.last, true, nil
}

func (s *slot) park(page *halyard.Page, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return
	}
	s.parked, s.err = page, err
}
