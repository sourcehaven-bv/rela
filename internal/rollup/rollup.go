// Package rollup compiles the `rollup:` properties of a metamodel
// (TKT-6I2OPG) into [Column] values: the relation to walk, the related type, the
// aggregate and the related properties it reads.
//
// A roll-up is computed when an entity is read, with the reader's access, and
// never stored. This package only checks and describes the declarations; the
// gated computation lives in internal/visibility, and the aggregate itself in
// the store ([store.Rollup]). The loader in internal/metamodel checks the shape
// of one declaration; [Compile] checks what needs the related type.
package rollup

import (
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Column is one compiled roll-up property.
type Column struct {
	// Property is the roll-up property on the source type.
	Property string
	// Func is the declared function.
	Func metamodel.RollupFunc
	// Path are the hops before the last one, from the source type, for a
	// via that names several relations (TKT-LTSNHD). It is empty for a
	// single relation.
	Path []Hop
	// Relation is the canonical relation of the last hop; SourceIsTo says
	// its edge runs from the related entity to the entity before it (an
	// inverse via).
	Relation   string
	SourceIsTo bool
	// Target is the related entity type, at the end of the path.
	Target string
	// Where are the equalities a related entity must meet, sorted by
	// property.
	Where []store.PropPredicate
	// Value is the related property aggregated (min, max, sum, avg) or
	// picked (latest_by); By orders latest_by. Numeric compares Value as a
	// number. Decimal reads Value as exact decimals; for an avg over
	// related entities it follows the related property, whose result is
	// always decimal text ([Column.Places]).
	Value   string
	By      string
	Numeric bool
	Decimal bool
	// Reads are the related properties whose value decides whether a row
	// counts: the where keys, the min/max/sum/avg property and latest_by. The
	// pick is not among them; a hidden pick withholds the value only.
	Reads []string
	// Records names the record type a roll-up over records reads
	// (TKT-VMSWSWP); the relation fields above are then empty. Value is the
	// record field, Window the age limit of the rows (zero for all).
	Records string
	Window  time.Duration
	// BodyTasks is the count of a roll-up over the entity's own body
	// (TKT-SQ8O0EQ): done, open or total. It is computed in Go from the
	// body by [CountTasks]; the relation and record fields are then empty.
	BodyTasks string
	// Along is the walk of an inherited roll-up (design gap 1); the
	// relation and record fields are then empty, and Value and Numeric
	// describe a min or max. Nil for every other roll-up.
	Along *Along
	// Siblings is the compiled earlier-siblings roll-up (design gap 2); the
	// other relation and record fields are then empty. Nil for every other
	// roll-up.
	Siblings *Siblings
	// Types are the entity types whose rows or edges the roll-up reads
	// directly, sorted. [Set.ReadTypes] adds those of its inner roll-ups.
	Types []string
	// Rows names the rows property of the same entity a roll-up over rows
	// reads (TKT-0VGEGH3); Value is then the summed field, empty for count.
	// It is computed in Go by [Column.RowsValue].
	Rows string
	// Weight is how a rows sum weighs its rows (TKT-7N2PVBV); zero for a
	// plain sum.
	Weight RowsWeight
	// wholeCells are the integer fields of a decimal rows sum; a
	// fractional value in one makes its row not count.
	wholeCells map[string]bool
	// avgDigits is [Column.Places].
	avgDigits int
}

// Places is the digits after the point of an avg over related entities
// (store.RollupQuery.Places); zero for every other roll-up.
func (c Column) Places() int {
	return c.avgDigits
}

// RowsWeight holds the row fields a rows sum multiplies into each row
// (Times) and the property of the same entity it multiplies the total by
// (Scale).
type RowsWeight struct {
	Times []string
	Scale string
}

// TaskCount picks the column's count from the task lines of body.
func (c Column) TaskCount(body string) int64 {
	done, total := CountTasks(body)
	switch c.BodyTasks {
	case metamodel.BodyTasksDone:
		return int64(done)
	case metamodel.BodyTasksOpen:
		return int64(total - done)
	case metamodel.BodyTasksTotal:
		return int64(total)
	}
	return 0 // Compile admits no other count
}

// Hop is one step of a roll-up path before the last: the canonical relation
// walked, whether its edge runs from the entity reached to the entity before
// it, and the type reached.
type Hop struct {
	Relation   string
	SourceIsTo bool
	Target     string
}

// StoreFunc maps the declared function onto the store's aggregate. exists
// is a count read as "more than zero".
func (c Column) StoreFunc() store.RollupFunc {
	switch c.Func {
	case metamodel.RollupMin:
		return store.RollupMin
	case metamodel.RollupMax:
		return store.RollupMax
	case metamodel.RollupSum:
		return store.RollupSum
	case metamodel.RollupLatest:
		return store.RollupLatest
	case metamodel.RollupAvg:
		return store.RollupAvg
	case metamodel.RollupCount, metamodel.RollupExists, metamodel.RollupLatestRow, metamodel.RollupBodyTasks:
	}
	return store.RollupCount
}

// ValueOf turns a store result into the property's value, or reports false
// when the roll-up has none (no related row supplied one). count and exists
// always have a value.
func (c Column) ValueOf(res store.RollupResult) (any, bool) {
	switch c.Func {
	case metamodel.RollupCount:
		return res.Count, true
	case metamodel.RollupExists:
		return res.Count > 0, true
	case metamodel.RollupMin, metamodel.RollupMax, metamodel.RollupSum, metamodel.RollupLatest,
		metamodel.RollupAvg, metamodel.RollupLatestRow, metamodel.RollupBodyTasks:
	}
	return res.Value, res.Value != nil
}

// Set is the compiled roll-ups of a metamodel.
//
// Nil: accepted by every method; a nil Set has no roll-ups.
type Set struct {
	byType map[string][]Column
}

// For returns the roll-ups of an entity type, sorted by property. The
// slice is shared; callers must not change it.
func (s *Set) For(entityType string) []Column {
	if s == nil {
		return nil
	}
	return s.byType[entityType]
}

// Is reports whether property is a roll-up of entityType.
func Is(meta *metamodel.Metamodel, entityType, property string) bool {
	if meta == nil {
		return false
	}
	def, ok := meta.Entities[entityType]
	if !ok {
		return false
	}
	pd, ok := def.Properties[property]
	return ok && pd.Rollup != nil
}

// Compile checks every roll-up of meta against the related type and returns
// the compiled set, or one error listing every problem.
//
// Nil: meta rejected — a required input from the wiring site.
func Compile(meta *metamodel.Metamodel) (*Set, error) {
	if meta == nil {
		return nil, errors.New("rollup: Compile: nil metamodel")
	}
	set := &Set{byType: map[string][]Column{}}
	eval := predicatefns.NewEvaluator(meta).LoweringSemantics()
	var problems []string
	for _, typeName := range slices.Sorted(maps.Keys(meta.Entities)) {
		def := meta.Entities[typeName]
		for _, name := range slices.Sorted(maps.Keys(def.Properties)) {
			pd := def.Properties[name]
			if pd.Rollup == nil {
				continue
			}
			col, errs := compileColumn(meta, eval, typeName, name, pd)
			if len(errs) > 0 {
				problems = append(problems, errs...)
				continue
			}
			col.Types = columnTypes(meta, typeName, col)
			set.byType[typeName] = append(set.byType[typeName], col)
		}
	}
	if len(problems) == 0 {
		problems = buildGraph(set.byType).problems()
	}
	if len(problems) > 0 {
		slices.Sort(problems)
		return nil, fmt.Errorf("rollup: invalid roll-up properties:\n  %s", strings.Join(problems, "\n  "))
	}
	return set, nil
}

func compileColumn(
	meta *metamodel.Metamodel, eval *predicatefns.Evaluator, typeName, name string, pd metamodel.PropertyDef,
) (col Column, problems []string) {
	r := pd.Rollup
	at := fmt.Sprintf("entity %q property %q: rollup", typeName, name)
	fn, prop, ok := r.Func()
	if !ok {
		// The loader reports the shape; nothing more to check.
		return Column{}, []string{at + " must declare exactly one function"}
	}
	if c, p, shaped := compileShapedColumn(meta, eval, typeName, name, pd, fn, prop, at); shaped {
		return c, p
	}
	switch fn {
	case metamodel.RollupBodyTasks:
		return compileBodyTasksColumn(name, strings.TrimSpace(prop), pd, at)
	case metamodel.RollupLatestRow:
		return Column{}, []string{fmt.Sprintf("%s: %s is only valid with records", at, fn)}
	case metamodel.RollupCount, metamodel.RollupExists, metamodel.RollupMin, metamodel.RollupMax,
		metamodel.RollupSum, metamodel.RollupLatest, metamodel.RollupAvg:
	}
	path := make([]string, len(r.Via))
	for i, v := range r.Via {
		path[i] = strings.TrimSpace(v)
	}
	via := viaText(path)
	if len(path) == 0 || len(path) > metamodel.MaxRollupPath || slices.Contains(path, "") {
		// The loader reports the shape; nothing more to check.
		return Column{}, []string{fmt.Sprintf("%s via %s: needs 1 to %d relation names",
			at, via, metamodel.MaxRollupPath)}
	}
	hops, err := predicatefns.ResolveTraversal(meta, typeName, predicate.TraversalSpec{
		Subject: "entity", Path: path, EntityType: strings.TrimSpace(r.Type),
	})
	if err != nil {
		return Column{}, []string{fmt.Sprintf("%s via %s: %s", at, via, strings.TrimPrefix(err.Error(), "related: "))}
	}
	for _, h := range hops {
		if metamodel.IsContentScoped(meta, h.Relation) {
			return Column{}, []string{fmt.Sprintf(
				"%s via %s: relation %q is content-scoped; a roll-up follows identity-scoped relations only",
				at, via, h.Relation)}
		}
		if _, ok := meta.Entities[h.Target]; !ok {
			return Column{}, []string{fmt.Sprintf("%s via %s: related type %q is not an entity type", at, via, h.Target)}
		}
	}
	hop := hops[len(hops)-1]
	target := meta.Entities[hop.Target]
	col = Column{
		Property: name, Func: fn, Relation: hop.Relation, SourceIsTo: hop.Incoming, Target: hop.Target,
	}
	for _, h := range hops[:len(hops)-1] {
		col.Path = append(col.Path, Hop{Relation: h.Relation, SourceIsTo: h.Incoming, Target: h.Target})
	}
	related := func(role, p string) (metamodel.PropertyDef, bool) {
		rp, ok := target.Properties[p]
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("%s: %s %q is not a property of %q", at, role, p, hop.Target))
		case rp.Rollup != nil:
			problems = append(problems, fmt.Sprintf(
				"%s: %s %q on %q is itself a roll-up; roll-ups cannot be chained", at, role, p, hop.Target))
		case rp.List:
			problems = append(problems, fmt.Sprintf("%s: %s %q on %q is a list", at, role, p, hop.Target))
		default:
			return rp, true
		}
		return metamodel.PropertyDef{}, false
	}

	for _, key := range slices.Sorted(maps.Keys(r.Where)) {
		value := strings.TrimSpace(r.Where[key])
		rp, ok := related("where", key)
		if !ok {
			continue
		}
		pred, problem := wherePredicate(meta, key, value, rp)
		if problem != "" {
			problems = append(problems, fmt.Sprintf("%s: where %q: %s", at, key, problem))
			continue
		}
		col.Where = append(col.Where, pred)
		col.Reads = append(col.Reads, key)
	}

	compileFunc(&col, fn, strings.TrimSpace(prop), r, pd, related, &problems, at)
	slices.Sort(col.Reads)
	col.Reads = slices.Compact(col.Reads)
	return col, problems
}

