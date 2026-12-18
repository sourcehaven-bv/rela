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
	caller := func(user string, c principal.Claims) context.Context {
		return principal.With(context.Background(), principal.VerifiedFrom(user, principal.ToolDataEntry, c))
	}
	user := caller("alice", principal.Claims{PrincipalType: "user"})
	agent := caller("alice", principal.Claims{PrincipalType: "agent"})
	keys := map[string]string{
		"user":             renderKey(user, "T-1", "doc"),
		"other user":       renderKey(caller("bob", principal.Claims{PrincipalType: "user"}), "T-1", "doc"),
		"other document":   renderKey(user, "T-1", "doc2"),
		"agent":            renderKey(agent, "T-1", "doc"),
		"agent, proposing": renderKey(writemode.With(agent, writemode.Propose), "T-1", "doc"),
	}
	for name, c := range map[string]principal.Claims{
		"one scope":        {Scopes: []string{"a"}},
		"one role":         {Roles: []string{"a"}},
		"two roles":        {Roles: []string{"a", "b"}},
		"a role with both": {Roles: []string{"a b"}},
		"a role, quoted":   {Roles: []string{`a" "b`}},
		"organization":     {OrgID: "a"},
	} {
		c.PrincipalType = "user"
		keys[name] = renderKey(caller("alice", c), "T-1", "doc")
	}
	seen := map[string]string{}
	for name, key := range keys {
		assert.Empty(t, seen[key], "%s shares a render", name)
		seen[key] = name
	}
	assert.Equal(t, keys["user"], renderKey(user, "T-1", "doc"))
	assert.NotEqual(t, renderKey(user, "T-1|x", "doc"), renderKey(user, "T-1", "x|doc"), "a separator in an id")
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
