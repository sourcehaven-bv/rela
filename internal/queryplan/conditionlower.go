package queryplan

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// ConditionLowering is a query condition rewritten as store predicates that
// REPLACE its Go evaluation (TKT-I39Y7N4, TKT-8HY05WB). The condition is
// the AND of Props, Traversals and Where; a caller must apply all three, or
// it answers a wider query than the condition.
//
// Props and Traversals are the plain leaves of the top-level AND, kept apart
// so a store can use an index on them. Each traversal still has to pass the
// principal's traversal gate before it becomes a [store.DirectedRelation];
// a negated one then sets [store.RelationPredicate.Negate]. Where holds the
// other conjuncts (an `or`, a `not` over anything but a traversal), nil when
// there are none.
type ConditionLowering struct {
	Props      []store.PropPredicate
	Traversals []predicate.TraversalTerm
	Where      *LoweredCond
}

// LoweredCond is one node of [ConditionLowering.Where]: a [store.Cond] whose
// relation leaves are still traversals for the caller to gate. Op is a
// [store.CondOp]; Prop is meaningful for CondProp, Traversal (bound to the
// identity) for CondRelated, Rollup for CondRollup, Args for the others.
// Literal true is an AND without arguments and literal false an OR without
// arguments.
type LoweredCond struct {
	Op        store.CondOp
	Prop      store.PropPredicate
	Traversal predicate.TraversalSpec
	Rollup    LoweredRollup
	Args      []LoweredCond
}

// PropCond returns c as a [store.Cond]. ok is false when c holds a
// traversal or a roll-up anywhere: each must be bound for the principal
// before it becomes a store leaf, which this conversion cannot do. It
// does not check field visibility; the property leaves match the stored
// row.
func (c LoweredCond) PropCond() (store.Cond, bool) {
	switch c.Op {
	case store.CondProp:
		return store.PropLeaf(c.Prop), true
	case store.CondRelated, store.CondRollup:
		return store.Cond{}, false
	default:
	}
	out := store.Cond{Op: c.Op}
	for _, a := range c.Args {
		ac, ok := a.PropCond()
		if !ok {
			return store.Cond{}, false
		}
		out.Args = append(out.Args, ac)
	}
	return out, true
}

// LowerCondition decides whether a query condition on entityType can be
// answered by the store alone, and if so returns the predicates that answer
// it. A query condition is one that narrows a collection read: a list's
// `condition:`, a nav status rule, a list query scope, an MCP list
// condition, a desktop notification rule (TKT-I3MGCRT).
//
// The Go path it replaces must evaluate with
// [predicatefns.Evaluator.LoweringSemantics]: an ordered comparison on an
// unset or off-type value is then false, as in the store. Under the default
// semantics it is an error, which no store query reproduces.
//
// It is NOT [LowerScope], and must not replace it. LowerScope also decides
// whether a `visible:` grant compiles into a search field scope, so it keeps
// refusing every shape a field scope cannot express. This lowering admits
// more, because its store query answers the whole condition:
//
//   - `and`, `or` and `not` at any depth ([store.Cond]), with literal
//     `true` and `false`
//   - `entity.p ~= v` lowers to [store.PropNotEqualOrEmpty], whose "not v,
//     or unset" reading is the language's `nil ~= v` (true)
//   - an ordered comparison of a string property (string, enum or an
//     enum-like custom type; not a date) with a string literal lowers with
//     [store.OrderString]; of an integer property with an int literal, with
//     [store.OrderInteger]
//   - `==` and `~=` of an integer property with an int literal lower to the
//     range `>= v and <= v` and its negation, which is false and true on an
//     unset value as the language's equality is
//   - a membership (`has_current_user(entity.list)`) lowers to a non-scalar
//     [store.PropEqual], which every backend reads as "some element equals"
//   - a comparison of a scalar `date` property in the default format with a
//     date literal, today() or now() lowers with [store.OrderDate];
//     today() and now() bind from [Request.ReadTime]
//   - `related(...)` on the entity lowers to a traversal leaf, or to an
//     `or` of one leaf per target type for an untyped union hop
//     ([predicatefns.ExpandTraversal])
//
// Every leaf must produce a predicate with the same meaning, or ok is false
// and the caller keeps the Go path:
//
//   - an equality the metamodel gate refuses (an undeclared property, a
//     boolean, decimal, date or list, or `id`) declines, as does a
//     membership over anything but a declared list of strings
//   - an ordered comparison on a decimal, datetime, boolean or list
//     declines, as does a date with a custom `format:` or an equality of
//     a date with an instant that is not midnight
//   - a rollup property declines: the stored row holds no rollup value
//     ([LowerConditionRollups] lowers some comparisons of one)
//   - `current_user.tool` declines, and a `current_user` reference with no
//     identity declines, as in [LowerScope]
//   - a tree over [store.MaxCondDepth], [store.MaxCondLeaves] or
//     [store.MaxCondRelations] declines
//
// The returned predicates match on the STORED row. A caller whose Go path
// judges a redacted row must push only when every attribute the condition
// reads is visible to the principal on every row.
//
// req carries the request's identity and read time ([Request]).
func LowerCondition(
	prog *predicate.Program, meta *metamodel.Metamodel, entityType string, req Request,
) (ConditionLowering, bool) {
	out, err := LowerConditionExplained(prog, meta, entityType, req)
	return out, err == nil
}

