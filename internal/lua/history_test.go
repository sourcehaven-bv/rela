package lua_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// historyStore is a memstore with a canned version history per face, keyed
// by the entity's state ref (`ID` or `ID@face`).
type historyStore struct {
	store.Store
	versions map[string][]store.VersionSnapshot
}

func (h historyStore) ListVersions(_ context.Context, ref entity.Ref) ([]store.VersionMeta, error) {
	var out []store.VersionMeta
	for _, s := range h.versions[ref.String()] {
		out = append(out, s.VersionMeta)
	}
	return out, nil
}

func (h historyStore) GetVersion(_ context.Context, ref entity.Ref, n int) (*store.VersionSnapshot, error) {
	vs := h.versions[ref.String()]
	if n < 1 || n > len(vs) {
		return nil, store.ErrNotFound
	}
	return &vs[n-1], nil
}

func snapshot(n int, typ string, props map[string]any) store.VersionSnapshot {
	return store.VersionSnapshot{
		VersionMeta: store.VersionMeta{
			Version: n, Op: store.VersionOpUpdate, Type: typ,
			ContentHash: "hash" + strconv.Itoa(n), PrincipalUser: "bob",
			CreatedAt: time.Date(2026, 1, n, 0, 0, 0, 0, time.UTC),
		},
		Content:    "body " + strconv.Itoa(n),
		Properties: props,
	}
}

func otherFace(s store.VersionSnapshot) store.VersionSnapshot {
	s.Face = "draft"
	return s
}

func purged(s store.VersionSnapshot) store.VersionSnapshot {
	s.Op = store.VersionOpPurge
	return s
}

// newHistoryWorld is the ACL fixture over a store with history: P-1 has two
// versions, the hidden SEC-1 one, and TKT-1's lineage holds a version of
// another type, one of another face and a purge row.
func newHistoryWorld(t *testing.T) (lua.WriteDeps, *acl.Declarative) {
	t.Helper()
	st := historyStore{Store: memstore.New(), versions: map[string][]store.VersionSnapshot{
		"P-1": {
			snapshot(1, "person", map[string]any{"name": "Ann", "salary": "90000"}),
			snapshot(2, "person", map[string]any{"name": "Ann B", "salary": "100000"}),
		},
		"SEC-1": {snapshot(1, "secret", map[string]any{"title": "Classified"})},
		"TKT-1": {
			snapshot(1, "ticket", map[string]any{"title": "Visible"}),
			snapshot(2, "secret", map[string]any{"title": "Other lineage"}),
			otherFace(snapshot(3, "ticket", map[string]any{"title": "Other face"})),
			purged(snapshot(4, "ticket", nil)),
		},
	}}
	_, deps, decl := newACLWorldOn(t, st)
	return deps, decl
}

// runAsAliceErr runs src as alice and returns the script error.
func runAsAliceErr(t *testing.T, decl *acl.Declarative, deps lua.WriteDeps, src string) error {
	t.Helper()
	var out strings.Builder
	ctx := acltest.Bind(principal.With(context.Background(), principal.Principal{
		User: "alice", Tool: principal.ToolScheduler,
	}), t, decl)
	rt := lua.NewWriter(deps, &out, lua.WithContext(ctx), lua.WithPrincipal(principal.From(ctx)))
	defer rt.Close()
	return rt.RunString(src)
}

func TestHistory_Timeline(t *testing.T) {
	deps, decl := newHistoryWorld(t)
	out := runAsAlice(t, decl, deps, `
local h = rela.history("P-1")
rela.output("n=" .. #h)
local v = h[2]
rela.output(v.version .. " " .. v.op .. " " .. v.type .. " " .. v.user .. " " .. v.created_at)
rela.output("hash=" .. tostring(v.content_hash))
rela.output("face=[" .. v.face .. "]")
`)
	for _, want := range []string{"n=2", "2 update person bob 2026-01-02T00:00:00Z", "face=[]",
		// The hash covers the unredacted snapshot, so it must not reach a
		// script that cannot see every field.
		"hash=nil",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q lacks %q", out, want)
		}
	}
}

func TestHistory_GetVersionRedacts(t *testing.T) {
	deps, decl := newHistoryWorld(t)
	out := runAsAlice(t, decl, deps, `
local e = rela.get_version("P-1", 1)
rela.output("v=" .. e.version .. " id=" .. e.id .. " type=" .. e.type)
rela.output("name=" .. tostring(e.properties.name))
rela.output("salary=" .. tostring(e.properties.salary))
rela.output("content=" .. e.content)
rela.output("mod=" .. e.mod_time)
`)
	for _, want := range []string{
		"v=1 id=P-1 type=person", "name=Ann", "salary=nil", "content=body 1", "mod=2026-01-01T00:00:00Z",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q lacks %q", out, want)
		}
	}
}

