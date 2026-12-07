package httpapi

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/changefeed"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// The analysis behind GET /_analyze reads every entity and takes seconds on
// a large project, and a dashboard asks for it on every load. analyzeCache
// keeps the result of one run per reader and per state of the project.
//
// A result is gated: it holds only the issues of entities the reader may
// read, redacted for that reader. So the key holds everything the read gate
// depends on, and no answer is served to another reader:
//
//   - the reader: the principal with its claims, the membership closure the
//     global roles came from, and whether it was an unmatched verified
//     assertion;
//   - the world the request reads in, and the UTC day of the read time,
//     which date conditions in grants and rules resolve against;
//   - the project state: the schema and config snapshot (a reload makes a
//     new one), the ACL policy value, and the change feed's head, which
//     moves on every entity or relation write.
//
// The change feed counts a write a moment after it lands and may drop
// events under a burst, so an entry also expires after analyzeCacheTTL. A
// read of a past instant (`as_of`) is never cached. Without a counting
// feed nothing is cached, because a write would not change the key. A
// result over analyzeCacheEntryBytes (as JSON) is not kept, so the cache
// holds at most analyzeCacheEntries times that; a full cache drops expired
// entries, then its oldest. An entry is stamped with the time its run
// started, so the TTL bounds how old the state it shows can be.
const (
	analyzeCacheTTL        = time.Minute
	analyzeCacheEntries    = 64
	analyzeCacheEntryBytes = 1 << 20
)

// analyzeKey is one cache entry's key. policy is compared as a map key, so
// an App built with another policy never matches. A policy value that cannot
// be compared is not cached, so a lookup never panics.
type analyzeKey struct {
	schema *Schema
	policy acl.ACL
	head   uint64
	reader string
}

type analyzeEntry struct {
	result AnalysisResult
	at     time.Time
}

// analyzeRun is one analysis in flight; done closes when res is set. ok is
// false when the run's request ended before it finished, so its result is
// incomplete and neither kept nor shared.
type analyzeRun struct {
	done chan struct{}
	res  AnalysisResult
	ok   bool
}

// analyzeCache is safe for concurrent use. Concurrent misses on one key share
// one run, so a write followed by many dashboard loads runs the analysis once.
type analyzeCache struct {
	feed   func() *changefeed.Bus
	policy func() acl.ACL
	now    func() time.Time

	mu       sync.Mutex
	entries  map[analyzeKey]analyzeEntry
	inFlight map[analyzeKey]*analyzeRun
	// waiting counts the misses waiting for a run in flight, so a test can
	// tell that followers wait rather than find a kept result.
	waiting atomic.Int32
}

func newAnalyzeCache(feed func() *changefeed.Bus, policy func() acl.ACL) *analyzeCache {
	return &analyzeCache{
		feed: feed, policy: policy, now: time.Now,
		entries: map[analyzeKey]analyzeEntry{}, inFlight: map[analyzeKey]*analyzeRun{},
	}
}

// get returns the cached result for the request on ctx, or runs compute and
// keeps its result. compute runs uncached when the key cannot be built. A
// miss waits for a run of the same key already in flight; when that run's
// request ends first, one waiter becomes the next run. A waiter whose own
// request ends gets an empty result, which its handler cannot send anyway.
//
// Nil: accepted. A nil cache runs compute every time.
func (c *analyzeCache) get(
	ctx context.Context, schema *Schema, compute func(context.Context) AnalysisResult,
) AnalysisResult {
	if c == nil {
		return compute(ctx)
	}
	key, ok := c.key(ctx, schema)
	if !ok {
		return compute(ctx)
	}
	for {
		c.mu.Lock()
		if e, hit := c.entries[key]; hit {
			if c.now().Sub(e.at) < analyzeCacheTTL {
				c.mu.Unlock()
				return e.result
			}
			delete(c.entries, key)
		}
		run, busy := c.inFlight[key]
		if !busy {
			break
		}
		c.mu.Unlock()
		c.waiting.Add(1)
		select {
		case <-run.done:
			c.waiting.Add(-1)
			if run.ok {
				return run.res
			}
		case <-ctx.Done():
			c.waiting.Add(-1)
			return AnalysisResult{}
		}
	}
	run := &analyzeRun{done: make(chan struct{})}
	c.inFlight[key] = run
	started := c.now()
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.inFlight, key)
		if run.ok && analysisFits(run.res) {
			c.keep(key, run.res, started)
		}
		c.mu.Unlock()
		close(run.done)
	}()
	run.res = compute(ctx)
	run.ok = ctx.Err() == nil
	return run.res
}