// compileShapedColumn compiles a siblings, along, via with condition or
// records roll-up, and reports false for a plain via roll-up, which compileColumn handles.
func compileShapedColumn(
	meta *metamodel.Metamodel, eval *predicatefns.Evaluator, typeName, name string, pd metamodel.PropertyDef,
	fn metamodel.RollupFunc, prop, at string,
) (col Column, problems []string, shaped bool) {
	r := pd.Rollup
	switch {
	case strings.TrimSpace(r.SiblingsBefore) != "":
		col, problems = compileSiblingsColumn(meta, typeName, name, fn, r, at)
	case len(r.Along) > 0:
		col, problems = compileAlongColumn(meta, eval, typeName, name, pd, fn, prop, at)
	case len(r.Condition) > 0 && len(r.Via) > 0:
		col, problems = compileViaConditionColumn(meta, eval, typeName, name, pd, fn, prop, at)
	case r.Records != "" || r.Rows != "":
		col, problems = compileOwnDataColumn(meta, typeName, name, fn, strings.TrimSpace(prop), pd, at)
	default:
		return Column{}, nil, false
	}
	return col, problems, true
}

// compileFunc fills col's value, order and reads for its function fn over
// the related property prop, adding each problem found to problems.
func compileFunc(
	col *Column, fn metamodel.RollupFunc, prop string, r *metamodel.RollupDef, pd metamodel.PropertyDef,
	related func(role, p string) (metamodel.PropertyDef, bool), problems *[]string, at string,
) {
	switch fn {
	case metamodel.RollupCount, metamodel.RollupExists, metamodel.RollupLatestRow, metamodel.RollupBodyTasks:
	case metamodel.RollupAvg:
		compileAvg(col, prop, pd, related, problems, at)
	case metamodel.RollupMin, metamodel.RollupMax:
		if rp, ok := related(string(fn), prop); ok {
			switch {
			case rp.Type != metamodel.PropertyTypeInteger && !isoDate(rp):
				*problems = append(*problems, fmt.Sprintf(
					"%s: %s %q has type %q; min and max need integer or date in the default format",
					at, fn, prop, rp.Type))
			case rp.Type != pd.Type:
				*problems = append(*problems, fmt.Sprintf(
					"%s: %s %q has type %q, but the roll-up is declared %q", at, fn, prop, rp.Type, pd.Type))
			}
		}
		col.Value, col.Numeric = prop, pd.Type == metamodel.PropertyTypeInteger
		col.Reads = append(col.Reads, prop)
	case metamodel.RollupSum:
		if rp, ok := related("sum", prop); ok {
			switch {
			case !metamodel.IsNumericType(rp.Type):
				*problems = append(*problems, fmt.Sprintf(
					"%s: sum %q has type %q; sum needs integer or decimal", at, prop, rp.Type))
			case rp.Type != pd.Type:
				*problems = append(*problems, fmt.Sprintf(
					"%s: sum %q has type %q, but the roll-up is declared %q", at, prop, rp.Type, pd.Type))
			}
		}
		if !metamodel.IsNumericType(pd.Type) {
			*problems = append(*problems, fmt.Sprintf("%s: sum needs type integer or decimal, not %q", at, pd.Type))
		}
		col.Value, col.Numeric, col.Decimal = prop, true, pd.Type == metamodel.PropertyTypeDecimal
		col.Reads = append(col.Reads, prop)
	case metamodel.RollupLatest:
		by := strings.TrimSpace(r.LatestBy)
		if rp, ok := related("latest_by", by); ok && !isoDate(rp) {
			*problems = append(*problems, fmt.Sprintf(
				"%s: latest_by %q has type %q; it needs date in the default format", at, by, rp.Type))
		}
		if rp, ok := related("pick", prop); ok {
			if problem := sameType(pd, rp); problem != "" {
				*problems = append(*problems, fmt.Sprintf("%s: pick %q %s", at, prop, problem))
			}
		}
		col.Value, col.By = prop, by
		col.Reads = append(col.Reads, by)
	}
}

