package lua

import (
	"bytes"
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	lua "github.com/yuin/gopher-lua"

	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// The unwired doubles satisfy their interfaces and panic when called, so a
// binding that gets past the guard fails its test.
type (
	unwiredTags     struct{ VersionTagWriter }
	unwiredOAuth    struct{ OAuthTokens }
	unwiredRender   struct{ AttachRenderer }
	unwiredAttach   struct{ AttachFiler }
	unwiredDetach   struct{ FileDetacher }
	unwiredRecords  struct{ RecordAppender }
	unwiredReads    struct{ RecordReader }
	unwiredPiles    struct{ PileReader }
	unwiredPilePush struct{ PileWriter }
	unwiredUpdater  struct{ ElevatedUpdater }
)

type refusals []string

func (r *refusals) RecordRefusedWrite(_ context.Context, binding string) { *r = append(*r, binding) }

// fullWriter returns a writer runtime with every dependency and capability
// wired, so that every binding is registered.
func fullWriter(ctx context.Context, t *testing.T, rec RefusalRecorder) *Runtime {
	t.Helper()
	ws := newMockWorkspace(t) //nolint:contextcheck // the fixture seeds a memory store
	deps := ws.services(t.TempDir())
	deps.Piles, deps.PileWriter = unwiredPiles{}, unwiredPilePush{}
	deps.VersionTags, deps.OAuth, deps.Records = unwiredTags{}, unwiredOAuth{}, unwiredRecords{}
	deps.AttachRender, deps.AttachFile, deps.DetachFile = unwiredRender{}, unwiredAttach{}, unwiredDetach{}
	deps.ElevatedManager, deps.ElevatedUpdater = deps.EntityManager, unwiredUpdater{}
	deps.RecordReads = unwiredReads{}
	deps.RefusalRecorder = rec
	r := NewWriter(deps, &bytes.Buffer{}, WithContext(ctx), WithCache(NewCache()), WithCapabilities(Capabilities{
		HTTP: true, AI: true, Mail: true, WriteFile: true, Tokens: []string{"t"},
	}))
	t.Cleanup(r.Close)
	return r
}

func collectFunctions(prefix string, tbl *lua.LTable, out map[string]bool) {
	tbl.ForEach(func(k, v lua.LValue) {
		switch v := v.(type) {
		case *lua.LFunction:
			out[prefix+k.String()] = true
		case *lua.LTable:
			collectFunctions(prefix+k.String()+".", v, out)
		}
	})
}

// proposingBindings are the graph writes. In proposal mode the writer behind
// them proposes, or refuses where nothing can be proposed, so the runtime does
// not wrap them.
var proposingBindings = []string{
	"rela.create_entity", "rela.update_entity", "rela.delete_entity",
	"rela.create_relation", "rela.delete_relation",
}

// allowedBindings change no entity, relation or side store. The second group
// acts outside the graph with a capability the operator granted, which
// proposal mode does not take away; rela.oauth also refreshes or clears the
// token rela holds, which a script that uses http needs. The cache of a
// proposing script is its own.
var allowedBindings = []string{
	"crypto.base64_decode", "crypto.base64_encode", "crypto.hmac_sha256_base64", "crypto.sha256_hex",
	"http.encode_query", "mail.render",
	"rela.aggregate_records", "rela.bypass_acl", "rela.cache.get", "rela.cache.memoize", "rela.cache.set",
	"rela.list_records",
	"rela.date_add", "rela.date_next_weekday", "rela.date_weekday", "rela.days_since",
	"rela.feed.parse", "rela.find_by_external_ref", "rela.find_path", "rela.get_entity",
	"rela.get_entity_types", "rela.get_mentioned_by", "rela.get_relation_types", "rela.get_relations",
	"rela.get_version", "rela.history", "rela.json.decode", "rela.json.encode", "rela.list_entities",
	"rela.output", "rela.piles.items", "rela.piles.list", "rela.principals_with_role", "rela.rrule_next",
	"rela.search", "rela.sort_entities", "rela.sync.merge", "rela.tagged_entities", "rela.trace_from",
	"rela.trace_to", "rela.version_by_tag", "rela.version_token",
	"rela.xml.decode", "rela.xml.find", "rela.xml.find_all", "rela.xml.text",

	"ai.chat", "ai.complete", "ai.embed", "mail.send",
	"http.delete", "http.get", "http.patch", "http.post", "http.put", "http.request",
	"rela.oauth.access_token", "rela.oauth.invalidate",
}

// pureModules only compute: every function under them is allowed.
var pureModules = []string{"rela.md.", "rela.url."}

// registeredBindings returns the name of every function the runtime adds to
// plain Lua, nested tables included.
func registeredBindings(r *Runtime) []string {
	base := lua.NewState()
	defer base.Close()
	found := map[string]bool{}
	r.L.G.Global.ForEach(func(k, v lua.LValue) {
		if base.GetGlobal(k.String()) != lua.LNil {
			return
		}
		switch v := v.(type) {
		case *lua.LFunction:
			found[k.String()] = true
		case *lua.LTable:
			collectFunctions(k.String()+".", v, found)
		}
	})
	return slices.Sorted(maps.Keys(found))
}

// elevatedWrites are the functions of the bypass_acl handle that write. All
// of them go through the entity manager, which refuses.
var elevatedWrites = []string{
	"create_relation", "delete_entity", "delete_relation", "update_entity",
}

// elevatedReads are the functions of the bypass_acl handle that only read.
var elevatedReads = []string{"get_entity", "get_relations", "list_entities"}

// TestEveryElevatedBindingIsClassified is [TestEveryBindingIsClassified] for
// the handle that exists only inside a bypass_acl call.
func TestEveryElevatedBindingIsClassified(t *testing.T) {
	r := fullWriter(context.Background(), t, nil)
	var handle []string
	r.L.SetGlobal("collect", r.L.NewFunction(func(ls *lua.LState) int {
		found := map[string]bool{}
		collectFunctions("", ls.CheckTable(1), found)
		handle = slices.Sorted(maps.Keys(found))
		return 0
	}))
	require.NoError(t, r.RunString(`rela.bypass_acl(function(admin) collect(admin) end)`))
	assert.ElementsMatch(t, slices.Concat(elevatedWrites, elevatedReads), handle)
}

// TestWriteMode_CacheIsSeparate pins that a proposing run cannot place a value
// that a live run of the same script reads.
func TestWriteMode_CacheIsSeparate(t *testing.T) {
	shared := NewCache()
	run := func(ctx context.Context, src string) {
		ws := newMockWorkspace(t) //nolint:contextcheck // the fixture seeds a memory store
		r := NewWriter(ws.services(t.TempDir()), &bytes.Buffer{}, WithContext(ctx), WithCache(shared))
		defer r.Close()
		r.SetScriptPath("same.lua")
		require.NoError(t, r.RunString(src)) //nolint:contextcheck // the runtime got ctx through WithContext
	}
	propose := writemode.With(context.Background(), writemode.Propose)
	run(propose, `rela.cache.set("k", "planted")`)
	run(context.Background(), `assert(rela.cache.get("k") == nil, "a live run read a proposing run's value")`)
	run(propose, `assert(rela.cache.get("k") == "planted")`)
}

func refusedByGuard() []string {
	var names []string
	for _, n := range modeGuarded {
		names = append(names, "rela."+n)
	}
	for _, n := range modeGuardedPiles {
		names = append(names, "rela.piles."+n)
	}
	return names
}

// TestEveryBindingIsClassified fails on a new binding until someone decides
// what it does in proposal mode: refuse it in modeGuarded, or list it here.
func TestEveryBindingIsClassified(t *testing.T) {
	registered := registeredBindings(fullWriter(context.Background(), t, nil))
	known := slices.Concat(refusedByGuard(), proposingBindings, allowedBindings)
	for _, name := range registered {
		if slices.ContainsFunc(pureModules, func(m string) bool { return strings.HasPrefix(name, m) }) {
			continue
		}
		assert.Contains(t, known, name, "classify this binding for proposal mode")
	}
	for _, name := range known {
		assert.Contains(t, registered, name, "listed but not registered")
	}
}

// runProposing runs src in proposal mode.
func runProposing(t *testing.T, rec RefusalRecorder, src string) error {
	t.Helper()
	ctx := writemode.With(context.Background(), writemode.Propose)
	return fullWriter(ctx, t, rec).RunString(src)
}

func TestWriteMode_GuardedBindingsRefuse(t *testing.T) {
	for _, name := range refusedByGuard() {
		t.Run(name, func(t *testing.T) {
			var rec refusals
			err := runProposing(t, &rec, name+`("a", "b")`)
			require.ErrorContains(t, err, name+": "+writemode.Reason)
			assert.Equal(t, refusals{strings.TrimPrefix(name, "rela.")}, rec)
		})
	}
	t.Run("no recorder", func(t *testing.T) {
		require.ErrorContains(t, runProposing(t, nil, `rela.write_file("a", "b")`), writemode.Reason)
	})
	t.Run("live writes", func(t *testing.T) {
		var rec refusals
		r := fullWriter(context.Background(), t, &rec)
		require.NoError(t, r.RunString(`rela.write_file("a.txt", "b")`))
		assert.Empty(t, rec)
	})
}

// TestWriteMode_HTTPRefusesLocalAddresses pins that a proposing script cannot
// reach a local server, such as rela's own webhook endpoint.
func TestWriteMode_HTTPRefusesLocalAddresses(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer srv.Close()
	src := `local r, err = http.post("` + srv.URL + `/hooks/x", "{}")
if err then rela.output(err.kind or tostring(err)) end`

	require.NoError(t, fullWriter(context.Background(), t, nil).RunString(src))
	require.Equal(t, 1, calls, "precondition: a live script reaches it")

	require.NoError(t, runProposing(t, nil, src))
	assert.Equal(t, 1, calls)
}
