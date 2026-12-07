package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/changefeed"
	"github.com/Sourcehaven-BV/rela/internal/channels"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/presence"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/realtime"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/wakeup"
)

// Live views (TKT-HJ5Z9Y). A stream subscribes to GET resources; after a
// change the live worker replays each subscribed GET as the subscriber,
// through the same handlers and ACL middleware as a real request, and hashes
// the response. When the hash moves, the stream gets a live:changed frame
// naming the client's own key, and the client refetches.
//
// The frame reveals no more than polling the GET would: it is sent only when
// that principal's response changed. That holds only while a response is a
// pure function of the data the principal can read, which the determinism
// tests in live_test.go pin for every shape.
//
// Presence rides on the same machinery: a subscription to an entity's
// `_presence` path joins the hub's tracker while its replays answer 200, and
// a presence change runs a round over the subscriptions of that face only.
// Lock order: h.mu, then c.mu, then the tracker's own lock.

const (
	liveWindow         = 500 * time.Millisecond // round clock: changes within one tick share a round
	liveReplayTimeout  = 5 * time.Second
	liveParallel       = 4                // replays in flight at once, rounds and PUT baselines together
	liveWatchParallel  = 4                // Host.Watch loopback reads in flight at once, across every watch
	liveRoundCap       = 256              // replays per round; the rest fall back to refetch
	liveRoundBudget    = 10 * time.Second // no replay starts later in a round; the rest fall back
	liveMaxPerConn     = 16
	liveMaxPerIdentity = 64
	// liveMaxGanttPerConn and liveMaxGanttPerIdentity bound diagram
	// subscriptions (gantts and heavy route shapes: sankeys, documents,
	// dashboards, grouped searches), whose replay loads every row of their
	// types rather than one page. All share the caps and the code
	// too_many_gantts.
	liveMaxGanttPerConn     = 2
	liveMaxGanttPerIdentity = 4
	liveMaxBody             = 16 << 10
)

