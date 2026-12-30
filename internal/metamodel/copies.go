package metamodel

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// newEntityPrefix marks a copy's `to:` as CROSS-ENTITY — it creates the
// target rather than writing a face of the source (design doc §9.1).
const newEntityPrefix = "new "

// CopyTarget is a parsed `from:` / `to:` address.
type CopyTarget struct {
	// Type is the entity type. Always set on a valid target.
	Type string
	// Face is the content state, or "" for the default face.
	Face string
	// IsNew is true for the `new <type>` form, which creates the target.
	IsNew bool
}

// ParseCopyTarget splits a copy address: `type`, `type@face`, or
// `new type`. Whitespace-trimmed; the caller validates that the parts name
// declared things.
//
// The returned Face is both the declared name and the coordinate the store
// addresses: a face has one spelling (BUG-HC6I2T). Empty means the address
// named no face, which is legal only for a type declaring none.
func ParseCopyTarget(s string) (CopyTarget, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return CopyTarget{}, errors.New("empty target")
	}
	var t CopyTarget
	if rest, ok := strings.CutPrefix(s, newEntityPrefix); ok {
		t.IsNew = true
		s = strings.TrimSpace(rest)
		if s == "" {
			return CopyTarget{}, fmt.Errorf("%q names no entity type", newEntityPrefix)
		}
	}
	typeName, face, found := strings.Cut(s, "@")
	t.Type, t.Face = strings.TrimSpace(typeName), strings.TrimSpace(face)
	if t.Type == "" {
		return CopyTarget{}, errors.New("names a state but no entity type")
	}
	if found && t.Face == "" {
		return CopyTarget{}, fmt.Errorf("names no content state after %q", "@")
	}
	if t.IsNew && found {
		return CopyTarget{}, errors.New(
			"a `new` target creates an entity, so it addresses the type's default " +
				"state and must not name one")
	}
	return t, nil
}

// IsSameEntity reports whether a definition copies between faces of ONE
// entity (promote, revise) rather than into a different entity.
//
// This is the ELEVATION BOUNDARY (§9.2), so it is one predicate rather than
// a condition spelled out at each call site: same-entity copies run
// elevated, cross-entity copies read through the caller's visibility gate.
func (c CopyDef) IsSameEntity() bool {
	from, ferr := ParseCopyTarget(c.From)
	to, terr := ParseCopyTarget(c.To)
	if ferr != nil || terr != nil {
		return false
	}
	return !to.IsNew && from.Type == to.Type
}

// validateCopies checks the `copies:` block against the schema. Every check
// here is a LOAD-TIME refusal: a copy writes content into a face that a
// world may publish, so a definition that resolves wrongly is exactly the
// leak this feature exists to prevent.
func validateCopies(m *Metamodel) []string {
	if len(m.Copies) == 0 {
		return nil
	}
	names := make([]string, 0, len(m.Copies))
	for name := range m.Copies {
		names = append(names, name)
	}
	slices.Sort(names)

	var errs []string
	for _, name := range names {
		errs = append(errs, validateCopy(m, name, m.Copies[name])...)
	}
	return errs
}

