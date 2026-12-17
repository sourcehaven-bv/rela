package entitymanager_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

var testProposal = audit.Proposal{Changeset: "CS-1", Identity: "bot", User: "bot", Tool: "mcp", EditedBy: "edith"}

// proposedCtx is a reviewer who writes on an accepted changeset.
func proposedCtx() context.Context {
	return audit.WithProposal(
		principal.With(context.Background(), principal.Principal{User: "edith", Tool: "data-entry"}), testProposal)
}

// TestProposal_OnEveryAuditRecord pins that each write on an accepted
// changeset names the proposer, with the writes its triggers make, and that
// the reviewer stays the principal (TKT-OS513VI).
func TestProposal_OnEveryAuditRecord(t *testing.T) {
	tests := []struct {
		name  string
		write func(m *entitymanager.Manager) error
		ops   []string
	}{
		{"create", func(m *entitymanager.Manager) error {
			_, err := m.CreateEntity(proposedCtx(), &entity.Entity{Type: "task", Properties: map[string]any{"title": "x"}},
				entity.CreateOptions{})
			return err
		}, []string{audit.OpCreateEntity}},
		{"patch", func(m *entitymanager.Manager) error {
			_, err := m.PatchEntity(proposedCtx(), "T-1", entity.Patch{Properties: map[string]any{"title": "y"}})
			return err
		}, []string{audit.OpUpdateEntity}},
		{"delete", func(m *entitymanager.Manager) error {
			_, err := m.DeleteEntity(proposedCtx(), "T-9", true)
			return err
		}, []string{audit.OpDeleteEntity}},
		{"relate with a trigger", func(m *entitymanager.Manager) error {
			_, err := m.CreateRelation(proposedCtx(), taskKey("in_project", "P-1"), entity.RelationOptions{})
			return err
		}, []string{audit.OpCreateRelation, audit.OpUpdateEntity}},
		{"cascade delete", func(m *entitymanager.Manager) error {
			if _, err := m.CreateRelation(proposedCtx(), taskKey("tagged", "P-1"), entity.RelationOptions{}); err != nil {
				return err
			}
			_, err := m.DeleteEntity(proposedCtx(), "P-1", true)
			return err
		}, []string{audit.OpCreateRelation, audit.OpDeleteRelation, audit.OpDeleteEntity}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, aud := newRelTriggerManager(t, memstore.New())
			require.NoError(t, tc.write(m))
			requireProposed(t, aud, tc.ops...)
		})
	}
	t.Run("denied", func(t *testing.T) {
		m, aud := newRelTriggerManagerWith(t, memstore.New(), denyDeleteACL{})
		_, err := m.DeleteEntity(proposedCtx(), "T-9", true)
		require.Error(t, err)
		requireProposed(t, aud, audit.OpDeniedWrite)
	})
	t.Run("unrelate with a trigger", func(t *testing.T) {
		m, aud := newRelTriggerManager(t, memstore.New())
		_, err := m.CreateRelation(context.Background(), taskKey("in_project", "P-1"), entity.RelationOptions{})
		require.NoError(t, err)
		before := len(aud.Records())
		for _, r := range aud.Records() {
			require.Nil(t, r.ProposedBy, "a direct write names nobody")
		}
		require.NoError(t, m.DeleteRelation(proposedCtx(), taskKey("in_project", "P-1")))
		requireProposedFrom(t, aud.Records()[before:], audit.OpDeleteRelation, audit.OpUpdateEntity)
	})
}

func requireProposed(t *testing.T, aud *audit.Memory, ops ...string) {
	t.Helper()
	requireProposedFrom(t, aud.Records(), ops...)
}

func requireProposedFrom(t *testing.T, recs []audit.Record, ops ...string) {
	t.Helper()
	got := make([]string, 0, len(recs))
	for _, r := range recs {
		got = append(got, r.Op)
		require.Equal(t, &testProposal, r.ProposedBy, r.Op)
		require.Equal(t, "edith", r.Principal.User, r.Op)
	}
	require.ElementsMatch(t, ops, got)
}

// TestProposal_OnDeleteVersion: a delete is versioned from the ctx,
// not from the row.
func TestProposal_OnDeleteVersion(t *testing.T) {
	m, rec := newVersionManager(t)
	ctx := audit.WithProposal(context.Background(), testProposal)
	e := entity.New("", "requirement")
	e.Properties = map[string]any{"title": "R1"}
	created, err := m.CreateEntity(ctx, e, entity.CreateOptions{})
	require.NoError(t, err)
	_, err = m.DeleteEntity(ctx, created.Entity.ID, true)
	require.NoError(t, err)
	require.Len(t, rec.records, 1)
	require.Equal(t, store.Proposal{Changeset: "CS-1", User: "bot", Tool: "mcp"}, rec.records[0].Proposal)
}
