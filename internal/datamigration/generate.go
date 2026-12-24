package datamigration

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// stampLayout is the filename timestamp: YYYYMMDDHHMMSS, which sorts
// lexicographically in chronological order, so [LoadDir]'s plain name sort is
// also the run order.
//
// Timestamps replaced the old %04d sequence because that numbering collides
// silently across concurrent branches: two PRs cut from the same commit both
// pick the same next index, and since the filenames differ in no other way
// git merges both cleanly into an undefined order. rela hit exactly this in
// its own postgres DDL ladder (BUG-TY2XQC).
const stampLayout = "20060102150405"

// Draft is a generated migration file, ready to be written to
// migrations/<FileName> and REVIEWED by the operator. The guesses are the
// value; the review is the safety — a draft is never applied unseen.
type Draft struct {
	FileName string
	Content  []byte
	// Report is the classified diff the draft was generated from.
	Report metamodel.ShapeReport
}

// Generate drafts a migration from the store's recorded shape to the live
// schema's shape. Needs-migration deltas and safe,
// deterministic computed-property drift produce active steps; other drift
// deltas produce commented-out optional cleanups (drops, backfills) the operator may enable. Returns nil when the
// shapes are identical or the change is purely additive with no drift — in
// both cases there is nothing worth a file.
func Generate(
	current, live metamodel.ShapeProjection, description string, now time.Time,
) (*Draft, error) {
	for _, p := range []metamodel.ShapeProjection{current, live} {
		if err := CheckDraftNames(p); err != nil {
			return nil, err
		}
	}
	report := metamodel.CompareShapes(current, live)
	if len(report.Deltas) == 0 {
		return nil, nil //nolint:nilnil // nil draft = shapes identical, nothing to generate (documented)
	}
	if report.Tier() < metamodel.TierDrift {
		return nil, nil //nolint:nilnil // nil draft = purely additive change, nothing worth a file (documented)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Data migration drafted by `rela migrate gen` — REVIEW BEFORE APPLYING.\n")
	fmt.Fprintf(&b, "# Steps marked GUESS were inferred from the schema diff and may be wrong;\n")
	fmt.Fprintf(&b, "# steps marked TODO need values filled in; commented steps are optional\n")
	fmt.Fprintf(&b, "# cleanups that DELETE data when uncommented.\n")
	if description == "" {
		description = "schema change"
	}
	fmt.Fprintf(&b, "description: %s\n", quoteYAML(description))
	b.WriteString("steps:\n")

	steps, comments := draftSteps(report, current, live)
	if steps == "" && comments == "" {
		b.WriteString("  []\n")
	} else {
		b.WriteString(steps)
		b.WriteString(comments)
	}

	// The embedded projections make the file self-contained: step targets are
	// validated against the shapes THIS file spans, and validateDeltasResolved
	// recomputes the file's own edge. Neither can be reconstructed later —
	// once a further migration has run, the live schema no longer contains the
	// property a rename step names. See the [File] doc.
	fromYAML, err := marshalProjectionYAML("from_projection", current)
	if err != nil {
		return nil, err
	}
	toYAML, err := marshalProjectionYAML("to_projection", live)
	if err != nil {
		return nil, err
	}
	b.WriteString(fromYAML)
	b.WriteString(toYAML)

	migName, err := NewMigrationFileName(now.UTC().Format(stampLayout), description)
	if err != nil {
		return nil, err
	}
	name := migName.String()
	content := []byte(b.String())
	// A draft must round-trip through the parser — a generator bug that
	// emits an unparsable file should fail HERE, not when the operator runs
	// `migrate data`.
	//
	// The exception is a draft carrying a CHANGEME placeholder. Those are
	// deliberately UNAPPLIABLE: a placeholder is not a valid face or value, so
	// the step refuses it and the operator must make a real choice before
	// anything runs. Failing generation over one would mean the generator could
	// not draft the very changes that most need review, so the placeholder is
	// checked for by name and the parse error is expected rather than fatal.
	if _, err := ParseFile(name, content); err != nil && !bytes.Contains(content, []byte(placeholderValue)) {
		return nil, fmt.Errorf("datamigration: generated draft does not parse (generator bug): %w", err)
	}
	return &Draft{FileName: name, Content: content, Report: report}, nil
}

// placeholderValue marks a spot the operator MUST fill in. It is deliberately
// not a valid face or enum value, so a draft carrying one cannot be applied
// unedited — see the round-trip exception in [Generate].
const placeholderValue = "CHANGEME"

// draftSteps renders the active steps and the commented optional cleanups.
func draftSteps(
	report metamodel.ShapeReport, current, live metamodel.ShapeProjection,
) (active, commented string) {
	// Subjects consumed by a rename guess must not ALSO get a drop comment.
	renamed := map[string]bool{}
	for _, d := range report.Deltas {
		if d.Kind == "possible_property_rename" || d.Kind == "possible_entity_type_rename" {
			renamed[d.Counterpart] = true
		}
	}
	var act, com strings.Builder
	recomputed := map[string]bool{}
	ordered := slices.Clone(report.Deltas)
	slices.SortStableFunc(ordered, func(a, b metamodel.ShapeDelta) int {
		return cmp.Compare(draftRank(a.Kind), draftRank(b.Kind))
	})
	for _, d := range ordered {
		draftActiveStep(&act, d, current, live, recomputed)
		draftCleanupComment(&com, d, live, renamed)
	}
	return act.String(), com.String()
}

// draftRank puts the steps that build on stored values last. A rename must
// come before the numbering, which gives a new number to every record that
// has none, and a computed property may read that number.
func draftRank(kind string) int {
	switch kind {
	case "sequence_property_added":
		return 1
	case "computed_property_added", "property_computed_changed":
		return 2
	}
	return 0
}

// draftActiveStep emits the uncommented (GUESS/TODO) step for one delta,
// if its kind produces one.
func draftActiveStep(
	w *strings.Builder, d metamodel.ShapeDelta, current, live metamodel.ShapeProjection,
	recomputed map[string]bool,
) {
	switch d.Kind {
	case "possible_property_rename":
		owner, newProp, ok := splitPropertyKey(d.Subject)
		_, oldProp, ok2 := splitPropertyKey(d.Counterpart)
		if !ok || !ok2 || strings.HasPrefix(d.Subject, "rel:") {
			return // relation property renames: lua territory in v1
		}
		fmt.Fprintf(w, "  # GUESS — confirm this is a rename, not an unrelated remove+add\n")
		fmt.Fprintf(w, "  - rename_property: {entity: %s, from: %s, to: %s}\n", flowYAML(owner), flowYAML(oldProp), flowYAML(newProp))
	case "possible_entity_type_rename":
		// A rename keeps each row's FACE, so a destination declaring a
		// different face set would strand every row on one the new type does
		// not name — which renameEntityTypeStep.Validate refuses. The rename
		// guess comes from propertyShapesSimilar, which compares PROPERTIES
		// only, so it happily pairs two types whose faces diverge.
		//
		// Emitted COMMENTED with the remedy named, rather than live. A live
		// step here cannot parse, and Generate's round-trip self-check turns
		// that into "generated draft does not parse (generator bug)" with no
		// file at all — the tool blaming itself for a schema change the
		// operator is entitled to make. The comment keeps the draft useful and
		// says what has to happen first.
		if orphaned := facesNotIn(current, d.Counterpart, live, d.Subject); len(orphaned) > 0 {
			fmt.Fprintf(w, "  # TODO — %s declares face(s) %s that %s does not.\n",
				d.Counterpart, strings.Join(orphaned, ", "), d.Subject)
			fmt.Fprintf(w, "  #        Move those rows first (rename_face / migrate_face),\n")
			fmt.Fprintf(w, "  #        then uncomment this step.\n")
			fmt.Fprintf(w, "  # - rename_entity_type: {from: %s, to: %s}\n", flowYAML(d.Counterpart), flowYAML(d.Subject))
			return
		}
		fmt.Fprintf(w, "  # GUESS — confirm this is a rename, not an unrelated remove+add\n")
		fmt.Fprintf(w, "  - rename_entity_type: {from: %s, to: %s}\n", flowYAML(d.Counterpart), flowYAML(d.Subject))
	case "enum_values_replaced":
		for _, target := range enumTargets(d.Subject, live) {
			fmt.Fprintf(w, "  # TODO — map each removed value to its replacement\n")
			fmt.Fprintf(w, "  - map_values:\n      entity: %s\n      property: %s\n      mapping:\n",
				flowYAML(target.entity), flowYAML(target.property))
			for i, removedVal := range d.Removed {
				guess := "CHANGEME"
				if i < len(d.Added) {
					guess = d.Added[i]
				}
				fmt.Fprintf(w, "        %s: %s\n", quoteYAML(removedVal), quoteYAML(guess))
			}
		}
	case "property_type_changed", "property_format_changed", "property_list_changed":
		draftConvertStep(w, d, live)
	case "faces_introduced":
		draftFaceStep(w, d, current, live)
	case "computed_property_added", "property_computed_changed":
		owner, prop, ok := splitPropertyKey(d.Subject)
		if !ok || strings.HasPrefix(d.Subject, "rel:") || recomputed[owner] {
			return
		}
		// A removed computed expression needs no evaluation. Additions and
		// changes do, and the entity-wide step also refreshes transitive users.
		ps, found := live.Entities[owner].Properties[prop]
		if !found || ps.Computed == "" {
			return
		}
		recomputed[owner] = true
		fmt.Fprintf(w, "  # recompute the entity's computed-property graph in dependency order\n")
		fmt.Fprintf(w, "  - recompute_computed: {entity: %s}\n", flowYAML(owner))
	case "sequence_property_added":
		draftSequenceStep(w, d, live)
	case "relation_endpoints_swapped":
		relType := strings.TrimPrefix(d.Subject, "rel:")
		fmt.Fprintf(w, "  # reverse every stored edge of %s to match the swapped endpoints\n", relType)
		fmt.Fprintf(w, "  - reverse_relation: {type: %s}\n", flowYAML(relType))
		if warn := cardinalityNotSwapped(relType, current, live); warn != "" {
			fmt.Fprintf(w, "  # WARNING — %s\n", warn)
		}
	case "relation_endpoint_narrowed", "relation_cardinality_tightened", "relation_symmetry_changed",
		"property_system_changed":
		fmt.Fprintf(w, "  # TODO — %s: no declarative step can fix this; write a lua step or adjust the data by hand\n", d.Detail)
	}
}

// draftSequenceStep emits the step that numbers the existing rows. The order
// and the period of a number come from a date the operator has to confirm.
func draftSequenceStep(w *strings.Builder, d metamodel.ShapeDelta, live metamodel.ShapeProjection) {
	owner, prop, ok := splitPropertyKey(d.Subject)
	if !ok {
		return
	}
	shape := live.Entities[owner]
	var date string
	for _, name := range slices.Sorted(maps.Keys(shape.Properties)) {
		if isDateShape(shape.Properties[name]) {
			date = name
			break
		}
	}
	comment := ""
	if date == "" && shape.Properties[prop].Sequence.HasDate() {
		date, comment = "CHANGEME", "# "
		fmt.Fprintf(w, "  # TODO — the format has a date; name the property that says when each record was made\n")
	} else {
		fmt.Fprintf(w, "  # GUESS — numbers existing records in the order of this date, then of the id\n")
	}
	fmt.Fprintf(w, "  %s- assign_sequence: {entity: %s, property: %s", comment, flowYAML(owner), flowYAML(prop))
	if date != "" {
		fmt.Fprintf(w, ", date_property: %s", flowYAML(date))
	}
	fmt.Fprintf(w, "}\n")
}

// draftConvertStep emits the step for a property whose declared type, format
// or list-ness changed: a convert when the target type has a built-in
// coercion, and a commented lua stub naming the script to write when it does
// not.
//
// Split out of [draftActiveStep] for the same reason as draftFaceStep: the
// switch dispatches, the arms decide. Keeping this arm inline pushed the
// dispatcher past its complexity budget.
func draftConvertStep(w *strings.Builder, d metamodel.ShapeDelta, live metamodel.ShapeProjection) {
	owner, prop, ok := splitPropertyKey(d.Subject)
	if !ok || strings.HasPrefix(d.Subject, "rel:") {
		return
	}
	ps, found := live.Entities[owner].Properties[prop]
	if !found {
		return
	}
	if isCoercible(ps.Type) {
		fmt.Fprintf(w, "  # GUESS — verify the coercion handles your stored values\n")
		fmt.Fprintf(w, "  - convert: {entity: %s, property: %s, to_type: %s}\n", flowYAML(owner), flowYAML(prop), flowYAML(ps.Type))
		return
	}
	fmt.Fprintf(w, "  # TODO — no built-in coercion to %q: write migrations/%s-%s.lua\n", ps.Type, owner, prop)
	if ps.Type == metamodel.PropertyTypeExternalRef {
		draftExternalRefScript(w, prop)
	}
	fmt.Fprintf(w, "  # - lua: {entity: %s, script: %s}\n", flowYAML(owner), flowYAML("migrations/"+owner+"-"+prop+".lua"))
}

// draftExternalRefScript drafts the Lua for a string property that becomes
// an external ref (TKT-SM20FG, D8): the old string is taken as the id. The
// operator checks that guess, and adds a url if the system has one.
func draftExternalRefScript(w *strings.Builder, prop string) {
	fmt.Fprintf(w, "  #   GUESS — the stored string is the remote id; check it, then save as the script:\n")
	fmt.Fprintf(w, "  #   function migrate(entity)\n")
	fmt.Fprintf(w, "  #     local v = entity.properties[%q]\n", prop)
	fmt.Fprintf(w, "  #     if type(v) ~= \"string\" then return nil end  -- already a ref, or empty\n")
	fmt.Fprintf(w, "  #     if v == \"\" then return { unset = { %q } } end\n", prop)
	fmt.Fprintf(w, "  #     return { properties = { [%q] = { id = v } } }\n", prop)
	fmt.Fprintf(w, "  #   end\n")
}

// cardinalityNotSwapped reports bounds the operator left behind when swapping
// the endpoints, or "" when they were swapped too.
//
// Swapping `from:`/`to:` without exchanging the outgoing/incoming bounds leaves
// the reversed data violating the schema it was migrated to satisfy — the edges
// move and the constraints do not follow. Compared through effectiveBound's
// normalization (absent min = 0, absent max = unbounded), so an unset bound and
// an explicit zero do not read as a difference.
func cardinalityNotSwapped(relType string, current, live metamodel.ShapeProjection) string {
	from, ok := current.Relations[relType]
	if !ok {
		return ""
	}
	to, ok := live.Relations[relType]
	if !ok {
		return ""
	}
	// One entry per BOUND PAIR, not per direction. A min that was not carried
	// across fails both `old.MinOutgoing == new.MinIncoming` and
	// `old.MinIncoming == new.MinOutgoing`, so checking all four directions
	// would name a single mistake twice and read as two problems.
	var stale []string
	for _, c := range []struct {
		name   string
		oldOut *int
		newIn  *int
		oldIn  *int
		newOut *int
		isMax  bool
	}{
		{"min_outgoing/min_incoming", from.MinOutgoing, to.MinIncoming, from.MinIncoming, to.MinOutgoing, false},
		{"max_outgoing/max_incoming", from.MaxOutgoing, to.MaxIncoming, from.MaxIncoming, to.MaxOutgoing, true},
	} {
		outMoved := metamodel.EffectiveBound(c.oldOut, c.isMax) == metamodel.EffectiveBound(c.newIn, c.isMax)
		inMoved := metamodel.EffectiveBound(c.oldIn, c.isMax) == metamodel.EffectiveBound(c.newOut, c.isMax)
		if !outMoved || !inMoved {
			stale = append(stale, c.name)
		}
	}
	if len(stale) == 0 {
		return ""
	}
	return fmt.Sprintf("the endpoints were swapped but these bounds were not: %s. "+
		"Exchange them in schema.yaml, or the reversed edges violate the cardinality "+
		"they were migrated to satisfy", strings.Join(stale, ", "))
}

// draftFaceStep emits the migrate_face step for a faces_introduced delta.
//
// The delta means every existing row sits at the zero coordinate, which names
// no declared face. The migration has to move them, and only the operator knows
// which face each one became — so the generator supplies the shape of the
// answer (every value of a plausible keying enum, pre-listed) and leaves the
// destinations as CHANGEME.
//
// Emitted LIVE, not commented: validateDeltasResolved refuses a file spanning
// this delta with no migrate_face step, so a commented draft could not parse.
// CHANGEME is not a declared face, so an unedited draft cannot parse either —
// the operator must make a real choice before anything runs, which is the point.
func draftFaceStep(w *strings.Builder, d metamodel.ShapeDelta, current, live metamodel.ShapeProjection) {
	typeName := d.Subject
	es, ok := live.Entities[typeName]
	if !ok || len(es.Faces) == 0 {
		return
	}

	prop, values, byElimination := faceCandidateProperty(current, typeName)
	if prop == "" {
		fmt.Fprintf(w, "  # TODO — %q gained faces (%s). Every existing row is at the zero coordinate,\n",
			typeName, strings.Join(es.Faces, ", "))
		fmt.Fprintf(w, "  #        which names no face, and must be moved to the face it belongs to.\n")
		fmt.Fprintf(w, "  #        No enum property was found to key the move on. Replace the property\n")
		fmt.Fprintf(w, "  #        below with one whose values say which face each row became, and map\n")
		fmt.Fprintf(w, "  #        each of its values to one of: %s\n", strings.Join(es.Faces, ", "))
		fmt.Fprintf(w, "  - migrate_face:\n      entity: %s\n      property: %s\n      mapping:\n",
			flowYAML(typeName), placeholderValue)
		fmt.Fprintf(w, "        %s: %s\n", placeholderValue, placeholderValue)
		return
	}

	fmt.Fprintf(w, "  # TODO — %q gained faces (%s). Every existing row is at the zero coordinate,\n",
		typeName, strings.Join(es.Faces, ", "))
	fmt.Fprintf(w, "  #        which names no face. Give each %s value the face its rows move to;\n", prop)
	fmt.Fprintf(w, "  #        replace every %s with one of: %s\n", placeholderValue, strings.Join(es.Faces, ", "))
	if byElimination {
		fmt.Fprintf(w, "  #        NOTE: %q is the type's only enum, chosen by elimination — it may have\n", prop)
		fmt.Fprintf(w, "  #        nothing to do with content state. Key this on a different property if so.\n")
	}
	fmt.Fprintf(w, "  #        Keep this step BEFORE any drop_property of %s — it reads those values.\n", prop)
	fmt.Fprintf(w, "  - migrate_face:\n      entity: %s\n      property: %s\n      mapping:\n",
		flowYAML(typeName), flowYAML(prop))
	for _, v := range values {
		fmt.Fprintf(w, "        %s: %s\n", quoteYAML(v), placeholderValue)
	}
}

// faceCandidateProperty picks the enum property most likely to have encoded the
// content state before faces existed, and returns it with its value set.
//
// A property literally named "status" or "state" is a confident match. A single
// unnamed enum is a WEAK one — "the type has exactly one enum" is evidence of a
// small schema, not of relevance, and the candidate may well be `priority` or
// `language`. It is still offered, because a skeleton keyed on the wrong
// property is easy to correct and a missing skeleton leaves the operator with
// nothing, but byElimination reports which kind of guess it was so the draft
// can say so rather than presenting both with equal confidence.
//
// With several unnamed candidates the generator declines: there is no basis to
// choose, and picking one would be a coin flip dressed as a recommendation.
func faceCandidateProperty(
	current metamodel.ShapeProjection, typeName string,
) (prop string, values []string, byElimination bool) {
	es, ok := current.Entities[typeName]
	if !ok {
		return "", nil, false
	}
	var candidates []string
	for _, p := range sortedPropKeys(es.Properties) {
		if es.Properties[p].List {
			continue // a multi-valued key cannot answer "which face"
		}
		if len(enumValuesIn(current, typeName, p)) > 0 {
			candidates = append(candidates, p)
		}
	}
	for _, name := range []string{"status", "state"} {
		if slices.Contains(candidates, name) {
			return name, enumValuesIn(current, typeName, name), false
		}
	}
	if len(candidates) == 1 {
		return candidates[0], enumValuesIn(current, typeName, candidates[0]), true
	}
	return "", nil, false
}

// draftCleanupComment emits the commented-out optional cleanup for one
// deletion delta. Deletions are NEVER emitted live — the operator uncomments.
func draftCleanupComment(
	w *strings.Builder, d metamodel.ShapeDelta, live metamodel.ShapeProjection, renamed map[string]bool,
) {
	switch d.Kind {
	case "property_removed":
		if renamed[d.Subject] || strings.HasPrefix(d.Subject, "rel:") {
			return
		}
		owner, prop, ok := splitPropertyKey(d.Subject)
		if !ok {
			return
		}
		fmt.Fprintf(w, "  # optional cleanup — uncomment to DELETE the orphaned values now (otherwise GC removes them after the grace period)\n")
		fmt.Fprintf(w, "  # - drop_property: {entity: %s, property: %s}\n", flowYAML(owner), flowYAML(prop))
	case "entity_type_removed":
		if renamed[d.Subject] {
			return
		}
		fmt.Fprintf(w, "  # optional cleanup — uncomment to DELETE all %q entities now\n", d.Subject)
		fmt.Fprintf(w, "  # - drop_entities: {type: %s}\n", flowYAML(d.Subject))
	case "relation_type_removed":
		fmt.Fprintf(w, "  # optional cleanup — uncomment to DELETE all %q relations now\n", trimRelPrefix(d.Subject))
		fmt.Fprintf(w, "  # - drop_relations: {type: %s}\n", flowYAML(trimRelPrefix(d.Subject)))
	case "required_property_added":
		owner, prop, ok := splitPropertyKey(d.Subject)
		if !ok || strings.HasPrefix(d.Subject, "rel:") {
			return
		}
		def := live.Entities[owner].Properties[prop].Default
		if def == "" {
			def = "CHANGEME"
		}
		fmt.Fprintf(w, "  # optional backfill for the new required property\n")
		fmt.Fprintf(w, "  # - set_default: {entity: %s, property: %s, value: %s}\n", flowYAML(owner), flowYAML(prop), flowYAML(def))
	}
}

// enumTarget is one (entity, property) pair affected by an enum value change.
type enumTarget struct{ entity, property string }

// enumTargets resolves an enum delta subject to concrete entity properties:
// an inline enum subject ("task.state") is itself the target; a named-type
// subject ("type:status") fans out to every entity property of that type.
func enumTargets(subject string, live metamodel.ShapeProjection) []enumTarget {
	if strings.HasPrefix(subject, "rel:") {
		return nil // relation property enums: lua territory in v1
	}
	if typeName, isNamed := strings.CutPrefix(subject, "type:"); isNamed {
		var targets []enumTarget
		for _, entName := range sortedShapeKeys(live.Entities) {
			for _, propName := range sortedPropKeys(live.Entities[entName].Properties) {
				if live.Entities[entName].Properties[propName].Type == typeName {
					targets = append(targets, enumTarget{entity: entName, property: propName})
				}
			}
		}
		return targets
	}
	owner, prop, ok := splitPropertyKey(subject)
	if !ok {
		return nil
	}
	return []enumTarget{{entity: owner, property: prop}}
}

func isCoercible(toType string) bool {
	switch toType {
	case "string", "integer", "decimal", "boolean", "date", "datetime":
		return true
	}
	return false
}

// marshalProjectionYAML renders one embedded projection as a top-level YAML
// key, indented under it.
func marshalProjectionYAML(key string, p metamodel.ShapeProjection) (string, error) {
	m, err := projectionToYAML(p)
	if err != nil {
		return "", err
	}
	data, err := yaml.Marshal(m)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s:\n", key)
	for line := range strings.SplitSeq(strings.TrimRight(string(data), "\n"), "\n") {
		b.WriteString("  ")
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String(), nil
}

// plainName matches names that are safe unquoted in any YAML context.
var plainName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./-]*$`)

// flowYAML renders a name for a flow mapping or block value: a plain
// identifier as is, anything else double-quoted, so a comma, brace or colon
// in a name cannot change the step's structure. YAML reads NEL, LS and PS
// as line breaks and json.Marshal leaves NEL raw, so all three are escaped.
func flowYAML(s string) string {
	if plainName.MatchString(s) {
		return s
	}
	b, err := json.Marshal(s)
	if err != nil {
		return quoteYAML(s)
	}
	return yamlBreakEscaper.Replace(string(b))
}

var yamlBreakEscaper = strings.NewReplacer("\u0085", `\u0085`, "\u2028", `\u2028`, "\u2029", `\u2029`)

// quoteYAML renders a scalar safely for the hand-built parts of the draft.
func quoteYAML(s string) string {
	var n yaml.Node
	n.SetString(s)
	out, err := yaml.Marshal(&n)
	if err != nil {
		return fmt.Sprintf("%q", s)
	}
	return strings.TrimRight(string(out), "\n")
}

// sortedShapeKeys/sortedPropKeys keep draft output deterministic.
func sortedShapeKeys(m map[string]metamodel.EntityShape) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func sortedPropKeys(m map[string]metamodel.PropertyShape) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
