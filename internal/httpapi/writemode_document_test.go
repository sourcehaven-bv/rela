package httpapi

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

func TestRenderKey(t *testing.T) {
	client := func(kind string, scopes ...string) context.Context {
		return principal.With(context.Background(), principal.VerifiedFrom("alice", principal.ToolDataEntry,
			principal.Claims{PrincipalType: kind, Scopes: scopes}))
	}
	keys := map[string]string{
		"user":          renderKey(client("user"), "T-1", "doc"),
		"agent":         renderKey(client("agent"), "T-1", "doc"),
		"agent, scoped": renderKey(client("agent", "tickets:read"), "T-1", "doc"),
		"agent, proposing": renderKey(
			writemode.With(client("agent"), writemode.Propose), "T-1", "doc"),
		"other document": renderKey(client("user"), "T-1", "doc2"),
	}
	seen := map[string]string{}
	for name, key := range keys {
		assert.Empty(t, seen[key], "%s shares a render", name)
		seen[key] = name
	}
	assert.Equal(t, keys["user"], renderKey(client("user"), "T-1", "doc"))
}

// modeEngine refuses in proposal mode, as a script that writes does, and holds
// that refusal until release is closed.
type modeEngine struct {
	documentScriptEngine

	started, release chan struct{}
}

func (e *modeEngine) ExecuteDocument(
	ctx context.Context, _ string, _ lua.WriteDeps, _ io.Writer, _, _ string, _ time.Duration,
) error {
	if err := writemode.Refuse(ctx, "create_entity"); err != nil {
		close(e.started)
		<-e.release
		return err
	}
	return nil
}

// TestRender_ConcurrentWriteModes pins that a live caller never receives the
// refusal of a proposing client that renders the same document at that moment.
func TestRender_ConcurrentWriteModes(t *testing.T) {
	s, _ := newTestService(t, reqEntity())
	started, release := make(chan struct{}), make(chan struct{})
	engine := &modeEngine{started: started, release: release}
	s.scriptEngine = engine
	cfg := documentRenderConfig{ConfigID: "notes", Script: "docs/notes.lua", Timeout: 5 * time.Second}
	live := principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolDataEntry})

	refused := make(chan error, 1)
	go func() {
		_, err := s.Render(writemode.With(live, writemode.Propose), "REQ-001", cfg)
		refused <- err
	}()
	<-started
	_, err := s.Render(live, "REQ-001", cfg)
	close(release)

	require.NoError(t, err)
	var mode *writemode.RefusedError
	require.ErrorAs(t, <-refused, &mode)
}
