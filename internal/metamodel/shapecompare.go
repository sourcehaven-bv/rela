package metamodel

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// ShapeTier classifies one schema-shape delta by its impact on stored data.
// The ordering is meaningful: a higher tier subsumes a lower one when a
// report is reduced to a single verdict.
type ShapeTier int

const (
	// TierAdditive deltas cannot invalidate stored content (new types, new
	// optional properties, new enum values, widenings, default-only edits).
	// A store may adopt the new shape silently.
	TierAdditive ShapeTier = iota
	// TierDrift deltas leave stored content stale but never broken:
	// deletions orphan data (GC territory), a new required property yields
	// soft warnings. A store adopts the new shape but the operator is told.
	TierDrift
	// TierMigration deltas mean stored values no longer fit the schema
	// (type/format changes, list flips, enum replacements, narrowings).
	// The store must not adopt the new shape until a migration runs.
	TierMigration
)

func (t ShapeTier) String() string {
	switch t {
	case TierAdditive:
		return "additive"
	case TierDrift:
		return "drift"
	case TierMigration:
		return "needs-migration"
	}
	return fmt.Sprintf("ShapeTier(%d)", int(t))
}

// ShapeDelta is one classified difference between two shape projections.
type ShapeDelta struct {
	Tier ShapeTier
	// Kind is a stable machine-readable delta kind (e.g. "property_removed",
	// "property_type_changed", "possible_property_rename"). The generator
	// switches on it.
	Kind string
	// Subject names what changed: "task", "task.status", "rel:implements",
	// "rel:implements.weight", or "type:status" for a named enum.
	Subject string
	// Detail is the human-readable explanation shown in gate notices.
	Detail string
	// Counterpart names the removed half of a possible-rename pair (the old
	// subject), for possible_property_rename / possible_entity_type_rename.
	Counterpart string
	// Removed/Added carry the value diff for enum_values_* kinds, so the
	// migration generator can draft a map_values stub without re-diffing.
	Removed []string
	Added   []string
}

// ShapeReport is the classified diff between two shape projections.
type ShapeReport struct {
	Deltas []ShapeDelta
}

// Tier reduces the report to a single verdict: the highest tier among the
// deltas. An empty report (identical shapes) is TierAdditive.
func (r ShapeReport) Tier() ShapeTier {
	verdict := TierAdditive
	for _, d := range r.Deltas {
		if d.Tier > verdict {
			verdict = d.Tier
		}
	}
	return verdict
}

// Compatible reports whether the target shape can be adopted without a
// migration (no needs-migration deltas).
func (r ShapeReport) Compatible() bool { return r.Tier() < TierMigration }

// ByTier returns the deltas of one tier, in report order.
func (r ShapeReport) ByTier(t ShapeTier) []ShapeDelta {
	var out []ShapeDelta
	for _, d := range r.Deltas {
		if d.Tier == t {
			out = append(out, d)
		}
	}
	return out
}

// CompareShapes classifies every difference between two shape projections.
// `from` is the shape the stored data conforms to; `to` is the live schema.
//
// The one inherent blind spot: a rename is indistinguishable from a
// delete+add. When a removed and an added property in the same entity type
// share type/list/format, the report carries an explicit
// possible_property_rename delta (drift tier) so the operator is told —
// but it cannot be more than a warning. Same for entity types of similar
// property shape.
func CompareShapes(from, to ShapeProjection) ShapeReport {
	var r ShapeReport

	compareEntityShapes(&r, from.Entities, to.Entities)
	compareRelationShapes(&r, from.Relations, to.Relations, from.RelationScopes && to.RelationScopes)
	compareNamedTypes(&r, from.Types, to.Types)

	return r
}

