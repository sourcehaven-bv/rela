package mcp

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// writeTools are the tools refused in proposal mode, with or without
// [WriteDeps.Proposals].
var writeTools = []string{
	"accept_comment_suggestion", "add_comment", "add_to_pile", "append_records", "attach_file",
	"claim_entity", "complete_flow_step", "convert_entity", "create_channel", "delete_attachment",
	"delete_comment", "edit_message", "lua_eval", "lua_run", "mark_read", "post_message", "post_messages",
	"release_lease", "remove_from_pile", "remove_message", "rename_entity", "renew_lease", "run_action",
	"update_comment",
}

// proposeTools are the tools that write nothing but proposals in that mode.
var proposeTools = []string{
	"create_entity", "create_relation", "delete_entity", "delete_relation", "submit_changeset",
	"update_entity", "withdraw_changeset",
}

// TestToolsAreClassified fails on a new tool until someone decides whether it
// writes: add it to readOnlyTools or to writeTools. A tool in proposingTools
// also needs the wrapper that proposing adds.
func TestToolsAreClassified(t *testing.T) {
	proposes := slices.Concat(slices.Collect(maps.Keys(proposingTools)), slices.Collect(maps.Keys(changesetTools)))
	assert.ElementsMatch(t, proposeTools, proposes)
	classified := slices.Concat(slices.Collect(maps.Keys(readOnlyTools)), writeTools, proposes)
	assert.ElementsMatch(t, slices.Collect(maps.Keys(knownToolNames)), classified)
}

// TestWriteMode_ToolsRefuse calls every write tool this server registers. The
// others need a service the fixture lacks; they register through the same
// addTool. Without proposals the proposing tools refuse too.
func TestWriteMode_ToolsRefuse(t *testing.T) {
	t.Run("no proposals", func(t *testing.T) {
		testToolsRefuse(t, slices.Concat(writeTools, proposeTools), false)
	})
	t.Run("proposals", func(t *testing.T) {
		testToolsRefuse(t, writeTools, true)
	})
}

func testToolsRefuse(t *testing.T, refuses []string, proposes bool) {
	t.Helper()
	meta, st := makeTestFixture(t)
	_, pf := newFakePiles(t)
	sink := audit.NewMemory()
	deps := newTestDeps(t, meta, st)
	if proposes {
		deps = newProposingDeps(t, meta, st)
	}
	deps.Attachments.Audit = sink
	srv, err := NewServer(deps, "test", WithLuaTools(), WithPiles(pf, pf), WithWriteMode(writemode.Propose),
		WithPrincipal(principal.Principal{User: "bot", Tool: principal.ToolMCP}))
	require.NoError(t, err)

	listed, rpcErr := dispatch(t, srv, "tools/list", `{}`)
	require.Nil(t, rpcErr)
	var list struct {
		Tools []struct{ Name string }
	}
	require.NoError(t, json.Unmarshal(listed, &list))
	refused := 0
	for _, tool := range list.Tools {
		name := tool.Name
		if !slices.Contains(refuses, name) {
			continue
		}
		refused++
		before := len(sink.Records())
		text, isErr := callTool(t, srv, name, `{}`)
		assert.True(t, isErr, name)
		assert.Contains(t, text, writemode.Reason, name)
		recs := sink.Records()[before:]
		require.Len(t, recs, 1, name)
		assert.Equal(t, audit.OpDeniedWrite, recs[0].Op)
		assert.Equal(t, "bot", recs[0].Principal.User)
		assert.Contains(t, recs[0].Summary, "mcp:"+name)
	}

	assert.GreaterOrEqual(t, refused, 10)
	text, isErr := callTool(t, srv, "list_entities", `{"type":"requirement"}`)
	assert.False(t, isErr, text)
}
