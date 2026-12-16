package store

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestParseProposal pins that a stored value reads back as it was, and that
// one that cannot be read gives no proposer instead of a failed read.
func TestParseProposal(t *testing.T) {
	p := Proposal{Changeset: "CS-1", User: "bot", Tool: "mcp"}
	broken := `{"changeset":`
	for _, tc := range []struct {
		name   string
		column *string
		want   Proposal
	}{
		{"stored", p.Column(), p},
		{"direct write", Proposal{}.Column(), Proposal{}},
		{"broken", &broken, Proposal{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, ParseProposal(tc.column))
		})
	}
}
