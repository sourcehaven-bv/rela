package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// The schema tool shows a type's notice in the overview and in the detail,
// so an agent reads it before it creates an entity of the type, and leaves
// the key out for a type without one.
func TestSchemaTool_Notice(t *testing.T) {
	t.Parallel()
	s := makeTestServer(t)
	h := group(s, selSchemaRes)
	def := h.meta.Entities["requirement"]
	def.Notice = "Requirements are deprecated; use Decision instead."
	h.meta.Entities["requirement"] = def

	call := func(typeArg string) string {
		t.Helper()
		req := &mcpgo.CallToolRequest{Params: &mcpgo.CallToolParamsRaw{}}
		if typeArg != "" {
			req.Params.Arguments = json.RawMessage(`{"type":"` + typeArg + `"}`)
		}
		result, err := h.handleSchema(context.Background(), req)
		if err != nil {
			t.Fatalf("handleSchema(%q): %v", typeArg, err)
		}
		return getResultText(t, result)
	}

	var overview struct {
		EntityTypes []entityTypeSummary `json:"entity_types"`
	}
	if err := json.Unmarshal([]byte(call("")), &overview); err != nil {
		t.Fatalf("parse overview: %v", err)
	}
	for _, et := range overview.EntityTypes {
		want := ""
		if et.Name == "requirement" {
			want = def.Notice
		}
		if et.Notice != want {
			t.Errorf("overview %s notice = %q, want %q", et.Name, et.Notice, want)
		}
	}

	var detail entityTypeDetail
	if err := json.Unmarshal([]byte(call("requirement")), &detail); err != nil {
		t.Fatalf("parse detail: %v", err)
	}
	if detail.Notice != def.Notice {
		t.Errorf("detail notice = %q, want %q", detail.Notice, def.Notice)
	}

	var raw map[string]any
	if err := json.Unmarshal([]byte(call("decision")), &raw); err != nil {
		t.Fatalf("parse decision: %v", err)
	}
	if _, ok := raw["notice"]; ok {
		t.Errorf("decision detail carries a notice key without a schema value: %v", raw["notice"])
	}
}

// A create or update of a type with a notice carries it in the result, so an
// agent that skipped the schema tool still reads it. A type without one gets
// no NOTICE section.
func TestWriteResult_Notice(t *testing.T) {
	t.Parallel()
	s := makeTestServer(t)
	meta := group(s, selSchemaRes).meta
	def := meta.Entities["requirement"]
	def.Notice = "Requirements are deprecated; use Decision instead."
	meta.Entities["requirement"] = def
	ctx := context.Background()
	want := "NOTICE: " + def.Notice + "\n---\n"

	created, err := s.handleCreateEntity(ctx, makeToolRequest(map[string]any{
		"type": "requirement", "properties": map[string]any{"title": "x"},
	}))
	if err != nil || created.IsError {
		t.Fatalf("create: %v %s", err, getResultText(t, created))
	}
	createdText := getResultText(t, created)
	if !strings.HasPrefix(createdText, want) {
		t.Errorf("create result = %q, want it to start with %q", createdText, want)
	}
	id := createdID(t, strings.TrimPrefix(createdText, want), "requirement")

	updated, err := s.handleUpdateEntity(ctx, makeToolRequest(map[string]any{
		"id": id, "properties": map[string]any{"status": "open"},
	}))
	if err != nil || updated.IsError {
		t.Fatalf("update: %v %v", err, updated)
	}
	if text := getResultText(t, updated); !strings.HasPrefix(text, want) {
		t.Errorf("update result = %q, want it to start with %q", text, want)
	}

	plain, err := s.handleCreateEntity(ctx, makeToolRequest(map[string]any{
		"type": "decision", "properties": map[string]any{"title": "y"},
	}))
	if err != nil || plain.IsError {
		t.Fatalf("create decision: %v %v", err, plain)
	}
	if text := getResultText(t, plain); strings.Contains(text, "NOTICE:") {
		t.Errorf("decision result carries a notice: %q", text)
	}
}

// createdID reads the id from a create result's first line,
// "Created <type> <id>".
func createdID(t *testing.T, text, typeName string) string {
	t.Helper()
	first, _, _ := strings.Cut(text, "\n")
	id, ok := strings.CutPrefix(first, "Created "+typeName+" ")
	if !ok || id == "" {
		t.Fatalf("create result %q does not start with Created %s <id>", text, typeName)
	}
	return id
}

// The notice goes after the warnings, so a result with warnings still starts
// with "WARNINGS (".
func TestTypeNotice_AfterWarnings(t *testing.T) {
	t.Parallel()
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{
		"task": {Label: "Task", TypeDocs: metamodel.TypeDocs{Notice: "Deprecated."}},
	}}
	text := prefixWarnings([]entity.Warning{{Code: "w", Detail: "d", Path: "p"}}) + typeNotice(meta, "task") + "Created task T-1"
	if !strings.HasPrefix(text, "WARNINGS (1):") {
		t.Errorf("result = %q, want it to start with the warnings", text)
	}
	if !strings.Contains(text, "---\nNOTICE: Deprecated.\n---\nCreated") {
		t.Errorf("result = %q, want the notice between the warnings and the body", text)
	}
}
