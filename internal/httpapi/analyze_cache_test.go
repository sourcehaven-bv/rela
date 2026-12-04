package httpapi

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/changefeed"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// cacheFeedSource is a store change feed the test writes to by hand.
type cacheFeedSource struct{ ch chan store.Event }

func (s cacheFeedSource) Subscribe(int) (events <-chan store.Event, stop func()) {
	return s.ch, func() {}
}

// analyzeCacheFixture is a cache over a started feed and a Declarative
// policy in which alice and bob read every ticket.
type analyzeCacheFixture struct {
	cache  *analyzeCache
	feed   *changefeed.Bus
	src    cacheFeedSource
	policy *acl.Declarative
	schema *Schema
	runs   int
	clock  time.Time
}

func newAnalyzeCacheFixture(t *testing.T) *analyzeCacheFixture {
	t.Helper()
	app := newTestAppV1(t)
	d := mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"ticket"}}},
		Assignments: map[string]string{"alice": "viewer", "bob": "viewer"},
	}, app.store)
	feed, err := changefeed.New()
	require.NoError(t, err)
	src := cacheFeedSource{ch: make(chan store.Event, 4)}
	require.NoError(t, feed.Start(src))
	t.Cleanup(feed.Close)
	f := &analyzeCacheFixture{feed: feed, src: src, policy: d, schema: app.State(),
		clock: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	f.cache = newAnalyzeCache(func() *changefeed.Bus { return feed }, func() acl.ACL { return d })
	f.cache.now = func() time.Time { return f.clock }
	return f
}

// run asks the cache as user and reports whether the analysis ran.
func (f *analyzeCacheFixture) run(ctx context.Context, t *testing.T) bool {
	t.Helper()
	before := f.runs
	f.cache.get(ctx, f.schema, func(context.Context) AnalysisResult {
		f.runs++
		return AnalysisResult{ErrorCount: f.runs}
	})
	return f.runs > before
}

func (f *analyzeCacheFixture) as(t *testing.T, user string) context.Context {
	t.Helper()
	return gateCtxFor(principalCtx(user), t, f.policy)
}

// write sends one entity change and waits until the feed counted it.
func (f *analyzeCacheFixture) write(t *testing.T) {
	t.Helper()
	before, _ := f.feed.Head()
	f.src.ch <- store.Event{Op: store.EventEntityUpdated, EntityType: "ticket", EntityID: "TKT-1"}
	require.Eventually(t, func() bool { seq, _ := f.feed.Head(); return seq > before }, time.Second, time.Millisecond)
}

func TestAnalyzeCache_KeepsOneResultPerReaderAndState(t *testing.T) {
	f := newAnalyzeCacheFixture(t)
	require.True(t, f.run(f.as(t, "alice"), t), "first read runs")
	require.False(t, f.run(f.as(t, "alice"), t), "a repeat read is served from the cache")
	require.True(t, f.run(f.as(t, "bob"), t), "another reader never gets alice's result")
	f.write(t)
	require.True(t, f.run(f.as(t, "alice"), t), "a write makes a new key")
	f.clock = f.clock.Add(analyzeCacheTTL)
	require.True(t, f.run(f.as(t, "alice"), t), "an entry expires")
}

func TestAnalyzeCache_DoesNotCacheWithoutAGateOrAFeed(t *testing.T) {
	f := newAnalyzeCacheFixture(t)
	unbound := principalCtx("alice")
	require.True(t, f.run(unbound, t))
	require.True(t, f.run(unbound, t), "no bound request under a Declarative policy: no key")

	f.feed.Close()
	ctx := f.as(t, "alice")
	require.True(t, f.run(ctx, t))
	require.True(t, f.run(ctx, t), "a feed that does not count cannot invalidate")

	var nilCache *analyzeCache
	ran := false
	nilCache.get(ctx, f.schema, func(context.Context) AnalysisResult { ran = true; return AnalysisResult{} })
	require.True(t, ran)
}

// Concurrent misses on one key share one run.
func TestAnalyzeCache_ConcurrentMissesShareOneRun(t *testing.T) {
	f := newAnalyzeCacheFixture(t)
	ctx := f.as(t, "alice")
	var runs atomic.Int32
	release := make(chan struct{})
	started := make(chan struct{})
	compute := func(context.Context) AnalysisResult {
		if runs.Add(1) == 1 {
			close(started)
		}
		<-release
		return AnalysisResult{ErrorCount: 7}
	}
	const readers = 8
	results := make(chan AnalysisResult, readers)
	go func() { results <- f.cache.get(ctx, f.schema, compute) }()
	<-started
	for range readers - 1 {
		go func() { results <- f.cache.get(ctx, f.schema, compute) }()
	}
	require.Eventually(t, func() bool {
		f.cache.mu.Lock()
		defer f.cache.mu.Unlock()
		return len(f.cache.inFlight) == 1
	}, time.Second, time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	close(release)
	for range readers {
		require.Equal(t, 7, (<-results).ErrorCount)
	}
	require.Equal(t, int32(1), runs.Load())
}

// A run whose request ended is incomplete: it is not kept, and a waiter
// runs the analysis itself.
func TestAnalyzeCache_DoesNotKeepARunWhoseRequestEnded(t *testing.T) {
	f := newAnalyzeCacheFixture(t)
	ctx, cancel := context.WithCancel(f.as(t, "alice"))
	f.cache.get(ctx, f.schema, func(context.Context) AnalysisResult {
		cancel()
		f.runs++
		return AnalysisResult{}
	})
	require.True(t, f.run(f.as(t, "alice"), t), "the cancelled run was not kept")
}

// A full cache drops its oldest entry, not every entry.
func TestAnalyzeCache_FullCacheDropsTheOldest(t *testing.T) {
	f := newAnalyzeCacheFixture(t)
	f.cache.keep(analyzeKey{reader: "oldest"}, AnalysisResult{})
	for i := range analyzeCacheEntries - 1 {
		f.clock = f.clock.Add(time.Millisecond)
		f.cache.keep(analyzeKey{reader: strconv.Itoa(i)}, AnalysisResult{})
	}
	f.clock = f.clock.Add(time.Millisecond)
	require.True(t, f.run(f.as(t, "alice"), t))
	f.cache.mu.Lock()
	defer f.cache.mu.Unlock()
	require.Len(t, f.cache.entries, analyzeCacheEntries)
	_, kept := f.cache.entries[analyzeKey{reader: "oldest"}]
	require.False(t, kept, "the oldest entry was dropped")
	_, kept = f.cache.entries[analyzeKey{reader: "0"}]
	require.True(t, kept, "newer entries stay")
}

// uncomparablePolicy is an ACL whose value cannot be a map key.
type uncomparablePolicy struct{ grants []string }

func (uncomparablePolicy) AuthorizeWrite(context.Context, acl.WriteRequest) acl.Decision {
	return acl.Decision{}
}

// A policy value that cannot be compared is not cached, so the lookup
// cannot panic.
func TestAnalyzeCache_DoesNotCacheAnUncomparablePolicy(t *testing.T) {
	f := newAnalyzeCacheFixture(t)
	f.cache.policy = func() acl.ACL { return uncomparablePolicy{grants: []string{"x"}} }
	ctx := principalCtx("alice")
	require.True(t, f.run(ctx, t))
	require.True(t, f.run(ctx, t), "no key for an uncomparable policy")
}
