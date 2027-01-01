// Lua bindings for entity version history (TKT-EC7F65).
//
//	rela.history(addr)        -> table of version rows, oldest first | nil
//	rela.get_version(addr, n) -> entity table as of version n | nil
//
// Each rela.history row carries `tags`, the names of the version tags that
// point at it (TKT-VO6VG9; see versiontags.go).
//
// The table rela.get_version and rela.version_by_tag return is the version
// as written: `type` and the properties are those it had then, also when a
// data migration has since renamed its type. A property the current type no
// longer declares is left out and listed as redacted. The table carries
// `version`, `schema` (the hash of the schema it was written under) and
// `current_schema` (true when that is the schema in force now).
//
// Both read through the runtime's VisibleReader, so an entity the script may
// not read answers nil, exactly as rela.get_entity does, and a snapshot is
// redacted for the caller. nil therefore means: no such entity, an entity
// the caller may not read, or no such version number. A version that exists
// but cannot be served (a purged version, or one the gate on the live row
// does not cover) raises an error that starts with
// "<binding>: version_unreadable:", so a script can stay strict about it.
//
// History exists on the database backends only. On any other backend both
// RAISE, for a missing id too: an empty answer there would read as "never
// changed", and a sync script comparing against a base version would then
// see every field as changed on both sides.
//
// Methods of historyBindings rather than of Runtime: Runtime is at its
// plimsoll method cap.
package lua

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"time"

	lua "github.com/yuin/gopher-lua"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// EntityVersionReader is the part of a script read surface that serves version
// history. visibility.ScriptReader and visibility.UnrestrictedReader satisfy
// it. Optional: a VisibleReader without it serves no history, and the
// bindings raise as for a backend that keeps none.
type EntityVersionReader interface {
	EntityVersions(ctx context.Context, addr string) ([]store.VersionMeta, error)
	EntityVersion(ctx context.Context, addr string, n int) (*entity.Entity, store.VersionMeta, error)
}

// historyBindings holds the runtime the history bindings read through.
type historyBindings struct {
	r      *Runtime
	schema *currentSchema
}

// currentSchema is the hash of the runtime's render schema, computed on first
// use. Shared by the bindings that serve a version. A nil meta has no hash.
type currentSchema struct {
	meta *metamodel.Metamodel
	hash string
	done bool
}

// Hash returns the current render-schema hash, or "" without a metamodel.
func (c *currentSchema) Hash() string {
	if !c.done {
		c.done = true
		if c.meta != nil {
			c.hash = metamodel.NewRenderProjection(c.meta).Hash()
		}
	}
	return c.hash
}

// versionEntityTable is the Lua table of a served version: the entity as
// written plus `version` and, when the version records its schema, `schema`
// and (when the runtime knows the current one) `current_schema`.
func versionEntityTable(
	ls *lua.LState, e *entity.Entity, meta store.VersionMeta, schema *currentSchema,
) *lua.LTable {
	t := EntityToTable(ls, e)
	t.RawSetString("version", lua.LNumber(meta.Version))
	if meta.SchemaHash == "" {
		return t
	}
	t.RawSetString("schema", lua.LString(meta.SchemaHash))
	if cur := schema.Hash(); cur != "" {
		t.RawSetString("current_schema", lua.LBool(meta.SchemaHash == cur))
	}
	return t
}

// registerHistoryBindings installs rela.history and rela.get_version.
func registerHistoryBindings(r *Runtime, rela *lua.LTable, schema *currentSchema) {
	hb := historyBindings{r: r, schema: schema}
	r.L.SetField(rela, "history", r.L.NewFunction(hb.luaHistory))
	r.L.SetField(rela, "get_version", r.L.NewFunction(hb.luaGetVersion))
}

// historyReader returns the runtime's history surface, raising when there is
// none.
func (hb historyBindings) historyReader(ls *lua.LState, binding string) (EntityVersionReader, bool) {
	rd, ok := hb.r.reader(ls, binding)
	if !ok {
		return nil, false
	}
	hr, ok := rd.(EntityVersionReader)
	if !ok {
		ls.RaiseError("%s: %s", binding, store.ErrHistoryUnsupported)
		return nil, false
	}
	return hr, true
}

