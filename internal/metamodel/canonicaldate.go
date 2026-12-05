package metamodel

import "time"

// CanonicalDate returns v as a default-format `date` property is stored
// (TKT-4Z2BIRG): the YYYY-MM-DD text of its UTC day. A string
// [ParseDateValue] reads and a time.Time are rewritten; any other value is
// returned as it is, for validation to report. changed reports a rewrite. A
// property that is not a date in the default format is never rewritten: a
// custom `format:` is the operator's chosen storage form.
//
// The UTC day, not the day in a written offset, because the condition
// engine compares instants: `2026-12-04T23:00:00-05:00` is on 2026-12-05.
// The time of day is lost, which is what a date property means.
func CanonicalDate(pd PropertyDef, v any) (out any, changed bool) {
	if pd.Type != PropertyTypeDate || pd.GetDateFormat() != DefaultDateFormat {
		return v, false
	}
	var t time.Time
	switch val := v.(type) {
	case time.Time:
		t = val
	case string:
		parsed, err := ParseDateValue(val, &pd)
		if err != nil {
			return v, false
		}
		t = parsed
	default:
		return v, false
	}
	s := t.UTC().Format(DefaultDateFormat)
	if str, isStr := v.(string); isStr && str == s {
		return v, false
	}
	return s, true
}
