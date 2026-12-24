package mcp

import (
	"context"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// readOnlyTools are the tools that change nothing, so a client in proposal
// mode may call them. A tool missing here, in [proposingTools] and in
// [changesetTools] is refused in that mode, which keeps a new tool closed until
// someone has classified it.
// TestToolsAreClassified pins that every tool is in one of these sets or in the
// test's list of refused tools.
var readOnlyTools = map[string]bool{
	"aggregate_records": true, "analyze": true, "find_path": true, "list_actions": true,
	"list_attachments": true, "list_channels": true, "list_comments": true, "list_conversions": true,
	"list_entities": true, "list_flow_tasks": true, "list_inbox": true, "list_leases": true,
	"list_piles": true, "list_record_types": true, "list_records": true, "list_relations": true,
	"list_worlds": true, "read_attachment": true, "read_channel": true, "read_message_file": true,
	"read_session": true, "schema": true, "search_entities": true, "show_changeset": true, "show_entity": true,
	"show_flow_run": true, "show_pile": true, "trace": true, "watch": true,
}

// refuseWriteTool returns the error result of a call to tool name by a client
// in proposal mode, and records the attempt. It returns nil when the call may
// go on: the tool reads, or proposes and this server takes proposals. The
// scripting tools are refused as a whole: they run with write bindings.
func refuseWriteTool(ctx context.Context, s *Server, name string) *mcpgo.CallToolResult {
	if readOnlyTools[name] {
		return nil
	}
	proposes := proposingTools[name] || changesetTools[name]
	if proposes && snapshotFor(ctx, s).deps.Writes.Proposals != nil {
		return nil
	}
	err := writemode.Refuse(ctx, name)
	if err == nil {
		return nil
	}
	if sink := s.deps().Attachments.Audit; sink != nil {
		sink.Record(audit.WriteModeRefusal(ctx, "mcp:"+name))
	}
	return toolErrorResult(ctx, err)
}
