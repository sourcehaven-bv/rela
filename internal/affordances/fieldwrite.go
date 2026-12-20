package affordances

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// FieldWriteRule names why a property write was refused. The values are a
// wire contract: httpapi serves them as the 403 `rule_id` prefix.
type FieldWriteRule string

const (
	RuleFieldHidden       FieldWriteRule = "field-affordance:hidden"
	RuleFieldReadOnly     FieldWriteRule = "field-affordance:read-only"
	RuleFieldEnumFiltered FieldWriteRule = "field-affordance:enum-filtered"
	// RuleRelationMetaReadOnly refuses a relation meta write; its path is
	// "<relation type>.<meta key>".
	RuleRelationMetaReadOnly FieldWriteRule = "relation-affordance:meta-read-only"
	// RuleRelationNotCreatable and RuleRelationNotRemovable refuse adding or
	// removing an edge; their path is the relation type.
	RuleRelationNotCreatable FieldWriteRule = "relation-affordance:not-creatable"
	RuleRelationNotRemovable FieldWriteRule = "relation-affordance:not-removable"
)

// FieldWriteError is a refused property write. Path is the property name,
// or "field=option" for a filtered enum option.
type FieldWriteError struct {
	Rule   FieldWriteRule
	Path   string
	Reason string
	// Attribution names the role or grant that denied, for audit only.
	Attribution string
}

// RuleID returns the wire identifier, "<rule>:<path>".
func (d *FieldWriteError) RuleID() string {
	if d.Path == "" {
		return string(d.Rule)
	}
	return string(d.Rule) + ":" + d.Path
}

// RefusesEdge reports whether d refuses adding or removing an edge, rather
// than writing a property of an entity or a relation.
func (d *FieldWriteError) RefusesEdge() bool {
	return d.Rule == RuleRelationNotCreatable || d.Rule == RuleRelationNotRemovable
}

func (d *FieldWriteError) Error() string {
	return d.RuleID() + ": " + d.Reason
}

// DeniedProperty returns the property the refusal is about, without the option.
func (d *FieldWriteError) DeniedProperty() string {
	name, _, _ := strings.Cut(d.Path, "=")
	return name
}

// AuditSummary is the denied-write audit summary, in the format httpapi
// records for the same refusal. It carries the attribution the wire omits.
func (d *FieldWriteError) AuditSummary() string {
	s := fmt.Sprintf("denied: %s (rule_kind=affordance rule_id=%s)", d.Reason, d.RuleID())
	if d.Attribution != "" {
		s += " attribution=" + d.Attribution
	}
	return s
}

// CheckFieldWrite returns the first denial the proposed writes trigger, or
// nil. set maps each property being written to its new value; unset names
// the properties being removed. Four classes are refused:
//
//  1. A field neither declared nor known to the resolver, refused exactly
//     like a hidden one, so a caller cannot probe which names exist (F8).
//  2. A hidden field.
//  3. A read-only field. A write of the unchanged value is refused too.
//  4. A filtered enum option, scalar or list. Only a set carries a value.
//
// Set keys are checked before unset keys, each in name order, so the
// denial reported for a multi-field write does not vary between calls.
func CheckFieldWrite(v FieldVerdicts, declared map[string]bool, set map[string]any, unset []string) *FieldWriteError {
	check := func(key string, value any, isSet bool) *FieldWriteError {
		if !declared[key] && !knownToResolver(v, key) {
			return &FieldWriteError{Rule: RuleFieldHidden, Path: key, Reason: fmt.Sprintf("field %q is not visible", key)}
		}
		if visible, ok := v.Visible[key]; ok && !visible {
			return &FieldWriteError{
				Rule: RuleFieldHidden, Path: key, Reason: fmt.Sprintf("field %q is not visible", key),
				Attribution: v.Attribution[key],
			}
		}
		if writable, ok := v.Writable[key]; ok && !writable {
			return &FieldWriteError{
				Rule: RuleFieldReadOnly, Path: key, Reason: fmt.Sprintf("field %q is not writable", key),
				Attribution: v.Attribution[key],
			}
		}
		if isSet && value != nil {
			if opts, ok := v.Options[key]; ok {
				if d := checkEnumOption(key, value, opts); d != nil {
					d.Attribution = v.Attribution[d.Path]
					return d
				}
			}
		}
		return nil
	}

	for _, k := range slices.Sorted(maps.Keys(set)) {
		if d := check(k, set[k], true); d != nil {
			return d
		}
	}
	for _, k := range slices.Sorted(slices.Values(unset)) {
		if d := check(k, nil, false); d != nil {
			return d
		}
	}
	return nil
}

// CheckContentWrite returns the denial of a change to the body under v, or
// nil. The body is [acl.ContentField] in the verdicts: a role whose
// `fields:` block applies to the row and does not name it may not change it.
// The caller asks only when the body actually changes.
func CheckContentWrite(v FieldVerdicts) *FieldWriteError {
	if writable, ok := v.Writable[acl.ContentField]; !ok || writable {
		return nil
	}
	return &FieldWriteError{
		Rule: RuleFieldReadOnly, Path: acl.ContentField, Reason: "the body is not writable",
		Attribution: v.Attribution[acl.ContentField],
	}
}

