package viewhash_test

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/pkg/viewhash"
)

// TestSumIsStable pins the same values as internal/canonical TestHash_Golden.
func TestSumIsStable(t *testing.T) {
	tests := []struct {
		name string
		got  viewhash.Digest
		want string
	}{
		{"entity", viewhash.SumEntity("TKT-1", "", "ticket", ticketProps(), "Body text."), "ed9c2dbb80ae1b438008d5865fcbb8e76edaae23fe718d6d9f827ab288e5879c"},
		{"faced entity", viewhash.SumEntity("TKT-1", "draft", "ticket", ticketProps(), "Body text."), "d41058f7fd740ce44ba6e6df93e463ddffcc91478bcf0c9bae3714e0e9e6bd91"},
		{"relation", viewhash.SumRelation("TKT-1", "draft", "affects", "CON-1", map[string]any{"weight": 2}, ""), "6e92ee6ca2f9eb4927c1234db80a92e317f8620eadbd79b3a5755ca812b8a215"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got.String() != tc.want {
				t.Fatalf("hash = %s, want %s; changing it breaks every peer and stored hash", tc.got, tc.want)
			}
		})
	}
}

func TestParseDigestRoundTrip(t *testing.T) {
	d := viewhash.SumEntity("X-1", "", "x", nil, "")
	got, err := viewhash.ParseDigest(d.String())
	if err != nil || got != d {
		t.Fatalf("ParseDigest(%s) = %v, %v", d, got, err)
	}
	for _, bad := range []string{"", "ABC", d.String()[:63] + "G"} {
		if _, err := viewhash.ParseDigest(bad); err == nil {
			t.Errorf("ParseDigest(%q) accepted", bad)
		}
	}
}

func ticketProps() map[string]any { return map[string]any{"title": "Hello", "priority": 3} }

// TestSumEntity_FoldsBackendRepresentations checks that values one backend
// decodes differently from another hash the same.
func TestSumEntity_FoldsBackendRepresentations(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600))
	tests := []struct {
		name string
		a, b any
	}{
		{"int and whole float", 2, 2.0},
		{"int8 and int64", int8(5), int64(5)},
		{"int16 and int32", int16(7), int32(7)},
		{"uint kinds", uint(9), uint8(9)},
		{"uint16 and uint32", uint16(11), uint32(11)},
		{"uint64 and int", uint64(12), 12},
		{"float32 and float64", float32(1.5), 1.5},
		{"json integer", json.Number("3"), 3},
		{"json fraction", json.Number("2.5"), 2.5},
		{"time and RFC 3339", ts, "2026-01-02T02:04:05Z"},
		{"string slice and any slice", []string{"a", "b"}, []any{"a", "b"}},
		{"any-keyed map", map[any]any{"k": 1, 2: "v"}, map[string]any{"k": 1, "2": "v"}},
		{"nested", map[string]any{"l": []any{int32(1), map[string]any{"f": 2.0}}}, map[string]any{"l": []any{1, map[string]any{"f": 2}}}},
		{"large int past float precision", int64(1<<60 + 1), float64(1 << 60)},
		{"large uint", uint64(1<<63 + 5), float64(1 << 63)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := viewhash.SumEntity("X-1", "", "x", map[string]any{"v": tc.a}, "")
			b := viewhash.SumEntity("X-1", "", "x", map[string]any{"v": tc.b}, "")
			if a != b {
				t.Fatalf("%v (%T) and %v (%T) hash differently", tc.a, tc.a, tc.b, tc.b)
			}
		})
	}
}

func TestSumEntity_DistinguishesValues(t *testing.T) {
	values := []any{nil, true, false, "1", 1, 1.5, math.Inf(1), []any{}, map[string]any{}, struct{ A int }{1}}
	seen := map[viewhash.Digest]any{}
	for _, v := range values {
		d := viewhash.SumEntity("X-1", "", "x", map[string]any{"v": v}, "")
		if prev, dup := seen[d]; dup {
			t.Fatalf("%v (%T) and %v (%T) hash the same", v, v, prev, prev)
		}
		seen[d] = v
	}
	if viewhash.SumEntity("X-1", "", "x", nil, "a") == viewhash.SumEntity("X-1", "", "x", nil, "b") {
		t.Fatal("body is not hashed")
	}
	if viewhash.SumRelation("A", "", "r", "B", nil, "") == viewhash.SumRelation("A", "f", "r", "B", nil, "") {
		t.Fatal("tail face is not hashed")
	}
}

func TestDigestText(t *testing.T) {
	d := viewhash.SumEntity("X-1", "", "x", nil, "")
	b, err := d.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	var back viewhash.Digest
	if err := back.UnmarshalText(b); err != nil || back != d {
		t.Fatalf("round trip: %v", err)
	}
	if err := back.UnmarshalText([]byte("zz")); err == nil {
		t.Fatal("bad text accepted")
	}
}