func validateCopy(m *Metamodel, name string, def CopyDef) []string {
	var errs []string
	bad := func(format string, args ...any) {
		errs = append(errs, fmt.Sprintf("copy %q: "+format, append([]any{name}, args...)...))
	}
	if strings.TrimSpace(name) == "" {
		return []string{"copies: definition name must not be empty"}
	}

	from, err := ParseCopyTarget(def.From)
	if err != nil {
		bad("from: %v", err)
	}
	to, terr := ParseCopyTarget(def.To)
	if terr != nil {
		bad("to: %v", terr)
	}
	if err != nil || terr != nil {
		return errs
	}
	errs = append(errs, validateCopyEndpoint(m, name, "from", from)...)
	errs = append(errs, validateCopyEndpoint(m, name, "to", to)...)

	sameEntity := !to.IsNew && from.Type == to.Type
	if snap := def.Snapshot; snap != nil {
		checkProjection(m, def, to, bad)
		if !sameEntity || from.Face == to.Face || to.Face == "" {
			bad("snapshot requires distinct faces of the same entity")
		}
		if model, ok := m.Entities[to.Type]; ok && snap.Sequence != "" {
			prop, ok := model.Properties[snap.Sequence]
			if !ok || prop.Type != "integer" {
				bad("snapshot sequence must name an integer property")
			}
		}
	}
	if !sameEntity && def.AllFields {
		// The load error the whole cross-entity half turns on. A cross-entity
		// copy reads through the CALLER'S visibility gate, so `fields: all`
		// would write whatever survived redaction as if it were the whole
		// entity — destroying the fields the principal could not see. That is
		// the redacted read-modify-write the codebase forbids everywhere, and
		// refusing at load costs an operator a startup message instead of
		// silent field destruction at runtime.
		bad("`fields: all` is not allowed on a cross-entity copy — that copy " +
			"reads through the caller's visibility gate, so copying every field " +
			"would write a REDACTED entity and destroy the fields they cannot " +
			"see; name the fields to copy explicitly")
	}
	if def.AllFields && len(def.Fields) > 0 {
		bad("declares both `fields: all` and a field mapping — pick one, " +
			"or list the values to override under `set:`")
	}
	if !def.AllFields && len(def.Fields) == 0 {
		bad("copies no fields — set `fields: all` (same-entity only) or map at least one")
	}
	if !sameEntity && from.Type != to.Type && len(def.Fields) == 0 {
		bad("a cross-type copy requires an explicit field map")
	}

	// A definition targeting a NON-DEFAULT face must carry a guard. §9.2's
	// "writable only by copy definitions naming it as target, EACH CARRYING
	// ITS OWN GUARD" is conditioned on the guard existing; an unguarded
	// definition into a guarded face would make the whole face writable by
	// anyone who can name the definition, which is the opposite of what
	// declaring it was supposed to buy.
	//
	// It is also the only way such a definition can ever be authorized:
	// nobody holds `update` on a guarded face by design, so the ordinary
	// write check can never pass there and an unguarded definition would be
	// dead on arrival. Refusing at load says so, instead of leaving the
	// operator a copy that always returns 403.
	//
	// Every NAMED face is guarded. This used to exempt the face that
	// `bare_face` mapped onto the zero coordinate, which is exactly the
	// asymmetry BUG-HC6I2T removed: a copy into that face needed no guard
	// while the identical copy into any sibling did, so which copies were
	// guarded moved when the operator repointed `bare_face`.
	if to.Face != "" && def.Guard.Permission == "" {
		bad("targets the guarded face %q@%q but declares no `guard: {permission: ...}` — "+
			"a guarded face is writable only through a definition that carries its "+
			"own guard, so an unguarded one would open the face to anyone who can "+
			"name this copy", to.Type, to.Face)
	}
	if def.Guard.When != "" {
		// Declared, parsed, and NOT evaluated. Accepting it silently would be
		// the worst outcome: an operator writes
		// `when: "source.status == 'approved'"`, the schema loads clean, and
		// unapproved drafts publish. Refusing costs them a startup message.
		bad("`guard.when` is not implemented yet — remove it, or the copy would " +
			"run without evaluating the condition you wrote")
	}

	errs = append(errs, validateCopyGuardValidations(m, name, def, from)...)
	errs = append(errs, validateCopyFields(m, name, def, to)...)
	errs = append(errs, validateCopyKeep(m, name, def, to)...)
	errs = append(errs, validateCopySet(m, name, def, to)...)
	errs = append(errs, validateCopyRelations(m, name, def, to)...)
	errs = append(errs, validateCopyLanding(m, name, def, to)...)
	return errs
}

// validateCopyGuardValidations checks `guard.validations`: each name is a
// declared validation rule, named once, that applies to the source type and,
// when the rule lists `faces:`, to the source face. A rule that cannot apply
// would never report, so the guard it forms would always pass.
func validateCopyGuardValidations(m *Metamodel, name string, def CopyDef, from CopyTarget) []string {
	var errs []string
	bad := func(format string, args ...any) {
		errs = append(errs, fmt.Sprintf("copy %q: `guard.validations` "+format, append([]any{name}, args...)...))
	}
	seen := make(map[string]bool, len(def.Guard.Validations))
	for _, ruleName := range def.Guard.Validations {
		if seen[ruleName] {
			bad("names %q twice", ruleName)
			continue
		}
		seen[ruleName] = true
		rule, ok := ValidationRuleNamed(m, ruleName)
		switch {
		case !ok:
			bad("names %q, which is not a declared validation rule", ruleName)
		case !rule.AppliesToType(from.Type):
			bad("names %q, which does not apply to type %q", ruleName, from.Type)
		case len(rule.Faces) > 0 && from.Face == "":
			bad("names %q, which checks only the faces %v, but the copy reads no face", ruleName, rule.Faces)
		case len(rule.Faces) > 0 && !slices.Contains(rule.Faces, from.Face):
			bad("names %q, which does not check the face %q the copy reads", ruleName, from.Face)
		}
	}
	return errs
}

// ValidationRuleNamed returns the declared validation rule with the given
// name.
func ValidationRuleNamed(m *Metamodel, name string) (*ValidationRule, bool) {
	for i := range m.Validations {
		if m.Validations[i].Name == name {
			return &m.Validations[i], true
		}
	}
	return nil, false
}

