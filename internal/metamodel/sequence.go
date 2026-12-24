package metamodel

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // a sequence names an IANA zone, which a minimal host may lack
	"unicode"
	"unicode/utf8"
)

// The periods after which a sequence starts again at 1.
const (
	SequenceResetNever = "never"
	SequenceResetYear  = "year"
	SequenceResetMonth = "month"
	SequenceResetDay   = "day"
)

// maxSequenceFormat and maxSequenceWidth bound a sequence format.
const (
	maxSequenceFormat = 64
	maxSequenceWidth  = 12
)

// SequenceDef makes a string property a number that rela assigns when the
// entity is created, such as INV/2026/0042 (TKT-YGCBXGR).
type SequenceDef struct {
	// Format is literal text around exactly one {number} or {number:N}, where
	// N is the minimum width, and the date parts of the Reset period.
	Format string `yaml:"format" json:"format"`
	// Reset is the period after which the number starts again at 1: never
	// (the default), year, month or day.
	Reset string `yaml:"reset,omitempty" json:"reset,omitempty"`
	// TimeZone is the IANA zone that decides which day it is. Default UTC.
	TimeZone string `yaml:"time_zone,omitempty" json:"time_zone,omitempty"`
}

// canonical returns d with a written-out default left empty, so that the two
// spellings are one shape.
func (d SequenceDef) canonical() SequenceDef {
	if d.Reset == SequenceResetNever {
		d.Reset = ""
	}
	if d.TimeZone == "UTC" {
		d.TimeZone = ""
	}
	return d
}

// IsDerived reports whether rela gives the property its value, so that no
// caller, template or configuration may author it.
func (p PropertyDef) IsDerived() bool {
	return p.Computed != "" || p.Rollup != nil || p.Sequence != nil
}

