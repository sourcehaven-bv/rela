package httpapi

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/filter"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// List filter and sort field gate (BUG-WJSYQT).
//
// A list filter or sort computes over the raw property values of every row
// the principal may read, before the served rows are redacted. On a property
// that `visible:` hides from the principal, the result would disclose the
// hidden value: `contains`, `lt` and `gt` recover it by binary search, and a
// sort orders rows by it. So a list request may filter or sort only on a
// property the principal sees on every row, and any other is refused with a
// 400 that names the property. Property names are configuration, not secrets,
// so naming one discloses nothing (root AGENTS.md).
//
// A property shown on some rows only (a `when:` grant, or a local role that
// hides it on the rows it applies to) is refused too. Evaluating such a
// filter on redacted rows instead would mean judging the field verdict of
// every row of the type before a page is cut, keeping a redacted copy of each
// row in step with the raw row the page returns, and keeping the store
// pushdown away from those requests. The static refusal costs no row reads,
// is the same on the Go path and in the pushdown, and fails closed. A role
// that needs to filter on the field gets an unconditional grant.
//
// Two narrowings stay outside the gate on purpose. Both are
// operator-authored config; the gate covers what the caller writes:
// `filter[]` and `sort`.
//
//   - A list's `condition:` judges the redacted row (see applyViewCondition),
//     and lowerViewCondition declines the store pushdown for a property not
//     visible on every row. A hidden value therefore cannot decide whether a
//     row appears, and the condition needs no gate. That redaction is the
//     protection; do not remove it as redundant.
//   - A query scope (`query_scope:` or the `?query_scope=` a caller picks from
//     the declared ones) compares stored values. That is the accepted channel
//     appbuild.QueryScopeVisibilityConflicts describes: the read gate runs
//     first, so the scope can only drop rows the reader may already read, and
//     the operator is warned at load for every declared scope. The caller
//     picks a scope by name but cannot change what it compares, so there is
//     no guess to confirm.
//
// The refusal must not depend on rows: the gate runs before the page scope,
// the free-text pass and the deny-all short cut, and its answer comes from
// the policy and the caller's own roles only. Otherwise the difference
// between a 400 and a 200 would itself say something about the data.

// errPropertyNotVisible marks a list filter or sort on a property the
// principal does not see on every row. Surfaced as HTTP 400
// property_not_visible by writeListPipelineError.
var errPropertyNotVisible = errors.New("property not visible")

// propertyNotVisibleError is the refusal gateListQuery returns. It says how
// the request used the property, so the 400 can tell a client whether it may
// drop that part of the request and read again.
type propertyNotVisibleError struct {
	use, property, entityType string
}

func (e *propertyNotVisibleError) Error() string {
	return fmt.Sprintf("%s: cannot %s on %q of %q, because it is hidden from you on some or all rows",
		errPropertyNotVisible, e.use, e.property, e.entityType)
}

// Is makes errors.Is(err, errPropertyNotVisible) hold for the refusal.
func (e *propertyNotVisibleError) Is(target error) bool { return target == errPropertyNotVisible }

// gatedListQuery is a list request's query parameters after gateListQuery
// checked every property they filter or sort on. The list pipeline's filter,
// sort, relation pass and store pushdown take this type rather than the raw
// map, so no list path can reach them with an unchecked query.
// TestGatedListQuery_BuiltOnlyByTheGate keeps the literal in this file.
type gatedListQuery struct {
	params map[string][]string
	// def is the listed type's schema, passed to gateListQuery by every
	// caller. An ordered filter on a date in the default format reads the
	// stored value through store.CalendarDay, as the pushed path does
	// (TKT-E647BLK).
	//
	// Nil: accepted for a type the schema does not declare; ordered
	// filters then compare the stored text.
	def *metamodel.EntityDef
	// isRelationKey is the classification the gate used to tell relation
	// filter keys from property keys. The filter, relation pass and pushdown
	// route keys with this same function, so a key the gate skipped as a
	// relation is never evaluated as a property.
	//
	// Nil: accepted — every key is a property key.
	isRelationKey func(string) bool
	// user is the caller's principal id that a `$user` filter value stands
	// for; empty when the caller is not identified.
	user string
	// now is the operation's read time (see internal/readtime), which
	// `$today`, `$now` and their offsets resolve against.
	now time.Time
	// reach narrows the read to these ids, as a page scope does: an entity
	// dashboard card sets it to the rows its anchor reaches, so the read
	// asks the store for those ids only (TKT-OF4O8PZ). Each id still passes
	// the read gate.
	//
	// Nil: accepted. The read is not narrowed.
	reach map[string]bool
	// budget limits the rows the Go path reads. The store path selects the
	// rows itself and does not use it.
	//
	// Nil: accepted. The number of rows is not limited.
	budget *rowBudget
	// texts answers the request's `q` for one type, from one search that all
	// types of the request share.
	//
	// Nil: accepted. The read runs its own search.
	texts typeTextSearch
	// relationTargets is what each relation filter value names, keyed by
	// its query key ([resolveRelationTargets]). The relation pass and the
	// pushdown both read it, so they decide id or title the same way.
	//
	// Nil: accepted. A relation key without an entry is judged as a title.
	relationTargets map[string]relationTarget
}

