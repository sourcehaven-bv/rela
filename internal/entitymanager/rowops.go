package entitymanager

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// ErrRowOp reports a row operation that cannot apply: a property that is not
// of type rows, an unknown op, a key no row has, or a key already in use. A
// missing key may mean another writer removed the row; re-read and retry.
var ErrRowOp = errors.New("row operation cannot apply")

// maxRowOps caps the ops in one patch. The result is still bounded by the
// property's `max`; this bounds the work spent before validation sees it.
const maxRowOps = 2 * metamodel.RowsMaxLimit

// resolveRowOps returns p with each Rows entry turned into a Properties
// upsert of the whole new value, computed from the stored value. Every gate
// after it then sees an ordinary property write.
func resolveRowOps(meta *metamodel.Metamodel, stored *entity.Entity, p entity.Patch) (entity.Patch, error) {
	if len(p.Rows) == 0 {
		return p, nil
	}
	def, ok := meta.GetEntityDef(stored.Type)
	if !ok {
		return p, fmt.Errorf("%w: unknown entity type %q", ErrRowOp, stored.Type)
	}
	props := make(map[string]any, len(p.Properties)+len(p.Rows))
	maps.Copy(props, p.Properties)
	count := 0
	for _, name := range slices.Sorted(maps.Keys(p.Rows)) {
		ops := p.Rows[name]
		count += len(ops)
		if count > maxRowOps {
			return p, fmt.Errorf("%w: more than %d row operations", ErrRowOp, maxRowOps)
		}
		pd, declared := def.Properties[name]
		if !declared || pd.Type != metamodel.PropertyTypeRows {
			return p, fmt.Errorf("%w: %q is not a rows property", ErrRowOp, name)
		}
		if _, named := p.Properties[name]; named || slices.Contains(p.MetaUnset, name) {
			return p, fmt.Errorf("%w: %q is also set or unset by the patch", ErrRowOp, name)
		}
		next, err := applyRowOps(stored.Properties[name], ops)
		if err != nil {
			return p, fmt.Errorf("%w: %s: %w", ErrRowOp, name, err)
		}
		props[name] = next
	}
	p.Properties = props
	p.Rows = nil
	return p, nil
}

// applyRowOps applies ops to a stored rows value and returns the new value.
// Rows of the stored value that have no key get one first, so an op can name
// every row it returns.
func applyRowOps(val any, ops []entity.RowOp) ([]any, error) {
	rows, ok := metamodel.RowsOf(val)
	if !ok || hasNilRow(rows) {
		return nil, errors.New("the stored value is not a list of rows")
	}
	out := make([]map[string]any, len(rows))
	for i, r := range rows {
		out[i] = maps.Clone(r)
	}
	keyRows(out)
	for i, op := range ops {
		var err error
		if out, err = applyRowOp(out, op); err != nil {
			return nil, fmt.Errorf("op %d (%s): %w", i+1, op.Op, err)
		}
	}
	res := make([]any, len(out))
	for i, r := range out {
		res[i] = r
	}
	return res, nil
}

func rowIndex(rows []map[string]any, key string) int {
	return slices.IndexFunc(rows, func(r map[string]any) bool { return r[metamodel.RowKeyField] == key })
}

func insertRow(rows []map[string]any, op entity.RowOp) ([]map[string]any, error) {
	row := make(map[string]any, len(op.Values)+1)
	for k, v := range op.Values {
		if v != nil {
			row[k] = v
		}
	}
	key := op.Key
	for key == "" || (op.Key == "" && rowIndex(rows, key) >= 0) {
		key = newRowKey()
	}
	if !metamodel.ValidRowKey(key) {
		return nil, fmt.Errorf("key %q is not a valid row key", key)
	}
	if rowIndex(rows, key) >= 0 {
		return nil, fmt.Errorf("key %q is already in use", key)
	}
	row[metamodel.RowKeyField] = key
	pos := len(rows)
	if op.Before != "" {
		if pos = rowIndex(rows, op.Before); pos < 0 {
			return nil, fmt.Errorf("no row has key %q", op.Before)
		}
	}
	return slices.Insert(rows, pos, row), nil
}

func applyRowOp(rows []map[string]any, op entity.RowOp) ([]map[string]any, error) {
	if _, has := op.Values[metamodel.RowKeyField]; has {
		return nil, errors.New("values may not name the key cell; use the op's key")
	}
	at := func(key string) int { return rowIndex(rows, key) }
	switch op.Op {
	case entity.RowInsert:
		return insertRow(rows, op)
	case entity.RowUpdate:
		i := at(op.Key)
		if op.Key == "" || i < 0 {
			return nil, fmt.Errorf("no row has key %q", op.Key)
		}
		for k, v := range op.Values {
			if v == nil {
				delete(rows[i], k)
			} else {
				rows[i][k] = v
			}
		}
		return rows, nil
	case entity.RowRemove:
		i := at(op.Key)
		if op.Key == "" || i < 0 {
			return nil, fmt.Errorf("no row has key %q", op.Key)
		}
		return slices.Delete(rows, i, i+1), nil
	default:
		return nil, fmt.Errorf("unknown op %q", op.Op)
	}
}

