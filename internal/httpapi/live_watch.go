package httpapi

import (
	"context"
	"fmt"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// liveWatch serves [uihost.Host.Watch] from the app's live hub and event
// broker. It is its own type so the watch logic does not widen App.
type liveWatch struct {
	hub    *liveHub
	broker *eventBroker
}

// watch is [uihost.Host.Watch]. It accepts the callers an /api/v1/_events
// stream accepts, the anonymous one included; the /api/ edge refuses the
// rest. It registers a live connection for the stashed principal, with subs
// checked like a subscription PUT. Each round's context is built like a
// replay's: detached from ctx's values, carrying the stashed principal and a
// fresh read-only edge mark, so [uiLoopback] resolves identity again. The
// first round, with every key, runs once the baseline is taken, so a write
// between the caller's first read and the baseline is not lost.
func (w liveWatch) watch(ctx context.Context, subs []uihost.LiveSub, round func(context.Context, []string)) error {
	if round == nil {
		return errWatchNilRound
	}
	if _, ok := apiEdgeFrom(ctx); !ok {
		return errWatchNoEdge
	}
	owner, ok := replayPrincipalFrom(ctx)
	if !ok {
		return errWatchNoStash
	}
	expiry, hasExpiry := credentialExpiry(ctx)
	if hasExpiry && !nowFunc().Before(expiry) {
		return errWatchExpired
	}
	if _, fresh := freshAPIEdge(ctx); !fresh {
		return errWatchNoEdge
	}
	req := liveSubscriptionRequest{Subscriptions: make([]liveSubscription, len(subs))}
	for i, s := range subs {
		req.Subscriptions[i] = liveSubscription{Key: s.Key, Path: s.Path}
	}
	hub := w.hub
	next, bad := liveTargets(req, hub.meta())
	if bad != nil {
		return fmt.Errorf("%w: %s at %s: %s", uihost.ErrWatchRefused, bad.code, bad.at, bad.title)
	}

	events := w.broker.subscribe()
	defer w.broker.unsubscribe(events)
	c := hub.register(owner)
	defer hub.unregister(c)
	added, refused := hub.replace(c, next)
	switch refused {
	case liveCapTotal:
		return fmt.Errorf("%w: too_many_subscriptions: at most %d across the principal's streams",
			uihost.ErrWatchRefused, liveMaxPerIdentity)
	case liveCapGantts:
		return fmt.Errorf("%w: too_many_gantts: at most %d across the principal's streams",
			uihost.ErrWatchRefused, liveMaxGanttPerIdentity)
	}
	hub.syncBaseline(ctx, c, added)

	live, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	if hasExpiry {
		var cancel context.CancelFunc
		live, cancel = context.WithDeadlineCause(live, expiry, uihost.ErrWatchExpired)
		defer cancel()
	}
	go endOnConfigChange(live, events, stop)

	if len(subs) > 0 {
		keys := make([]string, len(subs))
		for i, s := range subs {
			keys[i] = s.Key
		}
		runWatchRound(live, hub.watchRounds, owner, expiry, hasExpiry, keys, round)
	}
	for {
		select {
		case <-live.Done():
			return watchEnd(ctx, live)
		case <-c.wake():
			if live.Err() != nil {
				return watchEnd(ctx, live)
			}
			frames := c.takeChanged()
			if len(frames) == 0 {
				continue
			}
			keys := make([]string, len(frames))
			for i, f := range frames {
				keys[i] = f.key
			}
			runWatchRound(live, hub.watchRounds, owner, expiry, hasExpiry, keys, round)
		}
	}
}

// endOnConfigChange stops live with [uihost.ErrWatchConfigChanged] when
// the broker sends config-changed or closes. It reads events apart from
// the round loop, so a long round cannot make the lossy broker drop the
// event.
func endOnConfigChange(live context.Context, events <-chan sseEvent, stop context.CancelCauseFunc) {
	for {
		select {
		case <-live.Done():
			return
		case ev, open := <-events:
			if !open || ev.Name == sseConfigChanged {
				stop(uihost.ErrWatchConfigChanged)
				return
			}
		}
	}
}

// watchEnd is what liveWatch.watch returns once live ended: nil when the
// caller's ctx ended, otherwise why live ended.
func watchEnd(ctx, live context.Context) error {
	select {
	case <-ctx.Done():
		return nil
	default:
		return context.Cause(live)
	}
}

// runWatchRound calls round with a context detached from parent's values
// and cancelled with it, carrying owner, the credential expiry and a fresh
// read-only /api/ edge mark. It holds a slot of slots while round runs, and
// skips the round when parent ends first.
func runWatchRound(
	parent context.Context, slots chan struct{}, owner principal.Principal, expiry time.Time, hasExpiry bool,
	keys []string, round func(context.Context, []string),
) {
	select {
	case slots <- struct{}{}:
	case <-parent.Done():
		return
	}
	defer func() { <-slots }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer context.AfterFunc(parent, cancel)()
	ctx = principal.With(ctx, owner.Clone())
	ctx = context.WithValue(ctx, replayPrincipalKey{}, owner.Clone())
	if hasExpiry {
		ctx = withCredentialExpiry(ctx, expiry)
	}
	//nolint:contextcheck // detached on purpose, see liveWatch.watch; cancelled with parent
	round(withAPIEdge(ctx, nowFunc(), false), keys)
}