// SequencePropertyNames returns the sequence properties of entityType, sorted.
func SequencePropertyNames(m *Metamodel, entityType string) []string {
	def, ok := m.GetEntityDef(entityType)
	if !ok {
		return nil
	}
	var names []string
	for name, pd := range def.Properties {
		if pd.Sequence != nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// SequenceSeries is one run of numbers: a sequence within one period.
type SequenceSeries struct {
	// Period names the period: "" without a reset, else 2026, 2026-03 or
	// 2026-03-09.
	Period string
	// Prefix and Suffix are the text around the number.
	Prefix, Suffix string
	width          int
}

var sequencePlaceholder = regexp.MustCompile(`\{[^{}]*\}`)

// sequencePart is one literal or placeholder of a parsed format.
type sequencePart struct {
	literal, name string
	width         int
}

// Series returns the run of numbers that an entity created at now belongs to.
func (d SequenceDef) Series(now time.Time) (SequenceSeries, error) {
	parts, err := d.parse()
	if err != nil {
		return SequenceSeries{}, err
	}
	loc, err := d.location()
	if err != nil {
		return SequenceSeries{}, err
	}
	now = now.In(loc)
	var s SequenceSeries
	switch d.Reset {
	case SequenceResetYear:
		s.Period = now.Format("2006")
	case SequenceResetMonth:
		s.Period = now.Format("2006-01")
	case SequenceResetDay:
		s.Period = now.Format(time.DateOnly)
	}
	text := &s.Prefix
	for _, p := range parts {
		switch p.name {
		case "":
			*text += p.literal
		case "number":
			s.width = p.width
			text = &s.Suffix
		case "year":
			*text += now.Format("2006")
		case "month":
			*text += now.Format("01")
		case "day":
			*text += now.Format("02")
		}
	}
	return s, nil
}

// Value returns the property value for number n.
func (s SequenceSeries) Value(n int64) string {
	return s.Prefix + fmt.Sprintf("%0*d", s.width, n) + s.Suffix
}

func (d SequenceDef) location() (*time.Location, error) {
	if d.TimeZone == "" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(d.TimeZone)
	if err != nil || d.TimeZone == "Local" {
		return nil, fmt.Errorf("time_zone %q is not an IANA time zone, such as Europe/Amsterdam", d.TimeZone)
	}
	return loc, nil
}

// parse splits the format and checks everything that concerns it alone.
func (d SequenceDef) parse() ([]sequencePart, error) {
	switch {
	case d.Format == "":
		return nil, errors.New("format is required, such as \"INV/{year}/{number:4}\"")
	case utf8.RuneCountInString(d.Format) > maxSequenceFormat:
		return nil, fmt.Errorf("format is longer than %d characters", maxSequenceFormat)
	case strings.ContainsFunc(d.Format, func(r rune) bool { return !unicode.IsPrint(r) }):
		return nil, errors.New("format has a character that cannot be printed")
	case strings.TrimSpace(d.Format) != d.Format:
		return nil, errors.New("format starts or ends with a space")
	}
	var parts []sequencePart
	numberAt, end := -1, 0
	for _, m := range sequencePlaceholder.FindAllStringIndex(d.Format, -1) {
		if m[0] > end {
			parts = append(parts, sequencePart{literal: d.Format[end:m[0]]})
		}
		end = m[1]
		p, err := parseSequencePlaceholder(d.Format[m[0]+1 : m[1]-1])
		if err != nil {
			return nil, err
		}
		if p.name == "number" {
			if numberAt >= 0 {
				return nil, errors.New("format has more than one {number}")
			}
			numberAt = len(parts)
		}
		parts = append(parts, p)
	}
	if end < len(d.Format) {
		parts = append(parts, sequencePart{literal: d.Format[end:]})
	}
	for _, p := range parts {
		if strings.ContainsAny(p.literal, "{}") {
			return nil, errors.New("format has a brace that is not part of a placeholder")
		}
	}
	if numberAt < 0 {
		return nil, errors.New("format needs {number}")
	}
	if digitBeside(parts, numberAt) {
		return nil, errors.New("format needs a character that is not a digit between {number} and what is next to it")
	}
	return parts, nil
}

func parseSequencePlaceholder(name string) (sequencePart, error) {
	switch name {
	case "number", "year", "month", "day":
		return sequencePart{name: name}, nil
	}
	if width, ok := strings.CutPrefix(name, "number:"); ok {
		n, err := strconv.Atoi(width)
		if err != nil || n < 1 || n > maxSequenceWidth || strconv.Itoa(n) != width {
			return sequencePart{}, fmt.Errorf("{%s}: the width must be from 1 to %d", name, maxSequenceWidth)
		}
		return sequencePart{name: "number", width: n}, nil
	}
	return sequencePart{}, fmt.Errorf("unknown placeholder {%s}; use {number}, {number:4}, {year}, {month} or {day}", name)
}

// digitBeside reports whether a digit can stand directly next to the number,
// which would make a stored value ambiguous.
func digitBeside(parts []sequencePart, at int) bool {
	if at > 0 {
		before := parts[at-1]
		if before.name != "" || isASCIIDigit(before.literal[len(before.literal)-1]) {
			return true
		}
	}
	if at < len(parts)-1 {
		after := parts[at+1]
		return after.name != "" || isASCIIDigit(after.literal[0])
	}
	return false
}

func isASCIIDigit(c byte) bool { return c >= '0' && c <= '9' }

// problems returns what is wrong with the declaration by itself.
func (d SequenceDef) problems() []string {
	var out []string
	if _, err := d.location(); err != nil {
		out = append(out, err.Error())
	}
	parts, err := d.parse()
	if err != nil {
		return append(out, err.Error())
	}
	var needs []string
	switch d.Reset {
	case "", SequenceResetNever:
	case SequenceResetYear:
		needs = []string{"year"}
	case SequenceResetMonth:
		needs = []string{"year", "month"}
	case SequenceResetDay:
		needs = []string{"year", "month", "day"}
	default:
		return append(out, fmt.Sprintf("reset %q is not one of never, year, month, day", d.Reset))
	}
	for _, name := range []string{"year", "month", "day"} {
		has := slices.ContainsFunc(parts, func(p sequencePart) bool { return p.name == name })
		switch needed := slices.Contains(needs, name); {
		case needed && !has:
			out = append(out, fmt.Sprintf("reset: %s needs {%s} in the format, or two periods would give the same number",
				d.Reset, name))
		case has && !needed:
			out = append(out, fmt.Sprintf("{%s} in the format needs a reset at least every %s", name, name))
		}
	}
	return out
}

// HasDate reports whether the value depends on the date of creation.
func (d SequenceDef) HasDate() bool {
	parts, err := d.parse()
	return err == nil && slices.ContainsFunc(parts, func(p sequencePart) bool {
		return p.name != "" && p.name != "number"
	})
}

// validateSequenceOptions checks the `sequence:` option of one property.
func validateSequenceOptions(schemaName, propName string, pd PropertyDef, entityProp bool) []string {
	if pd.Sequence == nil {
		return nil
	}
	at := fmt.Sprintf("%s: property %q: sequence", schemaName, propName)
	if !entityProp {
		return []string{at + " is only supported on entity properties"}
	}
	var errs []string
	for _, p := range pd.Sequence.problems() {
		errs = append(errs, at+": "+p)
	}
	if pd.Type != PropertyTypeString {
		errs = append(errs, fmt.Sprintf("%s needs type string, not %q", at, pd.Type))
	}
	for _, c := range []struct {
		set  bool
		name string
	}{
		{pd.List, "list"},
		{pd.Required, "required"},
		{pd.Default != "", "default"},
		{pd.Computed != "", "computed"},
		{pd.Rollup != nil, "rollup"},
		{len(pd.Values) > 0, "values"},
		{pd.Format != "", "format"},
	} {
		if c.set {
			errs = append(errs, fmt.Sprintf("%s cannot be combined with %s: rela assigns the value on create", at, c.name))
		}
	}
	return errs
}

// validateSequenceFaces refuses a sequence on a type with faces: `unique:`
// holds per face, while every face of one entity would need the same number.
func validateSequenceFaces(m *Metamodel) []string {
	var errs []string
	for typ, def := range m.Entities {
		if len(def.Faces) == 0 {
			continue
		}
		for name, pd := range def.Properties {
			if pd.Sequence != nil {
				errs = append(errs, fmt.Sprintf(
					"entity %q: property %q: sequence is not supported on a type that declares faces", typ, name))
			}
		}
	}
	slices.Sort(errs)
	return errs
}

// markSequencesUnique sets Unique on every sequence property. A number is
// unique by definition, so the schema does not have to repeat it.
func markSequencesUnique(m *Metamodel) {
	for _, def := range m.Entities {
		for name, pd := range def.Properties {
			if pd.Sequence != nil {
				pd.Unique = true
				def.Properties[name] = pd
			}
		}
	}
}
