package comments_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/comments"
	"github.com/Sourcehaven-BV/rela/internal/comments/memcomments"
)

type recordingHook struct{ targets []comments.Target }

func (h *recordingHook) CommentAdded(_ context.Context, target comments.Target) {
	h.targets = append(h.targets, target)
}

// The added hook hears of every stored comment, with the target only, and
// of nothing a failed add did not store.
func TestAdd_TellsTheAddedHook(t *testing.T) {
	hook := &recordingHook{}
	svc, err := comments.NewService(memcomments.New(), nil, comments.WithAddedHook(hook))
	require.NoError(t, err)
	target := comments.Target{Type: "ticket", ID: "TKT-1", Face: "draft"}

	_, err = svc.Add(aliceCtx(), target, comments.AddRequest{Anchor: propAnchor(), Body: "a remark"})
	require.NoError(t, err)
	require.Equal(t, []comments.Target{target}, hook.targets)

	_, err = svc.Add(aliceCtx(), target, comments.AddRequest{Anchor: propAnchor(), Body: ""})
	require.Error(t, err)
	_, err = svc.Add(context.Background(), target, comments.AddRequest{Anchor: propAnchor(), Body: "x"})
	require.Error(t, err)
	require.Len(t, hook.targets, 1, "a refused add tells nobody")
}

func TestAdd_NilHookIsAccepted(t *testing.T) {
	svc, err := comments.NewService(memcomments.New(), nil, comments.WithAddedHook(nil))
	require.NoError(t, err)
	_, err = svc.Add(aliceCtx(), comments.Target{Type: "ticket", ID: "TKT-1"},
		comments.AddRequest{Anchor: propAnchor(), Body: "a remark"})
	require.NoError(t, err)
}