// LowerConditionExplained is [LowerCondition] for a caller that reports
// why a condition does not lower: the error is an
// [*UnsupportedConditionError] naming the refused part. A caller with no
// Go path to fall back on (MCP list_entities) returns it to its user.
func LowerConditionExplained(
	prog *predicate.Program, meta *metamodel.Metamodel, entityType string, req Request,
) (ConditionLowering, error) {
	return lowerCondition(prog, meta, entityType, req, nil)
}

// Request is what a lowering binds for one operation. It is an argument,
// never state: the resolvers that lower conditions are shared across
// principals and requests. The zero value has no identity and no read time.
type Request struct {
	// Identity is the request's query identity, empty when there is none.
	// A `current_user` reference without one declines.
	Identity string
	// ReadTime is the operation's read time (internal/readtime). today()
	// and now() bind from it; zero declines them. A lowering computed once
	// and reused across requests must pass zero, or it fixes "today".
	ReadTime time.Time
}

// lowerCondition is [LowerConditionRollups]; nil facts lower no roll-up.
func lowerCondition(
	prog *predicate.Program, meta *metamodel.Metamodel, entityType string, req Request, facts RollupFacts,
) (ConditionLowering, error) {
	if prog == nil || meta == nil || entityType == "" {
		return ConditionLowering{}, &UnsupportedConditionError{Construct: "condition", Reason: "nothing to lower"}
	}
	tree, unsupported := prog.ConditionTreeExplained(predicatefns.CurrentUserPrefilterSpec())
	if unsupported != "" {
		return ConditionLowering{}, &UnsupportedConditionError{
			Construct: unsupported,
			Reason: "the store cannot answer this; it answers a comparison of a property with a " +
				"string or integer literal, related(...), and and/or/not over those",
		}
	}
	l := lowerer{
		meta: meta, types: []string{entityType}, identity: req.Identity, readTime: req.ReadTime, rollups: facts,
	}
	root, err := l.lower(tree)
	if err != nil {
		return ConditionLowering{}, err
	}
	if !withinCondLimits(root) {
		return ConditionLowering{}, &UnsupportedConditionError{
			Construct: "condition",
			Reason: fmt.Sprintf("too large: at most %d levels, %d comparisons and %d related(...) terms; "+
				"a related(...) without type= counts once per target type",
				store.MaxCondDepth, store.MaxCondLeaves, store.MaxCondRelations),
		}
	}
	return splitConjuncts(root), nil
}

// UnsupportedConditionError reports the part of a query condition the store
// cannot answer. Construct is the source text of that part (an expression,
// or a comparison as the lowering read it); Reason says why. Both name
// schema and filter syntax only, never a stored value.
type UnsupportedConditionError struct {
	Construct string
	Reason    string
}

func (e *UnsupportedConditionError) Error() string {
	return fmt.Sprintf("%s: %s", e.Construct, e.Reason)
}