// relationTarget is what a relation filter value names (TKT-ZKPA1E). A
// value that is the id of an entity the principal is served, of a type the
// relation can reach, names that entity. Any other value is a display
// title, the deprecated form older URLs carry.
type relationTarget struct {
	// id is the served target's id; empty for a title value.
	id string
	// entityType and face are the served target's, set together with id.
	entityType string
	face       entity.Face
	// title is the display title to match when id is empty.
	title string
}

// fieldVisibility is what the list and search field gates need from the
// field verdict resolver: the live rule, and the rule for an as-of read.
type fieldVisibility interface {
	FieldVisibleOnEveryRow(ctx context.Context, entityType, property string) bool
	FieldValueVisibleOnEveryRow(ctx context.Context, entityType, property string) bool
}

// visibleForRead reports whether the reader on ctx sees property on every
// row of entityType under the rule this read redacts by: the historical
// rule on an as-of read, the live rule otherwise (BUG-BINAR2).
func visibleForRead(ctx context.Context, fields fieldVisibility, entityType, property string) bool {
	if affordances.IsHistoricalSubject(ctx) {
		return fields.FieldValueVisibleOnEveryRow(ctx, entityType, property)
	}
	return fields.FieldVisibleOnEveryRow(ctx, entityType, property)
}

// maxSortKeys caps the properties one read sorts on. Each key costs work per
// row, and PostgreSQL limits the expressions of one query.
const maxSortKeys = 100

// gateListQuery checks every property query filters or sorts on against
// fields and returns the checked query, or an errPropertyNotVisible error
// naming the first property the principal does not see on every row. A value
// that is not valid text is an errBadFilter, on every route that reads a list.
//
// isRelationKey identifies the filter keys the relation pass handles; those
// name a relation, not a property of typeName, and are not checked here.
func gateListQuery(
	ctx context.Context, fields fieldVisibility, isRelationKey func(string) bool,
	typeName string, def *metamodel.EntityDef, query map[string][]string,
) (gatedListQuery, error) {
	if err := queryTextError(query); err != nil {
		return gatedListQuery{}, fmt.Errorf("%w: %w", errBadFilter, err)
	}
	if n := len(parseSortParam(query)); n > maxSortKeys {
		return gatedListQuery{}, fmt.Errorf("%w: sort names %d properties; at most %d", errBadFilter, n, maxSortKeys)
	}
	for _, ref := range listQueryProperties(query, isRelationKey) {
		if !visibleForRead(ctx, fields, typeName, ref.property) {
			return gatedListQuery{}, &propertyNotVisibleError{
				use: ref.use, property: ref.property, entityType: typeName,
			}
		}
	}
	return gatedListQuery{
		params: query, isRelationKey: isRelationKey, user: filterUser(ctx), now: requestReadTime(ctx), def: def,
	}, nil
}

// filterUser is the principal id a `$user` filter value resolves to, or ""
// when ctx carries no identified caller.
func filterUser(ctx context.Context) string {
	user := principal.From(ctx).User
	if user == principal.Unknown {
		return ""
	}
	return user
}

