package dataentryconfig

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// Query is one entry of `queries:`: a named, server-owned selection of
// entities that apps read by name. rela applies all of it on the read
// (the condition, the static filters, the query scope and the declared
// params), so every client and every subscription of one query and one set
// of params sees the same rows. Presentation (columns, lenses, grouping)
// belongs to the app that shows the query, not here.
//
// A query is presentation, not authorization, like a list's `condition:`:
// ACL and field visibility still apply to every read.
type Query struct {
	// EntityType is the type the query reads. It is empty when the query
	// reads several; see EntityTypes.
	EntityType string `yaml:"entity_type,omitempty" json:"entity_type,omitempty"`
	// EntityTypes replaces `entity_type`. An abstract type stands for its
	// variants. After load it holds two or more concrete types, or is empty:
	// a set that expands to one type becomes the EntityType.
	EntityTypes []string `yaml:"entity_types,omitempty" json:"entity_types,omitempty"`
	// Where is a condition expression over the entity, in the dialect of a
	// list's `condition:`. Empty: no condition.
	Where string `yaml:"where,omitempty" json:"-"`
	// Filters are static property filters, as a list's `filters:`.
	Filters []FilterConfig `yaml:"filters,omitempty" json:"-"`
	// QueryScope names one of the type's `query_scopes:`, applied always.
	QueryScope string `yaml:"query_scope,omitempty" json:"-"`
	// Sort is the default order.
	Sort []SortSpec `yaml:"sort,omitempty" json:"sort,omitempty"`
	// Marks are named conditions over the entity. A boolean param may switch
	// one on, and an app may name one to give a row a tone.
	Marks map[string]string `yaml:"marks,omitempty" json:"-"`
	// Params are the only request parameters the query accepts besides
	// paging and its anchors.
	Params map[string]QueryParam `yaml:"params,omitempty" json:"params,omitempty"`
	// Facets are the properties an app may group the rows by.
	Facets []string `yaml:"facets,omitempty" json:"facets,omitempty"`
	// Anchors are the relations an app may narrow the query by, to the rows
	// related to one context entity.
	Anchors []QueryAnchor `yaml:"anchors,omitempty" json:"anchors,omitempty"`
}

// QueryParam is one declared parameter of a [Query]. Exactly one of
// Property, Mark, QueryScope and Relation is set. A property param takes
// values of the property; a mark or query scope param is a boolean that
// switches the mark or scope on. A relation param takes ids of related items
// and keeps the rows linked to one of them over Relation; Direction is the
// side of the row, as on a [QueryAnchor].
type QueryParam struct {
	Property   string    `yaml:"property,omitempty" json:"property,omitempty"`
	Mark       string    `yaml:"mark,omitempty" json:"mark,omitempty"`
	QueryScope string    `yaml:"query_scope,omitempty" json:"query_scope,omitempty"`
	Relation   string    `yaml:"relation,omitempty" json:"relation,omitempty"`
	Direction  Direction `yaml:"direction,omitempty" json:"direction,omitempty"`
}

// The kinds of a [QueryParam].
const (
	QueryParamProperty   = "property"
	QueryParamMark       = "mark"
	QueryParamQueryScope = "query_scope"
	QueryParamRelation   = "relation"
)

// Kind is one of the QueryParam* kinds, or "" when no field is set. Config
// load refuses a param without exactly one kind.
func (p QueryParam) Kind() string {
	switch {
	case p.Relation != "":
		return QueryParamRelation
	case p.Property != "":
		return QueryParamProperty
	case p.Mark != "":
		return QueryParamMark
	case p.QueryScope != "":
		return QueryParamQueryScope
	default:
		return ""
	}
}

// Anchor is the relation of a relation param as a [QueryAnchor], so the
// checks and the read of an anchor apply to it.
func (p QueryParam) Anchor() QueryAnchor {
	return QueryAnchor{Relation: p.Relation, Direction: p.Direction}
}

// QueryAnchor is one relation a [Query] may be narrowed by.
type QueryAnchor struct {
	Relation  string    `yaml:"relation" json:"relation"`
	Direction Direction `yaml:"direction,omitempty" json:"direction,omitempty"`
}

// queryNamePattern is the grammar of a query, mark or param name: it
// appears in request parameters, so it stays plain.
var queryNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// maxQueryTypes caps the types of one query, since a read of it runs once per
// type.
const maxQueryTypes = 20

