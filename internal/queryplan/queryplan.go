// Package queryplan compiles the safe store-side subset of data-entry search
// queries. Runtime pushdown and static index planning share this package.
package queryplan

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/conditionlint"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/filter"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/migration"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
	"github.com/Sourcehaven-BV/rela/internal/search/searchparser"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// UniqueSpecs returns the derived unique specs the metamodel declares: one
// [store.DerivedUnique] per non-list `unique: true` property, and one
// [store.DerivedExternalRefUnique] per external-ref property. The wiring
// layer and `rela db reconcile` share it so they converge to one desired
// set. Sorted by kind, type and property.
func UniqueSpecs(meta *metamodel.Metamodel) []store.DerivedObjectSpec {
	if meta == nil {
		return nil
	}
	var specs []store.DerivedObjectSpec
	for _, typeName := range meta.EntityTypes() {
		def, ok := meta.GetEntityDef(typeName)
		if !ok {
			continue
		}
		for propName, pd := range def.PropertyDefs() {
			switch {
			case pd.Type == metamodel.PropertyTypeExternalRef:
				specs = append(specs, store.DerivedObjectSpec{
					Kind: store.DerivedExternalRefUnique, Type: typeName, Property: propName,
				})
			case pd.Unique && !pd.List:
				specs = append(specs, store.DerivedObjectSpec{
					Kind: store.DerivedUnique, Type: typeName, Property: propName,
				})
			}
		}
	}
	slices.SortFunc(specs, func(a, b store.DerivedObjectSpec) int {
		return strings.Compare(string(a.Kind)+"\x00"+a.Type+"\x00"+a.Property,
			string(b.Kind)+"\x00"+b.Type+"\x00"+b.Property)
	})
	return specs
}

// LoadStaticIndexSpecs parses and validates a complete data-entry config before
// deriving specs. Deprecated syntax is read through the same in-memory
// migration as the server. An error yields no partial desired set:
// reconciliation treats absence as permission to drop owned indexes.
func LoadStaticIndexSpecs(data []byte, meta *metamodel.Metamodel) ([]store.DerivedObjectSpec, error) {
	migrated, err := migration.MigrateBytes(dataentryconfig.ConfigFile, data, migration.FileTypeDataEntry, nil)
	if err != nil {
		return nil, err
	}
	data = migrated.Data
	var cfg dataentryconfig.Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	if err := dataentryconfig.ValidateConfig(data, &cfg, meta); err != nil {
		return nil, err
	}
	// A next-action condition that does not compile is a load error on the
	// server (projectsetup), so the desired set must be computed from the
	// same gate here: `rela db reconcile` reading a config the server would
	// refuse must not converge to an index shape the server never derives.
	if _, problems := conditionlint.CompileNextActions(&cfg, meta); len(problems) > 0 {
		return nil, fmt.Errorf("next-action condition: %s", problems[0])
	}
	return StaticIndexSpecs(&cfg, meta), nil
}

// PushdownPrefilters returns the store-evaluable pre-filter subset. The caller
// must still run every filter through the metamodel-aware evaluator.
func PushdownPrefilters(filters []*filter.Filter, meta *metamodel.Metamodel, types []string) []store.PropPredicate {
	if len(types) == 0 || meta == nil {
		return nil
	}
	var pushed []store.PropPredicate
	for _, f := range filters {
		if f.IsGlob || f.Operator != filter.OpEqual || !stringComparableOnEveryType(meta, types, f.Property) ||
			dateOnAnyType(meta, types, f.Property) {

			continue
		}
		pushed = append(pushed, store.PropPredicate{
			Property: f.Property, Op: store.PropEqual, Value: f.Value, Scalar: f.Value != "",
		})
	}
	return pushed
}

// dateOnAnyType reports whether prop is a date or datetime on any listed
// type. The Go pass compares those as instants: "2026-11-16" equals a stored
// time.Time or "2026-11-16T00:00:00Z", and a custom `format:` parses too. The
// store compares the stored text, so an equality pre-filter would drop rows
// the Go pass keeps (TKT-08ZI5XN). Exact date pushdown waits for canonical
// date storage (TKT-4Z2BIRG).
func dateOnAnyType(meta *metamodel.Metamodel, types []string, prop string) bool {
	for _, typ := range types {
		def, ok := meta.GetEntityDef(typ)
		if !ok {
			continue
		}
		switch def.Properties[prop].Type {
		case metamodel.PropertyTypeDate, metamodel.PropertyTypeDatetime:
			return true
		}
	}
	return false
}

