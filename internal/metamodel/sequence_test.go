package metamodel_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

const sequenceShapeSchema = `version: "1.0"
entities:
  invoice:
    label: Invoice
    id_prefix: "INV-"
    FACES
    properties:
      PROP
relations: {}
`

func parseSequenceSchema(prop, faces string) (*metamodel.Metamodel, error) {
	return metamodel.Parse([]byte(strings.NewReplacer("PROP", prop, "FACES", faces).Replace(sequenceShapeSchema)))
}

func TestSequence_Load(t *testing.T) {
	t.Parallel()
	seq := func(body string) string { return `no: {type: string, sequence: {` + body + `}}` }
	tests := []struct {
		name, prop, faces string
		want              string // "" means the schema loads
	}{
		{name: "plain", prop: seq(`format: "{number}"`)},
		{name: "full", prop: seq(`format: "INV/{year}/{month}/{day}/{number:4}-x", reset: day, time_zone: Europe/Amsterdam`)},
		{name: "date without reset", prop: seq(`format: "{year}-{number}"`), want: "{year} in the format needs a reset"},
		{name: "date finer than reset", prop: seq(`format: "{year}{month}-{number}", reset: year`),
			want: "{month} in the format needs a reset at least every month"},
		{name: "no format", prop: seq(`reset: year`), want: "format is required"},
		{name: "no number", prop: seq(`format: "INV"`), want: "needs {number}"},
		{name: "two numbers", prop: seq(`format: "{number}-{number}"`), want: "more than one"},
		{name: "unknown placeholder", prop: seq(`format: "{week}-{number}"`), want: "unknown placeholder {week}"},
		{name: "width zero", prop: seq(`format: "{number:0}"`), want: "width"},
		{name: "width too large", prop: seq(`format: "{number:13}"`), want: "width"},
		{name: "width padded", prop: seq(`format: "{number:04}"`), want: "width"},
		{name: "loose brace", prop: seq(`format: "a}{number}"`), want: "brace"},
		{name: "digit before", prop: seq(`format: "A1{number}"`), want: "not a digit"},
		{name: "digit after", prop: seq(`format: "{number}0"`), want: "not a digit"},
		{name: "year beside number", prop: seq(`format: "{year}{number}"`), want: "not a digit"},
		{name: "control character", prop: seq(`format: "a\n{number}"`), want: "cannot be printed"},
		{name: "outer space", prop: seq(`format: " {number}"`), want: "space"},
		{name: "too long", prop: seq(`format: "` + strings.Repeat("a", 60) + `{number}"`), want: "longer than"},
		{name: "unknown reset", prop: seq(`format: "{number}", reset: week`), want: "not one of"},
		{name: "reset without its date", prop: seq(`format: "{year}-{number}", reset: month`), want: "needs {month}"},
		{name: "unknown zone", prop: seq(`format: "{number}", time_zone: Mars/Base`), want: "IANA"},
		{name: "local zone", prop: seq(`format: "{number}", time_zone: Local`), want: "IANA"},
		{name: "wrong type", prop: `no: {type: integer, sequence: {format: "{number}"}}`, want: "needs type string"},
		{name: "required", prop: `no: {type: string, required: true, sequence: {format: "{number}"}}`, want: "combined with required"},
		{name: "default", prop: `no: {type: string, default: x, sequence: {format: "{number}"}}`, want: "combined with default"},
		{name: "list", prop: `no: {type: string, list: true, sequence: {format: "{number}"}}`, want: "combined with list"},
		{name: "faces", prop: seq(`format: "{number}"`), faces: "faces: {draft: {}, live: {}}", want: "faces"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, err := parseSequenceSchema(tc.prop, tc.faces)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("parse: %v", err)
				}
				if !m.Entities["invoice"].Properties["no"].Unique {
					t.Error("a sequence property must be unique")
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), `"no"`) {
				t.Fatalf("error = %v, want one that names the property and %q", err, tc.want)
			}
		})
	}
}

func TestSequence_Series(t *testing.T) {
	t.Parallel()
	newYear := time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)
	tests := []struct {
		name          string
		def           metamodel.SequenceDef
		period, value string
	}{
		{"never", metamodel.SequenceDef{Format: "T-{number:3}"}, "", "T-007"},
		{"utc", metamodel.SequenceDef{Format: "{year}/{number}", Reset: "year"}, "2026", "2026/7"},
		{"zone", metamodel.SequenceDef{Format: "{year}/{number}", Reset: "year", TimeZone: "Europe/Amsterdam"}, "2027", "2027/7"},
		{"month", metamodel.SequenceDef{Format: "{month}-{year}/{number:2}x", Reset: "month"}, "2026-12", "12-2026/07x"},
		{"day", metamodel.SequenceDef{Format: "{year}{month}{day}-{number:4}", Reset: "day"}, "2026-12-31", "20261231-0007"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, err := tc.def.Series(newYear)
			if err != nil {
				t.Fatal(err)
			}
			if s.Period != tc.period || s.Value(7) != tc.value {
				t.Errorf("period %q, value %q; want %q, %q", s.Period, s.Value(7), tc.period, tc.value)
			}
		})
	}
	s, _ := metamodel.SequenceDef{Format: "{number:2}"}.Series(newYear)
	if got := s.Value(1234); got != "1234" {
		t.Errorf("a number wider than its width = %q", got)
	}
}

func TestSequence_Shape(t *testing.T) {
	t.Parallel()
	shape := func(prop string) metamodel.ShapeProjection {
		t.Helper()
		m, err := parseSequenceSchema(prop, "")
		if err != nil {
			t.Fatal(err)
		}
		return metamodel.NewShapeProjection(m)
	}
	plain := shape(`a: {type: string}`)
	base := shape(`no: {type: string, sequence: {format: "N-{number}"}}`)
	written := shape(`no: {type: string, sequence: {format: "N-{number}", reset: never, time_zone: UTC}}`)
	yearly := shape(`no: {type: string, sequence: {format: "{year}-{number}", reset: year}}`)

	if base.Hash() != written.Hash() {
		t.Error("a written-out default must not change the shape")
	}
	if base.Hash() == yearly.Hash() {
		t.Error("the reset must be part of the shape")
	}
	kinds := func(from, to metamodel.ShapeProjection) string {
		var out []string
		for _, d := range metamodel.CompareShapes(from, to).Deltas {
			out = append(out, d.Kind)
		}
		return strings.Join(out, " ")
	}
	if got := kinds(plain, base); !strings.Contains(got, "sequence_property_added") {
		t.Errorf("added: %s", got)
	}
	if got := kinds(shape(`no: {type: string}`), base); got != "sequence_property_added" {
		t.Errorf("sequence on an existing property: %s", got)
	}
	if got := kinds(base, yearly); got != "property_sequence_changed" {
		t.Errorf("changed: %s", got)
	}
}