// IsMultiType reports whether the query reads several entity types.
func (q Query) IsMultiType() bool { return len(q.EntityTypes) > 1 }

// RowTypes returns the entity types the query reads.
func (q Query) RowTypes() []string {
	if q.IsMultiType() {
		return slices.Clone(q.EntityTypes)
	}
	return []string{q.EntityType}
}

// SharesProperty reports whether every type of q declares prop alike and
// stores it, as [List.SharesProperty] does for a list.
func (q Query) SharesProperty(meta *metamodel.Metamodel, prop string) bool {
	return typesShareProperty(meta, q.RowTypes(), prop)
}

// ConditionID is the id a condition of q compiles under for rows of
// entityType, given the condition's own id: the query's name, or
// [QueryMarkConditionID]. A query with one type compiles under id itself.
func (q Query) ConditionID(id, entityType string) string {
	if q.IsMultiType() {
		return ListConditionID(id, entityType)
	}
	return id
}

// QueryMarkConditionID is the condition id of mark of query. Neither name can
// hold a slash or colon ([queryNamePattern]), so ids stay unambiguous.
func QueryMarkConditionID(query, mark string) string { return query + "/" + mark }

// QuerySection is the `queries:` block.
func (c *Config) QuerySection() map[string]Query { return c.Queries }

// validateQueries settles the types and anchor directions of each query in
// cfg and checks `queries:` against the metamodel.
func validateQueries(cfg *Config, meta *metamodel.Metamodel) []string {
	errs := make([]string, 0, len(cfg.Queries))
	for _, name := range slices.Sorted(maps.Keys(cfg.Queries)) {
		q, err := settleQuery(cfg.Queries[name], meta)
		if err != "" {
			errs = append(errs, fmt.Sprintf("queries[%s]: %s", name, err))
			continue
		}
		cfg.Queries[name] = q
		errs = append(errs, validateQuery(name, q, meta)...)
	}
	return errs
}

// settleQuery expands the abstract names in `entity_types`, makes a set of one
// type the query's `entity_type`, and fills in each anchor direction that the
// types leave no doubt about. It returns what is wrong with the types, if
// anything.
func settleQuery(q Query, meta *metamodel.Metamodel) (settled Query, problem string) {
	if q.EntityTypes != nil {
		if q.EntityType != "" {
			return q, "sets both entity_type and entity_types; use one"
		}
		if dup := duplicateListType(meta, q.EntityTypes); dup != "" {
			return q, fmt.Sprintf("entity_types names %q more than once (directly or through an abstract type)", dup)
		}
		switch types := metamodel.ExpandTypeNames(meta, q.EntityTypes); {
		case len(types) == 0:
			return q, "entity_types is empty"
		case len(types) > maxQueryTypes:
			return q, fmt.Sprintf("entity_types gives %d types; the limit is %d", len(types), maxQueryTypes)
		case len(types) == 1:
			q.EntityType, q.EntityTypes = types[0], nil
		default:
			q.EntityTypes = types
		}
	}
	q.Anchors = slices.Clone(q.Anchors)
	for i, a := range q.Anchors {
		if a.Direction == "" {
			q.Anchors[i].Direction = anchorDirection(q.RowTypes(), a.Relation, meta)
		}
	}
	q.Params = maps.Clone(q.Params)
	for name, p := range q.Params {
		if p.Relation != "" && p.Direction == "" {
			p.Direction = anchorDirection(q.RowTypes(), p.Relation, meta)
			q.Params[name] = p
		}
	}
	return q, ""
}

// anchorDirection is the one side of relation that every type is on, or ""
// when a type is on both sides or on none, or the types differ.
func anchorDirection(types []string, relation string, meta *metamodel.Metamodel) Direction {
	var dir Direction
	for _, t := range types {
		d, res := InferDirection(t, relation, meta)
		if res != DirectionResolved || dir != "" && d != dir {
			return ""
		}
		dir = d
	}
	return dir
}