// checkEnumOption refuses an enum value outside the allow-set. A list value
// is refused on its first disallowed element. Values of other types pass:
// type validation rejects those elsewhere.
func checkEnumOption(key string, value any, opts map[string]bool) *FieldWriteError {
	deny := func(option string) *FieldWriteError {
		return &FieldWriteError{
			Rule:   RuleFieldEnumFiltered,
			Path:   key + "=" + option,
			Reason: fmt.Sprintf("option %q is not allowed for field %q", option, key),
		}
	}
	switch v := value.(type) {
	case string:
		if allowed, ok := opts[v]; ok && !allowed {
			return deny(v)
		}
	case []any:
		for _, elem := range v {
			str, ok := elem.(string)
			if !ok {
				continue
			}
			if allowed, ok := opts[str]; ok && !allowed {
				return deny(str)
			}
		}
	case []string:
		for _, str := range v {
			if allowed, ok := opts[str]; ok && !allowed {
				return deny(str)
			}
		}
	}
	return nil
}

// knownToResolver reports whether the verdicts mention name at all, which
// admits a field the metamodel does not declare but the policy names.
func knownToResolver(v FieldVerdicts, name string) bool {
	if _, ok := v.Writable[name]; ok {
		return true
	}
	if _, ok := v.Visible[name]; ok {
		return true
	}
	_, ok := v.Options[name]
	return ok
}

// DeclaredProperties returns the property names the metamodel declares for
// entityType. An unknown type declares nothing, so every write to it is
// refused as hidden.
func DeclaredProperties(meta *metamodel.Metamodel, entityType string) map[string]bool {
	out := make(map[string]bool)
	if meta == nil {
		return out
	}
	def, ok := meta.Entities[entityType]
	if !ok {
		return out
	}
	for name := range def.Properties {
		out[name] = true
	}
	return out
}

// WriteGate refuses property writes the caller's field grants forbid. It
// satisfies entitymanager.FieldWriteGate; the principal comes from ctx.
type WriteGate struct {
	resolver *PolicyResolver
}

// NewWriteGate returns a gate over r, which must be fully built, machines
// included, because the gate shares it with concurrent callers.
//
// Nil: rejected. A deployment without field grants wires
// entitymanager.AllowAllFieldGate instead.
func NewWriteGate(r *PolicyResolver) (*WriteGate, error) {
	if r == nil {
		return nil, errors.New("affordances: NewWriteGate: resolver is required")
	}
	return &WriteGate{resolver: r}, nil
}

// CheckFieldWrite returns a *[FieldWriteError] for the first refused write
// to the existing row e, or nil.
func (g *WriteGate) CheckFieldWrite(ctx context.Context, e *entity.Entity, set map[string]any, unset []string) error {
	return g.check(ctx, e, set, unset, g.resolver.FieldVerdicts)
}

// WriteRecheck returns the flow edit ceiling's part of the
// [WriteGate.CheckFieldWrite] verdict on the row e, to be asked again
// inside the write's store transaction (TKT-XI7IDBS). It is the only part
// another writer can change under the caller: a run starting or stepping
// on the row. The permissions the ceiling's rules ask for are answered
// here, before the transaction, so the check inside it reads only the runs.
//
// Nil: returned when no flow edit ceiling governs e's type, or the write
// names no property.
func (g *WriteGate) WriteRecheck(
	ctx context.Context, e *entity.Entity, set map[string]any, unset []string,
) func(context.Context) error {
	c := g.resolver.flowEdits
	if e == nil || e.ID == "" || c == nil || !c.Governs(e.Type) || (len(set) == 0 && len(unset) == 0) {
		return nil
	}
	held := map[string]bool{}
	if req, err := g.resolver.requestFor(ctx); err == nil {
		for _, p := range c.Permissions(e.Type) {
			held[p] = req.HoldsPermissionForEntity(ctx, e.ID, p)
		}
	}
	keys := slices.Concat(slices.Sorted(maps.Keys(set)), slices.Sorted(slices.Values(unset)))
	return func(txCtx context.Context) error {
		withheld, err := c.Withheld(txCtx, e, func(p string) bool { return held[p] })
		if err != nil {
			slog.WarnContext(txCtx, "affordances: flow runs unreadable at write; refusing",
				"type", e.Type, "id", e.ID, "err", err)
			return flowEditRefusal(keys[0], ruleFlowEditsUnavailable)
		}
		for _, k := range keys {
			if rule, ok := withheld[k]; ok {
				return flowEditRefusal(k, rule)
			}
		}
		return nil
	}
}

// flowEditRefusal is the refusal of a write to key that the flow edit
// ceiling withholds by rule, attributed as [PolicyResolver.FieldVerdicts]
// attributes it.
func flowEditRefusal(key, rule string) *FieldWriteError {
	return &FieldWriteError{
		Rule: RuleFieldReadOnly, Path: key, Reason: fmt.Sprintf("field %q is not writable", key),
		Attribution: recordAttribution(nil, key, kindReadOnly, rule)[key],
	}
}