// stringComparableOnEveryType reports whether prop is, on every listed type,
// a scalar whose stored form is a string compared byte-for-byte: string,
// enum, date, datetime, or a custom type (an enum declared under `types:`).
// Integers and booleans are excluded — their string form is not their order —
// as are lists.
//
// This is also the mandatory gate for the ORDERED store predicates
// ([store.PropGreaterEqual] / [store.PropLessEqual]). The store compares
// byte-wise and cannot consult the metamodel, so it cannot tell a date from
// an integer; a caller that emits an ordered predicate without checking here
// would push `"10" < "9"` and silently return the wrong rows.
//
// Checking here is what turns a bad ordered comparison into a CONFIG-LOAD
// error naming the property, rather than a query that quietly matches
// nothing. The store's own list/empty refusal is a parity guard for values
// whose shape contradicts their declaration (legacy rows, imports), not a
// substitute for this one.
func stringComparableOnEveryType(meta *metamodel.Metamodel, types []string, prop string) bool {
	return declaredOnEveryType(meta, types, prop, false)
}

// stringListOnEveryType is the list twin of stringComparableOnEveryType: the
// property must be a LIST of strings on every type, so a membership predicate
// compares element text the same way the Go pass does.
func stringListOnEveryType(meta *metamodel.Metamodel, types []string, prop string) bool {
	return declaredOnEveryType(meta, types, prop, true)
}

func declaredOnEveryType(meta *metamodel.Metamodel, types []string, prop string, list bool) bool {
	if len(types) == 0 {
		return false
	}
	for _, typ := range types {
		def, ok := meta.GetEntityDef(typ)
		if !ok {
			return false
		}
		pd, ok := def.Properties[prop]
		if !ok || pd.List != list || pd.Rollup != nil {
			return false
		}
		// A list must be a list of plain strings; a scalar may be any
		// string-shaped type the store compares byte-for-byte.
		if list && pd.Type != metamodel.PropertyTypeString {
			return false
		}
		if !list && !StringShaped(meta, pd) {
			return false
		}
	}
	return true
}

// StringShaped reports whether a scalar property's stored value is a string
// whose byte order IS its order. See [metamodel.Metamodel.StringShaped], the
// one definition the pushdown planners and traversal validation share.
func StringShaped(meta *metamodel.Metamodel, pd metamodel.PropertyDef) bool {
	return metamodel.StringShaped(meta, pd)
}

// DeclaredValues returns the declared order of property's values when it is
// enum-shaped, or nil when it compares byte-wise.
//
// An inline `values:` list wins over a custom type's, matching buildEnumIndex
// on the Go sort path — the two must agree or a ranked query and the Go
// comparator order the same rows differently.
func DeclaredValues(meta *metamodel.Metamodel, def *metamodel.EntityDef, property string) []string {
	if meta == nil || def == nil {
		return nil
	}
	pd, ok := def.Properties[property]
	if !ok || pd.List {
		return nil
	}
	if len(pd.Values) > 0 {
		return slices.Clone(pd.Values)
	}
	if ct, ok := meta.Types[pd.Type]; ok && len(ct.Values) > 0 {
		return slices.Clone(ct.Values)
	}
	return nil
}

// orderValuesKey renders per-key declared orders into a dedup-map key. The
// separators cannot occur in a schema value, so two different orders cannot
// encode to the same string.
func orderValuesKey(values [][]string) string {
	if len(values) == 0 {
		return ""
	}
	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, strings.Join(v, "\x00"))
	}
	return strings.Join(parts, "\x01")
}