// ConditionSuperset returns a store filter that keeps every entity of
// entityType that prog matches, for a condition [LowerCondition] declines.
// It is the AND of the top-level conjuncts of prog that lower exactly
// ([predicate.Program.ConditionConjuncts]); the others are left out, so the
// filter is a SUPERSET of the condition. Unlike [LowerCondition], it does
// not replace the Go evaluation: the caller must still evaluate prog on
// every row the filter returns.
//
// Soundness does not depend on [predicatefns.Evaluator.LoweringSemantics]:
// a row prog matches made every conjunct true, and a conjunct that lowers
// exactly is then true in the store too. A row prog fails on, or errors
// on, may be dropped or kept; the caller's evaluation decides it.
//
// A conjunct that holds a traversal anywhere is left out, so the result has
// no Traversals and its Where converts with [LoweredCond.PropCond]. A
// conjunct that would push the AND over the store's [store.Cond] limits is
// left out too, so the filter is never one every backend refuses. The zero
// value narrows nothing.
//
// The filter matches on the STORED row, as [LowerCondition]'s predicates
// do. A caller whose Go path judges a redacted row must push it only when
// every attribute the filter reads is visible to the principal on every
// row: otherwise the store drops rows the Go check would keep, and whether
// a row appears reveals a hidden value.
func ConditionSuperset(
	prog *predicate.Program, meta *metamodel.Metamodel, entityType string, req Request,
) ConditionLowering {
	if prog == nil || meta == nil || entityType == "" {
		return ConditionLowering{}
	}
	l := lowerer{meta: meta, types: []string{entityType}, identity: req.Identity, readTime: req.ReadTime}
	root := LoweredCond{Op: store.CondAnd}
	for _, t := range prog.ConditionConjuncts(predicatefns.CurrentUserPrefilterSpec()) {
		c, err := l.lower(t)
		if err != nil {
			continue
		}
		if _, plain := c.PropCond(); !plain {
			continue
		}
		next := LoweredCond{Op: store.CondAnd, Args: append(slices.Clone(root.Args), c)}
		if !withinCondLimits(next) {
			continue
		}
		root = next
	}
	return splitConjuncts(root)
}

// splitConjuncts moves the plain leaves of root's top-level AND into Props
// and Traversals and leaves the rest in Where.
func splitConjuncts(root LoweredCond) ConditionLowering {
	conjuncts := []LoweredCond{root}
	if root.Op == store.CondAnd {
		conjuncts = root.Args
	}
	var out ConditionLowering
	var rest []LoweredCond
	for len(conjuncts) > 0 {
		c := conjuncts[0]
		conjuncts = conjuncts[1:]
		switch {
		case c.Op == store.CondAnd && len(c.Args) > 0:
			conjuncts = append(slices.Clone(c.Args), conjuncts...)
		case c.Op == store.CondProp:
			out.Props = append(out.Props, c.Prop)
		case c.Op == store.CondRelated:
			out.Traversals = append(out.Traversals, predicate.TraversalTerm{Spec: c.Traversal})
		case c.Op == store.CondNot && c.Args[0].Op == store.CondRelated:
			out.Traversals = append(out.Traversals, predicate.TraversalTerm{Spec: c.Args[0].Traversal, Negated: true})
		case c.Op == store.CondAnd:
			// Literal true: no constraint.
		default:
			rest = append(rest, c)
		}
	}
	switch len(rest) {
	case 0:
	case 1:
		out.Where = &rest[0]
	default:
		out.Where = &LoweredCond{Op: store.CondAnd, Args: rest}
	}
	return out
}

// withinCondLimits reports whether root fits the store's [store.Cond]
// limits, so a caller never builds a query every backend refuses.
func withinCondLimits(root LoweredCond) bool {
	leaves, rels := 0, 0
	var depth func(LoweredCond) int
	depth = func(c LoweredCond) int {
		switch c.Op {
		case store.CondProp:
			leaves++
		case store.CondRelated, store.CondRollup:
			leaves++
			rels++
		default:
		}
		d := 0
		for _, a := range c.Args {
			d = max(d, depth(a))
		}
		return d + 1
	}
	return depth(root) <= store.MaxCondDepth && leaves <= store.MaxCondLeaves && rels <= store.MaxCondRelations
}

// lowerer lowers a [predicate.CondTree] against one metamodel and identity.
type lowerer struct {
	meta     *metamodel.Metamodel
	types    []string
	identity string
	readTime time.Time
	rollups  RollupFacts
}