// avgPlaces is how many more digits after the point an avg shows than its
// related property's declared scale, as a records avg does.
const avgPlaces = 2

// compileAvg fills col for an avg of the related property prop. The value
// has the roll-up's declared scale, or else the related property's scale
// plus [avgPlaces]. Both come from the schema, so a value never changes
// with the data averaged; without the first, a decimal related property
// must declare the second.
func compileAvg(
	col *Column, prop string, pd metamodel.PropertyDef,
	related func(role, p string) (metamodel.PropertyDef, bool), problems *[]string, at string,
) {
	if pd.Type != metamodel.PropertyTypeDecimal {
		*problems = append(*problems, fmt.Sprintf("%s: avg needs type decimal, not %q", at, pd.Type))
	}
	col.Value, col.avgDigits = prop, avgPlaces
	col.Reads = append(col.Reads, prop)
	if rp, ok := related("avg", prop); ok {
		switch {
		case !metamodel.IsNumericType(rp.Type):
			*problems = append(*problems, fmt.Sprintf(
				"%s: avg %q has type %q; avg needs integer or decimal", at, prop, rp.Type))
		case rp.Type != metamodel.PropertyTypeDecimal:
		case rp.Scale != nil:
			col.Decimal, col.avgDigits = true, *rp.Scale+avgPlaces
		case pd.Scale == nil:
			*problems = append(*problems, fmt.Sprintf(
				"%s: avg %q needs a declared scale on %q, or on the roll-up", at, prop, col.Target))
		default:
			col.Decimal = true
		}
	}
	if pd.Scale != nil {
		col.avgDigits = *pd.Scale
	}
}