// validateQuery returns the problems of query q. One type needs to declare a
// property the query names; several must declare it alike.
func validateQuery(name string, q Query, meta *metamodel.Metamodel) []string {
	prefix := fmt.Sprintf("queries[%s]", name)
	if !queryNamePattern.MatchString(name) {
		return []string{prefix + ": name must match " + queryNamePattern.String()}
	}
	defs := make([]namedDef, 0, len(q.RowTypes()))
	for _, t := range q.RowTypes() {
		def, ok := meta.GetEntityDef(t)
		if !ok {
			return []string{fmt.Sprintf("%s: unknown entity type %q", prefix, t)}
		}
		if _, canonical := meta.Entities[t]; !canonical {
			return []string{fmt.Sprintf("%s: %q is an alias; use the name of the entity type", prefix, t)}
		}
		defs = append(defs, namedDef{name: t, def: def})
	}
	var errs []string
	propErrs := func(at, p string) []string {
		if q.IsMultiType() {
			return sharedPropertyProblem(at, p, defs)
		}
		if _, ok := defs[0].def.Properties[p]; !ok {
			return []string{fmt.Sprintf("%s: unknown property %q", at, p)}
		}
		return nil
	}
	scopeErrs := func(at, scope string) []string {
		for _, d := range defs {
			if _, ok := d.def.QueryScopes[scope]; !ok {
				return []string{fmt.Sprintf("%s: unknown query_scope %q on %q", at, scope, d.name)}
			}
		}
		return nil
	}
	errs = append(errs, validateQueryFilters(prefix, q.Filters)...)
	for i, f := range q.Filters {
		errs = append(errs, propErrs(fmt.Sprintf("%s.filters[%d]", prefix, i), f.Property)...)
		if !validFilterOperators[f.Operator] {
			errs = append(errs, fmt.Sprintf("%s.filters[%d]: invalid operator %q (valid: %s)",
				prefix, i, f.Operator, joinMapKeys(validFilterOperators)))
		}
	}
	if q.QueryScope != "" {
		errs = append(errs, scopeErrs(prefix, q.QueryScope)...)
	}
	errs = append(errs, validateQuerySort(prefix, q.Sort, propErrs)...)
	errs = append(errs, validateQueryMarks(prefix, q.Marks)...)
	anchorErrs := func(at string, a QueryAnchor) []string { return validateAnchorTypes(at, q, a, meta) }
	errs = append(errs, validateQueryParams(prefix, q, propErrs, scopeErrs, anchorErrs)...)
	for i, f := range q.Facets {
		errs = append(errs, propErrs(fmt.Sprintf("%s.facets[%d]", prefix, i), f)...)
	}
	for i, a := range q.Anchors {
		errs = append(errs, validateAnchorTypes(fmt.Sprintf("%s.anchors[%d]", prefix, i), q, a, meta)...)
	}
	return errs
}

// validateAnchorTypes checks anchor a, or the relation of a relation param,
// against every type of q. It gives the problem of the first type that has
// one.
func validateAnchorTypes(at string, q Query, a QueryAnchor, meta *metamodel.Metamodel) []string {
	for _, t := range q.RowTypes() {
		if e := validateQueryAnchor(at, t, a, meta); e != nil {
			return e
		}
	}
	return nil
}

// validateQuerySort checks the default sort. propErrs checks one property
// against the types of the query.
func validateQuerySort(prefix string, sort []SortSpec, propErrs func(at, p string) []string) []string {
	var errs []string
	for i, s := range sort {
		if !isBuiltinSortField(s.Property) {
			errs = append(errs, propErrs(fmt.Sprintf("%s.sort[%d]", prefix, i), s.Property)...)
		}
		if !validSortDirections[s.Direction] {
			errs = append(errs, fmt.Sprintf("%s.sort[%d]: invalid direction %q (valid: asc, desc)", prefix, i, s.Direction))
		}
	}
	return errs
}

// validateQueryMarks checks the names of the marks and that each has a
// condition. Package conditionlint compiles the conditions.
func validateQueryMarks(prefix string, marks map[string]string) []string {
	var errs []string
	for _, m := range slices.Sorted(maps.Keys(marks)) {
		if !queryNamePattern.MatchString(m) {
			errs = append(errs, fmt.Sprintf("%s.marks[%s]: name must match %s", prefix, m, queryNamePattern))
		}
		if strings.TrimSpace(marks[m]) == "" {
			errs = append(errs, fmt.Sprintf("%s.marks[%s]: condition is required", prefix, m))
		}
	}
	return errs
}