// keyRows gives each row without a key a fresh one. A row whose key cell is
// present but malformed is left for validation to refuse.
func keyRows(rows []map[string]any) {
	used := make(map[string]bool, len(rows))
	for _, r := range rows {
		if k, ok := r[metamodel.RowKeyField].(string); ok {
			used[k] = true
		}
	}
	for _, r := range rows {
		if r == nil {
			continue
		}
		if _, has := r[metamodel.RowKeyField]; !has {
			k := newRowKey()
			for used[k] {
				k = newRowKey()
			}
			used[k] = true
			r[metamodel.RowKeyField] = k
		}
	}
}

// assignRowKeys keys the rows of every rows property whose value the write
// changes, judged against old (nil on create). An unchanged value is left
// as stored, so a bad stored value stays a warning ([rowsShapeAsWarning]).
// A value that is not a list of row objects is left for validation.
func assignRowKeys(meta *metamodel.Metamodel, entityType string, props map[string]any, old *entity.Entity) {
	def, ok := meta.GetEntityDef(entityType)
	if !ok {
		return
	}
	for name, pd := range def.Properties {
		v, set := props[name]
		if pd.Type != metamodel.PropertyTypeRows || !set {
			continue
		}
		if old != nil && reflect.DeepEqual(old.Properties[name], v) {
			continue
		}
		rows, isRows := metamodel.RowsOf(v)
		if !isRows || len(rows) == 0 || hasNilRow(rows) {
			continue
		}
		clones := make([]map[string]any, len(rows))
		for i, r := range rows {
			clones[i] = maps.Clone(r)
		}
		keyRows(clones)
		keyed := make([]any, len(clones))
		for i, c := range clones {
			keyed[i] = c
		}
		props[name] = keyed
	}
}

var rowKeyEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newRowKey returns "r" and 10 lowercase base32 characters: 50 random bits,
// unique enough within one value of at most [metamodel.RowsMaxLimit] rows.
func newRowKey() string {
	var b [7]byte
	_, _ = rand.Read(b[:])
	return "r" + strings.ToLower(rowKeyEncoding.EncodeToString(b[:]))[:10]
}

func hasNilRow(rows []map[string]any) bool {
	return slices.ContainsFunc(rows, func(r map[string]any) bool { return r == nil })
}

// gatedRowOps resolves p's row ops against stored. A field-gated handle, or
// a grant's write (recheck) whose caller judged field verdicts on its own
// read, asks the field gate on stored before the ops resolve, so an error
// cannot depend on a hidden value; a grant's write also asks on the result,
// since an unpinned row-op patch may land on a later row than the caller
// read. A field-gated handle judges the result with the rest of the patch.
func gatedRowOps(
	ctx context.Context, m *Manager, stored *entity.Entity, p entity.Patch, recheck bool,
) (entity.Patch, error) {
	if len(p.Rows) == 0 {
		return p, nil
	}
	grantPath := !fieldGated(m) && recheck && !m.bypassACL && !m.cascadeWrite
	if fieldGated(m) || grantPath {
		if err := checkFieldWrite(ctx, m, stored, storedRowProps(stored, p.Rows), nil); err != nil {
			return p, err
		}
	}
	names := slices.Collect(maps.Keys(p.Rows))
	resolved, err := resolveRowOps(m.deps.Meta, stored, p)
	if err != nil {
		return p, err
	}
	if grantPath {
		if err := checkFieldWrite(ctx, m, stored, resolvedRowProps(resolved.Properties, names), nil); err != nil {
			return p, err
		}
	}
	return resolved, nil
}

// resolvedRowProps picks the resolved values of the row properties out of
// props. A grant's caller judged its field verdicts on its own read; row ops
// may land on a later row, so the manager judges them again on each attempt.
func resolvedRowProps(props map[string]any, names []string) map[string]any {
	out := make(map[string]any, len(names))
	for _, n := range names {
		out[n] = props[n]
	}
	return out
}

// storedRowProps names each property in rows at its stored value, so the
// field gate can refuse a row op before its outcome depends on that value.
func storedRowProps(stored *entity.Entity, rows map[string][]entity.RowOp) map[string]any {
	out := make(map[string]any, len(rows))
	for name := range rows {
		out[name] = stored.Properties[name]
	}
	return out
}

// normalizeStoredProps stores decimals as text, dates as YYYY-MM-DD and keys
// changed rows values.
func normalizeStoredProps(meta *metamodel.Metamodel, entityType string, props map[string]any, old *entity.Entity) {
	canonicalizeStoredProps(meta, entityType, props)
	assignRowKeys(meta, entityType, props, old)
}
