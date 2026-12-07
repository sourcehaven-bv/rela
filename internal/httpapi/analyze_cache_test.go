package httpapi

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/changefeed"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/readtime"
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

// Concurrent misses on one key share one run: every follower is seen
// waiting for the leader's blocked run before it is released.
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
	var followers sync.WaitGroup
	for range readers - 1 {
		followers.Go(func() { results <- f.cache.get(ctx, f.schema, compute) })
	}
	require.Eventually(t, func() bool { return f.cache.waiting.Load() == readers-1 }, time.Second, time.Millisecond,
		"every follower waits for the run in flight")
	close(release)
	followers.Wait()
	for range readers {
		require.Equal(t, 7, (<-results).ErrorCount)
	}
	require.Equal(t, int32(1), runs.Load())
}

// A panic in compute leaves no in-flight entry behind: the next read runs
// and its result is kept.
func TestAnalyzeCache_PanicLeavesNoRunInFlight(t *testing.T) {
	f := newAnalyzeCacheFixture(t)
	ctx := f.as(t, "alice")
	func() {
		defer func() { _ = recover() }()
		f.cache.get(ctx, f.schema, func(context.Context) AnalysisResult { panic("boom") })
	}()
	f.cache.mu.Lock()
	require.Empty(t, f.cache.inFlight)
	f.cache.mu.Unlock()
	require.True(t, f.run(ctx, t))
	require.False(t, f.run(ctx, t), "the run after the panic is kept")
}

// A waiter whose leader's request ended becomes the next run, so a
// cancelled leader does not send every waiter to an uncached run.
func TestAnalyzeCache_WaiterTakesOverFromACancelledRun(t *testing.T) {
	f := newAnalyzeCacheFixture(t)
	leaderCtx, cancel := context.WithCancel(f.as(t, "alice"))
	release := make(chan struct{})
	started := make(chan struct{})
	go f.cache.get(leaderCtx, f.schema, func(context.Context) AnalysisResult {
		close(started)
		<-release
		cancel()
		return AnalysisResult{ErrorCount: 1}
	})
	<-started
	var runs atomic.Int32
	done := make(chan AnalysisResult, 1)
	go func() {
		done <- f.cache.get(f.as(t, "alice"), f.schema, func(context.Context) AnalysisResult {
			runs.Add(1)
			return AnalysisResult{ErrorCount: 3}
		})
	}()
	close(release)
	require.Equal(t, 3, (<-done).ErrorCount)
	require.Equal(t, int32(1), runs.Load())
	require.False(t, f.run(f.as(t, "alice"), t), "the waiter's run is kept")
}

// Every input of the read gate is in the key: changing one, with the rest
// fixed, gives another key.
func TestAnalyzeCache_KeyCoversEveryReadGateInput(t *testing.T) {
	f := newAnalyzeCacheFixture(t)
	day := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	base := func() context.Context { return readtime.With(f.as(t, "alice"), day) }
	baseKey, ok := f.cache.key(base(), f.schema)
	require.True(t, ok)
	other := *f.schema
	for _, tc := range []struct {
		name   string
		ctx    func() context.Context
		schema *Schema
	}{
		{"another user", func() context.Context { return readtime.With(f.as(t, "bob"), day) }, f.schema},
		{"another claim", func() context.Context {
			p := principal.Principal{User: "alice", Tool: principal.ToolDataEntry}.WithEmail("a@example.test")
			return readtime.With(gateCtxFor(principal.With(context.Background(), p), t, f.policy), day)
		}, f.schema},
		{"another world", func() context.Context { return withWorld(base(), worldHandle{name: "draft"}) }, f.schema},
		{"a denied world", func() context.Context { return withWorld(base(), worldHandle{denied: true}) }, f.schema},
		{"another day", func() context.Context { return readtime.With(f.as(t, "alice"), day.AddDate(0, 0, 1)) }, f.schema},
		{"another schema snapshot", base, &other},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, ok := f.cache.key(tc.ctx(), tc.schema)
			require.True(t, ok)
			require.False(t, sameKey(baseKey, k), "the key did not change")
		})
	}
	t.Run("another policy", func(t *testing.T) {
		app := newTestAppV1(t)
		d := mustNewACL(t, &acl.Policy{
			Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"ticket"}}},
			Assignments: map[string]string{"alice": "viewer"},
		}, app.store)
		f.cache.policy = func() acl.ACL { return d }
		k, ok := f.cache.key(readtime.With(gateCtxFor(principalCtx("alice"), t, d), day), f.schema)
		require.True(t, ok)
		require.False(t, sameKey(baseKey, k), "the key did not change")
	})
	t.Run("members and the unmatched flag", func(t *testing.T) {
		alice := principal.Principal{User: "alice", Tool: principal.ToolDataEntry}
		plain := readerKeyOf(alice, nil, false, worldHandle{}, day)
		require.NotEqual(t, plain, readerKeyOf(alice, []string{"editors"}, false, worldHandle{}, day))
		require.NotEqual(t, plain, readerKeyOf(alice, nil, true, worldHandle{}, day))
	})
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
	f.cache.keep(analyzeKey{reader: "oldest"}, AnalysisResult{}, f.clock)
	for i := range analyzeCacheEntries - 1 {
		f.clock = f.clock.Add(time.Millisecond)
		f.cache.keep(analyzeKey{reader: strconv.Itoa(i)}, AnalysisResult{}, f.clock)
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

// sameKey reports whether two cache keys are equal as map keys.
func sameKey(a, b analyzeKey) bool { return a == b }

// A result over analyzeCacheEntryBytes is not kept, so the cache's memory is
// bounded by analyzeCacheEntries times that.
func TestAnalyzeCache_DoesNotKeepAnOversizedResult(t *testing.T) {
	f := newAnalyzeCacheFixture(t)
	ctx := f.as(t, "alice")
	big := AnalysisResult{Sections: []AnalysisSection{{Issues: []AnalysisIssue{
		{Title: strings.Repeat("x", analyzeCacheEntryBytes)},
	}}}}
	runs := 0
	compute := func(context.Context) AnalysisResult { runs++; return big }
	f.cache.get(ctx, f.schema, compute)
	f.cache.get(ctx, f.schema, compute)
	require.Equal(t, 2, runs, "an oversized result is not kept")
}

// An entry is stamped when its run started: a run that takes longer than
// the TTL is not kept as fresh.
func TestAnalyzeCache_EntryIsStampedAtRunStart(t *testing.T) {
	f := newAnalyzeCacheFixture(t)
	ctx := f.as(t, "alice")
	f.cache.get(ctx, f.schema, func(context.Context) AnalysisResult {
		f.clock = f.clock.Add(analyzeCacheTTL)
		f.runs++
		return AnalysisResult{}
	})
	require.True(t, f.run(ctx, t), "a result whose run started a TTL ago is stale")
}