// liveKeyPattern is the client label allowlist for a subscription key.
var liveKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_:.-]{1,64}$`)

// liveHub owns the live subscriptions of every stream and the worker that
// replays them. Streams only write frames. Replays run on the worker, where
// connections of one principal share a replay, and in a PUT taking the
// baseline of its new subscriptions; slots bounds both together.
type liveHub struct {
	meta   func() *metamodel.Metamodel
	window time.Duration // liveWindow; tests shorten it before start
	slots  chan struct{} // cap liveParallel: one per replay in flight
	// watchRounds bounds the loopback reads of Host.Watch rounds in flight
	// across every watch ([watchSlotsKey]): those reads are neither shared
	// between watches nor paced by the transport, so many watches of the one
	// anonymous identity would otherwise turn one write into that many reads.
	watchRounds chan struct{}

	noReplay sync.Once // logs a round that finds no replay handler, once

	// replay is the handler chain a replay runs through, installed by
	// NewRouter. Until then rounds do nothing.
	replay atomic.Pointer[http.Handler]

	mu    sync.Mutex
	conns map[string]*liveConn
	// byFP is conns by share key, so a served GET finds its principal's
	// subscriptions without scanning every stream (see live_served.go).
	// Guarded by fpMu, which a GET takes without h.mu; lock order h.mu,
	// then fpMu.
	fpMu sync.Mutex
	byFP map[string]map[*liveConn]struct{}
	// gen counts the rounds that collected, so a round compares only the
	// served responses recorded before it collected. Guarded by mu.
	gen uint64
	// pending holds the subscriptions a changed round could not replay: it
	// skipped them while their PUT took the baseline, or had no room or time
	// for them ([liveHub.fallback]). The next tick replays them, in a full
	// round or in a presence round with the faces that changed, so a change
	// that round saw is compared against the baseline they end up with. A
	// round that selects them takes the set; the ones it skips again come
	// back through fallback. Guarded by mu.
	pending map[*liveSub]struct{}

	// presence is who has which entity open. It lives and dies with the
	// hub, so a new App starts with nobody present.
	presence *presence.Tracker
	// now is the presence clock; tests replace it before start.
	now func() time.Time

	kick chan struct{} // cap 1: a PUT asks for a baseline round
	// wakes collects the topics of writes outside the entity graph until a
	// tick runs a topic round over them (see live_wakes.go).
	wakes liveWakes
	// reconfigured (cap 1) asks for a full round: a reload changed who may
	// read what. See [liveHub.policyChanged].
	reconfigured chan struct{}

	// rotate is where the next over-cap round starts in the sorted pairs, so
	// the cap passes over every subscription in turn instead of always
	// dropping the same tail. presenceRotate is the same for presence
	// rounds, whose pairs are a subset: sharing one cursor would let them
	// move where a full round cuts. Worker goroutine only.
	rotate         int
	presenceRotate int

	// ticks counts the ticks the worker has finished, the round of each
	// included. Tests wait on it instead of on the wall clock. The inbox
	// grid does not read it: a ticker drops ticks during a slow round (see
	// live_inbox.go).
	ticks atomic.Uint64
	// ticker makes the round clock; nil is a time.Ticker of window. Tests
	// replace it before start to drive ticks one at a time.
	ticker func(time.Duration) (c <-chan time.Time, stop func())
	// inboxGrid is the tick spacing of inbox replays; see [SetInboxGrid].
	// Set before start.
	inboxGrid uint64
	// inboxClock places ticks on the inbox grid (worker goroutine only),
	// and inboxNow is what the tick in progress does for inbox
	// subscriptions, packed by [inboxTick.pack] (see live_inbox.go).
	inboxClock inboxClock
	inboxNow   atomic.Uint64
	// safetySliceOf replaces the safety slice hash; tests set it before
	// start. Nil is FNV-1a of the share key.
	safetySliceOf func(fp string) uint64
	// roundCap and roundBudget are liveRoundCap and liveRoundBudget;
	// tests lower them before start.
	roundCap    int
	roundBudget time.Duration

	runMu  sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func newLiveHub(meta func() *metamodel.Metamodel) *liveHub {
	return &liveHub{
		meta: meta, window: liveWindow, slots: make(chan struct{}, liveParallel),
		wakes:       liveWakes{signal: make(chan struct{}, 1), topics: map[string]bool{}},
		watchRounds: make(chan struct{}, liveWatchParallel),
		conns:       make(map[string]*liveConn), byFP: make(map[string]map[*liveConn]struct{}),
		kick:         make(chan struct{}, 1),
		reconfigured: make(chan struct{}, 1), presence: presence.New(), now: time.Now,
		inboxGrid: LiveInboxGrid, roundCap: liveRoundCap, roundBudget: liveRoundBudget,
	}
}

// liveConn is one stream's subscription set.
type liveConn struct {
	id    string
	owner principal.Principal // pre-resolution, as the JWT gate stamped it
	fp    string              // owner.ShareKey(): connections with equal keys share replays

	mu      sync.Mutex
	subs    map[string]*liveSub
	changed map[string]struct{}
	notify  chan struct{} // cap 1, never closed
}

// liveSub is one subscription. hash is the baseline: the PUT takes it
// before answering. The client's refetch after the 204, or after a frame,
// can be newer than the baseline, and can show a change that is reverted
// before the next tick; served records such responses (see live_served.go).
// hash is empty only when that replay did not finish; the round that then
// takes it also sends a frame, because the client may have fetched a newer
// response than the baseline. syncing is set while the PUT takes the
// baseline, and rounds skip the subscription.
//
// A change can land after the PUT's replay read the data and before the
// baseline is stored. The client's refetch shows it, but the baseline does
// not, so a later change back to the baseline would send no frame. A changed
// round that skips a syncing subscription therefore sets recheck, and the
// PUT then leaves the subscription pending for the next tick's replay.
//
// A presence subscription (presenceID set) has three faces:
//   - watching is the face its last finished replay resolved with a 200. A
//     presence round over that face replays it, so it gets a frame when
//     the viewers change even when it is not listed itself: refused by a
//     cap, or anonymous.
//   - joined is the face the tracker holds for its slot. It is empty while
//     a cap refuses the join; each presence round over watching tries again.
//   - left is the face it watched before a replay that did not finish. A
//     presence round over that face replays it again so it can rejoin.
//
// A channel subscription (channel set) has a topic: the channel head or
// anchor its last finished replay resolved with a 200 (see live_topics.go).
// An inbox subscription (inbox set) has a wake set instead, learned the
// same way (see live_inbox.go), and so has a busy list subscription (busy
// set; see live_busy.go).
type liveSub struct {
	url        string // replay URL rebuilt by livePath.String
	presenceID string // livePath.presenceID
	channel    bool   // livePath.isChannel
	inbox      bool   // livePath.isInbox
	busy       string // livePath.busyType
	gantt      bool   // a gantt path, counted against the gantt caps
	// wakeTopic is the wake topic a route shape's path names (records,
	// comments, git); learnedWake is the one its replay recorded (piles).
	wakeTopic   string
	learnedWake string
	// wake is what an inbox subscription's last 200 reported it listens
	// to; nil until then, and after a refusal (see live_inbox.go).
	wake *inboxWake
	// busyWake is what a busy list subscription's last 200 reported it
	// listens to; nil until then, after a refusal, and after a replay whose
	// busy read was not served (see live_busy.go).
	busyWake *busyWake
	topic    string
	// reader is whose read marker the topic's last 200 showed; a moved
	// marker of that reader replays it (see live_topics.go).
	reader   channels.Reader
	hash     string
	syncing  bool
	watching string
	joined   string
	left     string
	recheck  bool
	served   servedState
	// delta marks a list subscription in delta mode (see live_delta.go).
	// latest is the replay a frame is owed for, needReset says that frame
	// must be a reset, and refetch that the next frame is live:changed.
	// sent is the stream goroutine's own; nothing else touches it.
	delta     bool
	latest    *liveRows
	needReset bool
	refetch   bool
	sent      *liveSent
}

// liveTarget is a subscription a PUT asks for.
type liveTarget struct {
	url        string
	presenceID string
	channel    bool
	inbox      bool
	busy       string
	delta      bool
	gantt      bool
	wakeTopic  string
}

// keyedSub is a subscription with its key.
type keyedSub struct {
	key string
	sub *liveSub
}

// register adds a stream owned by p and returns its connection.
func (h *liveHub) register(p principal.Principal) *liveConn {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		// coverage-ignore: crypto/rand does not fail on supported platforms.
		panic(fmt.Sprintf("live: connection id: %v", err))
	}
	c := &liveConn{
		id:      base64.RawURLEncoding.EncodeToString(raw[:]),
		owner:   p,
		fp:      p.ShareKey(),
		subs:    make(map[string]*liveSub),
		changed: make(map[string]struct{}),
		notify:  make(chan struct{}, 1),
	}
	h.mu.Lock()
	h.conns[c.id] = c
	h.fpMu.Lock()
	if h.byFP[c.fp] == nil {
		h.byFP[c.fp] = make(map[*liveConn]struct{})
	}
	h.byFP[c.fp][c] = struct{}{}
	h.fpMu.Unlock()
	h.mu.Unlock()
	return c
}

// unregister removes c and leaves its presence with grace. Safe to call
// more than once. A replay of c that finishes later commits nothing: every
// commit checks under h.mu that c is still registered.
func (h *liveHub) unregister(c *liveConn) {
	h.mu.Lock()
	delete(h.conns, c.id)
	h.fpMu.Lock()
	if peers := h.byFP[c.fp]; peers != nil {
		delete(peers, c)
		if len(peers) == 0 {
			delete(h.byFP, c.fp)
		}
	}
	h.fpMu.Unlock()
	h.presence.LeaveConn(c.id, h.now())
	h.mu.Unlock()
}

// wake is signaled when a subscription changed; takeChanged reads which.
func (c *liveConn) wake() <-chan struct{} { return c.notify }

// takeChanged returns one frame per key whose response changed since the
// last call, sorted by key, and clears them. A delta frame carries the rows
// the subscription is owed and hands them over. A delta key marked with no
// rows owed gets live:changed, and its next rows arrive as a reset.
func (c *liveConn) takeChanged() []liveFrame {
	c.mu.Lock()
	defer c.mu.Unlock()
	frames := make([]liveFrame, 0, len(c.changed))
	for k := range c.changed {
		s := c.subs[k]
		switch {
		case s == nil || !s.delta || s.refetch:
			if s != nil {
				s.refetch = false
			}
			frames = append(frames, liveFrame{key: k})
		case s.latest != nil:
			frames = append(frames, liveFrame{key: k, sub: s, rows: s.latest, reset: s.needReset})
			s.latest, s.needReset = nil, false
		default:
			s.needReset = true
			frames = append(frames, liveFrame{key: k})
		}
	}
	clear(c.changed)
	slices.SortFunc(frames, func(a, b liveFrame) int { return strings.Compare(a.key, b.key) })
	return frames
}

// markChanged records key as changed and wakes the stream. Callers hold c.mu.
func (c *liveConn) markChanged(key string) {
	c.changed[key] = struct{}{}
	select {
	case c.notify <- struct{}{}:
	default:
	}
}

// --- PUT /api/v1/_events/{conn}/subscriptions ---

type liveSubscriptionRequest struct {
	Subscriptions []liveSubscription `json:"subscriptions"`
}

// liveSubscription is one subscription a PUT or liveWatch.watch asks for.
type liveSubscription struct {
	Key  string `json:"key"`
	Path string `json:"path"`
	Mode string `json:"mode,omitempty"`
}

// liveTargetError is a PUT body refusal: its code, title and the field it
// names. Each is a 400.
type liveTargetError struct{ code, title, at string }

// liveTargets checks each subscription of req and returns the targets by
// key, or the first refusal.
func liveTargets(req liveSubscriptionRequest, meta *metamodel.Metamodel) (map[string]liveTarget, *liveTargetError) {
	if len(req.Subscriptions) > liveMaxPerConn {
		return nil, &liveTargetError{"too_many_subscriptions",
			fmt.Sprintf("At most %d subscriptions per stream", liveMaxPerConn), "subscriptions"}
	}
	next := make(map[string]liveTarget, len(req.Subscriptions))
	gantts := 0
	for i, s := range req.Subscriptions {
		at := fmt.Sprintf("subscriptions[%d]", i)
		if !liveKeyPattern.MatchString(s.Key) {
			return nil, &liveTargetError{"invalid_key",
				"A key is 1-64 characters of letters, digits and _ : . -", at + ".key"}
		}
		if _, dup := next[s.Key]; dup {
			return nil, &liveTargetError{"duplicate_key", "Duplicate key " + s.Key, at + ".key"}
		}
		lp, err := parseLivePath(s.Path, meta)
		if err != nil {
			return nil, &liveTargetError{"invalid_path", err.Error(), at + ".path"}
		}
		delta, err := liveDeltaMode(s.Mode, lp)
		if err != nil {
			return nil, &liveTargetError{"invalid_mode", err.Error(), at + ".mode"}
		}
		heavy := lp.shape == liveGantt || lp.heavy
		if heavy {
			gantts++
			if gantts > liveMaxGanttPerConn {
				return nil, &liveTargetError{"too_many_gantts",
					fmt.Sprintf("At most %d diagram subscriptions per stream", liveMaxGanttPerConn), at + ".path"}
			}
		}
		next[s.Key] = liveTarget{
			url: lp.String(), presenceID: lp.presenceID(), channel: lp.isChannel(), inbox: lp.isInbox(),
			busy: lp.busyType(), delta: delta, gantt: heavy, wakeTopic: lp.wakeTopic,
		}
	}
	return next, nil
}

// handlePut replaces a stream's subscription set.
//
//archplan:auth=required reason="events are gated per subscriber"
func (h *liveHub) handlePut(w http.ResponseWriter, r *http.Request) {
	rest, _ := strings.CutPrefix(r.URL.Path, "/api/v1/_events/")
	connID, tail, _ := strings.Cut(rest, "/")
	if tail != "subscriptions" || connID == "" {
		writeV1Error(w, r, http.StatusNotFound, "not_found", "Not found", "")
		return
	}
	if r.Method != http.MethodPut {
		w.Header().Set("Allow", http.MethodPut)
		writeV1Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Use PUT", "")
		return
	}

	caller, ok := replayPrincipalFrom(r.Context())
	h.mu.Lock()
	c := h.conns[connID]
	h.mu.Unlock()
	if !ok || c == nil || !c.owner.SameIdentity(caller) {
		writeV1Error(w, r, http.StatusNotFound, "stream_not_found", "No such event stream", "")
		return
	}
	if !c.owner.Equal(caller) {
		writeV1Error(w, r, http.StatusConflict, "stream_principal_stale",
			"The event stream was opened with different credentials; reconnect it", "")
		return
	}

	var req liveSubscriptionRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, liveMaxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeV1Error(w, r, http.StatusBadRequest, "invalid_body", "Invalid subscription body", err.Error())
		return
	}
	next, perr := liveTargets(req, h.meta())
	if perr != nil {
		writeV1Error(w, r, http.StatusBadRequest, perr.code, perr.title, perr.at)
		return
	}
	added, refused := h.replace(c, next)
	switch refused {
	case liveCapTotal:
		writeV1Error(w, r, http.StatusTooManyRequests, "too_many_subscriptions",
			fmt.Sprintf("At most %d subscriptions across your streams", liveMaxPerIdentity), "subscriptions")
		return
	case liveCapGantts:
		writeV1Error(w, r, http.StatusTooManyRequests, "too_many_gantts",
			fmt.Sprintf("At most %d diagram subscriptions across your streams", liveMaxGanttPerIdentity), "subscriptions")
		return
	}

	h.syncBaseline(r.Context(), c, added)
	w.WriteHeader(http.StatusNoContent)
}

// syncBaseline takes the baselines of added on a context detached from
// parent's values and cancelled with it, so a replay resolves identity from
// the stashed principal alone. When a replay did not finish it asks the
// worker for a round.
func (h *liveHub) syncBaseline(parent context.Context, c *liveConn, added []keyedSub) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer context.AfterFunc(parent, cancel)()
	//nolint:contextcheck // detached on purpose, see above; cancelled with parent
	if !h.baseline(ctx, c, added) {
		select {
		case h.kick <- struct{}{}:
		default:
		}
	}
}

// liveCap names the identity cap a replace would exceed; "" is none.
type liveCap string

const (
	liveCapTotal  liveCap = "total"
	liveCapGantts liveCap = "gantts"
)

// replace sets c's subscriptions to next and returns the ones that need a
// baseline. It changes nothing and names the cap when c's identity would
// hold more than liveMaxPerIdentity subscriptions or liveMaxGanttPerIdentity
// gantts. Unauthenticated callers share one identity, so the total cap does
// not apply to them; the gantt cap does, and bounds them all together. A
// dropped or changed subscription leaves its presence with grace.
func (h *liveHub) replace(c *liveConn, next map[string]liveTarget) (added []keyedSub, refused liveCap) {
	h.mu.Lock()
	defer h.mu.Unlock()
	total, gantts := h.identityTotalLocked(c, next)
	if c.owner.User != principal.Unknown && total > liveMaxPerIdentity {
		return nil, liveCapTotal
	}
	if gantts > liveMaxGanttPerIdentity {
		return nil, liveCapGantts
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	subs := make(map[string]*liveSub, len(next))
	for key, target := range next {
		if old := c.subs[key]; old != nil && old.url == target.url && old.delta == target.delta {
			subs[key] = old
		} else {
			s := &liveSub{
				url: target.url, presenceID: target.presenceID, channel: target.channel, inbox: target.inbox,
				busy: target.busy, syncing: true, delta: target.delta, needReset: target.delta, gantt: target.gantt,
				wakeTopic: target.wakeTopic,
			}
			subs[key] = s
			added = append(added, keyedSub{key: key, sub: s})
		}
	}
	now := h.now()
	for key, old := range c.subs {
		if subs[key] != old && old.joined != "" {
			h.presence.Leave(presence.Slot{Conn: c.id, Sub: key}, now, true)
		}
	}
	c.subs = subs
	for key := range c.changed {
		if subs[key] == nil {
			delete(c.changed, key)
		}
	}
	return added, ""
}

// baseline takes the baseline of each added subscription of c before the PUT
// answers. It reports false when a replay did not finish; that subscription
// is left for a round. A presence subscription joins here when its replay
// answered 200, unless a later PUT replaced it or the stream closed while the
// replay ran.
func (h *liveHub) baseline(ctx context.Context, c *liveConn, added []keyedSub) bool {
	hp := h.replay.Load()
	results := make([]replayResult, len(added))
	ctx = withInboxMemo(ctx)
	if hp != nil {
		var wg sync.WaitGroup
	acquire:
		for i, ks := range added {
			select {
			case h.slots <- struct{}{}:
			case <-ctx.Done():
				break acquire
			}
			wg.Go(func() {
				defer func() { <-h.slots }()
				results[i] = replayHash(ctx, *hp, c.owner, ks.sub.url, ks.sub.delta)
			})
		}
		wg.Wait()
	}
	all := true
	h.mu.Lock()
	current := h.conns[c.id] == c
	c.mu.Lock()
	for i, ks := range added {
		s := ks.sub
		s.syncing = false
		if results[i].ok {
			if s.delta && current && c.subs[ks.key] == s {
				commitDeltaLocked(c, ks.key, s, results[i])
			}
			s.hash = results[i].hash
		} else {
			all = false
		}
		if current && c.subs[ks.key] == s {
			h.applyPresenceLocked(c, ks.key, s, results[i])
			applyTopic(s, results[i])
			if s.recheck {
				h.addPendingLocked(s)
			}
		}
		s.recheck = false
	}
	c.mu.Unlock()
	h.mu.Unlock()
	return all
}

// applyPresenceLocked joins or leaves presence for the subscription s of c
// after a replay that ran, with result res. Callers hold h.mu and c.mu, and
// have checked that c is registered and s is still its subscription under
// key. A replay that did not finish leaves without grace (the hub cannot tell
// whether the subscriber still may read the entity); the next 200 rejoins.
// Any other status, or a probe naming another entity, leaves for good. The
// anonymous principal never joins: it is shared by every unauthenticated
// caller.
func (h *liveHub) applyPresenceLocked(c *liveConn, key string, s *liveSub, res replayResult) {
	if s.presenceID == "" {
		return
	}
	slot := presence.Slot{Conn: c.id, Sub: key}
	now := h.now()
	leave := func() {
		if s.joined != "" {
			h.presence.Leave(slot, now, false)
			s.joined = ""
		}
	}
	if !res.ok {
		if s.watching != "" {
			s.left, s.watching = s.watching, ""
		}
		leave()
		return
	}
	s.left = ""
	face, who, ok := res.presenceJoin(s.presenceID)
	if !ok {
		s.watching = ""
		leave()
		return
	}
	s.watching = face
	if who.User != principal.Unknown && c.owner.User != principal.Unknown &&
		h.presence.Join(face, slot, who, now) {

		s.joined = face
		return
	}
	leave()
}

// identityTotalLocked is how many subscriptions, and how many of them
// gantts, c's owner would hold across all streams if c held next. Callers
// hold h.mu.
func (h *liveHub) identityTotalLocked(c *liveConn, next map[string]liveTarget) (total, gantts int) {
	total = len(next)
	for _, t := range next {
		if t.gantt {
			gantts++
		}
	}
	for _, other := range h.conns {
		if other == c || !other.owner.SameIdentity(c.owner) {
			continue
		}
		other.mu.Lock()
		total += len(other.subs)
		for _, s := range other.subs {
			if s.gantt {
				gantts++
			}
		}
		other.mu.Unlock()
	}
	return total, gantts
}

// --- worker ---

// leaseWaker is the lease wake-up source the live worker listens to: a
// claim, a status change, a release or an expiry may change a response's
// `_lease`. A renew that only extends the lease does not wake it. A renew
// that moves the expiry earlier does, and that round sends no frame:
// `_lease` has no expiry, so no response changes.
type leaseWaker interface {
	Subscribe() (wake <-chan struct{}, cancel func())
}

// policyChanged makes the next tick run a full round. A reload that changes
// who may read what calls it: a topic round replays only subscriptions whose
// last replay succeeded, so without a full round a revoked subscriber would
// keep its topic, and get one frame at the channel's next message, which
// reveals when that message was posted. The full round replays it at the
// reload instead, where the 404 or 403 clears the topic. A full round frames
// at the reload's time, which the subscriber may learn: configuration is
// not a secret.
func (h *liveHub) policyChanged() {
	select {
	case h.reconfigured <- struct{}{}:
	default:
	}
}

// start runs the live worker on feed, on leases when it is non-nil, and on
// the channel changes chans subscribes to when it is non-nil, until stop. A
// second start before stop is a no-op.
func (h *liveHub) start(feed *changefeed.Bus, leases leaseWaker, chans func() channelChanges, wakes ...*wakeup.Sub) {
	h.runMu.Lock()
	defer h.runMu.Unlock()
	if h.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel, h.done = cancel, make(chan struct{})
	sub := feed.Subscribe("")
	var leaseWake <-chan struct{}
	unsubscribe := func() {}
	if leases != nil {
		leaseWake, unsubscribe = leases.Subscribe()
	}
	var chanSub channelChanges
	if chans != nil {
		chanSub = chans()
	}
	for _, w := range wakes {
		go h.follow(ctx, w)
	}
	go func() {
		defer close(h.done)
		defer sub.Close()
		defer unsubscribe()
		if chanSub != nil {
			defer chanSub.Close()
		}
		h.run(ctx, sub, leaseWake, chanSub)
	}()
}

// clock returns the round clock's channel and its stop.
func (h *liveHub) clock() (tick <-chan time.Time, stop func()) {
	if h.ticker != nil {
		return h.ticker(h.window)
	}
	t := time.NewTicker(h.window)
	return t.C, t.Stop
}

// stop ends the worker and waits for it. Safe before start and repeated.
func (h *liveHub) stop() {
	h.runMu.Lock()
	cancel, done := h.cancel, h.done
	h.cancel = nil
	h.runMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// liveFeed is what the worker needs from its change-feed subscription.
type liveFeed interface {
	Wake() <-chan struct{}
	Take() changefeed.Batch
}

// run runs one round at a time: a changed round on each tick of a fixed
// clock when anything changed, and a baseline round when a PUT asks for one.
// The clock is fixed so that a round's start never depends on when a change
// arrived; otherwise a write, lease or message the subscriber cannot read
// would move its next frame. A channel change runs a topic round on the tick
// instead of dirtying the round. A realtime.yaml reload dirties the round so
// a revoked reader is re-checked at once. Presence expiry also runs on the
// tick.
func (h *liveHub) run(ctx context.Context, feed liveFeed, leaseWake <-chan struct{}, chans channelChanges) {
	tick, stopTick := h.clock()
	defer stopTick()
	var chanWake <-chan struct{}
	if chans != nil {
		chanWake = chans.Wake()
	}
	dirty, channelsDirty := false, false
	for {
		select {
		case <-ctx.Done():
			return
		case <-feed.Wake():
			dirty = true
		case <-leaseWake:
			dirty = true
		case <-h.reconfigured:
			dirty = true
		case <-chanWake:
			channelsDirty = true
		case <-h.wakes.signal:
		case <-h.kick:
			h.round(ctx, false)
		case at := <-tick:
			now := h.inboxClock.tickAt(at, h.window, h.inboxGrid, h.safetySlices())
			h.inboxNow.Store(now.pack())
			select {
			case <-chanWake:
				channelsDirty = true
			default:
			}
			select {
			case <-feed.Wake():
				dirty = true
			default:
			}
			faces := h.presence.TakeChanged(h.now())
			var ch realtime.LiveChanges
			if channelsDirty {
				channelsDirty = false
				ch = chans.TakeLive()
			}
			safety := now.slices != 0
			woken := h.wakes.take()
			switch {
			case dirty:
				dirty = false
				feed.Take()
				h.round(ctx, true)
			case len(faces) > 0 || !ch.Empty() || len(woken) > 0 || safety || h.hasPending():
				f := newRoundFilter(faces, ch.Keys, ch.Resync)
				f.wakes = woken
				f.addReads(ch.Reads)
				f.addInbox(ch.Durable, ch.Addressed)
				f.addMoved(ch.Moved)
				h.replayRound(ctx, true, f)
			}
			h.ticks.Add(1)
		}
	}
}

// replayPair is one distinct (principal, URL) replay and the subscriptions
// that share it.
type replayPair struct {
	owner principal.Principal
	url   string
	subs  []subRef
	res   replayResult
}

// keepBody reports whether a subscription of p needs the replay body.
func (p *replayPair) keepBody() bool {
	return slices.ContainsFunc(p.subs, func(r subRef) bool { return r.sub.delta })
}

type subRef struct {
	conn *liveConn
	key  string
	sub  *liveSub
	// dueOnly is set when a topic round took the subscription only because
	// it was pending: the round's changes did not select it, and neither
	// did a safety turn (see liveHub.fallback).
	dueOnly bool
}

// roundKind is whether a round replays every subscription or only those a
// topic round selects.
type roundKind int

const (
	// fullRound replays every subscription: a graph or lease change, a
	// reload of realtime.yaml, or a baseline round.
	fullRound roundKind = iota
	// topicRound replays the subscriptions a [roundFilter] selects, and
	// the pending ones.
	topicRound
)

// kindOf is the kind of a round with filter only.
func kindOf(only *roundFilter) roundKind {
	if only == nil {
		return fullRound
	}
	return topicRound
}

// round replays the subscriptions and flags changed ones. When changed is
// false only subscriptions without a baseline are replayed.
func (h *liveHub) round(ctx context.Context, changed bool) {
	h.replayRound(ctx, changed, nil)
}

// presenceRound replays only the presence subscriptions that watch, or
// left, one of faces, the faces whose viewers changed, and the pending ones
// an earlier round could not replay. A subscriber who got a 404 watches no
// face, so a change of viewers never replays it.
func (h *liveHub) presenceRound(ctx context.Context, faces []string) {
	h.replayRound(ctx, true, newRoundFilter(faces, nil, false))
}

// replayRound replays what collect(changed, only) selects.
func (h *liveHub) replayRound(ctx context.Context, changed bool, only *roundFilter) {
	hp := h.replay.Load()
	if hp == nil {
		h.noReplay.Do(func() {
			slog.Error("live: no replay handler installed; NewRouter installs it, so live views send no frames")
		})
		return
	}
	start := time.Now()
	pairs, gen := h.collect(changed, only)
	if len(pairs) == 0 {
		return
	}
	cursor := &h.rotate
	if only != nil {
		cursor = &h.presenceRotate
	}
	first := *cursor % len(pairs)
	pairs = append(pairs[first:], pairs[:first]...)
	overflow := 0
	if len(pairs) > h.roundCap {
		*cursor = first + h.roundCap
		overflow = len(pairs) - h.roundCap
		h.fallback(pairs[h.roundCap:], kindOf(only))
		pairs = pairs[:h.roundCap]
	}

	ctx, stats := store.WithQueryStats(ctx)
	ctx = withInboxMemo(ctx)
	var wg sync.WaitGroup
	started := len(pairs)
	for i, p := range pairs {
		h.slots <- struct{}{}
		if time.Since(start) > h.roundBudget {
			<-h.slots
			started = i
			break
		}
		wg.Go(func() {
			defer func() { <-h.slots }()
			p.res = replayHash(ctx, *hp, p.owner, p.url, p.keepBody())
		})
	}
	wg.Wait()
	if started < len(pairs) {
		*cursor = first + started
		overflow += len(pairs) - started
		h.fallback(pairs[started:], kindOf(only))
		pairs = pairs[:started]
	}

	h.commitRound(pairs, gen)
	slog.Debug("live: round", "replays", len(pairs), "overflow", overflow,
		"duration_ms", time.Since(start).Milliseconds(),
		"queries", stats.Queries(), "db_ms", stats.Duration().Milliseconds())
}

// commitRound stores the results of the replays of round gen that ran, and
// frames the subscriptions whose response moved from the baseline or from a
// response served before the round collected ([liveSub.servedMoved]).
//
// It holds h.mu across the whole loop so the registration check and the
// presence join are one step against unregister; a join after the leave would
// never expire. It does no I/O, only map updates for at most liveRoundCap
// pairs.
func (h *liveHub) commitRound(pairs []*replayPair, gen uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range pairs {
		for _, ref := range p.subs {
			current := h.conns[ref.conn.id] == ref.conn
			ref.conn.mu.Lock()
			if s := ref.conn.subs[ref.key]; current && s == ref.sub {
				switch {
				case p.res.ok && s.delta:
					commitDeltaLocked(ref.conn, ref.key, s, p.res)
					s.hash = p.res.hash
				case p.res.ok:
					served := s.servedMoved(p.res.hash, gen)
					if s.hash != p.res.hash || served {
						ref.conn.markChanged(ref.key)
					}
					s.hash = p.res.hash
				}
				h.applyPresenceLocked(ref.conn, ref.key, s, p.res)
				applyTopic(s, p.res)
			}
			ref.conn.mu.Unlock()
		}
	}
}

// collect groups the current subscriptions into distinct replays, in a
// stable order; round rotates where the cap cuts it, so every pair gets its
// turn. A non-nil only keeps the subscriptions it selects
// ([roundFilter.selects]) and the pending ones. A changed round takes the
// pending set and marks skipped syncing subscriptions for a recheck. A topic
// round marks pending-only pairs dueOnly. A changed round off the inbox grid
// defers inbox subscriptions to pending (see live_inbox.go).
func (h *liveHub) collect(changed bool, only *roundFilter) (pairs []*replayPair, gen uint64) {
	byKey := make(map[string]*replayPair)
	now := h.inboxTickNow()
	h.mu.Lock()
	h.gen++
	gen = h.gen
	var due map[*liveSub]struct{}
	if changed {
		due, h.pending = h.pending, nil
	}
	for _, c := range h.conns {
		c.mu.Lock()
		for key, s := range c.subs {
			if s.syncing {
				_, wasDue := due[s]
				s.recheck = s.recheck || wasDue || changed && (only == nil || s.presenceID != "" || s.channel ||
					s.inbox || s.busy != "" && only.movesBusy(s.busy))
				continue
			}
			if !changed && s.hash != "" {
				continue
			}
			take, dueOnly := h.collects(only, now, due, c.fp, s)
			if !take {
				continue
			}
			if changed && s.inbox && !now.grid {
				h.addPendingLocked(s)
				continue
			}
			k := c.fp + " " + s.url
			p := byKey[k]
			if p == nil {
				p = &replayPair{owner: c.owner, url: s.url}
				byKey[k] = p
			}
			p.subs = append(p.subs, subRef{conn: c, key: key, sub: s, dueOnly: dueOnly})
		}
		c.mu.Unlock()
	}
	h.mu.Unlock()
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	pairs = make([]*replayPair, len(keys))
	for i, k := range keys {
		pairs[i] = byKey[k]
	}
	return pairs, gen
}

// collects reports whether a round with filter only takes s, of the
// principal with share key fp, on the tick now, given the pending set due;
// and dueOnly when a topic round takes it only because it is pending.
func (h *liveHub) collects(
	only *roundFilter, now inboxTick, due map[*liveSub]struct{}, fp string, s *liveSub,
) (take, dueOnly bool) {
	if only == nil || only.selects(s) || h.safetyDue(now, fp, s) {
		return true, false
	}
	_, pending := due[s]
	return pending, pending
}

// fallback handles replays a round of kind had no room or time for: each
// subscription is told it changed, so the client refetches. An inbox
// subscription, a busy list in a topic round, and a dueOnly pair are not
// told, because the frame could reveal a change they cannot see. Every
// subscription keeps its baseline and goes into pending, so a later replay
// frames if its response moved. A presence subscription keeps its join as it
// was; revocation is checked when the skipped replay runs, within
// ceil(n/liveRoundCap) ticks. A delta subscription is not told either: a
// refetch would not update its rows, which arrive when that replay runs.
func (h *liveHub) fallback(pairs []*replayPair, kind roundKind) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range pairs {
		for _, ref := range p.subs {
			current := h.conns[ref.conn.id] == ref.conn
			ref.conn.mu.Lock()
			if s := ref.conn.subs[ref.key]; current && s == ref.sub {
				quiet := s.inbox || s.delta || kind == topicRound && (s.busy != "" || ref.dueOnly)
				if !quiet {
					ref.conn.markChanged(ref.key)
				}
				h.addPendingLocked(s)
			}
			ref.conn.mu.Unlock()
		}
	}
}

// addPendingLocked leaves s for the next tick's replay. Callers hold h.mu.
func (h *liveHub) addPendingLocked(s *liveSub) {
	if h.pending == nil {
		h.pending = make(map[*liveSub]struct{})
	}
	h.pending[s] = struct{}{}
}

// hasPending reports whether a subscription waits for a pending replay.
func (h *liveHub) hasPending() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.pending) > 0
}

// replayResult is the outcome of one replay. ok is false when the replay
// did not finish (timeout, cancellation, panic); the other fields are then
// zero.
type replayResult struct {
	hash   string // status and body
	status int
	ok     bool
	probe  presenceProbe
	topic  string          // the topic a channel route recorded, see live_topics.go
	wakeOn string          // the wake topic a pile route recorded, see live_wakes.go
	reader channels.Reader // the reader that route recorded with the topic
	inbox  *inboxWake      // the wake set an inbox route recorded, see live_inbox.go
	busy   *busyWake       // the wake a busy list read recorded, see live_busy.go
	rows   *liveRows       // the parsed list, when kept for a delta subscription
}

// presenceJoin returns the face to join and who joins it, for a presence
// subscription whose path names the entity id wantID. It reports false
// unless the replay answered 200 and its probe names that same entity.
func (r replayResult) presenceJoin(wantID string) (face string, who presence.Identity, ok bool) {
	if wantID == "" || r.status != http.StatusOK || !r.probe.set || r.probe.id != wantID {
		return "", presence.Identity{}, false
	}
	return r.probe.key, r.probe.who, true
}

// replayHash runs a GET of url as p through handler and hashes the status
// and body. Headers are not hashed. With keepBody it also parses the body
// for delta subscriptions; rows is nil when a 200 cannot be diffed. The result is not ok when the replay did
// not finish, so the caller keeps the old hash. Each call carries its own
// presence probe.
func replayHash(
	ctx context.Context, handler http.Handler, p principal.Principal, url string, keepBody bool,
) (res replayResult) {
	defer func() {
		// why: net/http recovers a handler panic, but a replay runs on a worker
		// where a panic would end the process.
		if r := recover(); r != nil {
			slog.Error("live: replay panicked", "url", url, "panic", r)
			res = replayResult{}
		}
	}()
	ctx, cancel := context.WithTimeout(principal.With(ctx, p), liveReplayTimeout)
	defer cancel()
	ctx, probe := withPresenceProbe(ctx)
	ctx, topic := withTopicProbe(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		slog.Warn("live: build replay request", "err", err)
		return replayResult{}
	}
	hw := &hashWriter{h: sha256.New(), header: http.Header{}}
	var body *bodyCapture
	if keepBody {
		body = &bodyCapture{}
		hw.tee = body
	}
	handler.ServeHTTP(hw, req)
	if err := ctx.Err(); err != nil {
		slog.Warn("live: replay did not finish", "err", err)
		return replayResult{}
	}
	status := hw.status
	if status == 0 {
		status = http.StatusOK
	}
	res = replayResult{
		hash: liveHash(status, hw.h), status: status, ok: true, probe: *probe, topic: topic.topic, wakeOn: topic.wakeOn,
		reader: topic.reader, inbox: topic.inbox, busy: topic.busy,
	}
	if body != nil {
		res.rows = body.rows(status)
	}
	return res
}

// hashWriter is a ResponseWriter that keeps only a hash of the body.
type hashWriter struct {
	h      hash.Hash
	header http.Header
	status int
	tee    *bodyCapture // nil unless a delta subscription needs the body
}

func (w *hashWriter) Header() http.Header { return w.header }

func (w *hashWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *hashWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.tee != nil {
		_, _ = w.tee.Write(b)
	}
	return w.h.Write(b)
}

// --- replay principal ---

type replayPrincipalKey struct{}

// stashReplayPrincipal saves the principal as the transport stamped it,
// before attachACLRequest resolves it, so a replay starts from the same
// identity a real request does and is resolved exactly once.
func stashReplayPrincipal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), replayPrincipalKey{}, principal.From(r.Context()))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// replayPrincipalFrom returns the principal saved by stashReplayPrincipal.
// It reports false when the middleware did not run: the context then holds
// only the resolved principal, and a replay would resolve it a second time.
func replayPrincipalFrom(ctx context.Context) (principal.Principal, bool) {
	p, ok := ctx.Value(replayPrincipalKey{}).(principal.Principal)
	return p.Clone(), ok
}
