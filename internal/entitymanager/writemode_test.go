package entitymanager_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

func proposingCtx() context.Context {
	ctx := principal.With(context.Background(), principal.Principal{User: "bot", Tool: principal.ToolMCP})
	return writemode.With(ctx, writemode.Propose)
}

func requireModeRefusal(t *testing.T, err error) {
	t.Helper()
	var forbidden *acl.ForbiddenError
	require.ErrorAs(t, err, &forbidden)
	assert.Equal(t, writemode.RuleKind, forbidden.Decision.RuleKind)
}

// TestWriteMode_ManagerWritesRefuse drives the writing entry points, plain and
// elevated, in proposal mode. Nothing may change and each attempt leaves
// one denied-write row.
func TestWriteMode_ManagerWritesRefuse(t *testing.T) {
	key := entity.RelationKey{From: "DEC-001", Type: "addresses", To: "REQ-001"}
	title := entity.Patch{Properties: map[string]any{"title": "changed"}}
	writes := map[string]func(context.Context, *entitymanager.Manager) error{
		"CreateEntity": func(ctx context.Context, m *entitymanager.Manager) error {
			e := entity.New("REQ-900", "requirement")
			e.SetString("title", "new")
			_, err := m.CreateEntity(ctx, e, entity.CreateOptions{})
			return err
		},
		"UpdateEntity": func(ctx context.Context, m *entitymanager.Manager) error {
			e := entity.New("REQ-001", "requirement")
			e.SetString("title", "changed")
			_, err := m.UpdateEntity(ctx, e)
			return err
		},
		"PatchEntity": func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := m.PatchEntity(ctx, "REQ-001", title)
			return err
		},
		"AuthorizeUpdate": func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := m.AuthorizeUpdate(ctx, entity.New("REQ-001", "requirement"))
			return err
		},
		"DeleteEntity": func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := m.DeleteEntity(ctx, "REQ-001", true)
			return err
		},
		"DeleteRelation": func(ctx context.Context, m *entitymanager.Manager) error {
			return m.DeleteRelation(ctx, entity.RelationKey{From: "DEC-001", Type: "addresses", To: "REQ-002"})
		},
		"UpdateRelation": func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := m.UpdateRelation(ctx,
				entity.RelationKey{From: "DEC-001", Type: "addresses", To: "REQ-002"}, entity.RelationOptions{})
			return err
		},
		"RecreateEntity": func(ctx context.Context, m *entitymanager.Manager) error {
			e := entity.New("REQ-900", "requirement")
			e.SetString("title", "changed")
			_, err := entitymanager.RecreateEntity(ctx, m, e)
			return err
		},
		"CreateBatch": func(ctx context.Context, m *entitymanager.Manager) error {
			e := entity.New("", "requirement")
			e.SetString("title", "new")
			_, err := entitymanager.CreateBatch(ctx, m,
				entitymanager.Batch{Entities: []entitymanager.BatchEntity{{Entity: e}}})
			return err
		},
		"CreateLinked": func(ctx context.Context, m *entitymanager.Manager) error {
			e := entity.New("", "requirement")
			e.SetString("title", "new")
			_, err := entitymanager.CreateLinked(ctx, m, entitymanager.LinkedCreate{Entity: e})
			return err
		},
		"ReplaceRelations": func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := m.ReplaceRelations(ctx, nil, []entity.RelationKey{{From: "DEC-001", Type: "addresses", To: "REQ-002"}})
			return err
		},
		"CreateRelation": func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := m.CreateRelation(ctx, key, entity.RelationOptions{})
			return err
		},
		"elevated CreateRelation": func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := m.Elevated().CreateRelation(ctx, key, entity.RelationOptions{})
			return err
		},
		"elevated DeleteEntity": func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := m.Elevated().DeleteEntity(ctx, "REQ-001", true)
			return err
		},
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			sink := audit.NewMemory()
			mgr, st := newManagerWithACL(t, acl.NopACL{}, sink)
			seedEntity(t, st, "decision", "From decision")
			seedEntity(t, st, "requirement", "To requirement")
			seedEntity(t, st, "requirement", "Linked requirement")
			seedRelation(t, st, "DEC-001", "addresses", "REQ-002")

			requireModeRefusal(t, write(proposingCtx(), mgr))

			recs := sink.Records()
			require.Len(t, recs, 1)
			assert.Equal(t, audit.OpDeniedWrite, recs[0].Op)
			assert.Equal(t, "bot", recs[0].Principal.User)
			assert.Contains(t, recs[0].Summary, "rule_kind="+writemode.RuleKind)
			got, err := st.GetEntity(context.Background(), entity.New("REQ-001", "requirement").Ref())
			require.NoError(t, err)
			assert.Equal(t, "To requirement", got.Properties["title"])
			_, err = st.GetRelation(context.Background(), key)
			require.Error(t, err)
			_, err = st.GetRelation(context.Background(),
				entity.RelationKey{From: "DEC-001", Type: "addresses", To: "REQ-002"})
			require.NoError(t, err)
		})
	}
}

func TestWriteMode_RenameAndFaceDeleteRefuse(t *testing.T) {
	ctx := context.Background()
	mgr, st := newCopyAuthzManager(t, acl.NopACL{})
	seedRaw(ctx, t, st, &entity.Entity{ID: "N-1", Type: "note", Properties: map[string]any{"title": "n"}})
	for _, face := range []entity.Face{"draft", "published"} {
		seedRaw(ctx, t, st, &entity.Entity{ID: "PAGE-1", Type: "page", Face: face,
			Properties: map[string]any{"title": "p"}})
	}

	_, err := mgr.RenameEntity(proposingCtx(), "N-1", "N-2", entity.RenameOptions{})
	requireModeRefusal(t, err)
	_, err = mgr.DeleteEntityFace(proposingCtx(), "PAGE-1", "draft", false)
	requireModeRefusal(t, err)

	_, err = st.GetEntity(ctx, entity.New("N-1", "note").Ref())
	require.NoError(t, err)
	_, err = st.GetEntity(ctx, entity.Ref{ID: "PAGE-1", Face: "draft"})
	require.NoError(t, err)
}

// TestWriteMode_GuardedCopyRefuses covers the copy whose guard permission
// replaces the write check.
func TestWriteMode_GuardedCopyRefuses(t *testing.T) {
	ctx := context.Background()
	mgr, st := newCopyAuthzManager(t, acl.NopACL{})
	seedRaw(ctx, t, st, &entity.Entity{ID: "PAGE-1", Type: "page", Face: "published",
		Properties: map[string]any{"title": "published"}})

	_, err := mgr.CopyState(proposingCtx(), entitymanager.CopyRequest{Definition: "revert-draft", SourceID: "PAGE-1"})
	requireModeRefusal(t, err)

	_, err = mgr.CopyState(proposingCtx(), entitymanager.CopyRequest{Definition: "revert-draft", SourceID: "PAGE-404"})
	require.ErrorIs(t, err, entitymanager.ErrCopySourceMissing, "a missing source still reads as missing")

	_, err = mgr.CopyState(ctx, entitymanager.CopyRequest{Definition: "revert-draft", SourceID: "PAGE-1"})
	require.NoError(t, err, "the same copy works live")
}