// TestHistory_MissesAnswerNil covers every case that must look like a
// missing entity: a hidden one, an absent one and an absent version. A
// version that exists but cannot be served raises version_unreadable: one of
// another declared type or face than the live row, and a purge row. A
// version number past the int32 range raises.
func TestHistory_MissesAnswerNil(t *testing.T) {
	deps, decl := newHistoryWorld(t)
	out := runAsAlice(t, decl, deps, `
rela.output("hidden_history=" .. tostring(rela.history("SEC-1")))
rela.output("hidden_version=" .. tostring(rela.get_version("SEC-1", 1)))
rela.output("absent_history=" .. tostring(rela.history("NOPE-1")))
rela.output("absent_version=" .. tostring(rela.get_version("NOPE-1", 1)))
rela.output("no_such_version=" .. tostring(rela.get_version("P-1", 99)))
local function unreadable(n)
  local ok, err = pcall(rela.get_version, "TKT-1", n)
  return tostring(not ok and string.find(err, "rela.get_version: version_unreadable:", 1, true) ~= nil)
end
rela.output("other_type=" .. unreadable(2))
rela.output("other_face=" .. unreadable(3))
rela.output("purged=" .. unreadable(4))
rela.output("too_large=" .. tostring(pcall(rela.get_version, "TKT-1", 2^40)))
rela.output("own_type=" .. rela.get_version("TKT-1", 1).properties.title)
`)
	for _, want := range []string{
		"hidden_history=nil", "hidden_version=nil", "absent_history=nil", "absent_version=nil",
		"no_such_version=nil", "other_type=true", "other_face=true", "purged=true", "too_large=false",
		"own_type=Visible",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q lacks %q", out, want)
		}
	}
}

func TestHistory_BadVersionRaises(t *testing.T) {
	deps, decl := newHistoryWorld(t)
	for _, n := range []string{"0", "-1", "1.5"} {
		err := runAsAliceErr(t, decl, deps, `rela.get_version("P-1", `+n+`)`)
		if err == nil || !strings.Contains(err.Error(), "version must be a positive integer") {
			t.Errorf("version %s: err = %v", n, err)
		}
	}
}

// TestHistory_UnsupportedRaises: a store without history raises for an
// existing and a missing id alike, never answering an empty timeline.
func TestHistory_UnsupportedRaises(t *testing.T) {
	_, deps, decl := newACLWorld(t)
	for _, src := range []string{
		`rela.history("TKT-1")`, `rela.history("NOPE-1")`,
		`rela.get_version("TKT-1", 1)`, `rela.get_version("NOPE-1", 1)`,
	} {
		err := runAsAliceErr(t, decl, deps, src)
		if err == nil || !strings.Contains(err.Error(), store.ErrHistoryUnsupported.Error()) {
			t.Errorf("%s: err = %v", src, err)
		}
	}
}

// TestHistory_ReaderWithoutHistoryRaises: a VisibleReader that does not
// serve history raises like a backend without it.
func TestHistory_ReaderWithoutHistoryRaises(t *testing.T) {
	_, deps, decl := newACLWorld(t)
	deps.VisibleReader = readerOnly{deps.VisibleReader}
	err := runAsAliceErr(t, decl, deps, `rela.history("TKT-1")`)
	if err == nil || !strings.Contains(err.Error(), store.ErrHistoryUnsupported.Error()) {
		t.Errorf("err = %v", err)
	}
}

// readerOnly hides every method but the EntityReader ones.
type readerOnly struct{ lua.EntityReader }

// TestHistory_UnrestrictedReaderDoesNotRedact: the ungated reader the CLI
// uses serves the whole snapshot.
func TestHistory_UnrestrictedReaderDoesNotRedact(t *testing.T) {
	deps, decl := newHistoryWorld(t)
	st := historyStore{Store: memstore.New(), versions: map[string][]store.VersionSnapshot{
		"P-1": {snapshot(1, "person", map[string]any{"name": "Ann", "salary": "90000"})},
	}}
	if err := st.CreateEntity(context.Background(), &entity.Entity{ID: "P-1", Type: "person"}); err != nil {
		t.Fatal(err)
	}
	deps.VisibleReader = visibility.Unrestricted(st).WithWorld(visibility.WorldOf(store.TrivialScope())).WithHistory(st, nil, nil)
	out := runAsAlice(t, decl, deps, `rela.output("salary=" .. tostring(rela.get_version("P-1", 1).properties.salary))`)
	if !strings.Contains(out, "salary=90000") {
		t.Errorf("output %q", out)
	}
}

