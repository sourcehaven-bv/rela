package lua

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	lua "github.com/yuin/gopher-lua"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// writeOpts is the parsed trailing options table shared by the create
// bindings. Zero value means "no options supplied", which is exactly the
// behavior every pre-existing call site had.
type writeOpts struct {
	// Face is the content state to write, already through the codec.
	Face entity.Face
	// Content is the relation body. A pointer so "absent" and "set to the
	// empty string" stay distinguishable, matching entity.RelationOptions.
	Content *string
	// Expect is the caller's token the target must still have
	// (rela.update_entity only).
	Expect store.EntityVersion
	// Token asks the write to return the caller's token of the row as
	// written. Expect implies it. Without either the write takes no token
	// and pays for no read-back.
	Token bool
	// Rows holds row ops for rows properties (rela.update_entity only).
	Rows map[string][]entity.RowOp
}

// Known keys per binding. Package-level so the unknown-key rejection and its
// test read the SAME set — an allowlist the test restates by hand drifts from
// the parser it is meant to pin.
var (
	createEntityOptKeys   = []string{"face", "token"}
	createRelationOptKeys = []string{"face", "content"}
	deleteRelationOptKeys = []string{"face"}
	updateEntityOptKeys   = []string{"expect", "token", "rows"}

	// Prebuilt lookup sets, so the rejection path does not rebuild a map per
	// write — these bindings run inside script loops.
	createEntityOptSet   = optKeySet(createEntityOptKeys)
	createRelationOptSet = optKeySet(createRelationOptKeys)
	deleteRelationOptSet = optKeySet(deleteRelationOptKeys)
	updateEntityOptSet   = optKeySet(updateEntityOptKeys)
)

// optKeySet indexes an allowlist for membership testing.
func optKeySet(keys []string) map[string]struct{} {
	set := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		set[k] = struct{}{}
	}
	return set
}

// parseWriteOpts reads an optional trailing options table at argument
// position pos, accepting only the keys in allowed.
//
// The argument may be absent, nil, or a table; **anything else raises**.
// That last rule is the load-bearing one. gopher-lua's GetTop() counts
// explicit trailing nils, so a present-but-wrong-typed argument is
// distinguishable from an omitted one, and the obvious "ignore it unless it
// is a table" shortcut would silently swallow
// `create_entity(t, props, body, nil, "draft")` — a caller passing the face
// as a bare string, which is the mistake a script author actually makes. A
// dropped face is BUG-HC6I2T's exact shape: the write lands on a row the
// caller did not name, and on a faced type the resulting `face_required`
// names an argument the caller believes they supplied.
//
// Unknown keys are rejected for the same reason `DisallowUnknownFields`
// guards the HTTP create body: `{fce = "draft"}` must not read as "no face".
//
// Nil: returns the zero writeOpts and a nil error when the argument is
// absent or nil.
func parseWriteOpts(
	s *lua.LState, pos int, allowed []string, allowedSet map[string]struct{},
) (writeOpts, error) {
	var o writeOpts
	if s.GetTop() < pos {
		return o, nil
	}
	switch arg := s.Get(pos).(type) {
	case *lua.LNilType:
		return o, nil
	case *lua.LTable:
		if err := readWriteOptKeys(arg, allowed, allowedSet, &o); err != nil {
			return writeOpts{}, err
		}
		return o, nil
	default:
		return writeOpts{}, fmt.Errorf("options must be a table, got %s", arg.Type())
	}
}

// readWriteOptKeys fills o from tbl, rejecting unknown keys and wrong-typed
// values rather than skipping either.
func readWriteOptKeys(
	tbl *lua.LTable, allowed []string, allowedSet map[string]struct{}, o *writeOpts,
) error {
	if err := rejectUnknownOptKeys(tbl, allowed, allowedSet); err != nil {
		return err
	}
	for _, key := range allowed {
		raw := tbl.RawGetString(key)
		if _, absent := raw.(*lua.LNilType); absent {
			continue
		}
		// Type-assert per key rather than once up front: both keys are
		// strings today, but hoisting the check would force the next
		// non-string option (a bool, a nested table) to either loosen it for
		// everyone or restructure this loop.
		switch key {
		case "face":
			str, ok := raw.(lua.LString)
			if !ok {
				return fmt.Errorf("option %q must be a string, got %s", key, raw.Type())
			}
			// Branch on key PRESENCE, never on emptiness: `{face = ""}` is a
			// caller naming a face that is not a valid one, and ParseFace
			// says so. Treating "" as absent (which the HTTP path does, for
			// its own reasons) would turn that into a silent default-face
			// write. ParseFace is also the only sanctioned constructor from
			// external input, and a script IS external input.
			face, err := entity.ParseFace(string(str))
			if err != nil {
				return fmt.Errorf("option %q: %w", key, err)
			}
			o.Face = face
		case "content":
			str, ok := raw.(lua.LString)
			if !ok {
				return fmt.Errorf("option %q must be a string, got %s", key, raw.Type())
			}
			body := string(str)
			o.Content = &body
		case "expect":
			str, ok := raw.(lua.LString)
			if !ok || str == "" {
				return fmt.Errorf("option %q must be a non-empty token string", key)
			}
			o.Expect = store.EntityVersion(str)
		case "token":
			b, ok := raw.(lua.LBool)
			if !ok {
				return fmt.Errorf("option %q must be a boolean, got %s", key, raw.Type())
			}
			o.Token = bool(b)
		case "rows":
			tbl, ok := raw.(*lua.LTable)
			if !ok {
				return fmt.Errorf("option %q must be a table, got %s", key, raw.Type())
			}
			rows, err := luaRowOps(tbl)
			if err != nil {
				return fmt.Errorf("option %q: %w", key, err)
			}
			o.Rows = rows
		}
	}
	return nil
}