// validateCopyLanding checks `on_success.landing`: a scalar must be `written`
// or `stay`; a world must be declared (or `default`); a face must be one the
// TARGET type declares, since the page lands on the entity the copy wrote.
// Naming both a world and a face is refused rather than resolved by a
// precedence rule nobody would remember.
func validateCopyLanding(m *Metamodel, name string, def CopyDef, to CopyTarget) []string {
	l := def.OnSuccess.Landing
	if l.IsZero() {
		return nil
	}
	bad := func(format string, args ...any) []string {
		return []string{fmt.Sprintf("copy %q: `on_success.landing` "+format, append([]any{name}, args...)...)}
	}
	if l.Mode != "" {
		if l.Mode != LandingWritten && l.Mode != LandingStay {
			return bad("must be %q, %q, `{world: <name>}` or `{face: <name>}` (got %q)",
				LandingWritten, LandingStay, l.Mode)
		}
		return nil
	}
	if l.World != "" && l.Face != "" {
		return bad("names both a world and a face — pick one")
	}
	if l.World != "" {
		if err := CheckWorldName(m, l.World); err != nil {
			return bad("names a world that does not exist: %v", err)
		}
	}
	if l.Face != "" {
		def, ok := m.Entities[to.Type]
		if !ok {
			return nil // the endpoint check already reported the type
		}
		if _, declared := def.Faces[l.Face]; !declared {
			return bad("names face %q, which type %q does not declare", l.Face, to.Type)
		}
	}
	return nil
}

// validateCopyEndpoint checks that a target names a declared type and, when
// it names a face, a face that type declares.
func validateCopyEndpoint(m *Metamodel, name, side string, t CopyTarget) []string {
	var errs []string
	def, ok := m.GetEntityDef(t.Type)
	if !ok {
		return []string{fmt.Sprintf(
			"copy %q: %s: entity type %q is not declared", name, side, t.Type)}
	}
	if t.Face == "" {
		return nil
	}
	if _, declared := def.Faces[t.Face]; !declared {
		errs = append(errs, fmt.Sprintf(
			"copy %q: %s: entity type %q declares no content state %q",
			name, side, t.Type, t.Face))
	}
	return errs
}

// validateCopyFields checks mapped field names against the TARGET type's
// declared properties. The value side is an interpolation template, checked
// only for grammar — its property references resolve at copy time.
func validateCopyFields(m *Metamodel, name string, def CopyDef, to CopyTarget) []string {
	targetDef, ok := m.GetEntityDef(to.Type)
	if !ok {
		return nil // already reported by validateCopyEndpoint
	}
	fields := make([]string, 0, len(def.Fields))
	for f := range def.Fields {
		fields = append(fields, f)
	}
	slices.Sort(fields)

	var errs []string
	for _, f := range fields {
		pd, declared := targetDef.Properties[f]
		if !declared {
			errs = append(errs, fmt.Sprintf(
				"copy %q: fields: entity type %q declares no property %q",
				name, to.Type, f))
		}
		if pd.Sequence != nil {
			errs = append(errs, fmt.Sprintf(
				"copy %q: fields: %q is a sequence property, which rela assigns", name, f))
		}
	}
	return errs
}

// validateCopyKeep checks `keep:`: it needs `fields: all`, since a field
// mapping already leaves every unmapped property alone, and each name must be
// a property the target type declares.
func validateCopyKeep(m *Metamodel, name string, def CopyDef, to CopyTarget) []string {
	if len(def.Keep) == 0 {
		return nil
	}
	if !def.AllFields {
		return []string{fmt.Sprintf("copy %q: `keep` needs `fields: all`; "+
			"a field mapping already leaves every property it does not map as the target holds it", name)}
	}
	targetDef, ok := m.GetEntityDef(to.Type)
	if !ok {
		return nil // already reported by validateCopyEndpoint
	}
	var errs []string
	seen := make(map[string]bool, len(def.Keep))
	for _, f := range def.Keep {
		if seen[f] {
			errs = append(errs, fmt.Sprintf("copy %q: keep: %q is listed twice", name, f))
			continue
		}
		seen[f] = true
		if _, declared := targetDef.Properties[f]; !declared {
			errs = append(errs, fmt.Sprintf(
				"copy %q: keep: entity type %q declares no property %q", name, to.Type, f))
		}
	}
	return errs
}

