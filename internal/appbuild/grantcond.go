package appbuild

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
)

// grantEdgeVar is the record a role relation's `when:` names: the grant
// edge itself, with the relation type's declared properties.
const grantEdgeVar = "edge"

// rowVar is the record a conditional `read:`, `update:` or `delete:` entry
// names: the entity's stored row.
const rowVar = "entity"

// grantConditionCompiler compiles a `role_relations:` `when:` against the
// relation type's declared properties (TKT-TKSCSBT). See
// [compileGrantCondition] for what it accepts.
func grantConditionCompiler(meta *metamodel.Metamodel) acl.GrantConditionCompiler {
	return func(relType, source string) (*acl.GrantCondition, error) {
		def, ok := meta.GetRelationDef(relType)
		if !ok {
			return nil, fmt.Errorf("relation type %q is not declared in the schema", relType)
		}
		return compileGrantCondition(meta, grantEdgeVar, def.Properties, source)
	}
}

// rowConditionCompiler compiles the `when:` of a role's own entry against
// the entity type's declared properties (TKT-3X3P163). See
// [compileGrantCondition] for what it accepts. It also refuses an enum value
// the property does not have, because that condition would hide every row.
func rowConditionCompiler(meta *metamodel.Metamodel) acl.RowConditionCompiler {
	return func(entityType, source string) (*acl.GrantCondition, error) {
		def, ok := meta.Entities[entityType]
		if !ok {
			return nil, fmt.Errorf("%q is not an entity type of the schema; name the type itself, "+
				"not an alias", entityType)
		}
		cond, err := compileGrantCondition(meta, rowVar, def.Properties, source)
		if err != nil {
			return nil, err
		}
		for _, term := range cond.Terms {
			prop := def.Properties[term.Property]
			if prop.Rollup != nil {
				return nil, fmt.Errorf("entity.%s is a roll-up; a condition compares a stored value", term.Property)
			}
			allowed := metamodel.EnumValues(prop, meta)
			if !term.Date && len(allowed) > 0 && !slices.Contains(allowed, term.Literal) {
				return nil, fmt.Errorf("entity.%s never equals %q; its values are %s",
					term.Property, term.Literal, strings.Join(allowed, ", "))
			}
		}
		return cond, nil
	}
}

// compileGrantCondition compiles source over the record named by varName,
// whose fields are props. It accepts only what [acl.GrantCondition.Bind]
// lowers exactly into a store query:
//
//   - an AND of comparisons `<varName>.<prop> <op> <operand>`
//   - on a `date` property with the default format: ==, <, <=, >, >= against
//     today() or a date literal at UTC midnight
//   - on a string or enum property: == against a non-empty literal
//
// A datetime property is refused because a stored datetime keeps its offset,
// so its byte order is not its time order.
func compileGrantCondition(
	meta *metamodel.Metamodel, varName string, props map[string]metamodel.PropertyDef, source string,
) (*acl.GrantCondition, error) {
	env := predicate.NewEnv()
	if err := env.DeclareVar(varName, propertyRecordType(meta, props)); err != nil {
		return nil, err
	}
	if err := predicatefns.Declare(env); err != nil {
		return nil, err
	}
	prog, err := predicate.Compile(env, source)
	if err != nil {
		if kw := reservedProperty(props); kw != "" {
			return nil, fmt.Errorf("%w (property %q is a reserved word, so %s.%s cannot be written; "+
				"rename it, for example to valid_%s)", err, kw, varName, kw, kw)
		}
		return nil, err
	}
	cmps, ok := prog.OrderedConjunction(varName, map[string]bool{"today": true})
	if !ok {
		return nil, fmt.Errorf("must be an AND of comparisons `%s.<property> <op> <value>`, "+
			"with today() or a literal as the value", varName)
	}
	cond := &acl.GrantCondition{Source: source}
	for _, c := range cmps {
		term, err := grantTerm(varName, props, c)
		if err != nil {
			return nil, err
		}
		cond.Terms = append(cond.Terms, term)
	}
	return cond, nil
}

// grantTerm maps one comparison to a term, checking it against the
// property's declared type.
func grantTerm(
	varName string, props map[string]metamodel.PropertyDef, c predicate.OrderedComparison,
) (acl.GrantTerm, error) {
	at := varName + "." + c.Attribute
	prop, ok := props[c.Attribute]
	if !ok {
		return acl.GrantTerm{}, fmt.Errorf("%s is not a declared property", at)
	}
	if prop.List {
		return acl.GrantTerm{}, fmt.Errorf("%s is a list; a condition compares one value", at)
	}
	term := acl.GrantTerm{Property: c.Attribute, Op: grantOps[c.Op]}
	switch prop.Type {
	case metamodel.PropertyTypeDate:
		if prop.Format != "" && prop.Format != metamodel.DefaultDateFormat {
			return acl.GrantTerm{}, fmt.Errorf("%s has format %q; a condition needs the default %s",
				at, prop.Format, metamodel.DefaultDateFormat)
		}
		term.Date = true
		switch c.Func {
		case "today":
			term.Operand = acl.OperandToday
		default:
			d, isDate := c.Literal.(predicate.Date)
			if !isDate {
				return acl.GrantTerm{}, fmt.Errorf("%s compares with a non-date", at)
			}
			lit := d.Time().UTC()
			if !lit.Equal(lit.Truncate(utcDay)) {
				return acl.GrantTerm{}, fmt.Errorf("%s compares with %s, which has a time of day; "+
					"a date property compares with a date", at, lit.Format(time.RFC3339))
			}
			term.Literal = lit.Format(time.DateOnly)
		}
	case metamodel.PropertyTypeDatetime:
		return acl.GrantTerm{}, fmt.Errorf("%s is a datetime; declare it as a date "+
			"(a stored datetime keeps its offset, so the store cannot compare it exactly)", at)
	default:
		s, isString := c.Literal.(predicate.String)
		if c.Op != "==" || !isString || s.String() == "" {
			return acl.GrantTerm{}, fmt.Errorf("%s: only a date property may be ordered or "+
				"compared with today(); others compare with == and a non-empty text", at)
		}
		term.Literal = s.String()
	}
	if err := term.CheckShape(); err != nil {
		return acl.GrantTerm{}, err
	}
	return term, nil
}

// reservedProperty returns a declared property whose name is a
// reserved word of the condition language, or "" if there is none. Such a
// property cannot be named in a condition; `until` is the likely one.
func reservedProperty(props map[string]metamodel.PropertyDef) string {
	for _, kw := range []string{"until", "end", "do", "then", "repeat", "function", "local", "return", "in"} {
		if _, ok := props[kw]; ok {
			return kw
		}
	}
	return ""
}

// utcDay is the length of a UTC calendar day: a date literal must start one.
const utcDay = 24 * time.Hour

var grantOps = map[string]acl.GrantOp{
	"==": acl.GrantEq, ">=": acl.GrantGE, ">": acl.GrantGT, "<=": acl.GrantLE, "<": acl.GrantLT,
}

// propertyRecordType is the record of declared properties only, without the
// built-in fields predicatefns.EntityRecordType adds for an entity.
func propertyRecordType(meta *metamodel.Metamodel, props map[string]metamodel.PropertyDef) predicate.RecordType {
	rt := make(predicate.RecordType, len(props))
	for name, prop := range props {
		p := prop
		scalar, ok := predicatefns.ScalarTypeForProp(meta, &p)
		if !ok {
			continue
		}
		if prop.List {
			rt[name] = predicate.ListType{Elem: scalar}
			continue
		}
		rt[name] = scalar
	}
	return rt
}