func compareEntityShapes(r *ShapeReport, from, to map[string]EntityShape) {
	var removedTypes []string
	for _, name := range slices.Sorted(maps.Keys(from)) {
		if _, ok := to[name]; !ok {
			removedTypes = append(removedTypes, name)
			r.add(TierDrift, "entity_type_removed", name,
				fmt.Sprintf("entity type %q removed: existing entities become unknown to the schema (readable, but every write is rejected) until migrated or GC'd", name))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(to)) {
		if _, ok := from[name]; !ok {
			r.add(TierAdditive, "entity_type_added", name, fmt.Sprintf("entity type %q added", name))
			// A removed type whose property shape resembles this added one
			// may be a rename spelled as delete+add.
			for _, old := range removedTypes {
				if propertyShapesSimilar(from[old].Properties, to[name].Properties) {
					r.Deltas = append(r.Deltas, ShapeDelta{
						Tier: TierDrift, Kind: "possible_entity_type_rename", Subject: name, Counterpart: old,
						Detail: fmt.Sprintf("entity type %q removed and %q added with similar properties — if this is a rename, generate a migration (rela migrate gen) before the old entities are GC'd", old, name),
					})
				}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(from)) {
		toShape, ok := to[name]
		if !ok {
			continue
		}
		compareProperties(r, name, from[name].Properties, toShape.Properties, nil)
		compareFaces(r, name, from[name], toShape)
	}
}

// compareFaces classifies a change to a type's content states (TKT-O0A8FO).
//
// A face is a stored COORDINATE, so these deltas move rows rather than values —
// which is why they are tiered by what happens to the rows that already exist,
// not by whether the schema got bigger.
func compareFaces(r *ShapeReport, typeName string, from, to EntityShape) {
	fromSet := make(map[string]bool, len(from.Faces))
	for _, f := range from.Faces {
		fromSet[f] = true
	}
	toSet := make(map[string]bool, len(to.Faces))
	for _, f := range to.Faces {
		toSet[f] = true
	}

	var removed, added []string
	for _, f := range from.Faces {
		if !toSet[f] {
			removed = append(removed, f)
		}
	}
	for _, f := range to.Faces {
		if !fromSet[f] {
			added = append(added, f)
		}
	}

	// A REMOVED face orphans every row stored at that coordinate: no world can
	// select it and no read addresses it. Drift rather than needs-migration —
	// the rows are intact and readable as storage, exactly the "deletions orphan
	// data (GC territory)" case the tier describes.
	for _, f := range removed {
		r.add(TierDrift, "face_removed", typeName+"."+f, fmt.Sprintf(
			"entity %q no longer declares face %q: rows stored at that coordinate become "+
				"unreachable (no world selects them) until migrated or GC'd", typeName, f))
	}

	// An ADDED face is additive on its own — nothing is stored there yet.
	for _, f := range added {
		r.add(TierAdditive, "face_added", typeName+"."+f,
			fmt.Sprintf("entity %q declares new face %q", typeName, f))
	}

	// One removed beside one added is very likely a RENAME spelled as
	// delete+add, and the same hint compareEntityShapes gives for types applies:
	// the rows are still there under the old coordinate and a migration can move
	// them, but only before a GC removes them.
	if len(removed) == 1 && len(added) == 1 {
		r.Deltas = append(r.Deltas, ShapeDelta{
			Tier: TierDrift, Kind: "possible_face_rename",
			Subject: typeName + "." + added[0], Counterpart: typeName + "." + removed[0],
			Detail: fmt.Sprintf(
				"entity %q: face %q removed and %q added — if this is a rename, generate a "+
					"migration (rela migrate gen) before the old rows are GC'd",
				typeName, removed[0], added[0]),
		})
	}

	// Gaining or losing faces is NEEDS-MIGRATION, not drift, because the zero
	// coordinate is not a face (BUG-HC6I2T): it is where a type with no faces
	// stores its single state.
	//
	// Flat -> faced leaves every existing row at a coordinate that now names no
	// declared face. Nothing looks wrong — no row moved and no value changed —
	// which is exactly why the store must not adopt this shape on its own: the
	// operator has to say which face the existing content became.
	//
	// Faced -> flat is the mirror: rows at named faces belong to no declared
	// face afterwards, and the type's single state is a coordinate none of them
	// occupies.
	switch {
	case len(from.Faces) == 0 && len(to.Faces) > 0:
		r.add(TierMigration, "faces_introduced", typeName, fmt.Sprintf(
			"entity %q gained faces (%s): existing rows are stored at the zero coordinate, "+
				"which names no face. Migrate them to the face they belong to",
			typeName, strings.Join(to.Faces, ", ")))
	case len(from.Faces) > 0 && len(to.Faces) == 0:
		r.add(TierMigration, "faces_removed", typeName, fmt.Sprintf(
			"entity %q no longer declares faces: rows at %s belong to no declared face, "+
				"and the type's single state is a coordinate none of them occupies",
			typeName, strings.Join(from.Faces, ", ")))
	}
}

func compareRelationShapes(r *ShapeReport, from, to map[string]RelationShape, scopes bool) {
	for _, name := range slices.Sorted(maps.Keys(from)) {
		if _, ok := to[name]; !ok {
			r.add(TierDrift, "relation_type_removed", "rel:"+name,
				fmt.Sprintf("relation type %q removed: existing relations become unknown to the schema until migrated or GC'd", name))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(to)) {
		if _, ok := from[name]; !ok {
			r.add(TierAdditive, "relation_type_added", "rel:"+name, fmt.Sprintf("relation type %q added", name))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(from)) {
		toRel, ok := to[name]
		if !ok {
			continue
		}
		fromRel := from[name]
		subject := "rel:" + name

		// A SWAP is one fact, not two narrowings. Comparing the sides
		// independently would report "from narrowed" and "to narrowed" — true in
		// isolation, and useless: the operator reversed the relation, and no
		// step can answer a narrowing (TKT-HH7PKJ).
		if endpointsSwapped(fromRel, toRel) {
			r.add(TierMigration, "relation_endpoints_swapped", subject, fmt.Sprintf(
				"relation %q endpoints swapped (%v--%v → %v--%v): every stored edge points the "+
					"wrong way and must be reversed",
				name, fromRel.From, fromRel.To, toRel.From, toRel.To))
		} else {
			compareEndpointList(r, subject, "from", fromRel.From, toRel.From)
			compareEndpointList(r, subject, "to", fromRel.To, toRel.To)
		}

		if fromRel.Symmetric != toRel.Symmetric {
			r.add(TierMigration, "relation_symmetry_changed", subject,
				fmt.Sprintf("relation %q symmetric flag changed %t → %t: the meaning of stored edges changes", name, fromRel.Symmetric, toRel.Symmetric))
		}
		compareCardinality(r, subject, "min_outgoing", fromRel.MinOutgoing, toRel.MinOutgoing, false)
		compareCardinality(r, subject, "max_outgoing", fromRel.MaxOutgoing, toRel.MaxOutgoing, true)
		compareCardinality(r, subject, "min_incoming", fromRel.MinIncoming, toRel.MinIncoming, false)
		compareCardinality(r, subject, "max_incoming", fromRel.MaxIncoming, toRel.MaxIncoming, true)

		if fromRel.Content && !toRel.Content {
			r.add(TierDrift, "relation_content_removed", subject,
				fmt.Sprintf("relation %q no longer supports body content: existing bodies are orphaned", name))
		} else if !fromRel.Content && toRel.Content {
			r.add(TierAdditive, "relation_content_added", subject, fmt.Sprintf("relation %q now supports body content", name))
		}
		if scopes {
			compareRelationScope(r, subject, name, fromRel.Scope, toRel.Scope)
		}

		compareProperties(r, name, fromRel.Properties, toRel.Properties, func(s string) string { return "rel:" + s })
	}
}

// compareRelationScope reports a content/identity scope change as drift.
// It is not TierMigration because no declarative step rewrites relation
// tails, so demanding a migration would leave the store unable to adopt the
// schema at all. Edges keep the tail they were filed under, which the new
// scope does not expect, and the operator is told.
func compareRelationScope(r *ShapeReport, subject, name string, from, to RelationScope) {
	switch {
	case from.IsContent() && to.IsIdentity():
		r.add(TierDrift, "relation_scope_changed", subject, fmt.Sprintf(
			"relation %q scope changed content → identity: edges filed on a face keep that tail, "+
				"which identity-scoped reads do not expect", name))
	case from.IsIdentity() && to.IsContent():
		r.add(TierDrift, "relation_scope_changed", subject, fmt.Sprintf(
			"relation %q scope changed identity → content: existing edges stay on the entity "+
				"(zero tail) and hang from no face", name))
	}
}

// endpointsSwapped reports whether to's endpoint lists are from's, exchanged.
//
// Deliberately exact: both sides must be non-empty, must differ from each
// other (otherwise the type is self-referential and a "swap" is unobservable),
// and must match the opposite side EXACTLY. A partial overlap — `[a,b] → [b,c]`
// — is not a reversal and stays two narrowings, which is the existing behavior
// and the safe reading. Guessing at a half-swap would draft a whole-type
// rewrite from an ambiguous diff.
func endpointsSwapped(from, to RelationShape) bool {
	if len(from.From) == 0 || len(from.To) == 0 {
		return false
	}
	if slices.Equal(from.From, from.To) {
		// Self-referential: `from` and `to` name the same types, so exchanging
		// them changes nothing observable in the schema and there is no way to
		// tell a swap from a no-op. The reverse step refuses such a type
		// anyway, because it cannot tell which way a stored edge points.
		return false
	}
	return slices.Equal(from.From, to.To) && slices.Equal(from.To, to.From)
}

// compareEndpointList classifies a relation endpoint (from/to) change:
// pure widening is additive; any removal is a narrowing (stored relations
// may reference an endpoint type no longer allowed).
func compareEndpointList(r *ShapeReport, subject, side string, from, to []string) {
	if slices.Equal(from, to) {
		return
	}
	narrowed := false
	for _, t := range from {
		if !slices.Contains(to, t) {
			narrowed = true
			break
		}
	}
	if narrowed {
		r.add(TierMigration, "relation_endpoint_narrowed", subject,
			fmt.Sprintf("%s %s endpoints narrowed %v → %v: existing relations may reference disallowed types", subject, side, from, to))
		return
	}
	r.add(TierAdditive, "relation_endpoint_widened", subject,
		fmt.Sprintf("%s %s endpoints widened %v → %v", subject, side, from, to))
}

// compareCardinality classifies a min/max bound change using EFFECTIVE
// values: an absent min bound means 0, an absent max bound means unbounded.
// Loosening (higher max, lower min) is additive; a no-op like
// `min: unset -> 0` produces no delta at all; tightening means existing data
// may violate the bound.
func compareCardinality(r *ShapeReport, subject, bound string, from, to *int, isMax bool) {
	fromEff, toEff := effectiveBound(from, isMax), effectiveBound(to, isMax)
	if fromEff == toEff {
		return
	}
	loosened := (isMax && toEff > fromEff) || (!isMax && toEff < fromEff)
	if loosened {
		r.add(TierAdditive, "relation_cardinality_loosened", subject,
			fmt.Sprintf("%s %s loosened %s → %s", subject, bound, fmtIntPtr(from), fmtIntPtr(to)))
		return
	}
	r.add(TierMigration, "relation_cardinality_tightened", subject,
		fmt.Sprintf("%s %s tightened %s → %s: existing relations may violate the bound", subject, bound, fmtIntPtr(from), fmtIntPtr(to)))
}

// EffectiveBound maps an absent cardinality bound to its semantic value: no
// minimum is 0, no maximum is unbounded.
//
// Exported for the migration generator, which compares a relation's outgoing
// bounds against its incoming ones to tell whether an endpoint swap carried the
// cardinality with it. Comparing the raw pointers there would report an unset
// bound and an explicit 0 as different, which is the same false positive this
// normalization exists to prevent inside CompareShapes.
func EffectiveBound(p *int, isMax bool) int { return effectiveBound(p, isMax) }

// effectiveBound maps an absent bound to its semantic value: no minimum is 0,
// no maximum is unbounded.
func effectiveBound(p *int, isMax bool) int {
	if p != nil {
		return *p
	}
	if isMax {
		return int(^uint(0) >> 1) // effectively unbounded
	}
	return 0
}

func fmtIntPtr(p *int) string {
	if p == nil {
		return "unset"
	}
	return strconv.Itoa(*p)
}

// compareProperties diffs one property map. owner is the entity or relation
// type name; subjectFn optionally rewrites subjects (relations prefix "rel:").
func compareProperties(r *ShapeReport, owner string, from, to map[string]PropertyShape, subjectFn func(string) string) {
	subject := func(prop string) string {
		s := owner + "." + prop
		if subjectFn != nil {
			return subjectFn(s)
		}
		return s
	}

	var removed []string
	for _, pname := range slices.Sorted(maps.Keys(from)) {
		if _, ok := to[pname]; !ok {
			removed = append(removed, pname)
			r.add(TierDrift, "property_removed", subject(pname),
				fmt.Sprintf("property %s removed: stored values are orphaned until migrated or GC'd", subject(pname)))
		}
	}
	for _, pname := range slices.Sorted(maps.Keys(to)) {
		if _, ok := from[pname]; ok {
			continue
		}
		added := to[pname]
		switch {
		case added.Computed != "" && subjectFn == nil:
			r.add(TierDrift, "computed_property_added", subject(pname),
				fmt.Sprintf("computed property %s added: existing records must be materialized", subject(pname)))
		case added.Sequence != nil && subjectFn == nil:
			r.add(TierDrift, "sequence_property_added", subject(pname),
				fmt.Sprintf("sequence property %s added: existing records have no number until assigned", subject(pname)))
		case added.Required:
			r.add(TierDrift, "required_property_added", subject(pname),
				fmt.Sprintf("required property %s added: existing records lack it (soft warnings) until backfilled", subject(pname)))
		default:
			r.add(TierAdditive, "property_added", subject(pname), fmt.Sprintf("property %s added", subject(pname)))
		}
		// Rename spelled as delete+add?
		for _, old := range removed {
			if samePropertyKernel(from[old], added) {
				r.Deltas = append(r.Deltas, ShapeDelta{
					Tier: TierDrift, Kind: "possible_property_rename", Subject: subject(pname), Counterpart: subject(old),
					Detail: fmt.Sprintf("property %s removed and %s added with the same shape — if this is a rename, generate a migration (rela migrate gen) before the old values are GC'd", subject(old), subject(pname)),
				})
			}
		}
	}
	for _, pname := range slices.Sorted(maps.Keys(from)) {
		toProp, ok := to[pname]
		if !ok {
			continue
		}
		comparePropertyShape(r, subject(pname), from[pname], toProp)
	}
}

func comparePropertyShape(r *ShapeReport, subject string, from, to PropertyShape) {
	if from.Type != to.Type {
		r.add(TierMigration, "property_type_changed", subject,
			fmt.Sprintf("property %s type changed %q → %q: stored values must be converted", subject, from.Type, to.Type))
	}
	if from.Format != to.Format {
		r.add(TierMigration, "property_format_changed", subject,
			fmt.Sprintf("property %s format changed %q → %q: stored values must be converted", subject, from.Format, to.Format))
	}
	if from.System != to.System {
		r.add(TierMigration, "property_system_changed", subject,
			fmt.Sprintf("property %s external system changed %q → %q: stored ids must be re-linked", subject, from.System, to.System))
	}
	if from.List != to.List {
		r.add(TierMigration, "property_list_changed", subject,
			fmt.Sprintf("property %s list flag changed %t → %t: stored values must be restructured", subject, from.List, to.List))
	}
	if !from.Required && to.Required {
		r.add(TierDrift, "property_became_required", subject,
			fmt.Sprintf("property %s became required: existing records without it get soft warnings until backfilled", subject))
	} else if from.Required && !to.Required {
		r.add(TierAdditive, "property_became_optional", subject, fmt.Sprintf("property %s became optional", subject))
	}
	if from.Default != to.Default {
		// Defaults only affect future creates, never stored data (A7).
		r.add(TierAdditive, "property_default_changed", subject,
			fmt.Sprintf("property %s default changed %q → %q (future creates only)", subject, from.Default, to.Default))
	}
	if from.Computed != to.Computed {
		r.add(TierDrift, "property_computed_changed", subject,
			fmt.Sprintf("property %s computed expression changed: stored values must be recomputed", subject))
	}
	if from.Sequence == nil && to.Sequence != nil {
		r.add(TierDrift, "sequence_property_added", subject,
			fmt.Sprintf("property %s became a sequence: records without a value have no number until assigned", subject))
	} else if fromSeq, toSeq := sequenceText(from.Sequence), sequenceText(to.Sequence); fromSeq != toSeq {
		r.add(TierAdditive, "property_sequence_changed", subject,
			fmt.Sprintf("property %s sequence changed %q → %q (future creates only)", subject, fromSeq, toSeq))
	}
	compareValueList(r, subject, from.Values, to.Values)
	compareRowsShape(r, subject, from.Rows, to.Rows)
}

// compareRowsShape classifies a change to a rows property's row shape
// (TKT-0VGEGH3). A removed field or a lower max leaves stored rows that no
// longer conform, and v1 has no step that rewrites row fields, so both need a
// migration; a changed field is compared like a property.
func compareRowsShape(r *ShapeReport, subject string, from, to *RowsShape) {
	if from == nil || to == nil {
		return
	}
	if to.Max < from.Max {
		r.add(TierMigration, "property_rows_max_lowered", subject,
			fmt.Sprintf("property %s rows max lowered %d → %d: stored values may hold too many rows",
				subject, from.Max, to.Max))
	} else if to.Max > from.Max {
		r.add(TierAdditive, "property_rows_max_raised", subject,
			fmt.Sprintf("property %s rows max raised %d → %d", subject, from.Max, to.Max))
	}
	for _, name := range slices.Sorted(maps.Keys(from.Fields)) {
		field := subject + ".rows." + name
		toField, kept := to.Fields[name]
		if !kept {
			r.add(TierMigration, "property_rows_field_removed", field,
				fmt.Sprintf("rows field %s removed: stored rows still hold it", field))
			continue
		}
		comparePropertyShape(r, field, from.Fields[name], toField)
	}
	for _, name := range slices.Sorted(maps.Keys(to.Fields)) {
		if _, had := from.Fields[name]; had {
			continue
		}
		field := subject + ".rows." + name
		if to.Fields[name].Required {
			r.add(TierDrift, "property_rows_field_added_required", field,
				fmt.Sprintf("required rows field %s added: stored rows without it get soft warnings", field))
		} else {
			r.add(TierAdditive, "property_rows_field_added", field, fmt.Sprintf("rows field %s added", field))
		}
	}
}

// sequenceText renders a sequence declaration for a report. Nil: accepted,
// for a property that is no sequence.
func sequenceText(d *SequenceDef) string {
	if d == nil {
		return ""
	}
	return strings.TrimSpace(strings.Join([]string{d.Format, d.Reset, d.TimeZone}, " "))
}

// compareValueList classifies an enum value-list change: additions widen,
// removals orphan stored values (drift), removals combined with additions
// look like value renames and need a map_values migration.
func compareValueList(r *ShapeReport, subject string, from, to []string) {
	if slices.Equal(from, to) {
		return
	}
	var removedVals, addedVals []string
	for _, v := range from {
		if !slices.Contains(to, v) {
			removedVals = append(removedVals, v)
		}
	}
	for _, v := range to {
		if !slices.Contains(from, v) {
			addedVals = append(addedVals, v)
		}
	}
	addValueDelta := func(tier ShapeTier, kind, detail string) {
		r.Deltas = append(r.Deltas, ShapeDelta{
			Tier: tier, Kind: kind, Subject: subject, Detail: detail,
			Removed: removedVals, Added: addedVals,
		})
	}
	switch {
	case len(removedVals) == 0 && len(addedVals) == 0:
		// Pure reorder: value identity unchanged, stored data unaffected.
		addValueDelta(TierAdditive, "enum_values_reordered", subject+" enum values reordered")
	case len(removedVals) == 0:
		addValueDelta(TierAdditive, "enum_values_added", fmt.Sprintf("%s enum values added: %v", subject, addedVals))
	case len(addedVals) == 0:
		addValueDelta(TierDrift, "enum_values_removed",
			fmt.Sprintf("%s enum values removed: %v — stored occurrences become invalid (soft warnings) until remapped or GC'd", subject, removedVals))
	default:
		addValueDelta(TierMigration, "enum_values_replaced",
			fmt.Sprintf("%s enum values replaced (removed %v, added %v): stored occurrences must be remapped (map_values)", subject, removedVals, addedVals))
	}
}

func compareNamedTypes(r *ShapeReport, from, to map[string][]string) {
	for _, name := range slices.Sorted(maps.Keys(from)) {
		if _, ok := to[name]; !ok {
			// Impact on data shows up via the property-level deltas of any
			// property that referenced this type; the type's disappearance
			// itself orphans nothing.
			r.add(TierAdditive, "named_type_removed", "type:"+name, fmt.Sprintf("named type %q removed", name))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(to)) {
		if _, ok := from[name]; !ok {
			r.add(TierAdditive, "named_type_added", "type:"+name, fmt.Sprintf("named type %q added", name))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(from)) {
		if _, ok := to[name]; !ok {
			continue
		}
		compareValueList(r, "type:"+name, from[name], to[name])
	}
}

// samePropertyKernel reports whether two property shapes agree on the fields
// that make a delete+add pair look like a rename (type, list, format).
func samePropertyKernel(a, b PropertyShape) bool {
	return a.Type == b.Type && a.List == b.List && a.Format == b.Format && a.Computed == b.Computed &&
		a.System == b.System
}

// propertyShapesSimilar reports whether two property maps share at least half
// of the larger map's property names with matching kernels — the heuristic
// for "a removed and an added entity type might be the same type renamed".
func propertyShapesSimilar(a, b map[string]PropertyShape) bool {
	larger := max(len(a), len(b))
	if larger == 0 {
		return true // two property-less types look alike by definition
	}
	shared := 0
	for name, ap := range a {
		if bp, ok := b[name]; ok && samePropertyKernel(ap, bp) {
			shared++
		}
	}
	return shared*2 >= larger
}

func (r *ShapeReport) add(tier ShapeTier, kind, subject, detail string) {
	r.Deltas = append(r.Deltas, ShapeDelta{Tier: tier, Kind: kind, Subject: subject, Detail: detail})
}

// migrationDeltaKinds is every delta kind [CompareShapes] can raise at
// [TierMigration] — the changes that cannot be adopted without an
// operator-authored migration.
//
// It is a hand-maintained list, kept honest by
// TestMigrationDeltaKinds_MatchesTheClassifier, which scans this file's own
// r.add/addValueDelta call sites and fails when the two disagree. A scan
// cannot BE the implementation (the kinds are string literals spread across
// several comparison functions, some behind helpers), but it can prove the
// list complete.
//
// Consumers use it to check that they can answer everything the classifier can
// demand: internal/datamigration maps each kind to the step kinds that resolve
// it, so a new kind cannot ship detection without either remediation or a
// visible exemption.
var migrationDeltaKinds = []string{
	"enum_values_replaced",
	"faces_introduced",
	"faces_removed",
	"property_format_changed",
	"property_list_changed",
	"property_rows_field_removed",
	"property_rows_max_lowered",
	"property_system_changed",
	"property_type_changed",
	"relation_cardinality_tightened",
	"relation_endpoint_narrowed",
	"relation_endpoints_swapped",
	"relation_symmetry_changed",
}

// MigrationDeltaKinds returns every delta kind classified [TierMigration],
// sorted. See [migrationDeltaKinds] for why the list is maintained by hand and
// how it is kept in step with the classifier.
func MigrationDeltaKinds() []string {
	return slices.Clone(migrationDeltaKinds)
}