// validateCopySet checks `set:`: it needs `fields: all`, since a field
// mapping already writes the values it names, and each name must be a
// property the target type declares that a template may write. A kept
// property is never written, a file value may only carry the source face's
// own files, an external ref is written only by a sync connector, and a
// computed or rollup value is rela's own, so setting any of them could only
// fail or be dropped at copy time.
func validateCopySet(m *Metamodel, name string, def CopyDef, to CopyTarget) []string {
	if len(def.Set) == 0 {
		return nil
	}
	if !def.AllFields {
		return []string{fmt.Sprintf("copy %q: `set` needs `fields: all`; "+
			"with a field mapping, put the value in the mapping", name)}
	}
	targetDef, ok := m.GetEntityDef(to.Type)
	if !ok {
		return nil // already reported by validateCopyEndpoint
	}
	var errs []string
	for _, f := range slices.Sorted(maps.Keys(def.Set)) {
		prop, declared := targetDef.Properties[f]
		switch {
		case !declared:
			errs = append(errs, fmt.Sprintf(
				"copy %q: set: entity type %q declares no property %q", name, to.Type, f))
		case slices.Contains(def.Keep, f):
			errs = append(errs, fmt.Sprintf(
				"copy %q: set: %q is also under `keep:`, which never writes it — pick one", name, f))
		case prop.Type == PropertyTypeFile:
			errs = append(errs, fmt.Sprintf(
				"copy %q: set: %q is a file property; a copy carries only the source face's own files", name, f))
		case prop.Type == PropertyTypeExternalRef:
			errs = append(errs, fmt.Sprintf(
				"copy %q: set: %q is an external ref, which only a sync connector writes", name, f))
		case prop.IsDerived():
			errs = append(errs, fmt.Sprintf(
				"copy %q: set: %q is computed by rela and cannot be written", name, f))
		}
	}
	return errs
}

// validateCopyRelations checks the per-relation-type verbs and that each
// named relation is declared and may originate from the target type.
func validateCopyRelations(m *Metamodel, name string, def CopyDef, to CopyTarget) []string {
	rels := make([]string, 0, len(def.Relations))
	for r := range def.Relations {
		rels = append(rels, r)
	}
	slices.Sort(rels)

	var errs []string
	for _, rel := range rels {
		switch def.Relations[rel] {
		case "merge", "replace":
		default:
			errs = append(errs, fmt.Sprintf(
				"copy %q: relations.%s: %q is not a valid mode (want \"merge\" or \"replace\")",
				name, rel, def.Relations[rel]))
		}
		relDef, ok := m.GetRelationDef(rel)
		if !ok {
			errs = append(errs, fmt.Sprintf(
				"copy %q: relations: relation type %q is not declared", name, rel))
			continue
		}
		// §9.2's FIRST mitigation for "copying relations can mint authority".
		// An identity-scoped edge attaches to the bare id and is shared by
		// every state (§2.2), so copying one onto a state tail is at best
		// meaningless and at worst mints a duplicate role-conferring edge
		// whose lifecycle nothing manages. Role-conferring types are declared
		// in acl.yaml, which the metamodel cannot see — but they are
		// overwhelmingly identity-scoped, so this catches the class.
		if relDef.Scope.IsIdentity() {
			errs = append(errs, fmt.Sprintf(
				"copy %q: relations.%s: relation %q is identity-scoped, so it attaches "+
					"to the entity rather than to a face and is shared by every state — "+
					"copying it would duplicate an edge that may confer roles; only "+
					"content-scoped relations can be copied",
				name, rel, rel))
			continue
		}
		if !slices.Contains(relDef.From, to.Type) {
			errs = append(errs, fmt.Sprintf(
				"copy %q: relations.%s: relation %q cannot originate from entity type %q "+
					"(its `from` is %v)", name, rel, rel, to.Type, relDef.From))
		}
	}
	return errs
}

// FaceLabel is the display text for one face of an entity type: the
// operator's [FaceDef.Label] when set, else the face name itself.
//
// A face's name IS its stored coordinate (BUG-HC6I2T), so the caller's
// coordinate indexes `faces:` directly.
//
// Returns "" for the zero coordinate — the single state of a type that
// declares no faces, which has no name. Callers render their own last-resort
// word for that case; this function does not invent one, because "default"
// is a UI word and not a fact about the metamodel.
func FaceLabel(m *Metamodel, entityType, stored string) string {
	declared := stored
	if declared == "" {
		return ""
	}
	if m == nil {
		return declared
	}
	def, ok := m.GetEntityDef(entityType)
	if !ok {
		return declared
	}
	if p, found := def.Faces[declared]; found && p.Label != "" {
		return p.Label
	}
	return declared
}

// CopySnapshot requests immediate history capture in the target write transaction.
type CopySnapshot struct {
	Stage      SnapshotStage   `yaml:"stage,omitempty"`
	Projection *CopyProjection `yaml:"projection,omitempty"`
	Sequence   string          `yaml:"sequence,omitempty"`
}

type SnapshotStage string

const (
	SnapshotCapture SnapshotStage = "capture"
	SnapshotVerify  SnapshotStage = "verify"
	SnapshotRender  SnapshotStage = "render"
)