func (l lowerer) lower(t predicate.CondTree) (LoweredCond, error) {
	switch t.Op {
	case predicate.CondTreeConst:
		if t.Const {
			return LoweredCond{Op: store.CondAnd}, nil
		}
		return LoweredCond{Op: store.CondOr}, nil
	case predicate.CondTreeTraversal:
		spec, err := predicatefns.BindTraversal(t.Traversal, l.identity)
		if err != nil {
			return LoweredCond{}, &UnsupportedConditionError{
				Construct: "related(entity, " + strings.Join(t.Traversal.Path, ", ") + ", ...)",
				Reason:    err.Error(),
			}
		}
		return l.lowerTraversal(spec)
	case predicate.CondTreeCompare:
		return l.lowerCompare(t.Cmp)
	case predicate.CondTreeAnd, predicate.CondTreeOr, predicate.CondTreeNot:
		op := map[predicate.CondTreeOp]store.CondOp{
			predicate.CondTreeAnd: store.CondAnd,
			predicate.CondTreeOr:  store.CondOr,
			predicate.CondTreeNot: store.CondNot,
		}[t.Op]
		out := LoweredCond{Op: op, Args: make([]LoweredCond, 0, len(t.Args))}
		for _, a := range t.Args {
			la, err := l.lower(a)
			if err != nil {
				return LoweredCond{}, err
			}
			out.Args = append(out.Args, la)
		}
		return out, nil
	}
	return LoweredCond{}, &UnsupportedConditionError{Construct: "condition", Reason: "unknown node"}
}

// lowerTraversal lowers a bound traversal to its relation leaf, or to an
// `or` of one leaf per target type when [predicatefns.ExpandTraversal]
// expands it. A traversal that does not resolve stays one leaf; resolving
// its hop then reports why. With several candidate types the expansion is
// not defined, so an untyped union declines.
func (l lowerer) lowerTraversal(spec predicate.TraversalSpec) (LoweredCond, error) {
	leaf := LoweredCond{Op: store.CondRelated, Traversal: spec}
	if len(l.types) != 1 {
		for _, typ := range l.types {
			if predicatefns.IsUnionTraversal(l.meta, typ, spec) {
				return LoweredCond{}, &UnsupportedConditionError{
					Construct: "related(entity, " + strings.Join(spec.Path, ", ") + ")",
					Reason:    "reaches several types; add type= when the condition covers several row types",
				}
			}
		}
		return leaf, nil
	}
	parts, err := predicatefns.ExpandTraversal(l.meta, l.types[0], spec)
	if err == nil && len(parts) > 1 {
		out := LoweredCond{Op: store.CondOr, Args: make([]LoweredCond, 0, len(parts))}
		for _, part := range parts {
			out.Args = append(out.Args, LoweredCond{Op: store.CondRelated, Traversal: part})
		}
		return out, nil
	}
	return leaf, nil
}

// lowerCompare lowers one comparison leaf.
func (l lowerer) lowerCompare(c predicate.Comparison) (LoweredCond, error) {
	refuse := func(reason string) (LoweredCond, error) {
		return LoweredCond{}, &UnsupportedConditionError{Construct: describeComparison(c), Reason: reason}
	}
	if rollupOnAnyType(l.meta, l.types, c.Attribute) {
		return l.lowerRollup(c)
	}
	switch {
	case c.Date:
		return l.lowerDate(c)
	case c.Bool:
		return refuse("a boolean comparison lowers only on an exists roll-up")
	case c.Int:
		if !integerOnEveryType(l.meta, l.types, c.Attribute) {
			return refuse("not a declared integer property")
		}
		at := func(op store.PropOp) LoweredCond {
			return LoweredCond{Op: store.CondProp, Prop: store.PropPredicate{
				Property: c.Attribute, Op: op, Value: c.Value, Kind: store.OrderInteger,
			}}
		}
		if c.Order != "" {
			return at(orderedOps[c.Order]), nil
		}
		eq := LoweredCond{Op: store.CondAnd, Args: []LoweredCond{at(store.PropGreaterEqual), at(store.PropLessEqual)}}
		if c.NotEqual {
			return LoweredCond{Op: store.CondNot, Args: []LoweredCond{eq}}, nil
		}
		return eq, nil
	case c.Order != "":
		if !stringOrderableOnEveryType(l.meta, l.types, c.Attribute) {
			return refuse("an ordered comparison needs a string, enum or integer property " +
				"(dates, decimals and booleans are not supported)")
		}
		return LoweredCond{Op: store.CondProp, Prop: store.PropPredicate{
			Property: c.Attribute, Op: orderedOps[c.Order], Value: c.Value, Kind: store.OrderString,
		}}, nil
	}
	p, reason := lowerComparison(l.meta, l.types, c, l.identity)
	if reason != "" {
		return refuse(reason)
	}
	return LoweredCond{Op: store.CondProp, Prop: p}, nil
}

