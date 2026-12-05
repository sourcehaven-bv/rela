package entitymanager

import (
	"reflect"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// A decimal that arrives as a number is stored as text, so the stored type
// does not depend on the client (TKT-DTUAG3U).
func TestStoreDecimalsAsText(t *testing.T) {
	t.Parallel()
	meta, err := metamodel.Parse([]byte(`version: "1.0"
entities:
  invoice:
    label: Invoice
    plural: invoices
    id_type: manual
    properties:
      price:
        type: decimal
      rates:
        type: decimal
        list: true
      qty:
        type: integer
      lines:
        type: rows
        rows:
          max: 5
          fields:
            amount: {type: decimal}
            note: {type: string}
`))
	if err != nil {
		t.Fatalf("metamodel.Parse: %v", err)
	}

	tests := []struct {
		name string
		in   map[string]any
		want map[string]any
	}{
		{"float", map[string]any{"price": 12.5}, map[string]any{"price": "12.5"}},
		{"int", map[string]any{"price": 3}, map[string]any{"price": "3"}},
		{"text kept", map[string]any{"price": "12.50"}, map[string]any{"price": "12.50"}},
		{"list", map[string]any{"rates": []any{0.1, "0.20"}}, map[string]any{"rates": []any{"0.1", "0.20"}}},
		{"invalid left for validation", map[string]any{"price": true}, map[string]any{"price": true}},
		{"rows cells", map[string]any{"lines": []any{map[string]any{"amount": 1.5, "note": "a"}}},
			map[string]any{"lines": []any{map[string]any{"amount": "1.5", "note": "a"}}}},
		{"other types untouched", map[string]any{"qty": 4.0}, map[string]any{"qty": 4.0}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			canonicalizeStoredProps(meta, "invoice", tc.in)
			if !reflect.DeepEqual(tc.in, tc.want) {
				t.Errorf("got %#v, want %#v", tc.in, tc.want)
			}
		})
	}
}

// A date in the default format is stored as its UTC day, so the store can
// compare it (TKT-4Z2BIRG).
func TestStoreDatesCanonically(t *testing.T) {
	t.Parallel()
	meta, err := metamodel.Parse([]byte(`version: "1.0"
entities:
  task:
    label: Task
    plural: tasks
    id_type: manual
    properties:
      due:
        type: date
      dues:
        type: date
        list: true
      dutch:
        type: date
        format: "02-01-2006"
      stamp:
        type: datetime
`))
	if err != nil {
		t.Fatalf("metamodel.Parse: %v", err)
	}
	for _, tc := range []struct {
		name string
		in   map[string]any
		want map[string]any
	}{
		{"timestamp", map[string]any{"due": "2026-12-04T23:00:00-05:00"}, map[string]any{"due": "2026-12-05"}},
		{"canonical kept", map[string]any{"due": "2026-12-04"}, map[string]any{"due": "2026-12-04"}},
		{"invalid left for validation", map[string]any{"due": "TBD"}, map[string]any{"due": "TBD"}},
		{"list", map[string]any{"dues": []any{"2026-12-04T10:00:00Z", "x"}}, map[string]any{"dues": []any{"2026-12-04", "x"}}},
		{"custom format untouched", map[string]any{"dutch": "04-12-2026"}, map[string]any{"dutch": "04-12-2026"}},
		{"datetime untouched", map[string]any{"stamp": "2026-12-04T10:00:00Z"}, map[string]any{"stamp": "2026-12-04T10:00:00Z"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			canonicalizeStoredProps(meta, "task", tc.in)
			if !reflect.DeepEqual(tc.in, tc.want) {
				t.Errorf("got %#v, want %#v", tc.in, tc.want)
			}
		})
	}
}
