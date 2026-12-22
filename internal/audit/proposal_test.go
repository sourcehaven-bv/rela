package audit

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func TestStamp_Proposal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	raw, err := json.Marshal(Stamp(ctx, Record{Op: OpCreateEntity}))
	require.NoError(t, err)
	require.NotContains(t, string(raw), "proposed_by", "a direct write has no key")

	p := Proposal{Changeset: "CS-1", Identity: "bot", User: "bot", Tool: "mcp", EditedBy: "edith"}
	ctx = WithProposal(ctx, p)
	require.Equal(t, &p, Stamp(ctx, Record{}).ProposedBy)
	require.Nil(t, Stamp(WithProposal(ctx, Proposal{}), Record{}).ProposedBy, "the zero Proposal clears it")
}

// TestProposal_Cleaned pins that a hostile name cannot split a log line or
// grow a record, in the ctx value and in a record a sink stores.
func TestProposal_Cleaned(t *testing.T) {
	t.Parallel()
	dirty := Proposal{
		Changeset: "CS\n1", Identity: "a\x00b", User: strings.Repeat("é", 2*FieldLimit), Tool: "t\tx", EditedBy: "e\r",
	}
	requireClean := func(p Proposal) {
		t.Helper()
		for _, s := range []string{p.Changeset, p.Identity, p.User, p.Tool, p.EditedBy} {
			require.NotEmpty(t, s)
			require.False(t, strings.ContainsFunc(s, unicode.IsControl), "%q", s)
			require.LessOrEqual(t, utf8.RuneCountInString(s), FieldLimit)
		}
	}
	requireClean(ProposalFrom(WithProposal(context.Background(), dirty)))

	rec := Record{ProposedBy: &dirty}
	requireClean(*Prepare(rec).ProposedBy)
	require.Equal(t, "CS\n1", rec.ProposedBy.Changeset, "the caller's record is not changed")
}

// TestStamp_AttachRendered pins that a file a job renders for an accepted
// change names the proposal, as the job's other writes do.
func TestStamp_AttachRendered(t *testing.T) {
	t.Parallel()
	p := Proposal{Changeset: "CS-1", User: "bot"}
	rec := AttachRendered(WithProposal(context.Background(), p), "doc", "DOC-1", "", "file", "a.pdf", "00", 1, "x")
	require.Equal(t, &p, rec.ProposedBy)
}
