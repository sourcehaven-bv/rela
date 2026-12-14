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
	// EntityType is the one type the query reads.
	EntityType string `yaml:"entity_type" json:"entity_type"`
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

// QueryParam is one declared parameter of a [Query]. Exactly one field is
// set. A property param takes values of the property; a mark or query
// scope param is a boolean that switches the mark or scope on.
type QueryParam struct {
	Property   string `yaml:"property,omitempty" json:"property,omitempty"`
	Mark       string `yaml:"mark,omitempty" json:"mark,omitempty"`
	QueryScope string `yaml:"query_scope,omitempty" json:"query_scope,omitempty"`
}

// Kind is "property", "mark" or "query_scope".
func (p QueryParam) Kind() string {
	switch {
	case p.Property != "":
		return "property"
	case p.Mark != "":
		return "mark"
	default:
		return "query_scope"
	}
}

// QueryAnchor is one relation a [Query] may be narrowed by.
type QueryAnchor struct {
	Relation  string    `yaml:"relation" json:"relation"`
	Direction Direction `yaml:"direction,omitempty" json:"direction,omitempty"`
}

// queryNamePattern is the grammar of a query, mark or param name: it
// appears in request parameters, so it stays plain.
var queryNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// QueryMarkConditionID is the condition id of mark of query.
func QueryMarkConditionID(query, mark string) string { return query + "/" + mark }

// QuerySection is the `queries:` block.
func (c *Config) QuerySection() map[string]Query { return c.Queries }

// validateQueries checks `queries:` against the metamodel.
func validateQueries(cfg *Config, meta *metamodel.Metamodel) []string {
	errs := make([]string, 0, len(cfg.Queries))
	for _, name := range slices.Sorted(maps.Keys(cfg.Queries)) {
		errs = append(errs, validateQuery(name, cfg.Queries[name], meta)...)
	}
	return errs
}

func validateQuery(name string, q Query, meta *metamodel.Metamodel) []string {
	prefix := fmt.Sprintf("queries[%s]", name)
	if !queryNamePattern.MatchString(name) {
		return []string{prefix + ": name must match " + queryNamePattern.String()}
	}
	def, ok := meta.GetEntityDef(q.EntityType)
	if !ok {
		return []string{fmt.Sprintf("%s: unknown entity type %q", prefix, q.EntityType)}
	}
	if _, canonical := meta.Entities[q.EntityType]; !canonical {
		return []string{fmt.Sprintf("%s: %q is an alias; use the name of the entity type", prefix, q.EntityType)}
	}
	var errs []string
	hasProp := func(p string) bool { _, ok := def.Properties[p]; return ok }
	errs = append(errs, validateQueryFilters(prefix, q.Filters)...)
	for i, f := range q.Filters {
		if !hasProp(f.Property) {
			errs = append(errs, fmt.Sprintf("%s.filters[%d]: unknown property %q", prefix, i, f.Property))
		}
		if !validFilterOperators[f.Operator] {
			errs = append(errs, fmt.Sprintf("%s.filters[%d]: invalid operator %q (valid: %s)",
				prefix, i, f.Operator, joinMapKeys(validFilterOperators)))
		}
	}
	if q.QueryScope != "" {
		if _, ok := def.QueryScopes[q.QueryScope]; !ok {
			errs = append(errs, fmt.Sprintf("%s: unknown query_scope %q", prefix, q.QueryScope))
		}
	}
	for i, s := range q.Sort {
		if !hasProp(s.Property) && !isBuiltinSortField(s.Property) {
			errs = append(errs, fmt.Sprintf("%s.sort[%d]: unknown property %q", prefix, i, s.Property))
		}
		if !validSortDirections[s.Direction] {
			errs = append(errs, fmt.Sprintf("%s.sort[%d]: invalid direction %q (valid: asc, desc)", prefix, i, s.Direction))
		}
	}
	for _, m := range slices.Sorted(maps.Keys(q.Marks)) {
		if !queryNamePattern.MatchString(m) {
			errs = append(errs, fmt.Sprintf("%s.marks[%s]: name must match %s", prefix, m, queryNamePattern))
		}
		if strings.TrimSpace(q.Marks[m]) == "" {
			errs = append(errs, fmt.Sprintf("%s.marks[%s]: condition is required", prefix, m))
		}
	}
	errs = append(errs, validateQueryParams(prefix, q, def, hasProp)...)
	for i, f := range q.Facets {
		if !hasProp(f) {
			errs = append(errs, fmt.Sprintf("%s.facets[%d]: unknown property %q", prefix, i, f))
		}
	}
	for i, a := range q.Anchors {
		errs = append(errs, validateQueryAnchor(fmt.Sprintf("%s.anchors[%d]", prefix, i), q.EntityType, a, meta)...)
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
// the side its direction names, so a narrowed read is not always empty.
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
		dir, _ = InferDirection(entityType, a.Relation, meta)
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

func validateQueryParams(prefix string, q Query, def *metamodel.EntityDef, hasProp func(string) bool) []string {
	var errs []string
	props := map[string]string{}
	for _, p := range slices.Sorted(maps.Keys(q.Params)) {
		pp := q.Params[p]
		at := fmt.Sprintf("%s.params[%s]", prefix, p)
		if !queryNamePattern.MatchString(p) || slices.Contains(queryReservedParams, p) {
			errs = append(errs, at+": name must match "+queryNamePattern.String()+" and not be reserved")
		}
		set := 0
		for _, s := range []string{pp.Property, pp.Mark, pp.QueryScope} {
			if s != "" {
				set++
			}
		}
		if set != 1 {
			errs = append(errs, at+": set exactly one of property, mark, query_scope")
			continue
		}
		switch pp.Kind() {
		case "property":
			if !hasProp(pp.Property) {
				errs = append(errs, fmt.Sprintf("%s: unknown property %q", at, pp.Property))
			}
			if other, dup := props[pp.Property]; dup {
				errs = append(errs, fmt.Sprintf("%s: param %q already filters %q", at, other, pp.Property))
			}
			props[pp.Property] = p
		case "mark":
			if _, ok := q.Marks[pp.Mark]; !ok {
				errs = append(errs, fmt.Sprintf("%s: unknown mark %q", at, pp.Mark))
			}
		default:
			if _, ok := def.QueryScopes[pp.QueryScope]; !ok {
				errs = append(errs, fmt.Sprintf("%s: unknown query_scope %q", at, pp.QueryScope))
			}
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