// StaticIndexSpecs derives one composite index per canonical static query
// shape. Query literal values are deliberately absent from the spec.
func StaticIndexSpecs(cfg *dataentryconfig.Config, meta *metamodel.Metamodel) []store.DerivedObjectSpec {
	if cfg == nil || meta == nil {
		return nil
	}
	var ev *predicatefns.Evaluator
	byKey := make(map[string]store.DerivedObjectSpec)
	for _, q := range staticQueries(cfg) {
		sq := searchparser.ParseQuery(q.query)
		if len(sq.ParseErrors) != 0 || len(sq.EntityTypes) != 1 || sq.HasFreeText() {
			continue
		}
		if q.condition != "" && ev == nil {
			ev = predicatefns.NewEvaluator(meta)
		}
		props := staticIndexProps(sq, q.condition, meta, ev)
		if len(props) == 0 {
			continue
		}
		spec := store.DerivedObjectSpec{Kind: store.DerivedQueryIndex, Type: sq.EntityTypes[0], Properties: props}
		byKey[spec.Type+"\x00"+strings.Join(props, "\x00")] = spec
	}
	for _, list := range listShapes(cfg, meta) {
		// The evaluator is shared with the next-action condition path above
		// and built lazily, since most configs declare neither.
		if ev == nil && listDeclaresQueryScope(list, meta) {
			ev = predicatefns.NewEvaluator(meta)
		}
		spec, ok := listIndexSpec(list, meta, ev)
		if !ok {
			continue
		}
		// The declared value order is part of the key, not just the sort
		// property: two lists ordering one enum differently need two
		// indexes, and without this they collide here and one is silently
		// discarded — leaving the other list to seq-scan forever.
		byKey[string(spec.Kind)+"\x00"+spec.Type+"\x00"+strings.Join(spec.Properties, "\x00")+
			"\x01"+strings.Join(spec.OrderBy, "\x00")+
			"\x02"+orderValuesKey(spec.OrderValues)] = spec
	}
	for _, ts := range scopeTraversalSpecs(meta) {
		byKey[traversalSpecKey(ts)] = ts
	}
	for _, ts := range conditionTraversalSpecs(cfg, meta) {
		byKey[traversalSpecKey(ts)] = ts
	}
	keys := make([]string, 0, len(byKey))
	for key := range byKey {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	out := make([]store.DerivedObjectSpec, 0, len(keys))
	for _, key := range keys {
		out = append(out, byKey[key])
	}
	return out
}

// listShapes returns every list-shaped page the SPA requests from the list
// endpoint: each `lists:` entry, plus one synthetic list per navigation
// `entities:` entry (TKT-PEKL8L).
//
// A list with several entity_types yields one shape per row type, since
// each type is queried on its own.
//
// A nav entry sends the same request a list with its type, scope and sort
// sends, so it derives the same index through the same [listIndexSpec] — and
// through the same evaluator initialisation and dedupe key, which a separate
// loop would have to copy. Its sort is the EFFECTIVE one
// ([dataentryconfig.EffectiveNavSort]), the order the sidebar actually
// requests; the entry's own `sort:` alone would miss the type's default_sort.
func listShapes(cfg *dataentryconfig.Config, meta *metamodel.Metamodel) []dataentryconfig.List {
	out := make([]dataentryconfig.List, 0, len(cfg.Lists))
	for _, list := range cfg.Lists {
		for _, t := range list.RowTypes() {
			shape := list
			shape.EntityType, shape.ListTypes = t, dataentryconfig.ListTypes{}
			out = append(out, shape)
		}
	}
	for _, nav := range dataentryconfig.AllNavEntitiesEntries(cfg) {
		out = append(out, dataentryconfig.List{
			EntityType: nav.Entities,
			QueryScope: nav.QueryScope,
			Sort:       dataentryconfig.EffectiveNavSort(nav, meta),
		})
	}
	return out
}

// staticQuery is one operator-declared query and, for a next-action source,
// the condition that is pushed down beside it at runtime. The two are ANDed
// by the store, so they share ONE composite index — the same shape the
// runtime pushdown (httpapi's executeQuery with the condition prefilters
// appended) actually probes.
type staticQuery struct{ query, condition string }

// staticQueries collects every query shape the config declares statically.
func staticQueries(cfg *dataentryconfig.Config) []staticQuery {
	var queries []staticQuery
	for _, dash := range cfg.AllDashboards() {
		for _, card := range dash.Config.Cards {
			queries = append(queries, staticQuery{query: card.Query})
		}
	}
	for _, src := range cfg.NextActions {
		if src.Query != "" {
			queries = append(queries, staticQuery{query: src.Query, condition: src.Condition})
		}
		for _, offer := range src.Actions {
			if offer.PickOne != nil {
				queries = append(queries, staticQuery{query: offer.PickOne.Query})
			}
		}
	}
	return queries
}

// staticIndexProps returns the sorted, deduplicated index columns for one
// static query: the query's scalar pushdown properties plus, when a condition
// is present, its scalar pushdown properties ([ConditionIndexProperties]).
//
// A condition that does not compile contributes nothing. Every production
// entry point ([LoadStaticIndexSpecs], and the server's own load) has
// already refused such a config through conditionlint, so this branch is
// reachable only from a caller building a Config in code; skipping keeps it
// non-destructive there rather than pretending to a guarantee.
func staticIndexProps(
	sq *searchparser.SearchQuery, condition string, meta *metamodel.Metamodel, ev *predicatefns.Evaluator,
) []string {
	pushed := PushdownPrefilters(sq.PropertyFilters, meta, sq.EntityTypes)
	props := make([]string, 0, len(pushed))
	for _, p := range pushed {
		if p.Scalar {
			props = append(props, p.Property)
		}
	}
	if condition != "" && ev != nil {
		prog, err := ev.CompileWithCurrentUser(sq.EntityTypes[0], condition)
		if err != nil {
			slog.Warn("queryplan: next-action condition skipped for index derivation",
				"type", sq.EntityTypes[0], "error", err)
		} else {
			props = append(props, ConditionIndexProperties(prog, meta, sq.EntityTypes)...)
		}
	}
	slices.Sort(props)
	return slices.Compact(props)
}

// ConditionPrefilters returns the store-evaluable pre-filter subset of a
// compiled predicate condition, resolving the current user's identity to
// a literal.
//
// It is the predicate-path twin of [PushdownPrefilters] and carries the
// identical contract: the returned predicates are a PRE-FILTER only, and
// the caller must still evaluate the whole program in Go. The store may
// remove rows the Go pass would also have removed — never more.
//
// Soundness rests on two independent gates:
//
//   - [predicate.Program.ConstEqualities] restricts the shape to
//     top-level ANDed equalities against a request-constant (a literal,
//     current_user.id, or the is_current_user / has_current_user sugar),
//     so a pushed predicate can never contradict the program.
//   - The metamodel gate (shared with the filter path) restricts it to
//     declared string properties — scalar for an equality, list-of-string
//     for a membership — so the store's string-form comparison cannot
//     disagree with the metamodel-aware Go pass on a typed value.
//
// A membership (`has_current_user(entity.watchers)`) lowers to a
// NON-scalar [store.PropEqual], which every backend already defines as
// "some element equals" for a list value (the multi-select rule pinned by
// storetest's Props_value_shapes). It needs no new store operator, but it
// is not indexable by the derived static-query index, which covers scalar
// text only — see [ConditionIndexProperties].
//
// The metamodel gate is the one [PushdownPrefilters] uses, so enum-typed
// (custom-type) properties are not pushed from either path even though the
// predicate compiler treats them as strings. Widening that gate is a
// shared decision for both pushdowns, not one to take here alone.
//
// `identity` is the current user's query identity (see
// predicatefns.QueryIdentity.ID). An EMPTY identity pushes nothing
// rather than an empty-string equality: an unidentified request must not
// silently pre-filter to the rows whose property is unset. The Go pass
// fails that request closed on its own; this must not quietly answer it
// first.
func ConditionPrefilters(
	prog *predicate.Program, meta *metamodel.Metamodel, types []string, identity string,
) []store.PropPredicate {
	var pushed []store.PropPredicate
	for _, eq := range conditionEqualities(prog, meta, types) {
		value := eq.Value
		if eq.FromVar != "" {
			if identity == "" {
				continue
			}
			value = identity
		}
		// Scalar opts into the indexable string-only comparison; a
		// membership must keep the store's list reading. An empty value
		// cannot reach here — an empty identity continued above and an
		// empty literal is refused by ConstEqualities — so "is empty" is
		// never what this predicate means.
		pushed = append(pushed, store.PropPredicate{
			Property: eq.Attribute, Op: store.PropEqual, Value: value, Scalar: !eq.List,
		})
	}
	return pushed
}

// ConditionIndexProperties returns the properties of a compiled condition
// that [ConditionPrefilters] would push as SCALAR equalities — the shape
// the derived static-query index covers — regardless of what the identity
// resolves to at request time.
//
// It is the index-inference half of the eligibility decision
// ConditionPrefilters makes at runtime, and the two must not drift: an
// index derived for a predicate that is never pushed is dead weight, and
// a pushed predicate with no index is a sequential scan the operator was
// promised would not happen. Both call conditionEqualities, so they
// cannot disagree about which conjuncts qualify. Memberships are
// excluded here because the composite btree over `properties ->> p` does
// not serve a jsonb containment probe.
func ConditionIndexProperties(prog *predicate.Program, meta *metamodel.Metamodel, types []string) []string {
	var props []string
	for _, eq := range conditionEqualities(prog, meta, types) {
		if eq.List {
			continue
		}
		props = append(props, eq.Attribute)
	}
	return props
}

// conditionEqualities is the shared eligibility core: the program's
// request-constant equalities that ALSO pass the metamodel gate for every
// type they will be evaluated against. Only the identity field of
// current_user resolves — `tool` is deliberately not pushable: it is
// diagnostic, never an authorization or membership input (see
// internal/affordances), and pushing it would invite exactly that use.
func conditionEqualities(
	prog *predicate.Program, meta *metamodel.Metamodel, types []string,
) []predicate.ConstEquality {
	if prog == nil || meta == nil || len(types) == 0 {
		return nil
	}
	var out []predicate.ConstEquality
	for _, eq := range prog.ConstEqualities(predicatefns.CurrentUserPrefilterSpec()) {
		if eq.FromVar != "" && eq.FromVar != predicatefns.FieldCurrentUserID {
			continue
		}
		if eq.List {
			if !stringListOnEveryType(meta, types, eq.Attribute) {
				continue
			}
		} else if !stringComparableOnEveryType(meta, types, eq.Attribute) {
			continue
		}
		out = append(out, eq)
	}
	return out
}

// listDeclaresQueryScope reports whether a list's page would carry scope
// conjuncts, so the caller can avoid building an evaluator for the common
// config that declares no scopes at all.
//
// Deliberately cheap and approximate in the SAFE direction: it may say yes
// for a list whose scope contributes no columns (costing one unused
// evaluator), never no for one that would.
func listDeclaresQueryScope(list dataentryconfig.List, meta *metamodel.Metamodel) bool {
	if list.QueryScope == metamodel.AllQueryScopeName {
		return false
	}
	def, ok := meta.GetEntityDef(list.EntityType)
	return ok && len(def.QueryScopes) > 0
}

// listScopeIndexProperties returns the index columns a list's query scope
// contributes: the scalar equalities the runtime would push alongside the
// list's own filters.
//
// Resolution mirrors the runtime's exactly, and the two must agree or the
// derived index describes a query nobody issues:
//
//   - no `query_scope:` → the type's `default`, if it declares one
//   - `query_scope: all` → no predicate (the implicit scope that withdraws
//     the default), so no columns
//   - any other name → that scope, or nothing if the type does not declare
//     it (a config the loader already refuses; contributing nothing here
//     keeps this non-destructive for a Config built in code)
//
// A scope that does not compile contributes nothing, on the same terms
// [staticIndexProps] documents for a next-action condition.
func listScopeIndexProperties(
	list dataentryconfig.List, meta *metamodel.Metamodel, ev *predicatefns.Evaluator,
) []string {
	if ev == nil {
		return nil
	}
	def, ok := meta.GetEntityDef(list.EntityType)
	if !ok {
		return nil
	}
	name := list.QueryScope
	if name == metamodel.AllQueryScopeName {
		return nil
	}
	if name == "" {
		name = metamodel.DefaultQueryScopeName
	}
	source, ok := def.QueryScopes[name]
	if !ok || source == "" {
		return nil
	}
	prog, err := ev.CompileWithCurrentUser(list.EntityType, source)
	if err != nil {
		slog.Warn("queryplan: query scope skipped for index derivation",
			"type", list.EntityType, "scope", name, "error", err)
		return nil
	}
	return ConditionIndexProperties(prog, meta, []string{list.EntityType})
}

// listIndexSpec derives the index a list's default page uses: its static
// equality filters and its query scope's pushable equalities (any order),
// then its sort keys (in order), all string-shaped on the list's type. A list
// with no sort has no spec — the id-ordered page is served by the fixed
// (type, id) index — and a list whose filters or sort keys the store cannot
// evaluate byte-for-byte (see StringShaped) has none either, because such a
// page never pushes down.
//
// # Why the scope participates (TKT-EVR2TU, AC11)
//
// A query scope contributes conjuncts to EVERY page of its type, exactly as a
// static filter does — the default arrives without the list naming it. Leaving
// it out of the derivation is the drift [ConditionIndexProperties] warns
// about, in its costlier direction: the index is built for a narrower shape
// than the query actually probes, so the page scans. Nothing fails and no test
// goes red; the operator was simply promised an index that does not serve
// their query.
//
// `mijn: "is_current_user(entity.toegewezen_aan)"` is the sharp case. It
// lowers fully, so it derives a real column, and getting it wrong is a
// sequential scan on the most-used list shape there is.
//
// Only the PUSHABLE part participates, via the same conditionEqualities core
// the runtime pushdown uses — so a scope whose conjuncts are Go-side
// post-filters (`~=`, ordered comparison, disjunction) contributes no columns,
// which is correct: the store never sees them.
func listIndexSpec(
	list dataentryconfig.List, meta *metamodel.Metamodel, ev *predicatefns.Evaluator,
) (store.DerivedObjectSpec, bool) {
	if len(list.Sort) == 0 {
		return store.DerivedObjectSpec{}, false
	}
	def, ok := meta.GetEntityDef(list.EntityType)
	if !ok {
		return store.DerivedObjectSpec{}, false
	}
	shaped := func(prop string) bool {
		pd, ok := def.Properties[prop]
		return ok && StringShaped(meta, pd)
	}
	var props []string
	for _, f := range list.Filters {
		if f.Operator != "=" && f.Operator != "==" {
			continue // only equality is pushed; the page is not indexable on it
		}
		if !shaped(f.Property) {
			return store.DerivedObjectSpec{}, false
		}
		props = append(props, f.Property)
	}
	// A scope column that is not string-shaped is SKIPPED rather than
	// disqualifying the whole spec, unlike an unshaped static filter above.
	// The filter is part of the list's declared shape, so an unusable one
	// means the page does not push down at all; the scope merely adds
	// conjuncts, and the ones that do lower still deserve their columns.
	for _, prop := range listScopeIndexProperties(list, meta, ev) {
		if shaped(prop) {
			props = append(props, prop)
		}
	}
	slices.Sort(props)
	props = slices.Compact(props)
	order := make([]string, 0, len(list.Sort))
	values := make([][]string, 0, len(list.Sort))
	ranked := false
	for _, s := range list.Sort {
		if !shaped(s.Property) {
			return store.DerivedObjectSpec{}, false
		}
		order = append(order, s.Property)
		declared := DeclaredValues(meta, def, s.Property)
		values = append(values, declared)
		ranked = ranked || len(declared) > 0
	}
	if !ranked {
		// Belt and braces: a backend's index name must already ignore empty
		// value lists, and pgstore's does, so an unranked spec hashes the same
		// with nil or with per-key empties. Nilling it keeps the spec itself
		// comparable to one built before ranking existed, which is what the
		// dedup key and any equality assertion see.
		values = nil
	}
	return store.DerivedObjectSpec{
		Kind: store.DerivedListIndex, Type: list.EntityType,
		Properties: props, OrderBy: order, OrderValues: values,
	}, true
}
