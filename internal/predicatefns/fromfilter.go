package predicatefns

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/filter"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
)

// ErrUnknownProperty marks a [FromFilter] error for a clause that names a
// property the entity type does not declare.
var ErrUnknownProperty = errors.New("unknown property")

// ErrNotTranspilable marks a [FromFilter] error for a clause the legacy
// filter matcher accepts but no predicate expresses exactly: fuzzy with a
// wildcard, a wildcard on a list, or a property type predicate does not model. Every other
// FromFilter error is a mistake in the clause.
var ErrNotTranspilable = errors.New("not transpilable")

// FromFilter transpiles a parsed filter (the legacy `--where` /
// metamodel `When:`/`Then:` string syntax) into an equivalent predicate
// SOURCE expression over the `entity` record. The result is a string
// meant to be predicate.Compile'd against an Env built with
// EntityRecordType(meta, def) + Declare (so the host funcs match/regex/
// fuzzy/contains and the typed literals resolve).
//
// It lives in internal/predicatefns — NOT internal/filter — because it
// references the host-function names (FuncMatch etc.) and predicatefns
// already imports filter (a transpiler in filter would be a cycle).
//
// Typing: a value is emitted as a typed literal matching the property's
// declared predicate type (so `count>9` compiles numeric, `due<'2026-..'`
// as a date), driven by ScalarTypeForProp / the entity def. An unknown
// property, or an operator the property type can't support, is a
// transpile ERROR — never a silently-different predicate (RR-NKWJS6).
//
// The empty/missing-value contract (RR-S251K, pinned in
// parity_missing_test.go) is reproduced with presence guards:
//
//	prop=value   -> entity.prop ~= nil and entity.prop == <value>
//	prop!=value  -> entity.prop ~= nil and entity.prop ~= <value>
//	prop=        -> (entity.prop == nil or entity.prop == '')  (see emptyValueForm)
//	prop!=       -> entity.prop ~= nil and entity.prop ~= ''
//
// The result can be joined to another with `and` as it is. It is not wrapped
// in parentheses, because predicate refuses them around a bare call.
//
// User values are escaped as Lua string literals via luaStringLiteral so
// a value containing a quote/backslash/newline cannot break out of the
// generated source (RR-TQEHO4).
func FromFilter(meta *metamodel.Metamodel, def *metamodel.EntityDef, f *filter.Filter) (string, error) {
	prop, ok := def.Properties[f.Property]
	if !ok {
		return "", fmt.Errorf("%w %q", ErrUnknownProperty, f.Property)
	}
	if prop.Rollup != nil {
		return "", fmt.Errorf("predicatefns: property %q is a roll-up, computed on read and never stored; "+
			"a condition cannot read it", f.Property)
	}
	elem, modeled := ScalarTypeForProp(meta, &prop)
	if !modeled {
		return "", fmt.Errorf("predicatefns: property %q has a type (%s) that predicate cannot model: %w",
			f.Property, prop.Type, ErrNotTranspilable)
	}
	if prop.List && elem != predicate.StringType {
		return "", fmt.Errorf("predicatefns: list property %q holds %s values, which len and contains cannot take: %w",
			f.Property, prop.Type, ErrNotTranspilable)
	}

	acc := "entity." + f.Property

	if src, ok := emptyValueForm(acc, prop, f); ok {
		return src, nil
	}

	// List properties: filter's `=` is "ANY element matches", `!=` is
	// "NO element matches" — but a missing/empty list matches NEITHER
	// (match.go: missing/empty matches nothing except `prop=` empty).
	if prop.List {
		return fromFilterList(acc, f)
	}

	return fromFilterScalar(acc, prop, f)
}

// emptyValueForm transpiles the empty-value forms prop= and prop!=, which
// test presence whatever the property's type. A list is empty when it has
// no elements. A typed scalar (integer, decimal, boolean, date, datetime)
// reads an empty stored value as nil and cannot be compared with a string,
// so it is tested against nil alone.
func emptyValueForm(acc string, prop metamodel.PropertyDef, f *filter.Filter) (string, bool) {
	if f.Value != "" || f.IsGlob {
		return "", false
	}
	typed := isTypedScalar(prop)
	//nolint:exhaustive // only the two empty-value ops are special; the others are ordinary comparisons
	switch f.Operator {
	case filter.OpEqual:
		if prop.List {
			return fmt.Sprintf("%s(%s) == 0", FuncLen, acc), true
		}
		if typed {
			return acc + " == nil", true
		}
		return fmt.Sprintf("(%s == nil or %s == '')", acc, acc), true
	case filter.OpNotEqual:
		if prop.List {
			return fmt.Sprintf("%s(%s) > 0", FuncLen, acc), true
		}
		if typed {
			return acc + " ~= nil", true
		}
		return fmt.Sprintf("%s ~= nil and %s ~= ''", acc, acc), true
	}
	return "", false
}