// gateAppListQuery is gateListQuery with the app's field resolver and the
// relation-filter classification the list pipeline uses for typeName.
//
// The config's FilterControls are authoritative for that classification
// (RR-0HWAS0 / RR-B0JPPL): a relation filter applies only when a list or
// kanban control of this type configures it. Name-based GetRelationDef is
// only a fallback and only ever routes AWAY from properties, never toward
// relations without a control.
func gateAppListQuery(
	ctx context.Context, a *App, state *Schema, typeName string, query map[string][]string,
) (gatedListQuery, error) {
	isRelationKey := relationFilterClassifier(state.Meta, state.Cfg, typeName)
	def, _ := state.Meta.GetEntityDef(typeName)
	if def != nil {
		for _, ref := range listQueryProperties(query, isRelationKey) {
			if def.Properties[ref.property].Type == metamodel.PropertyTypeRows {
				return gatedListQuery{}, fmt.Errorf("%w: %q is a rows property and cannot be filtered or sorted on",
					errBadFilter, ref.property)
			}
		}
	}
	gated, err := gateListQuery(ctx, a.fieldResolver, isRelationKey, typeName, def, query)
	if err != nil {
		return gated, err
	}
	gated.relationTargets, err = resolveRelationTargets(ctx, a.visibleReader, state, typeName, gated)
	return gated, err
}

// resolveRelationTargets reads every `eq` and `ne` relation filter value of
// q as an id, in one batch through the read gate and the request's world. A
// served id whose type the relation reaches from typeName names that
// entity; any other value is a title. An unreadable id therefore filters
// exactly like a value that names nothing.
//
// It runs after the field gate. Any lookup fault, a gate error included, is
// errListLoad: reading it as "not served" would make `ne` admit every row.
func resolveRelationTargets(
	ctx context.Context, visible visibleReader, state *Schema, typeName string, q gatedListQuery,
) (map[string]relationTarget, error) {
	values, err := relationFilterValues(q)
	if err != nil || len(values) == 0 {
		return map[string]relationTarget{}, err
	}
	ids := make([]string, 0, len(values))
	for _, v := range values {
		ids = append(ids, v.value)
	}
	served, err := visible.servedIDsStrict(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("%w: relation filter target: %w", errListLoad, err)
	}
	out := make(map[string]relationTarget, len(values))
	for key, v := range values {
		h, ok := served[v.value]
		if ok && relationReaches(state, typeName, v.relation, h.Type) {
			out[key] = relationTarget{id: h.ID, entityType: h.Type, face: h.Face}
		} else {
			out[key] = relationTarget{title: v.value}
		}
	}
	return out, nil
}

// relationReaches reports whether a filter on relation, in the direction
// typeName's control reads it, can lead to an entity of targetType. It keeps
// a slug id that equals an old title value of another type in title mode.
func relationReaches(state *Schema, typeName, relation, targetType string) bool {
	def, ok := state.Meta.GetRelationDef(relation)
	if !ok {
		return false
	}
	if def.Symmetric {
		return slices.Contains(def.From, targetType) || slices.Contains(def.To, targetType)
	}
	direction, _ := state.Cfg.RelationFilterDirection(typeName, relation)
	if direction.IsIncoming() {
		return slices.Contains(def.From, targetType)
	}
	return slices.Contains(def.To, targetType)
}

// relationFilterValue is the relation and value of one relation filter key.
type relationFilterValue struct {
	relation, value string
}

// relationFilterValues returns the value of each `eq` and `ne` relation
// filter key of q, keyed by the query key. A key without a value constrains
// nothing and is left out. Other operators are left to the relation pass,
// which refuses them.
func relationFilterValues(q gatedListQuery) (map[string]relationFilterValue, error) {
	if q.isRelationKey == nil {
		return map[string]relationFilterValue{}, nil
	}
	out := make(map[string]relationFilterValue)
	for key, vals := range q.params {
		if !strings.HasPrefix(key, "filter[") {
			continue
		}
		fk, err := parseFilterKey(key)
		if err != nil || !q.isRelationKey(fk.property) || (fk.operator != "eq" && fk.operator != "ne") {
			continue
		}
		v, err := relationFilterValueOf(key, vals)
		if err != nil {
			return nil, err
		}
		if v != "" {
			out[key] = relationFilterValue{relation: fk.property, value: v}
		}
	}
	return out, nil
}