// CheckContentWrite returns a *[FieldWriteError] when the caller may not
// change the body of the existing row e, or nil. It returns an untyped nil
// rather than a nil *[FieldWriteError], which is a non-nil error.
func (g *WriteGate) CheckContentWrite(ctx context.Context, e *entity.Entity) error {
	if e == nil {
		return errors.New("affordances: content write check without an entity")
	}
	d := CheckContentWrite(g.resolver.FieldVerdicts(ctx, e))
	if d == nil {
		return nil
	}
	return d
}

// HiddenFields returns the fields of the existing row e that the caller on
// ctx cannot read: those its `visible:` grants hide. `visible:` covers declared
// properties only, so the body is never among them today. A changeset's review
// compares only what is not hidden here.
func (g *WriteGate) HiddenFields(ctx context.Context, e *entity.Entity) map[string]struct{} {
	out := map[string]struct{}{}
	for name, visible := range g.resolver.FieldVerdicts(ForVisibility(ctx), e).Visible {
		if !visible {
			out[name] = struct{}{}
		}
	}
	return out
}

// CheckCreateFieldWrite is [WriteGate.CheckFieldWrite] for creating e, judged
// against [PolicyResolver.CreateFieldVerdicts].
func (g *WriteGate) CheckCreateFieldWrite(ctx context.Context, e *entity.Entity, set map[string]any) error {
	return g.check(ctx, e, set, nil, g.resolver.CreateFieldVerdicts)
}

// CheckRelationMetaWrite returns a *[FieldWriteError] for the first meta key
// of a relType edge from source that the caller may not write, or nil.
func (g *WriteGate) CheckRelationMetaWrite(
	ctx context.Context, source acl.EdgeSource, relType string, set map[string]any, unset []string,
) error {
	if source.Row == nil {
		return errors.New("affordances: relation meta write check without a source")
	}
	if len(set) == 0 && len(unset) == 0 {
		return nil
	}
	rv, restricted := g.relationVerdicts(ctx, source).Types[relType]
	if !restricted {
		return nil
	}
	keys := slices.Concat(slices.Sorted(maps.Keys(set)), unset)
	for _, key := range keys {
		if rv.MetaWritable(key) {
			continue
		}
		return &FieldWriteError{
			Rule:        RuleRelationMetaReadOnly,
			Path:        relType + "." + key,
			Reason:      fmt.Sprintf("relation meta %q of %q is read-only for this principal", key, relType),
			Attribution: rv.Attribution["fields."+key],
		}
	}
	return nil
}

// CheckRelationOp returns a *[FieldWriteError] when the caller may not add
// ([acl.OpCreate]) or remove ([acl.OpDelete]) a relType edge from source, or
// nil.
func (g *WriteGate) CheckRelationOp(
	ctx context.Context, source acl.EdgeSource, relType string, op acl.Op,
) error {
	if source.Row == nil {
		return errors.New("affordances: relation write check without a source")
	}
	d := CheckRelationOp(g.relationVerdicts(ctx, source), relType, op)
	if d == nil {
		return nil
	}
	return d
}

func (g *WriteGate) relationVerdicts(ctx context.Context, source acl.EdgeSource) RelationVerdicts {
	if source.HiddenFace {
		return g.resolver.UnconditionalRelationVerdicts(ctx, source.Row)
	}
	return g.resolver.RelationVerdicts(ctx, source.Row)
}

// CheckRelationOp is the one rule body for adding ([acl.OpCreate]) or removing
// ([acl.OpDelete]) a relType edge under v. A relation type v does not name is
// unrestricted. Any other op is judged as a remove.
//
// Nil: returned when the write is allowed.
func CheckRelationOp(v RelationVerdicts, relType string, op acl.Op) *FieldWriteError {
	rv, restricted := v.Types[relType]
	create := op == acl.OpCreate
	switch {
	case !restricted:
		return nil
	case create && !rv.Creatable:
		return &FieldWriteError{
			Rule: RuleRelationNotCreatable, Path: relType,
			Reason:      fmt.Sprintf("relation %q is not creatable", relType),
			Attribution: rv.Attribution["create"],
		}
	case !create && !rv.Removable:
		return &FieldWriteError{
			Rule: RuleRelationNotRemovable, Path: relType,
			Reason:      fmt.Sprintf("relation %q is not removable", relType),
			Attribution: rv.Attribution["remove"],
		}
	}
	return nil
}

// check runs the shared field-write check against the verdicts verdictsFor
// computes for e.
func (g *WriteGate) check(
	ctx context.Context, e *entity.Entity, set map[string]any, unset []string,
	verdictsFor func(context.Context, *entity.Entity) FieldVerdicts,
) error {
	if e == nil {
		return errors.New("affordances: field write check without an entity")
	}
	if len(set) == 0 && len(unset) == 0 {
		return nil // a content-only write names no property
	}
	d := CheckFieldWrite(verdictsFor(ctx, e), DeclaredProperties(g.resolver.meta, e.Type), set, unset)
	if d == nil {
		return nil // not d: a nil *FieldWriteError is a non-nil error
	}
	return d
}