func isTypedScalar(prop metamodel.PropertyDef) bool {
	switch prop.Type {
	case metamodel.PropertyTypeInteger, metamodel.PropertyTypeDecimal, metamodel.PropertyTypeBoolean,
		metamodel.PropertyTypeDate, metamodel.PropertyTypeDatetime:
		return true
	default:
		return false
	}
}

// presentGuard is the predicate prefix that reproduces filter's
// universal rule: a missing OR empty property value matches NOTHING
// (except the `prop=` empty form, handled separately). For a string
// property the value can be a non-nil empty string, so both `~= nil`
// and `~= ”` are required; for typed fields (int/date/bool) an empty
// stored value already coerces to Nil, so `~= nil` suffices. Returns a
// guard ending in " and " ready to prefix the comparison.
func presentGuard(acc string, prop metamodel.PropertyDef) string {
	if isTypedScalar(prop) {
		return acc + " ~= nil and "
	}
	return fmt.Sprintf("%s ~= nil and %s ~= '' and ", acc, acc)
}

// fromFilterList maps a list property's = / != to contains(...). filter
// only supports = / != on lists (match.go matchList); any ordered/regex
// op on a list is a transpile error.
func fromFilterList(acc string, f *filter.Filter) (string, error) {
	if f.IsGlob {
		return "", fmt.Errorf("predicatefns: contains compares exactly, not by the wildcard in %q: %w",
			f.Value, ErrNotTranspilable)
	}
	elem := luaStringLiteral(f.Value)
	switch f.Operator {
	case filter.OpEqual:
		// ANY element equals value. A missing/empty list contains
		// nothing, so contains(...) is already false — no guard needed.
		return fmt.Sprintf("%s(%s, %s)", FuncContains, acc, elem), nil
	case filter.OpNotEqual:
		// filter's list != is "NO element equals value" BUT a missing/
		// empty list matches nothing (returns false), not true. So the
		// list must be non-empty AND not contain the value.
		return fmt.Sprintf("%s(%s) > 0 and not %s(%s, %s)", FuncLen, acc, FuncContains, acc, elem), nil
	default:
		return "", fmt.Errorf("predicatefns: operator %q is not supported on a list property", f.Operator)
	}
}

// fromFilterScalar maps a scalar property comparison. Ordered ops emit a
// typed literal; glob/regex/fuzzy emit a host-func call. String equality
// with a glob pattern routes through match(). Unsupported combinations
// (notably fuzzy-with-wildcard) are transpile errors (RR-NKWJS6).
func fromFilterScalar(acc string, prop metamodel.PropertyDef, f *filter.Filter) (string, error) {
	guard := presentGuard(acc, prop)
	switch f.Operator {
	case filter.OpEqual, filter.OpNotEqual:
		if f.IsGlob {
			return fromFilterGlob(acc, guard, f)
		}
		lit, err := typedLiteral(prop, f.Value)
		if err != nil {
			return "", err
		}
		op := "=="
		if f.Operator == filter.OpNotEqual {
			op = "~="
		}
		// Present-guarded so a missing/empty field matches neither = nor
		// != (parity with filter's missing/empty-value contract).
		return fmt.Sprintf("%s%s %s %s", guard, acc, op, lit), nil

	case filter.OpLess, filter.OpLessEqual, filter.OpGreater, filter.OpGreaterEqual:
		lit, err := typedLiteral(prop, f.Value)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s%s %s %s", guard, acc, orderedOp(f.Operator), lit), nil

	case filter.OpRegex:
		return fmt.Sprintf("%s%s(%s, %s)", guard, FuncRegex, acc, luaStringLiteral(f.Value)), nil

	case filter.OpFuzzy:
		// Two-phase fuzzy (fuzzy target + wildcard suffix) has no faithful
		// predicate host-fn equivalent — refuse rather than emit a
		// subtly-different predicate (RR-NKWJS6).
		if f.WildcardRe != nil {
			return "", fmt.Errorf("predicatefns: fuzzy-with-wildcard (%q) has no predicate equivalent: %w",
				f.Value, ErrNotTranspilable)
		}
		return fmt.Sprintf("%s%s(%s, %s)", guard, FuncFuzzy, acc, luaStringLiteral(f.FuzzyTarget)), nil
	}
	return "", fmt.Errorf("predicatefns: unsupported operator %q", f.Operator)
}