// relationFilterValueOf returns the one non-empty value given for a relation
// filter key, or "" when there is none. Two different values are
// errBadFilter: the filter matches one target, so keeping either would
// quietly drop the other.
func relationFilterValueOf(key string, vals []string) (string, error) {
	var v string
	for _, x := range vals {
		if x == "" || x == v {
			continue
		}
		if v != "" {
			return "", fmt.Errorf("%w: relation filter %q has more than one value", errBadFilter, key)
		}
		v = x
	}
	return v, nil
}

// listQueryProperty is one property a list query reads, and whether it
// filters or sorts on it.
type listQueryProperty struct {
	property string
	use      string
}

// listQueryProperties returns every property query filters or sorts on, with
// the parsers the filter, the relation pass and the pushdown use
// (parseFilterKey) and the sort uses (parseSortParam).
//
// A malformed filter key is skipped: applyV1Filters refuses it with a 400 and
// the pushdown declines it, so it never reaches a row. A virtual sort key
// (filter.IsVirtualSortProperty) orders by the entity id or modification
// time, which no `visible:` grant governs, and the pushdown never orders by
// it.
func listQueryProperties(query map[string][]string, isRelationKey func(string) bool) []listQueryProperty {
	var out []listQueryProperty
	for key := range query {
		if !strings.HasPrefix(key, "filter[") {
			continue
		}
		fk, err := parseFilterKey(key)
		if err != nil || (isRelationKey != nil && isRelationKey(fk.property)) {
			continue
		}
		out = append(out, listQueryProperty{property: fk.property, use: "filter"})
	}
	for _, spec := range parseSortParam(query) {
		if filter.IsVirtualSortProperty(spec.Property) {
			continue
		}
		out = append(out, listQueryProperty{property: spec.Property, use: "sort"})
	}
	for _, property := range groupByNames(query) {
		out = append(out, listQueryProperty{property: property, use: "group by"})
	}
	return out
}

// sidebarSkipLevel is the log level for a sidebar entry skipped because of
// err. A list refused for a hidden property is expected for some readers on
// every sidebar render, and the operator already got a load-time warning
// (warnListVisibilityConflicts), so it logs at DEBUG; any other cause stays a
// WARN.
func sidebarSkipLevel(err error) slog.Level {
	if errors.Is(err, errPropertyNotVisible) {
		return slog.LevelDebug
	}
	return slog.LevelWarn
}

// warnListVisibilityConflicts logs one warning per configured list that sorts,
// groups or filters on a property some role can hide with `visible:`. A
// reader whose roles do not show the property on every row is refused the
// list (see gateListQuery); a reader who also holds a role without a block
// that reads the type is not, because roles only add fields (BUG-Y5UF3K).
// The SPA reads a list again unsorted when only the sort is refused, but a
// refused filter or a sidebar count fails. The warning names the list, the
// property and the roles, so the operator finds the conflict at load rather
// than from a user report.
//
// Nil: accepted for cfg, meta and a non-declarative ACL — nothing to compare.
func warnListVisibilityConflicts(cfg *Config, meta *metamodel.Metamodel, aclImpl acl.ACL) {
	d, ok := aclImpl.(*acl.Declarative)
	if !ok || cfg == nil || meta == nil {
		return
	}
	for _, msg := range listVisibilityConflicts(cfg, meta, d.Policy()) {
		slog.Warn("data-entry config warning", "detail", msg)
	}
}

// configuredFieldUse is one place in the data-entry config that makes the SPA
// or the sidebar filter or sort a list read on a property.
type configuredFieldUse struct {
	surface    string // e.g. `list "tickets"`
	entityType string
	property   string
	// verb and effect say how the surface uses the property and what a
	// reader who does not see it gets.
	//
	// Empty: accepted. The surface sorts, groups or filters, and the reader
	// gets a 400.
	verb, effect string
}

