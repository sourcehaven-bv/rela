package metamodel_test

import (
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func TestCanonicalDate(t *testing.T) {
	date := metamodel.PropertyDef{Type: metamodel.PropertyTypeDate}
	for _, tc := range []struct {
		name    string
		pd      metamodel.PropertyDef
		in      any
		want    any
		changed bool
	}{
		{"canonical stays", date, "2026-12-04", "2026-12-04", false},
		{"timestamp loses its time", date, "2026-12-04T10:00:00Z", "2026-12-04", true},
		{"offset crosses midnight in UTC", date, "2026-12-04T23:00:00-05:00", "2026-12-05", true},
		{"local time without zone", date, "2026-12-04T10:00:00", "2026-12-04", true},
		{"time.Time from YAML", date, time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), "2026-12-04", true},
		{"unreadable stays", date, "TBD", "TBD", false},
		{"impossible day stays", date, "2026-02-30", "2026-02-30", false},
		{"number stays", date, 3, 3, false},
		{"datetime untouched", metamodel.PropertyDef{Type: metamodel.PropertyTypeDatetime}, "2026-12-04T10:00:00Z",
			"2026-12-04T10:00:00Z", false},
		{"custom format untouched", metamodel.PropertyDef{Type: metamodel.PropertyTypeDate, Format: "02-01-2006"},
			"2026-12-04", "2026-12-04", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, changed := metamodel.CanonicalDate(tc.pd, tc.in)
			if got != tc.want || changed != tc.changed {
				t.Errorf("CanonicalDate(%v) = %v, %v; want %v, %v", tc.in, got, changed, tc.want, tc.changed)
			}
		})
	}
}
