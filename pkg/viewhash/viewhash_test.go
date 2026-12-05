package viewhash_test

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/pkg/viewhash"
)

// TestSumIsStable pins the same values as internal/canonical TestHash_Golden.
func TestSumIsStable(t *testing.T) {
	tests := []struct {
		name string
		got  viewhash.Digest
		want string
	}{
		{"entity", viewhash.SumEntity(viewhash.Entity{
			ID: "TKT-1", Type: "ticket",
			Properties: map[string]any{"title": "Hello", "priority": 3},
			Content:    "Body text.",
		}), "ed9c2dbb80ae1b438008d5865fcbb8e76edaae23fe718d6d9f827ab288e5879c"},
		{"faced entity", viewhash.SumEntity(viewhash.Entity{
			ID: "TKT-1", Face: "draft", Type: "ticket",
			Properties: map[string]any{"title": "Hello", "priority": 3},
			Content:    "Body text.",
		}), "d41058f7fd740ce44ba6e6df93e463ddffcc91478bcf0c9bae3714e0e9e6bd91"},
		{"relation", viewhash.SumRelation(viewhash.Relation{
			From: "TKT-1", FromFace: "draft", Type: "affects", To: "CON-1",
			Properties: map[string]any{"weight": 2},
		}), "6e92ee6ca2f9eb4927c1234db80a92e317f8620eadbd79b3a5755ca812b8a215"},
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
	d := viewhash.SumEntity(viewhash.Entity{ID: "X-1", Type: "x"})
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