// viaText renders a via path for an error: the quoted name for one
// relation, a bracketed list for a path.
func viaText(path []string) string {
	quoted := make([]string, len(path))
	for i, p := range path {
		quoted[i] = strconv.Quote(p)
	}
	if len(quoted) == 1 {
		return quoted[0]
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// isoDate reports whether pd is a date in the default YYYY-MM-DD format,
// the one type whose text order is its time order on every backend. A
// datetime is not: a stored value may carry an offset or a fraction, so two
// instants can sort out of order as text.
func isoDate(pd metamodel.PropertyDef) bool {
	return pd.Type == metamodel.PropertyTypeDate && pd.GetDateFormat() == metamodel.DefaultDateFormat
}

// wherePredicate is the store equality for one where entry, or why the
// value cannot equal the property. A value that is the property's schema
// default also matches a row without the property, which holds the default.
func wherePredicate(
	meta *metamodel.Metamodel, key, value string, rp metamodel.PropertyDef,
) (pred store.PropPredicate, problem string) {
	pred = store.PropPredicate{Property: key, Op: store.PropEqual, Value: value}
	switch {
	case rp.Type == metamodel.PropertyTypeBoolean:
		if value != "true" && value != "false" {
			return pred, fmt.Sprintf("%q is not true or false", value)
		}
	case rp.Type == metamodel.PropertyTypeInteger:
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return pred, fmt.Sprintf("%q is not an integer", value)
		}
		pred.Value = strconv.FormatInt(n, 10) // "+05" names the stored 5
	case metamodel.StringShaped(meta, rp):
		if values := metamodel.EnumValues(rp, meta); len(values) > 0 && !slices.Contains(values, value) {
			return pred, fmt.Sprintf("%q is not one of %s", value, strings.Join(values, ", "))
		}
		pred.Scalar = true
	default:
		return pred, fmt.Sprintf("type %q cannot be compared in a where", rp.Type)
	}
	if metamodel.IsDeclaredDefault(rp, meta, pred.Value) {
		pred.Op = store.PropEqualOrEmpty
	}
	return pred, ""
}

// sameType reports why a picked property's type differs from the roll-up's
// declared type, or "".
func sameType(rollup, picked metamodel.PropertyDef) string {
	if picked.Type != rollup.Type {
		return fmt.Sprintf("has type %q, but the roll-up is declared %q", picked.Type, rollup.Type)
	}
	if picked.Type == metamodel.PropertyTypeEnum && !slices.Equal(slices.Sorted(slices.Values(picked.Values)),
		slices.Sorted(slices.Values(rollup.Values))) {

		return "is an enum with other values than the roll-up"
	}
	if picked.Type == metamodel.PropertyTypeFile || picked.Type == metamodel.PropertyTypeExternalRef {
		return fmt.Sprintf("has type %q, which a roll-up cannot pick", picked.Type)
	}
	return ""
}

// compileRecordsColumn checks a roll-up over a record type: the type is owned
// by typeName and the field is numeric and fits the declared type. A
// declaration that reads no rows of the owner would silently be empty, so it
// is refused.
func compileRecordsColumn(
	meta *metamodel.Metamodel, typeName, name string, pd metamodel.PropertyDef, at string,
) (col Column, problems []string) {
	r := pd.Rollup
	fn, field, _ := r.Func()
	field = strings.TrimSpace(field)
	recType := strings.TrimSpace(r.Records)
	rec, ok := meta.Records[recType]
	if !ok {
		return Column{}, []string{fmt.Sprintf("%s: records %q is not a record type", at, r.Records)}
	}
	if rec.Owner != typeName {
		problems = append(problems, fmt.Sprintf(
			"%s: record type %q is owned by %q, not %q", at, recType, rec.Owner, typeName))
	}
	fp, ok := rec.Fields[field]
	switch {
	case !ok:
		problems = append(problems, fmt.Sprintf(
			"%s: %s %q is not a field of record type %q", at, fn, field, recType))
	case !metamodel.IsNumericType(fp.Type):
		problems = append(problems, fmt.Sprintf("%s: %s %q has type %q; it needs integer or decimal", at, fn, field, fp.Type))
	case fp.Type == metamodel.PropertyTypeDecimal && fp.Scale == nil:
		// Without a declared scale a fold shows the most places any owner
		// on the page has, so a value would change with its neighbors.
		problems = append(problems, fmt.Sprintf("%s: %s %q needs a declared scale on record type %q",
			at, fn, field, r.Records))
	case fn == metamodel.RollupAvg && pd.Type != metamodel.PropertyTypeDecimal:
		problems = append(problems, fmt.Sprintf("%s: avg needs type decimal, not %q", at, pd.Type))
	case fn != metamodel.RollupAvg && fp.Type != pd.Type:
		problems = append(problems, fmt.Sprintf("%s: %s %q has type %q, but the roll-up is declared %q",
			at, fn, field, fp.Type, pd.Type))
	}
	window, err := metamodel.ParseRetention(r.Window)
	if err != nil {
		problems = append(problems, fmt.Sprintf("%s: window: %s", at, err))
	}
	return Column{Property: name, Func: fn, Records: recType, Value: field, Window: window,
		Numeric: pd.Type == metamodel.PropertyTypeInteger, Decimal: pd.Type == metamodel.PropertyTypeDecimal}, problems
}

// RecordQuery asks for one roll-up over a record type, for a batch of owners
// (TKT-VMSWSWP).
type RecordQuery struct {
	// Type is the record type and Field the numeric field it folds.
	Type, Field string
	// Func is sum, avg or latest.
	Func metamodel.RollupFunc
	// Owners are the entities whose rows fold. The answerer drops the ones
	// the caller may not read.
	Owners []string
	// From and To bound the rows to [From, To); zero is unbounded. A window
	// ends now, so a row dated in the future does not count.
	From, To time.Time
}

// RecordQuery returns the query of a roll-up over records for owners, with
// its window counted back from now.
func (c Column) RecordQuery(owners []string, now time.Time) RecordQuery {
	q := RecordQuery{Type: c.Records, Field: c.Value, Func: c.Func, Owners: owners}
	if c.Window > 0 {
		q.From, q.To = now.Add(-c.Window), now
	}
	return q
}

// compileOwnDataColumn compiles a roll-up over data the entity owns rather
// than over related entities: its records or a rows property.
func compileOwnDataColumn(
	meta *metamodel.Metamodel, typeName, name string, fn metamodel.RollupFunc, field string,
	pd metamodel.PropertyDef, at string,
) (col Column, problems []string) {
	if pd.Rollup.Records != "" {
		return compileRecordsColumn(meta, typeName, name, pd, at)
	}
	return compileRowsColumn(meta, typeName, name, fn, field, pd, at)
}

// compileRowsColumn is a roll-up over a rows property of the same entity
// (TKT-0VGEGH3): count of its rows, or the sum of an integer or decimal field
// of the roll-up's own type.
func compileRowsColumn(
	meta *metamodel.Metamodel, typeName, name string, fn metamodel.RollupFunc, field string,
	pd metamodel.PropertyDef, at string,
) (col Column, problems []string) {
	source := strings.TrimSpace(pd.Rollup.Rows)
	col = Column{Property: name, Func: fn, Rows: source, Numeric: true}
	def, _ := meta.GetEntityDef(typeName)
	sp, ok := def.Properties[source]
	if !ok || sp.Type != metamodel.PropertyTypeRows || sp.Rows == nil {
		return col, []string{fmt.Sprintf("%s: rows %q is not a rows property of %s", at, source, typeName)}
	}
	switch fn {
	case metamodel.RollupCount:
		if pd.Type != metamodel.PropertyTypeInteger {
			problems = append(problems, fmt.Sprintf("%s: count needs type integer, not %q", at, pd.Type))
		}
	case metamodel.RollupSum:
		for _, t := range pd.Rollup.Times {
			col.Weight.Times = append(col.Weight.Times, strings.TrimSpace(t))
		}
		col.Weight.Scale = strings.TrimSpace(pd.Rollup.Scale)
		decimal, more := rowsSumTypes(def, sp.Rows, field, col.Weight.Times, col.Weight.Scale, source, at)
		problems = append(problems, more...)
		if len(more) == 0 && resultType(decimal) != pd.Type {
			problems = append(problems, fmt.Sprintf("%s: sum %q has type %q but the roll-up has type %q",
				at, field, resultType(decimal), pd.Type))
		}
		col.Value, col.Decimal = field, decimal
		col.wholeCells = integerFields(sp.Rows, append([]string{field}, col.Weight.Times...))
	default:
		problems = append(problems, at+": a roll-up over rows declares count or sum")
	}
	return col, problems
}

// rowsSumTypes checks the summed field, the times fields and the scale
// property of a rows sum, and reports whether any of them is decimal.
func rowsSumTypes(
	def *metamodel.EntityDef, rows *metamodel.RowsDef, field string, times []string, scale, source, at string,
) (decimal bool, problems []string) {
	check := func(role, name string, fd metamodel.PropertyDef, has bool, of string) {
		switch {
		case !has:
			problems = append(problems, fmt.Sprintf("%s: %s %q is not a %s", at, role, name, of))
		case fd.Type != metamodel.PropertyTypeInteger && fd.Type != metamodel.PropertyTypeDecimal:
			problems = append(problems, fmt.Sprintf("%s: %s %q has type %q; %s needs integer or decimal",
				at, role, name, fd.Type, role))
		default:
			decimal = decimal || fd.Type == metamodel.PropertyTypeDecimal
		}
	}
	of := fmt.Sprintf("field of rows %q", source)
	fd, has := rows.Fields[field]
	check("sum", field, fd, has, of)
	for _, t := range times {
		fd, has := rows.Fields[t]
		check("times", t, fd, has, of)
	}
	if scale != "" {
		sp, has := def.Properties[scale]
		if has && (sp.Rollup != nil || sp.Computed != "") {
			problems = append(problems, fmt.Sprintf("%s: scale %q is a roll-up or computed; scale needs a stored property",
				at, scale))
		} else {
			check("scale", scale, sp, has, "property of the entity")
		}
	}
	return decimal, problems
}

// integerFields are the names among fields that rows declares integer.
func integerFields(rows *metamodel.RowsDef, fields []string) map[string]bool {
	out := map[string]bool{}
	for _, f := range fields {
		if rows.Fields[f].Type == metamodel.PropertyTypeInteger {
			out[f] = true
		}
	}
	return out
}

// resultType is the type a rows sum must declare.
func resultType(decimal bool) string {
	if decimal {
		return metamodel.PropertyTypeDecimal
	}
	return metamodel.PropertyTypeInteger
}

// RowsValue computes a roll-up over rows from the stored rows value and,
// for a scaled sum, the stored scale value. Each row contributes the
// product of its sum and times cells; a row missing one is skipped. An
// integer sum skips fractional cells and has no value past int64. A sum
// over no counted row, or with no scale value, has no value; a count always
// has one. Decimals multiply and sum exactly, printed at the largest
// product scale.
func (c Column) RowsValue(val, scaleVal any) (any, bool) {
	rows, _ := metamodel.RowsOf(val)
	if c.Func == metamodel.RollupCount {
		return int64(len(rows)), true
	}
	factor, fscale := big.NewRat(1, 1), 0
	if c.Weight.Scale != "" {
		r, s, ok := c.number(scaleVal)
		if !ok {
			return nil, false
		}
		factor, fscale = r, s
	}
	sum, scale, seen := new(big.Rat), 0, false
	for _, row := range rows {
		p, s, ok := c.rowProduct(row)
		if !ok {
			continue
		}
		sum.Add(sum, p)
		scale, seen = max(scale, s), true
	}
	if !seen {
		return nil, false
	}
	sum.Mul(sum, factor)
	scale += fscale
	if c.Decimal {
		return sum.FloatString(scale), true
	}
	if !sum.Num().IsInt64() {
		return nil, false
	}
	return sum.Num().Int64(), true
}

// rowProduct is one row's sum cell times its times cells, and the scale of
// the product. ok is false when a cell is missing or not a number.
func (c Column) rowProduct(row map[string]any) (p *big.Rat, scale int, ok bool) {
	p, scale, ok = c.cell(row, c.Value)
	for _, t := range c.Weight.Times {
		if !ok {
			return nil, 0, false
		}
		var r *big.Rat
		var s int
		r, s, ok = c.cell(row, t)
		if ok {
			p.Mul(p, r)
			scale += s
		}
	}
	return p, scale, ok
}

// cell parses the named cell of row; an integer field takes whole numbers
// only.
func (c Column) cell(row map[string]any, name string) (*big.Rat, int, bool) {
	r, s, ok := c.number(row[name])
	if !ok || (c.wholeCells[name] && !r.IsInt()) {
		return nil, 0, false
	}
	return r, s, true
}

// number parses one cell or the scale value; an integer roll-up takes
// whole numbers only.
func (c Column) number(v any) (*big.Rat, int, bool) {
	r, s, err := metamodel.ParseDecimal(v)
	if err != nil || (!c.Decimal && !r.IsInt()) {
		return nil, 0, false
	}
	return new(big.Rat).Set(r), s, true
}

// RowsResult is [Column.RowsValue] as a store result, so a caller can feed
// it to [Column.ValueOf]. ok is false when the roll-up has no value.
func (c Column) RowsResult(val, scaleVal any) (res store.RollupResult, ok bool) {
	v, ok := c.RowsValue(val, scaleVal)
	if !ok {
		return res, false
	}
	if n, isCount := v.(int64); isCount && c.Func == metamodel.RollupCount {
		return store.RollupResult{Count: int(n)}, true
	}
	return store.RollupResult{Value: v}, true
}

// compileBodyTasksColumn is a roll-up over the entity's own body
// (TKT-SQ8O0EQ). Nothing is related; the count and the type are checked
// again in case the metamodel did not come through the loader.
func compileBodyTasksColumn(name, count string, pd metamodel.PropertyDef, at string) (col Column, problems []string) {
	switch count {
	case metamodel.BodyTasksDone, metamodel.BodyTasksOpen, metamodel.BodyTasksTotal:
	default:
		problems = append(problems, fmt.Sprintf("%s: body_tasks %q is not done, open or total", at, count))
	}
	if pd.Type != metamodel.PropertyTypeInteger {
		problems = append(problems, fmt.Sprintf("%s: body_tasks needs type integer, not %q", at, pd.Type))
	}
	return Column{Property: name, Func: metamodel.RollupBodyTasks, BodyTasks: count, Numeric: true}, problems
}