// fromFilterGlob maps a glob-pattern string equality/inequality to
// match(). != negates via `not`. The guard reproduces filter's
// missing/empty-matches-nothing rule.
func fromFilterGlob(acc, guard string, f *filter.Filter) (string, error) {
	call := fmt.Sprintf("%s(%s, %s)", FuncMatch, acc, luaStringLiteral(f.Value))
	if f.Operator == filter.OpNotEqual {
		return fmt.Sprintf("%snot %s", guard, call), nil
	}
	return fmt.Sprintf("%s%s", guard, call), nil
}

// typedLiteral renders a filter value as a predicate literal appropriate
// to the property's predicate type. The predicate's compile-time literal
// coercion (walkRelational) then retypes it against the declared field
// type: a date field's string literal parses to a Date, an int field's
// number literal to an Int.
//
//   - Int    -> bare integer number literal (validated here; a
//     non-integer value is a transpile error, matching filter which
//     rejects a non-integer against an integer field).
//   - Decimal -> a Lua string literal, validated here; predicate
//     coerces it to an exact Decimal at compile.
//   - Bool   -> true / false keyword (non-bool value is a transpile error).
//   - Date   -> a date variable ($today, $now, ...) becomes the
//     expression that computes it (dateVariableExpr); anything else a Lua
//     string literal, which predicate coerces to a Date at compile against
//     the field layout. An unparseable date is caught at Compile.
//   - String / everything else -> a Lua string literal.
func typedLiteral(prop metamodel.PropertyDef, value string) (string, error) {
	switch prop.Type {
	case metamodel.PropertyTypeInteger:
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return "", fmt.Errorf("predicatefns: %q is not an integer for an integer property", value)
		}
		return strconv.FormatInt(n, 10), nil
	case metamodel.PropertyTypeDecimal:
		// A string literal keeps the value exact; predicate coerces it to
		// a Decimal at compile.
		if _, _, err := metamodel.ParseDecimal(value); err != nil {
			return "", fmt.Errorf("predicatefns: %q is not a decimal for a decimal property", value)
		}
		return luaStringLiteral(value), nil
	case metamodel.PropertyTypeDate, metamodel.PropertyTypeDatetime:
		if expr, ok := dateVariableExpr(value); ok {
			return expr, nil
		}
		return luaStringLiteral(value), nil
	case metamodel.PropertyTypeBoolean:
		switch value {
		case "true", "false":
			return value, nil
		}
		return "", fmt.Errorf("predicatefns: %q is not a boolean (true/false)", value)
	default:
		// String and enum take a Lua string literal.
		return luaStringLiteral(value), nil
	}
}

// dateVariableExpr turns a filter date variable ($today, $now, $today+7d,
// ...) into the predicate expression that computes it: today(), now() or
// date_add(...). The variable is evaluated at each Matches call with the
// evaluator's read time, so a compiled program cached across requests
// never keeps the day it was compiled on. Any other value reports false;
// predicate's compile-time coercion then parses it as a date literal
// against the field layout.
func dateVariableExpr(value string) (string, bool) {
	v, ok := filter.DateVariable(value)
	if !ok {
		return "", false
	}
	if v.Now {
		return FuncNow + "()", true
	}
	call := FuncToday + "()"
	if v.Days == 0 {
		return call, true
	}
	return fmt.Sprintf("%s(%s, %d, 'day')", FuncDateAdd, call, v.Days), true
}

func orderedOp(op filter.Operator) string {
	switch op {
	case filter.OpLess:
		return "<"
	case filter.OpLessEqual:
		return "<="
	case filter.OpGreater:
		return ">"
	case filter.OpGreaterEqual:
		return ">="
	default:
		return "?"
	}
}

// luaStringLiteral renders s as a single-quoted Lua string literal with
// every metacharacter escaped, so an arbitrary user value (incl. quotes,
// backslashes, newlines, control bytes) cannot break out of the
// generated predicate source (RR-TQEHO4). Uses Lua decimal `\ddd`
// escapes for control bytes.
func luaStringLiteral(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('\'')
	for i := range len(s) {
		c := s[i]
		switch c {
		case '\'':
			b.WriteString(`\'`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case 0:
			b.WriteString(`\0`)
		default:
			if c < 0x20 || c == 0x7f {
				fmt.Fprintf(&b, `\%d`, c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte('\'')
	return b.String()
}