// rejectUnknownOptKeys fails on any key the binding does not accept.
func rejectUnknownOptKeys(
	tbl *lua.LTable, allowed []string, known map[string]struct{},
) error {
	var unknown error
	tbl.ForEach(func(k, _ lua.LValue) {
		if unknown != nil {
			return
		}
		name, ok := k.(lua.LString)
		if !ok {
			unknown = fmt.Errorf("option keys must be strings, got %s", k.Type())
			return
		}
		if _, allowedKey := known[string(name)]; !allowedKey {
			unknown = fmt.Errorf("unknown option %q; accepted: %s",
				string(name), strings.Join(allowed, ", "))
		}
	})
	return unknown
}

// luaRowOps converts the `rows` option to row ops through the same strict
// decoder as the MCP and CLI surfaces. Property names are read in sorted
// order so the first error is stable.
func luaRowOps(tbl *lua.LTable) (map[string][]entity.RowOp, error) {
	tables := map[string]*lua.LTable{}
	var bad error
	tbl.ForEach(func(k, v lua.LValue) {
		name, ok := k.(lua.LString)
		ops, isTbl := v.(*lua.LTable)
		if bad == nil && (!ok || !isTbl) {
			bad = fmt.Errorf("%w: want a table of property names to op lists", entity.ErrRowOpsShape)
		}
		if ok && isTbl {
			tables[string(name)] = ops
		}
	})
	if bad != nil {
		return nil, bad
	}
	byProp := make(map[string]any, len(tables))
	for _, name := range slices.Sorted(maps.Keys(tables)) {
		list, err := luaOpList(name, tables[name])
		if err != nil {
			return nil, err
		}
		byProp[name] = list
	}
	data, err := json.Marshal(byProp)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", entity.ErrRowOpsShape, err)
	}
	return entity.DecodeRowOpsJSON(data)
}

// luaOpList converts one property's op list, which must be a sequence.
func luaOpList(name string, ops *lua.LTable) ([]any, error) {
	n, size := ops.Len(), 0
	ops.ForEach(func(_, _ lua.LValue) { size++ })
	if size != n {
		return nil, fmt.Errorf("%w: %q: want a list of ops", entity.ErrRowOpsShape, name)
	}
	list := make([]any, n)
	for i := range n {
		op, err := luaRowOp(ops.RawGetInt(i + 1))
		if err != nil {
			return nil, fmt.Errorf("%w: %q op %d: %w", entity.ErrRowOpsShape, name, i+1, err)
		}
		list[i] = op
	}
	return list, nil
}

// luaRowOp converts one op table. A value that is not a table passes
// through for the decoder to refuse. `values` always becomes an object, and
// [rela.sync.EMPTY] is allowed only as a cell there, where it clears the
// cell, since a Lua table cannot hold nil.
func luaRowOp(v lua.LValue) (any, error) {
	op, ok := v.(*lua.LTable)
	if !ok {
		return luaValueToGo(v), nil
	}
	var bad error
	op.ForEach(func(k, field lua.LValue) {
		if bad == nil && isSyncEmpty(field) {
			bad = fmt.Errorf("rela.sync.EMPTY is only allowed as a cell in values, not as %q", k.String())
		}
	})
	if bad != nil {
		return nil, bad
	}
	out, _ := luaValueToGo(op).(map[string]any)
	vals, isTbl := op.RawGetString("values").(*lua.LTable)
	if out == nil || !isTbl {
		return luaValueToGo(op), nil
	}
	m := map[string]any{}
	vals.ForEach(func(k, cell lua.LValue) {
		if isSyncEmpty(cell) {
			m[k.String()] = nil
			return
		}
		m[k.String()] = luaValueToGo(cell)
	})
	out["values"] = m
	return out, nil
}
