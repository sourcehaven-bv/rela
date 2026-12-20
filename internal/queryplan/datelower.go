package queryplan

import (
	"time"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// lowerDate lowers a comparison of a date property with a date operand
// (TKT-4Z2BIRG). The store reads a stored date as UTC midnight of its day
// ([store.OrderDate]), as Go does, so an operand instant T compares with
// it through D, the UTC day of T. When T is not midnight no stored date
// equals it, `<` reads as `<= D` and `>=` as `> D`.
func (l lowerer) lowerDate(c predicate.Comparison) (LoweredCond, error) {
	refuse := func(reason string) (LoweredCond, error) {
		return LoweredCond{}, &UnsupportedConditionError{Construct: describeComparison(c), Reason: reason}
	}
	if !isoDateOnEveryType(l.meta, l.types, c.Attribute) {
		return refuse("a date comparison needs a declared date property in the default YYYY-MM-DD format " +
			"(not a datetime, a list or a custom format)")
	}
	t, reason := l.dateOperand(c)
	if reason != "" {
		return refuse(reason)
	}
	t = t.UTC()
	if t.Year() < 0 || t.Year() > 9999 {
		return refuse("the date is outside the years 0000 to 9999")
	}
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	exact := t.Equal(day)
	at := func(op store.PropOp) LoweredCond {
		return LoweredCond{Op: store.CondProp, Prop: store.PropPredicate{
			Property: c.Attribute, Op: op, Value: day.Format(metamodel.DefaultDateFormat), Kind: store.OrderDate,
		}}
	}
	switch c.Order {
	case "<":
		if exact {
			return at(store.PropLess), nil
		}
		return at(store.PropLessEqual), nil
	case "<=":
		return at(store.PropLessEqual), nil
	case ">":
		return at(store.PropGreater), nil
	case ">=":
		if exact {
			return at(store.PropGreaterEqual), nil
		}
		return at(store.PropGreater), nil
	}
	if !exact {
		return refuse("an equality with a time of day never holds for a date; compare with the day instead")
	}
	eq := LoweredCond{Op: store.CondAnd, Args: []LoweredCond{at(store.PropGreaterEqual), at(store.PropLessEqual)}}
	if c.NotEqual {
		return LoweredCond{Op: store.CondNot, Args: []LoweredCond{eq}}, nil
	}
	return eq, nil
}

// dateOperand is the instant a date comparison compares with: the literal,
// or today() or now() at the request's read time.
func (l lowerer) dateOperand(c predicate.Comparison) (at time.Time, reason string) {
	switch c.Func {
	case "":
		return c.Time, ""
	case predicatefns.FuncToday, predicatefns.FuncNow:
		if l.readTime.IsZero() {
			return time.Time{}, c.Func + "() needs the request's read time, which this caller does not bind"
		}
		now := l.readTime.UTC()
		if c.Func == predicatefns.FuncNow {
			return now, ""
		}
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC), ""
	default:
		return time.Time{}, c.Func + "() is not a date the store can compare with"
	}
}

// isoDateOnEveryType reports whether prop is a scalar date in the default
// YYYY-MM-DD format on every type, the one date whose stored text the
// store can order.
func isoDateOnEveryType(meta *metamodel.Metamodel, types []string, prop string) bool {
	return everyTypeProp(meta, types, prop, IsISODate)
}

// IsISODate reports whether pd is a scalar date in the default YYYY-MM-DD
// format: the one date shape [store.OrderDate] orders by its text. A list
// filter and a condition decide date pushdown with this same check.
func IsISODate(pd metamodel.PropertyDef) bool {
	return !pd.List && pd.Type == metamodel.PropertyTypeDate && pd.GetDateFormat() == metamodel.DefaultDateFormat
}
