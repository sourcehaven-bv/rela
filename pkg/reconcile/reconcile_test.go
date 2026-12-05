package reconcile_test

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/pkg/reconcile"
	"github.com/Sourcehaven-BV/rela/pkg/viewhash"
)

// TestPeerElement_Golden builds an element the way a peer outside rela does,
// from plain fields, and pins the values internal/reconcile
// TestFingerprint_Golden pins for the same row.
func TestPeerElement_Golden(t *testing.T) {
	ticket := viewhash.Entity{
		ID: "TKT-1", Type: "ticket",
		Properties: map[string]any{"title": "Hello", "priority": 3},
		Content:    "Body text.",
	}
	faced := ticket
	faced.Face = "draft"
	tests := []struct {
		name, address, fp string
		row               viewhash.Entity
	}{
		{"entity", "ticket/TKT-1", "9265845eb2662ed7c12ccf91aec65aae", ticket},
		{"faced entity", "ticket/TKT-1@draft", "6d35514c03a472558d01d9e84138dcfb", faced},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			el := reconcile.Element{
				Kind:    reconcile.KindEntity,
				Address: reconcile.EntityAddress(tc.row.Type, tc.row.ID, tc.row.Face),
				Hash:    viewhash.SumEntity(tc.row),
			}
			if el.Address != tc.address {
				t.Errorf("address = %q, want %q", el.Address, tc.address)
			}
			if got := el.Fingerprint().String(); got != tc.fp {
				t.Errorf("fingerprint = %s, want %s", got, tc.fp)
			}
		})
	}
}

func TestRangeAndColumns(t *testing.T) {
	el := reconcile.Element{Kind: reconcile.KindEntity, Address: "x/X-1", Hash: viewhash.SumEntity(viewhash.Entity{ID: "X-1", Type: "x"})}
	r := reconcile.Range{}.Add(el)
	if r.Count != 1 || r.Remove(el) != (reconcile.Range{}) {
		t.Fatalf("add/remove did not invert: %+v", r)
	}
	if got := r.Merge(reconcile.Range{}); got != r {
		t.Fatalf("merge with empty changed the range")
	}
	c := el.Columns()
	var sums [4]uint64
	for i, l := range c.Limbs {
		sums[i] = uint64(l)
	}
	if reconcile.FingerprintFromLimbSums(sums) != el.Fingerprint() {
		t.Fatalf("columns do not fold back to the fingerprint")
	}
	if _, err := reconcile.ParseFingerprint(el.Fingerprint().String()); err != nil {
		t.Fatal(err)
	}
	if _, err := reconcile.ParseKind('Z'); err == nil {
		t.Fatal("ParseKind accepted Z")
	}
}