// listVisibilityConflicts reports, sorted, every configured filter or sort on
// a declared property that a reader may be refused because the property is
// hidden from them (BUG-WJSYQT); [configuredFieldUses] lists the surfaces. A
// property is reported when a role that reads the type has a `visible:` block
// that does not grant it without `when:`, or when a client baseline leaves it
// out of its `visible:` or names it in `redact:`. It is pessimistic like
// appbuild.QueryScopeVisibilityConflicts: there is no principal at load, so it
// asks whether ANY role or client could be refused.
func listVisibilityConflicts(cfg *Config, meta *metamodel.Metamodel, policy *acl.Policy) []string {
	return fieldUseConflicts(configuredFieldUses(cfg, meta), meta, policy)
}

// fieldUseConflicts reports, sorted, the uses of a property that some role or
// client baseline hides.
func fieldUseConflicts(uses []configuredFieldUse, meta *metamodel.Metamodel, policy *acl.Policy) []string {
	if policy == nil {
		return nil
	}
	var out []string
	for _, use := range uses {
		def, ok := meta.GetEntityDef(use.entityType)
		if !ok {
			continue
		}
		if _, declared := def.Properties[use.property]; !declared {
			continue
		}
		verb := cmp.Or(use.verb, "sorts, groups or filters on")
		effect := cmp.Or(use.effect, "gets 400 property_not_visible there")
		if roles := rolesHidingField(policy, use.entityType, use.property); len(roles) > 0 {
			out = append(out, fmt.Sprintf(
				"%s %s %q, which role(s) %s can hide with `visible:`; "+
					"a reader who sees it only through those roles %s",
				use.surface, verb, use.property, strings.Join(roles, ", "), effect))
		}
		if baselines := baselinesHidingField(policy, use.entityType, use.property); len(baselines) > 0 {
			out = append(out, fmt.Sprintf(
				"%s %s %q, which client baseline(s) %s hide; "+
					"a client under those baselines %s",
				use.surface, verb, use.property, strings.Join(baselines, ", "), effect))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// configuredFieldUses returns every configured filter or sort on a property,
// on each surface that sends one to the list endpoint. Virtual sort keys and
// relation filter controls are left out: neither names a property.
func configuredFieldUses(cfg *Config, meta *metamodel.Metamodel) []configuredFieldUse {
	var uses []configuredFieldUse
	add := func(surface, entityType, property string) {
		if property != "" && !filter.IsVirtualSortProperty(property) {
			uses = append(uses, configuredFieldUse{surface: surface, entityType: entityType, property: property})
		}
	}
	for listID, list := range cfg.Lists {
		surface := fmt.Sprintf("list %q", listID)
		for _, property := range configuredListProperties(list) {
			for _, t := range list.RowTypes() {
				add(surface, t, property)
			}
		}
	}
	for kanbanID, kanban := range cfg.Kanbans {
		for _, control := range kanban.FilterControls {
			if control.Relation == "" {
				add(fmt.Sprintf("kanban %q", kanbanID), kanban.EntityType, control.Property)
			}
		}
	}
	for id, q := range cfg.Queries {
		uses = append(uses, queryFieldUses(id, q)...)
	}
	for calendarID, calendar := range cfg.Calendars {
		surface := fmt.Sprintf("calendar %q", calendarID)
		for _, source := range calendar.Sources {
			add(surface, source.EntityType, source.Date)
			for _, clause := range source.Where {
				if parsed, err := filter.Parse(clause); err == nil {
					add(surface, source.EntityType, parsed.Property)
				}
			}
		}
	}
	uses = append(uses, dashboardQueryFieldUses(cfg, meta)...)
	for _, nav := range dataentryconfig.AllNavEntitiesEntries(cfg) {
		for _, spec := range dataentryconfig.EffectiveNavSort(nav, meta) {
			add(fmt.Sprintf("sidebar entities %q", nav.Entities), nav.Entities, spec.Property)
		}
	}
	return uses
}

// queryFieldUses returns the properties query q, named id, reads from each of
// its types through its filters, params, facets and sort.
func queryFieldUses(id string, q dataentryconfig.Query) []configuredFieldUse {
	var uses []configuredFieldUse
	surface := fmt.Sprintf("query %q", id)
	add := func(property, verb, effect string) {
		if property == "" || filter.IsVirtualSortProperty(property) {
			return
		}
		for _, t := range q.RowTypes() {
			uses = append(uses, configuredFieldUse{
				surface: surface, entityType: t, property: property, verb: verb, effect: effect,
			})
		}
	}
	for _, f := range q.Filters {
		add(f.Property, "", "")
	}
	for _, p := range q.Params {
		add(p.Property, "", "")
	}
	for _, facet := range q.Facets {
		add(facet, "", "")
	}
	for _, s := range q.Sort {
		add(s.Property, "sorts by default on", "gets the rows in order of their id")
	}
	return uses
}

// warnQueryConditionConflicts logs one warning per property that the `where:`
// or a mark of a named query reads and some role or client baseline hides. A
// condition judges the redacted row, so such a reader gets other rows, not an
// error. It runs when the conditions compile: at start and on each reload.
func warnQueryConditionConflicts(fn ViewConditionFunc, s *Schema, aclImpl acl.ACL) {
	d, ok := aclImpl.(*acl.Declarative)
	if !ok || fn == nil || s == nil || s.Cfg == nil || s.Meta == nil {
		return
	}
	for _, msg := range fieldUseConflicts(queryConditionUses(fn, s), s.Meta, d.Policy()) {
		slog.Warn("data-entry config warning", "detail", msg)
	}
}

// queryConditionUses returns the properties the compiled conditions of every
// named query read.
func queryConditionUses(fn ViewConditionFunc, s *Schema) []configuredFieldUse {
	lookup, _ := fn(s.Cfg, s.Meta)
	if lookup == nil {
		return nil
	}
	var uses []configuredFieldUse
	for id, q := range s.Cfg.Queries {
		for _, t := range q.RowTypes() {
			add := func(kind, conditionID string) {
				m, ok := lookup(kind, q.ConditionID(conditionID, t))
				if !ok {
					return
				}
				attrs, ok := m.(conditionAttributes)
				if !ok {
					return
				}
				for _, property := range attrs.EntityAttributes() {
					uses = append(uses, configuredFieldUse{
						surface: fmt.Sprintf("query %q", id), entityType: t, property: property,
						verb: "selects rows by", effect: "gets the rows that match without its value",
					})
				}
			}
			add(viewKindQuery, id)
			for mark := range q.Marks {
				add(viewKindQueryMark, dataentryconfig.QueryMarkConditionID(id, mark))
			}
		}
	}
	return uses
}

// configuredListProperties returns the distinct properties a list's config
// sorts, groups or filters on, including its property filter controls.
// Virtual sort keys are left out.
func configuredListProperties(list dataentryconfig.List) []string {
	var props []string
	add := func(p string) {
		if p != "" && !filter.IsVirtualSortProperty(p) && !slices.Contains(props, p) {
			props = append(props, p)
		}
	}
	for _, s := range list.Sort {
		add(s.Property)
	}
	if list.GroupBy != nil {
		add(list.GroupBy.Property)
	}
	for _, f := range list.Filters {
		add(f.Property)
	}
	for _, control := range list.FilterControls {
		if control.Relation == "" {
			add(control.Property)
		}
	}
	return props
}

// rolesHidingField returns, sorted, the roles that read entityType and whose
// `visible:` block for it does not grant property without `when:`. Such a
// role hides the property on at least the rows it applies to. A role that
// does not read the type shows no rows of it, so it hides nothing.
func rolesHidingField(policy *acl.Policy, entityType, property string) []string {
	var roles []string
	for name, role := range policy.Roles {
		grants, declared := role.Visible[entityType]
		if !declared {
			continue
		}
		if faces, all := acl.ReadFaces(role.Widest(), entityType); !all && len(faces) == 0 {
			continue
		}
		if !slices.ContainsFunc(grants, func(g acl.FieldGrant) bool { return g.Field == property && g.When == "" }) {
			roles = append(roles, name)
		}
	}
	slices.Sort(roles)
	return roles
}

// baselinesHidingField returns, sorted, the client baselines whose ceiling
// hides property on entityType: their `visible:` for the type leaves it out,
// or their `redact:` for the type names it.
func baselinesHidingField(policy *acl.Policy, entityType, property string) []string {
	var names []string
	for name, baseline := range policy.ClientBaselines {
		allowed, restricted := baseline.Visible[entityType]
		redacted := slices.Contains(baseline.Redact[entityType], property)
		if (restricted && !slices.Contains(allowed, property)) || redacted {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}