// describeComparison writes c back as the condition text it was read from,
// with the attribute on the left.
func describeComparison(c predicate.Comparison) string {
	attr := predicatefns.CurrentUserPrefilterSpec().RecordVar + "." + c.Attribute
	rhs := strconv.Quote(c.Value)
	switch {
	case c.FromVar != "":
		rhs = predicatefns.CurrentUserPrefilterSpec().ConstVar + "." + c.FromVar
	case c.Int:
		rhs = c.Value
	case c.Date && c.Func != "":
		rhs = c.Func + "()"
	case c.Date:
		rhs = strconv.Quote(c.Time.UTC().Format(time.RFC3339Nano))
	}
	switch {
	case c.List:
		return "membership of " + rhs + " in " + attr
	case c.Order != "":
		return attr + " " + c.Order + " " + rhs
	case c.NotEqual:
		return attr + " ~= " + rhs
	default:
		return attr + " == " + rhs
	}
}

// orderedOps maps a comparison's ordered operator to its store operator.
var orderedOps = map[string]store.PropOp{
	"<": store.PropLess, "<=": store.PropLessEqual, ">": store.PropGreater, ">=": store.PropGreaterEqual,
}

// integerOnEveryType reports whether prop is a scalar integer on every type.
func integerOnEveryType(meta *metamodel.Metamodel, types []string, prop string) bool {
	return everyTypeProp(meta, types, prop, func(pd metamodel.PropertyDef) bool {
		return !pd.List && pd.Type == metamodel.PropertyTypeInteger
	})
}

// stringOrderableOnEveryType reports whether prop is a scalar string whose
// predicate type is a string on every type: [StringShaped] without dates,
// which the predicate engine compares as dates.
func stringOrderableOnEveryType(meta *metamodel.Metamodel, types []string, prop string) bool {
	return everyTypeProp(meta, types, prop, func(pd metamodel.PropertyDef) bool {
		return StringShaped(meta, pd) &&
			pd.Type != metamodel.PropertyTypeDate && pd.Type != metamodel.PropertyTypeDatetime
	})
}

// rollupOnAnyType reports whether prop is a rollup on any of types.
func rollupOnAnyType(meta *metamodel.Metamodel, types []string, prop string) bool {
	for _, typ := range types {
		if def, ok := meta.GetEntityDef(typ); ok {
			if pd, ok := def.Properties[prop]; ok && pd.Rollup != nil {
				return true
			}
		}
	}
	return false
}

func everyTypeProp(meta *metamodel.Metamodel, types []string, prop string, ok func(metamodel.PropertyDef) bool) bool {
	if len(types) == 0 {
		return false
	}
	for _, typ := range types {
		def, found := meta.GetEntityDef(typ)
		if !found {
			return false
		}
		pd, found := def.Properties[prop]
		if !found || !ok(pd) {
			return false
		}
	}
	return true
}

// lowerComparison lowers one comparison leaf. reason is empty when it
// lowers, and otherwise says why not.
func lowerComparison(
	meta *metamodel.Metamodel, types []string, c predicate.Comparison, identity string,
) (pred store.PropPredicate, reason string) {
	value := c.Value
	switch c.FromVar {
	case "":
	case predicatefns.FieldCurrentUserID:
		if identity == "" {
			return store.PropPredicate{}, "no caller identity to compare with"
		}
		value = identity
	default:
		return store.PropPredicate{}, "only current_user.id can be compared in the store"
	}
	switch {
	case c.List:
		if c.NotEqual || !stringListOnEveryType(meta, types, c.Attribute) {
			return store.PropPredicate{}, "membership needs a declared list of strings"
		}
		return store.PropPredicate{Property: c.Attribute, Op: store.PropEqual, Value: value}, ""
	case !stringComparableOnEveryType(meta, types, c.Attribute):
		return store.PropPredicate{}, "equality needs a declared string, enum or integer property " +
			"(not a boolean, decimal, date, list or id)"
	case c.NotEqual:
		// Scalar: Go binds a non-string value under a string declaration
		// to nil, and `nil ~= v` is true, so only a stored string equal to
		// v is excluded.
		return store.PropPredicate{
			Property: c.Attribute, Op: store.PropNotEqualOrEmpty, Value: value, Scalar: true,
		}, ""
	default:
		return store.PropPredicate{Property: c.Attribute, Op: store.PropEqual, Value: value, Scalar: true}, ""
	}
}