// analysisFits reports whether res is small enough to keep.
func analysisFits(res AnalysisResult) bool {
	b, err := json.Marshal(res)
	return err == nil && len(b) <= analyzeCacheEntryBytes
}

// keep stores res under key, stamped at, the time its run started. It first
// drops expired entries, then the oldest entry when the cache is still full.
// Called with c.mu held.
func (c *analyzeCache) keep(key analyzeKey, res AnalysisResult, at time.Time) {
	now := c.now()
	for k, e := range c.entries {
		if now.Sub(e.at) >= analyzeCacheTTL {
			delete(c.entries, k)
		}
	}
	if _, present := c.entries[key]; !present && len(c.entries) >= analyzeCacheEntries {
		var oldest analyzeKey
		var oldestAt time.Time
		first := true
		for k, e := range c.entries {
			if first || e.at.Before(oldestAt) {
				oldest, oldestAt, first = k, e.at, false
			}
		}
		delete(c.entries, oldest)
	}
	c.entries[key] = analyzeEntry{result: res, at: at}
}

// key builds the cache key of the request on ctx; ok is false when the
// result must not be cached.
func (c *analyzeCache) key(ctx context.Context, schema *Schema) (analyzeKey, bool) {
	if _, past := asOfFromContext(ctx); past || c.feed == nil || c.policy == nil {
		return analyzeKey{}, false
	}
	feed := c.feed()
	if feed == nil {
		return analyzeKey{}, false
	}
	head, counting := feed.Head()
	if !counting {
		return analyzeKey{}, false
	}
	policy := c.policy()
	if policy == nil || !reflect.ValueOf(policy).Comparable() {
		return analyzeKey{}, false
	}
	reader, ok := readerKey(ctx, policy)
	if !ok {
		return analyzeKey{}, false
	}
	return analyzeKey{schema: schema, policy: policy, head: head, reader: reader}, true
}

// readerKey is the part of the key that names the reader and the world and
// day they read in. Under a Declarative policy it needs the bound request;
// without one, ok is false.
func readerKey(ctx context.Context, policy acl.ACL) (string, bool) {
	p := principal.From(ctx)
	var members []string
	unmatched := false
	if d, isDecl := policy.(*acl.Declarative); isDecl && d != nil {
		req, err := d.RequestFrom(ctx)
		if err != nil {
			return "", false
		}
		p = req.Principal()
		members = slices.Clone(req.Globals().Members)
		slices.Sort(members)
		unmatched = req.UnmatchedVerified()
	}
	return readerKeyOf(p, members, unmatched, worldFromContext(ctx), requestReadTime(ctx)), true
}

// readerKeyOf joins the reader's inputs of the read gate into one key: the
// principal with its claims, its sorted membership closure, the
// unmatched-verified flag, the world and the UTC day of the read time.
func readerKeyOf(p principal.Principal, members []string, unmatched bool, w worldHandle, at time.Time) string {
	parts := []string{
		p.ShareKey(), strings.Join(members, "\x1f"), boolText(unmatched),
		w.name, boolText(w.denied), at.UTC().Format(time.DateOnly),
	}
	return strings.Join(parts, "\x1e")
}

func boolText(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
