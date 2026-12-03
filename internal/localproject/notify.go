package localproject

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/desktopnotify"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Notifications and a badge count, driven by a project's desktop.yaml (see
// internal/desktopnotify for the file and its rules). Each open project runs
// one projectNotifier; the desktop delivers what it reports.

const (
	// notifyInterval re-evaluates with no write at all, because a condition
	// on today() starts matching at midnight without anything changing.
	notifyInterval = 5 * time.Minute
	// notifyDebounce collapses a burst of writes (an import, a cascade) into
	// one evaluation.
	notifyDebounce = 2 * time.Second
	// notifyFeedBuffer is how many store events may queue before the feed
	// drops some; a dropped event only delays the next evaluation.
	notifyFeedBuffer = 64
)

// ChangeFeed is the part of the store a notifier listens to.
type ChangeFeed interface {
	Subscribe(bufSize int) (events <-chan store.Event, cancel func())
}

// projectNotifier evaluates one project's desktop.yaml and reports what is
// new. The callbacks are the only way out, so the loop runs without Wails.
type projectNotifier struct {
	projectID string
	files     desktopnotify.ConfigLoader
	meta      func() *metamodel.Metamodel
	entities  store.GraphQueryer
	world     store.WorldScope // the world entities are read in
	feed      ChangeFeed
	tracker   *desktopnotify.Tracker

	deliver func(projectID string, m desktopnotify.Match)
	badge   func(projectID string, count int)

	interval, debounce time.Duration
	lastErr            string // the last load error logged, so it is logged once
	lastTruncated      string // the truncated rules last logged, so they are logged once
}

// newProjectNotifier checks its collaborators; see the struct for each one.
func newProjectNotifier(n projectNotifier) (*projectNotifier, error) {
	switch {
	case n.projectID == "":
		return nil, errors.New("notifier: project id is required")
	case n.files == nil, n.meta == nil, n.entities == nil, n.feed == nil, n.tracker == nil, !n.world.IsSet():
		return nil, errors.New("notifier: project services are required")
	case n.deliver == nil, n.badge == nil:
		return nil, errors.New("notifier: deliver and badge callbacks are required")
	}
	if n.interval <= 0 {
		n.interval = notifyInterval
	}
	if n.debounce <= 0 {
		n.debounce = notifyDebounce
	}
	return &n, nil
}

// run evaluates now, then after each burst of store changes and on every
// interval, until ctx ends. It clears the project's badge on the way out.
func (n *projectNotifier) run(ctx context.Context) {
	events, cancel := n.feed.Subscribe(notifyFeedBuffer)
	defer cancel()
	defer n.badge(n.projectID, 0)

	n.evaluate(ctx)

	tick := time.NewTicker(n.interval)
	defer tick.Stop()
	settle := time.NewTimer(n.debounce)
	settle.Stop()
	defer settle.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			settle.Reset(n.debounce)
		case <-settle.C:
			n.evaluate(ctx)
		case <-tick.C:
			n.evaluate(ctx)
		}
	}
}

// evaluate loads desktop.yaml afresh, so an edit applies on the next run
// without reopening the project. Matches the tracker records are delivered
// even when saving its state fails, since they will not be offered again.
func (n *projectNotifier) evaluate(ctx context.Context) {
	cfg, err := desktopnotify.Load(ctx, n.files, n.meta())
	if err != nil {
		if msg := err.Error(); msg != n.lastErr {
			n.lastErr = msg
			slog.Warn("desktop.yaml not applied", "project", n.projectID, "error", err)
		}
		n.badge(n.projectID, 0)
		return
	}
	n.lastErr = ""

	res, err := cfg.Evaluate(ctx, n.entities, n.world)
	if err != nil {
		slog.Warn("desktop notifications: evaluation failed", "project", n.projectID, "error", err)
		return
	}
	for _, e := range res.EvalErrors {
		slog.Debug("desktop notifications: condition failed", "project", n.projectID, "error", e)
	}
	if truncated := strings.Join(res.Truncated, ","); truncated != n.lastTruncated {
		n.lastTruncated = truncated
		if truncated != "" {
			slog.Warn("desktop notifications: rules match too many entities and notify nothing",
				"project", n.projectID, "rules", truncated, "max", desktopnotify.MaxMatchesPerRule)
		}
	}

	fresh, err := n.tracker.Update(ctx, res)
	if err != nil {
		slog.Warn("desktop notifications: state not saved", "project", n.projectID, "error", err)
	}
	for _, m := range fresh {
		n.deliver(n.projectID, m)
	}

	count := 0
	if cfg.HasBadge() {
		count = res.Badge
	}
	n.badge(n.projectID, count)
}

// NotifierConfig is what [RunNotifier] reads a project with.
type NotifierConfig struct {
	// ProjectID names the project in logs.
	ProjectID string
	Files     desktopnotify.ConfigLoader
	Meta      func() *metamodel.Metamodel
	// Entities reads rows through the visibility gate, so a row the bound
	// principal may not read gives no notice and no badge.
	Entities store.GraphQueryer
	World    store.WorldScope
	Feed     ChangeFeed
	Tracker  *desktopnotify.Tracker
	Deliver  func(desktopnotify.Match)
	Badge    func(count int)
}

// RunNotifier evaluates desktop.yaml for a project until ctx ends, as the
// principal bound on ctx. A notifier that cannot be built returns its
// error.
func RunNotifier(ctx context.Context, cfg NotifierConfig) error {
	deliver, badge := cfg.Deliver, cfg.Badge
	if deliver == nil || badge == nil {
		return errors.New("desktop notifications: deliver and badge callbacks are required")
	}
	n, err := newProjectNotifier(projectNotifier{
		projectID: cfg.ProjectID,
		files:     cfg.Files,
		meta:      cfg.Meta,
		entities:  cfg.Entities,
		world:     cfg.World,
		feed:      cfg.Feed,
		tracker:   cfg.Tracker,
		deliver:   func(_ string, m desktopnotify.Match) { deliver(m) },
		badge:     func(_ string, count int) { badge(count) },
	})
	if err != nil {
		return fmt.Errorf("desktop notifications: %w", err)
	}
	n.run(ctx)
	return nil
}