// historyAnswer pushes nil for a miss and raises for every other error. A
// miss covers a hidden entity too, which must not be told apart from a
// missing one. An unreadable version raises with its reason: version
// numbers, ops and type names that rela.history lists too, never a store
// error.
//
// A store error is logged, not passed on: its text can name tables and
// columns, and an action script's error can reach an HTTP client.
func historyAnswer(ls *lua.LState, binding string, err error) {
	switch {
	case errors.Is(err, visibility.ErrVersionUnreadable):
		ls.RaiseError("%s: %s", binding, err)
	case errors.Is(err, store.ErrNotFound):
		ls.Push(lua.LNil)
	case errors.Is(err, store.ErrHistoryUnsupported):
		ls.RaiseError("%s: %s", binding, store.ErrHistoryUnsupported)
	default:
		slog.Warn("lua: history read failed", "binding", binding, "err", err)
		ls.RaiseError("%s: the version history could not be read", binding)
	}
}

func (hb historyBindings) luaHistory(ls *lua.LState) int {
	const binding = "rela.history"
	addr := ls.CheckString(1)
	hr, ok := hb.historyReader(ls, binding)
	if !ok {
		return 0
	}
	metas, err := hr.EntityVersions(hb.r.callerCtx(), addr)
	if err != nil {
		historyAnswer(ls, binding, err)
		return 1
	}
	t := ls.CreateTable(len(metas), 0)
	for _, m := range metas {
		t.Append(versionToTable(ls, m))
	}
	ls.Push(t)
	return 1
}

func (hb historyBindings) luaGetVersion(ls *lua.LState) int {
	const binding = "rela.get_version"
	addr := ls.CheckString(1)
	var num lua.LNumber
	if ls.GetTop() == 1 {
		v, err := entity.ParseVersionRef(addr)
		if err != nil {
			ls.RaiseError("%s: expected a version reference", binding)
			return 0
		}
		addr = v.Ref.String()
		num = lua.LNumber(v.Version)
	} else {
		num = ls.CheckNumber(2)
	}
	// Capped at the int32 maximum, the range a version column holds, so a
	// huge number is refused here rather than by the database.
	n := int(num)
	if lua.LNumber(n) != num || n < 1 || n > math.MaxInt32 {
		ls.RaiseError("%s: version must be a positive integer", binding)
		return 0
	}
	hr, ok := hb.historyReader(ls, binding)
	if !ok {
		return 0
	}
	e, meta, err := hr.EntityVersion(hb.r.callerCtx(), addr, n)
	if err != nil {
		historyAnswer(ls, binding, err)
		return 1
	}
	ls.Push(versionEntityTable(ls, e, meta, hb.schema))
	return 1
}

// versionToTable is one timeline row. Copy origins are left out: the HTTP
// API gates the source entity each one names, and no script needs them yet.
//
// The content hash is left out on purpose. It is a hash of the UNREDACTED
// snapshot, so a script that knows the visible fields could try the few
// values a hidden field can take and find the one that matches. The HTTP
// timeline does not serve it either.
func versionToTable(ls *lua.LState, m store.VersionMeta) *lua.LTable {
	t := ls.NewTable()
	t.RawSetString("version", lua.LNumber(m.Version))
	t.RawSetString("op", lua.LString(string(m.Op)))
	t.RawSetString("type", lua.LString(m.Type))
	t.RawSetString("face", lua.LString(m.Face.String()))
	t.RawSetString("created_at", lua.LString(m.CreatedAt.UTC().Format(time.RFC3339)))
	t.RawSetString("user", lua.LString(m.PrincipalUser))
	t.RawSetString("tool", lua.LString(m.PrincipalTool))
	t.RawSetString("triggered_by", lua.LString(m.TriggeredBy))
	t.RawSetString("prev_id", lua.LString(m.PrevID))
	tags := ls.CreateTable(len(m.Tags), 0)
	for _, name := range m.Tags {
		tags.Append(lua.LString(name))
	}
	t.RawSetString("tags", tags)
	if p := m.Proposal; !p.IsZero() {
		by := ls.NewTable()
		by.RawSetString("changeset", lua.LString(p.Changeset))
		by.RawSetString("user", lua.LString(p.User))
		by.RawSetString("tool", lua.LString(p.Tool))
		t.RawSetString("proposed_by", by)
	}
	return t
}