// renamedTypeStore is a history in which person P-1 was first written as
// the type "staff", which a data migration then renamed to "person", and
// ticket TKT-1 reuses the id of a deleted entity of the removed type "gone".
func renamedTypeStore(currentHash string) historyStore {
	staff := snapshot(1, "staff", map[string]any{"name": "Ann", "salary": "90000", "badge": "7"})
	staff.Op = store.VersionOpCreate
	staff.SchemaHash = "old-schema"
	person := snapshot(2, "person", map[string]any{"name": "Ann", "salary": "90000"})
	person.SchemaHash = currentHash
	gone := snapshot(1, "gone", map[string]any{"title": "Earlier entity"})
	gone.Op = store.VersionOpCreate
	goneDeleted := snapshot(2, "gone", map[string]any{"title": "Earlier entity"})
	goneDeleted.Op = store.VersionOpDelete
	ticket := snapshot(3, "ticket", map[string]any{"title": "Visible"})
	ticket.Op = store.VersionOpCreate
	return historyStore{Store: memstore.New(), versions: map[string][]store.VersionSnapshot{
		"P-1":   {staff, person},
		"TKT-1": {gone, goneDeleted, ticket},
	}}
}

// TestHistory_GetVersionAfterTypeRename reads the full history of an entity
// whose type a data migration renamed. The version written under the old
// name is served as written, redacted as the live type, without the
// properties the live type does not declare, and marked as written under
// another schema.
func TestHistory_GetVersionAfterTypeRename(t *testing.T) {
	current := metamodel.NewRenderProjection(aclWorldMeta()).Hash()
	_, deps, decl := newACLWorldOn(t, renamedTypeStore(current))
	out := runAsAlice(t, decl, deps, `
for _, row in ipairs(rela.history("P-1")) do
  local v = rela.get_version("P-1", row.version)
  rela.output(v.version .. " type=" .. v.type .. " name=" .. tostring(v.properties.name) ..
    " salary=" .. tostring(v.properties.salary) .. " badge=" .. tostring(v.properties.badge) ..
    " schema=" .. v.schema .. " current=" .. tostring(v.current_schema) ..
    " badge_redacted=" .. tostring(v:is_redacted("badge")))
end
`)
	for _, want := range []string{
		"1 type=staff name=Ann salary=nil badge=nil schema=old-schema current=false badge_redacted=true",
		"2 type=person name=Ann salary=nil badge=nil schema=" + current + " current=true badge_redacted=false",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q lacks %q", out, want)
		}
	}
}

// TestHistory_FormerTypeNeedsSchemaAndLifecycle: a version of a type the
// schema no longer declares is refused when the reader has no schema, and
// when a delete lies between it and the live row, because the store's
// lineage does not stop at a delete and an earlier entity may have had the
// id.
func TestHistory_FormerTypeNeedsSchemaAndLifecycle(t *testing.T) {
	current := metamodel.NewRenderProjection(aclWorldMeta()).Hash()

	_, deps, decl := newACLWorldOn(t, renamedTypeStore(current))
	err := runAsAliceErr(t, decl, deps, `rela.get_version("TKT-1", 1)`)
	if err == nil || !strings.Contains(err.Error(), "version_unreadable") || !strings.Contains(err.Error(), "delete") {
		t.Errorf("earlier lifecycle: err = %v, want version_unreadable after a delete", err)
	}

	st := renamedTypeStore(current)
	_, deps, decl = newACLWorldOn(t, st)
	sr, ok := deps.VisibleReader.(*visibility.ScriptReader)
	if !ok {
		t.Fatalf("VisibleReader is %T", deps.VisibleReader)
	}
	deps.VisibleReader = sr.WithHistory(st, nil, nil)
	err = runAsAliceErr(t, decl, deps, `rela.get_version("P-1", 1)`)
	if err == nil || !strings.Contains(err.Error(), "version_unreadable") {
		t.Errorf("no schema: err = %v, want version_unreadable", err)
	}
}

// TestHistory_ProposedBy: a version of an accepted proposal names the
// proposer, and a direct write has no such field.
func TestHistory_ProposedBy(t *testing.T) {
	proposed := snapshot(2, "person", map[string]any{"name": "Ann"})
	proposed.Proposal = store.Proposal{Changeset: "CS-1", User: "bot", Tool: "mcp"}
	st := historyStore{Store: memstore.New(), versions: map[string][]store.VersionSnapshot{
		"P-1": {snapshot(1, "person", map[string]any{"name": "Ann"}), proposed},
	}}
	_, deps, decl := newACLWorldOn(t, st)
	out := runAsAlice(t, decl, deps, `
local h = rela.history("P-1")
rela.output("direct=" .. tostring(h[1].proposed_by))
local by = h[2].proposed_by
rela.output(by.changeset .. " " .. by.user .. " " .. by.tool)
`)
	for _, want := range []string{"direct=nil", "CS-1 bot mcp"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestHistory_GetVersionRefRedacts(t *testing.T) {
	deps, decl := newHistoryWorld(t)
	out := runAsAlice(t, decl, deps, `local e=rela.get_version("P-1#1")
rela.output(e.properties.name..":"..tostring(e.properties.salary))`)
	if !strings.Contains(out, "Ann:nil") {
		t.Fatal(out)
	}
}