// validateQueryFilters refuses static filters a read could not apply as
// written: one without a value, and a second one with the same property and
// operator, since a read carries one value per pair. `where:` expresses both.
func validateQueryFilters(prefix string, filters []FilterConfig) []string {
	var errs []string
	seen := map[[2]string]bool{}
	for i, f := range filters {
		op := f.Operator
		if op == "==" {
			op = "="
		}
		if strings.TrimSpace(f.Value) == "" {
			errs = append(errs, fmt.Sprintf("%s.filters[%d]: value is required; use where: to match an empty property", prefix, i))
		}
		if seen[[2]string{f.Property, op}] {
			errs = append(errs, fmt.Sprintf("%s.filters[%d]: a second %q filter on %q; use where: to combine them",
				prefix, i, f.Operator, f.Property))
		}
		seen[[2]string{f.Property, op}] = true
	}
	return errs
}

// validateQueryAnchor checks that the anchor's relation touches entityType on
// the side its direction names, so a narrowed read is not always empty. An
// anchor without a direction is one for which [settleQuery] found no side, or
// types on different sides.
func validateQueryAnchor(at, entityType string, a QueryAnchor, meta *metamodel.Metamodel) []string {
	def, ok := meta.GetRelationDef(a.Relation)
	if !ok {
		return []string{fmt.Sprintf("%s: unknown relation %q", at, a.Relation)}
	}
	if a.Direction != "" && a.Direction != DirectionIncoming && a.Direction != DirectionOutgoing {
		return []string{at + ": direction must be incoming or outgoing"}
	}
	if errs := CheckAmbiguousDirection(at, entityType, a.Relation, a.Direction, meta); errs != nil {
		return errs
	}
	dir := a.Direction
	if dir == "" {
		if _, res := InferDirection(entityType, a.Relation, meta); res == DirectionResolved {
			return []string{fmt.Sprintf("%s: the entity_types are not all on one side of relation %q; set direction",
				at, a.Relation)}
		}
		dir = DirectionOutgoing
	}
	side := def.From
	if dir.IsIncoming() {
		side = def.To
	}
	if !slices.Contains(side, entityType) {
		return []string{fmt.Sprintf("%s: relation %q has no %s side on %q", at, a.Relation, dir, entityType)}
	}
	return nil
}

// queryReservedParams are request parameters a query param may not shadow.
var queryReservedParams = []string{"page", "per_page", "sort", "via", "context", "world", "include", "q", "group_by"}

// validateQueryParams checks the params of q. propErrs, scopeErrs and
// anchorErrs check a property, a query scope and a relation against the types
// of q.
func validateQueryParams(
	prefix string, q Query, propErrs, scopeErrs func(at, name string) []string,
	anchorErrs func(at string, a QueryAnchor) []string,
) []string {
	var errs []string
	props := map[string]string{}
	for _, p := range slices.Sorted(maps.Keys(q.Params)) {
		pp := q.Params[p]
		at := fmt.Sprintf("%s.params[%s]", prefix, p)
		if !queryNamePattern.MatchString(p) || slices.Contains(queryReservedParams, p) {
			errs = append(errs, at+": name must match "+queryNamePattern.String()+" and not be reserved")
		}
		set := 0
		for _, s := range []string{pp.Property, pp.Mark, pp.QueryScope, pp.Relation} {
			if s != "" {
				set++
			}
		}
		if set != 1 {
			errs = append(errs, at+": set exactly one of property, mark, query_scope, relation")
			continue
		}
		if pp.Direction != "" && pp.Relation == "" {
			errs = append(errs, at+": direction belongs to a relation param")
			continue
		}
		switch pp.Kind() {
		case QueryParamRelation:
			errs = append(errs, anchorErrs(at, pp.Anchor())...)
		case QueryParamProperty:
			errs = append(errs, propErrs(at, pp.Property)...)
			if other, dup := props[pp.Property]; dup {
				errs = append(errs, fmt.Sprintf("%s: param %q already filters %q", at, other, pp.Property))
			}
			props[pp.Property] = p
		case QueryParamMark:
			if _, ok := q.Marks[pp.Mark]; !ok {
				errs = append(errs, fmt.Sprintf("%s: unknown mark %q", at, pp.Mark))
			}
		default:
			errs = append(errs, scopeErrs(at, pp.QueryScope)...)
			if q.QueryScope != "" {
				errs = append(errs, at+": a query with a fixed query_scope cannot take a query_scope param")
			}
		}
	}
	return errs
}

// isBuiltinSortField reports the sort names every type has besides its
// properties.
func isBuiltinSortField(p string) bool { return p == "id" || p == "modified" }
