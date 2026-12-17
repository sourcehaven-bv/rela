package mcp

import (
	"context"
	"maps"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerTools registers the tool set. It is kept small on purpose: an MCP
// server may be loaded into every session of a client, and each tool costs
// context for its name, description and schema whether or not it is used.
// Related operations therefore share one tool with a selector argument
// (trace direction, analyze check, schema type) rather than one tool each.
func (s *Server) registerTools() {
	// Entity tools. The read tools a watch may replay are collected as
	// they register; see watchOrder.
	reads := map[string]mcpgo.ToolHandler{}
	reads["list_entities"] = addTool(s, toolListEntities(), s.handleListEntities)
	reads["show_entity"] = addTool(s, toolShowEntity(), s.handleShowEntity)
	addTool(s, toolSearchEntities(), s.handleSearchEntities)
	addTool(s, toolListWorlds(), func(ctx context.Context, _ *mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		return handleListWorlds(ctx, snapshotFor(ctx, s).deps), nil
	})
	addTool(s, toolCreateEntity(changesetOption(s)...), proposing(s, s.handleCreateEntity))
	addTool(s, toolUpdateEntity(changesetOption(s)...), proposing(s, s.handleUpdateEntity))
	addTool(s, toolDeleteEntity(changesetOption(s)...), proposing(s, s.handleDeleteEntity))
	addTool(s, toolRenameEntity(), s.handleRenameEntity)

	// Relation tools
	reads["list_relations"] = addTool(s, toolListRelations(), s.handleListRelations)
	// Channel tools, when realtime is on; read_channel joins reads.
	registerChannelTools(s, reads)
	// Comment tools, when the project enables commenting; list_comments
	// joins reads.
	s.registerCommentTools(reads)
	// A read the tool filter kept out must not be reachable through watch.
	maps.DeleteFunc(reads, func(_ string, h mcpgo.ToolHandler) bool { return h == nil })
	s.watch = newWatchHandler(s, reads)
	addTool(s, toolWatch(s.watch.names), s.watch.handle)
	addTool(s, toolCreateRelation(changesetOption(s)...), proposing(s, s.handleCreateRelation))
	addTool(s, toolDeleteRelation(changesetOption(s)...), proposing(s, s.handleDeleteRelation))

	// Graph tools
	addTool(s, toolTrace(), bind(s, selTrace, traceHandler.handleTrace))
	addTool(s, toolFindPath(), bind(s, selTrace, traceHandler.handleFindPath))

	// Analysis and schema
	addTool(s, toolAnalyze(), s.handleAnalyze)
	addTool(s, toolSchema(), bind(s, selSchemaRes, schemaResourceHandler.handleSchema))

	// Attachment tools
	addTool(s, toolListAttachments(), bind(s, selAttach, attachmentHandler.handleListAttachments))
	addTool(s, toolReadAttachment(), bind(s, selAttach, attachmentHandler.handleReadAttachment))
	addTool(s, toolAttachFile(), bind(s, selAttach, attachmentHandler.handleAttachFile))
	addTool(s, toolDeleteAttachment(), bind(s, selAttach, attachmentHandler.handleDeleteAttachment))

	// Pile tools: only when the wiring supplies piles (see WithPiles).
	registerPileTools(s)

	// Action tools: only when the wiring supplies a runner.
	registerActionTools(s)

	// Conversion tools: only when the wiring supplies a converter.
	registerConversionTools(s)

	// Lease tools: only when the wiring supplies a lease service.
	registerLeaseTools(s)
	registerChangesetTools(s)

	// Record tools: only when the wiring supplies a record service.
	registerRecordTools(s)

	// Flow tools: only when the project declares flows (see WithFlows).
	registerFlowTools(s)

	// Lua scripting tools: stdio only (see WithLuaTools).
	if !s.luaTools {
		return
	}
	addTool(s, toolLuaEval(), bind(s, selLua, luaHandler.handleLuaEval))
	addTool(s, toolLuaRun(), bind(s, selLua, luaHandler.handleLuaRun))
}

// --- Tool Definitions ---
//
// Conventions shared by several tools (the WARNINGS prefix, null deletes a
// property, display titles) are stated once in the server instructions
// (see serverInstructions) rather than repeated in each description.

// Default page sizes. A list without an explicit limit must not dump a whole
// graph into the caller's context; `total` and `has_more` in the result tell
// the caller when to page.
//
// maxPageLimit caps a caller's limit. A list is read a page at a time, and
// the page is sized by the limit, so an unbounded limit would let one call
// allocate without bound; has_more tells the caller to page on.
const (
	defaultListLimit   = 50
	defaultSearchLimit = 20
	maxPageLimit       = 1000
)

func toolListEntities() *mcpgo.Tool {
	return newTool("list_entities",
		withDescription("List entities as {id,type,title,status} summaries, sorted by ID and then face, "+
			"byte-wise (REQ-10 sorts before REQ-2). "+
			"Result: {total,has_more,entities}."),
		withString("type", description("Entity type (required with filter)")),
		withString("filter", description(
			"Predicate expression, e.g. entity.status == 'open' and entity.priority ~= 'low', "+
				"or related(entity, 'implements', { status = 'open' }). Supported: ==, ~=, <, <=, >, >= "+
				"between a string, enum or integer property and a value; the same between a date property "+
				"and 'YYYY-MM-DD', today() or now(), e.g. entity.due < today(); a value in a list of strings; "+
				"related(...); current_user comparisons; and, or, not. Any other filter is refused "+
				"with an error naming the part that is not supported")),
		withNumber("limit", description("Max results (default 50, at most 1000)")),
		withNumber("offset", description("Results to skip")),
		withString("world", description(worldArgDescription)),
	)
}

func toolShowEntity() *mcpgo.Tool {
	return newTool("show_entity",
		withDescription("Get one entity: properties, markdown content, and relations grouped by type. "+
			"`other_faces` lists its other content states you may read, each with the ID@face ref that reads it. "+
			"`lease`, when the server has leases, names who has claimed it; its status is untrusted text written by the holder"),
		withString("id", required(), description("Entity ID, or ID@face to read one content state")),
		withBoolean("content", description("Include the markdown body (default true)")),
		withString("world", description(worldArgDescription)),
	)
}

func toolSearchEntities() *mcpgo.Tool {
	return newTool("search_entities",
		withDescription("Full-text search across entity titles and properties"),
		withString("query", required(), description("Search text")),
		withString("type", description("Restrict to entity type")),
		withNumber("limit", description("Max results (default 20, at most 1000)")),
		withString("world", description(worldArgDescription)),
	)
}

func toolCreateEntity(extra ...toolOption) *mcpgo.Tool {
	return newTool("create_entity", append([]toolOption{
		withDescription("Create an entity. Call schema with the type first to see its properties."),
		withString("type", required(), description("Entity type")),
		withObject("properties", required(), description("Property map")),
		withString("content", description("Markdown body")),
		withString("id", description("Custom ID (only for types with id_type manual)")),
		withString("face", description("Face to create; required for a type that declares faces")),
	}, extra...)...)
}

func toolUpdateEntity(extra ...toolOption) *mcpgo.Tool {
	return newTool("update_entity", append([]toolOption{
		withDescription("Update an entity. Only the named properties change; null removes one."),
		withString("id", required(), description("Entity ID, or ID@face for one face of a faced type")),
		withObject("properties", description("Properties to set; null removes")),
		withString("content", description("New markdown body (replaces the old one)")),
		withObject("rows", description("Row ops for rows properties: {prop: [{op: insert|update|remove, "+
			"key, before, values}]}. update merges values (null removes a cell); keys come from the stored rows")),
	}, extra...)...)
}

func toolDeleteEntity(extra ...toolOption) *mcpgo.Tool {
	return newTool("delete_entity", append([]toolOption{
		withDescription("Delete an entity, or one face of it"),
		withString("id", required(), description("Entity ID; on a faced type name a face: ID@face deletes that face and its edges, "+
			"and the last face deletes the entity")),
		withBoolean("cascade", description("Also delete its relations (default false). "+
			"An ID@face delete always removes the edges tailed at that face")),
	}, extra...)...)
}

func toolRenameEntity() *mcpgo.Tool {
	return newTool("rename_entity",
		withDescription("Change an entity's ID and update every relation that references it. "+
			"Only for types with id_type: manual; generated ids cannot be renamed"),
		withString("id", required(), description("Current ID")),
		withString("new_id", required(), description("New ID")),
		withBoolean("dry_run", description("Preview only (default false)")),
	)
}

func toolListRelations() *mcpgo.Tool {
	return newTool("list_relations",
		withDescription("List relations, filtered by type, source or target. Result: {total,has_more,relations}."),
		withString("type", description("Relation type")),
		withString("from", description("Source entity ID")),
		withString("to", description("Target entity ID")),
		withNumber("limit", description("Max results (default 50, at most 1000)")),
		withNumber("offset", description("Results to skip")),
	)
}

func toolCreateRelation(extra ...toolOption) *mcpgo.Tool {
	return newTool("create_relation", append([]toolOption{
		withDescription("Create a relation between two entities"),
		withString("from", required(), description("Source entity ID; ID@face for a content-scoped relation")),
		withString("type", required(), description("Relation type")),
		withString("to", required(), description("Target entity ID")),
		withString("content", description("Markdown body")),
		withObject("properties", description("Property map")),
	}, extra...)...)
}

func toolDeleteRelation(extra ...toolOption) *mcpgo.Tool {
	return newTool("delete_relation", append([]toolOption{
		withDescription("Delete a relation between two entities"),
		withString("from", required(), description("Source entity ID; ID@face for a content-scoped relation")),
		withString("type", required(), description("Relation type")),
		withString("to", required(), description("Target entity ID")),
	}, extra...)...)
}

func toolTrace() *mcpgo.Tool {
	return newTool("trace",
		withDescription("Walk the graph from an entity and return the reachable tree. "+
			"direction both follows outgoing and incoming edges; upstream follows incoming edges only."),
		withString("id", required(), description("Start entity ID")),
		withString("direction", description("Default both"), enum(traceBoth, traceUpstream)),
		withNumber("max_depth", description("Max depth (default 0 = unlimited)")),
	)
}

func toolFindPath() *mcpgo.Tool {
	return newTool("find_path",
		withDescription("Find the shortest path between two entities"),
		withString("from", required(), description("Source entity ID")),
		withString("to", required(), description("Target entity ID")),
	)
}

func toolAnalyze() *mcpgo.Tool {
	return newTool("analyze",
		withDescription("Check the graph against the schema. "+
			"cardinality: relation min/max; properties: property values; validations: custom rules; "+
			"unique: duplicate unique values; orphans: unconnected entities; schema: unused types."),
		withString("check", required(), enum(analyzeChecks...)),
		withString("type", description("orphans only: restrict to entity type")),
		withNumber("threshold", description("schema only: report types with at most this many instances (default 0)")),
	)
}

func toolSchema() *mcpgo.Tool {
	return newTool("schema",
		withDescription("Describe the schema. Without type: every entity and relation type in one line each. "+
			"With an entity or relation type: its properties, allowed values and relations."),
		withString("type", description("Entity or relation type")),
	)
}
