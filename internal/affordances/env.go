package affordances

import (
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
)

// userRecordType is the static type for the current_user variable.
// A predicate may reference:
//   - current_user.id   — the principal's user identity (the value
//     that appears on role-relation edges).
//   - current_user.tool — the entry-point tool the request came
//     through ("data-entry", "mcp", "cli", ...). It is NOT a user
//     classification; gate by role via has_role / has_global_role,
//     not by inspecting current_user.tool (M1).
//
// Aliased to [predicatefns.CurrentUserType] rather than redeclared:
// affordance `when:` and a query condition are one language to the
// operator writing them, so a field added to one and not the other
// would be a silent divergence between two surfaces that look
// identical. This package still binds the VALUE itself (bindings.go),
// because its identity comes from its own resolver rather than the
// query-identity context.
var userRecordType = predicatefns.CurrentUserType

// buildEnv constructs the predicate environment for one entity type:
// the `entity` record (materialized from the metamodel), `current_user`,
// and the host-function signatures. The same env compiles every grant
// for that type.
//
// Properties whose metamodel type maps to a predicate type are
// declared; unsupported types are omitted so a predicate referencing
// them fails at compile with "unknown variable" rather than silently
// evaluating against a wrong runtime type (DR-C2). The `id` and `type`
// pseudo-fields are always present.
func buildEnv(meta *metamodel.Metamodel, entityType string) (*predicate.Env, error) {
	return buildEnvWith(entityRecordType(meta, entityType, false))
}

// buildEnvWith is [buildEnv] over a given `entity` record type.
func buildEnvWith(entity predicate.RecordType) (*predicate.Env, error) {
	env := predicate.NewEnv()

	if err := env.DeclareVar("entity", entity); err != nil {
		// coverage-ignore: defensive: DeclareVar only errors on empty name / nil type / redeclare; "entity" is a non-
		// empty constant,
		// entityRecordType never returns nil, and this is the first declaration into a fresh env
		return nil, err
	}
	if err := env.DeclareVar("current_user", userRecordType); err != nil {
		// coverage-ignore: defensive: "current_user" is a non-empty constant with a non-nil userRecordType and no prior
		// declaration, so
		// DeclareVar cannot error here
		return nil, err
	}

	rec := predicate.RecordType{}
	str := predicate.StringType
	num := predicate.NumberType
	boolT := predicate.BoolType
	strList := predicate.ListType{Elem: predicate.StringType}

	funcs := []struct {
		name string
		sig  predicate.FuncSig
	}{
		{"has_role", predicate.FuncSig{Params: []predicate.Type{rec, rec, str}, Return: boolT}},
		{"has_global_role", predicate.FuncSig{Params: []predicate.Type{rec, str}, Return: boolT}},
		{"has_relation", predicate.FuncSig{Params: []predicate.Type{rec, str}, Return: boolT}},
		{"count_relations", predicate.FuncSig{Params: []predicate.Type{rec, str}, Return: num}},
		{"string_in_list", predicate.FuncSig{Params: []predicate.Type{str, strList}, Return: boolT}},
	}
	for _, f := range funcs {
		if err := env.DeclareFunc(f.name, f.sig); err != nil {
			// coverage-ignore: defensive: every func name is a distinct non-empty constant with a non-nil scalar Return
			// and non-nil params, so
			// DeclareFunc cannot error here
			return nil, err
		}
	}
	// The current-user sugar comes from the shared package so an
	// affordance `when:` and a query condition mean the same thing by
	// the same code. Note this env deliberately does NOT take the whole
	// predicatefns stdlib (no match/regex/today) — the ACL surface is
	// intentionally narrower.
	if err := predicatefns.DeclareCurrentUserFuncs(env); err != nil {
		return nil, err
	}
	return env, nil
}

// entityRecordType builds the RecordType for an entity type's
// properties. id and type are always present; each property maps per
// propertyPredicateType. Unsupported property types are omitted (DR-C2).
// withRollups declares each roll-up at its declared type too; only the
// load-time roll-up refusal compiles against it.
func entityRecordType(meta *metamodel.Metamodel, entityType string, withRollups bool) predicate.RecordType {
	rec := predicate.RecordType{
		"id":   predicate.StringType,
		"type": predicate.StringType,
	}
	if meta == nil {
		// coverage-ignore: defensive: buildEnv is the sole caller and always passes r.meta, which New rejects as nil;
		// meta is never nil on
		// this path
		return rec
	}
	def, ok := meta.Entities[entityType]
	if !ok {
		return rec
	}
	for name, prop := range def.Properties {
		if withRollups {
			prop.Rollup = nil
		}
		if t, ok := propertyPredicateType(meta, prop); ok {
			rec[name] = t
		}
	}
	return rec
}

// propertyPredicateType maps a metamodel property to a predicate type.
// Returns (_, false) for types the predicate type system can't model,
// so the caller omits them from the env (a predicate referencing them
// then fails at compile with "unknown variable" — DR-C2).
//
// The scalar type choice (integer->IntType, date->DateTypeWithLayout,
// boolean->BoolType, string/enum/custom->StringType, file/unknown->omit)
// is delegated to predicatefns.ScalarTypeForProp — the single canonical
// adapter (RR-TBG91). affordances keeps only its own policy: the list
// wrapping here, and the id/type pseudo-fields in entityRecordType. The
// list handling stays local because affordances declares list properties
// as ListType and binds them with coerceList; predicatefns owns the
// scalar decision, not the list-vs-scalar shape.
func propertyPredicateType(meta *metamodel.Metamodel, prop metamodel.PropertyDef) (predicate.Type, bool) {
	elem, ok := predicatefns.ScalarTypeForProp(meta, &prop)
	if !ok {
		return nil, false
	}
	if prop.List {
		return predicate.ListType{Elem: elem}, true
	}
	return elem, true
}

// FieldConditionReads reports static reads of entity in a grant's when
// expression. A whole-record use leaves additional dependencies unknown.
// This only describes dependencies and never decides whether access is granted.
func FieldConditionReads(meta *metamodel.Metamodel, typ, source string) (fields []string, whole bool, err error) {
	env, err := buildEnv(meta, typ)
	if err != nil {
		return nil, false, err
	}
	p, err := predicate.Compile(env, source)
	if err != nil {
		return nil, false, err
	}
	return p.Attributes("entity"), p.UsesWhole("entity"), nil
}
