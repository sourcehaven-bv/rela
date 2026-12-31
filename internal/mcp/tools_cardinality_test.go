package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"log/slog"
	"strings"
	"testing"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// failingCountReader wraps the server's GraphReader and fails every
// ListRelations call, simulating a backend outage while cardinality reads
// its edges.
//
// GraphReader must be non-nil — every method this does not override
// delegates to it, so a zero value panics at the first such call rather
// than at construction. Build one with newFailingCountReader.
type failingCountReader struct {
	GraphReader
	err error
}

func newFailingCountReader(t *testing.T, base GraphReader, err error) failingCountReader {
	t.Helper()
	if base == nil {
		t.Fatal("failingCountReader needs a non-nil base reader")
	}
	return failingCountReader{GraphReader: base, err: err}
}

func (f failingCountReader) ListRelationsStrict(
	context.Context, store.RelationQuery,
) iter.Seq2[*entity.Relation, error] {
	return func(yield func(*entity.Relation, error) bool) {
		yield(nil, f.err)
	}
}

// TestHandleAnalyzeCardinality_CountErrorFailsTheToolCall pins the reason
// TKT-CICJSN deleted the MCP-local copy: that copy did `count, _ :=
// CountRelations(...)`, so an outage counted as 0 and a min bound turned it
// into a fabricated "missing relations" violation. The shared checker fails
// the tool call instead, and must never report a violation computed from a
// failed count.
func TestHandleAnalyzeCardinality_CountErrorFailsTheToolCall(t *testing.T) {
	t.Parallel()

	meta, st := makeTestFixture(t)
	// DEC-001 genuinely HAS its one `addresses` edge, so only the outage
	// could manufacture a violation here.
	one := 1
	meta.Relations["addresses"] = metamodel.RelationDef{
		Label: "addresses", From: []string{"decision"}, To: []string{"requirement"},
		MinOutgoing: &one,
	}

	deps := newTestDeps(t, meta, st)
	countErr := errors.New("backend down")
	deps.Reads.Store = newFailingCountReader(t, deps.Reads.Store, countErr)

	srv := &Server{logger: slog.New(slog.DiscardHandler)}
	setDeps(srv, deps)

	result, err := srv.handleAnalyzeCardinality(context.Background(), &mcpgo.CallToolRequest{})
	if err != nil {
		t.Fatalf("unexpected transport error: %v", err)
	}
	if !isErrorResult(result) {
		t.Fatalf("want an error result, got: %s", getResultText(t, result))
	}
	text := getResultText(t, result)
	if text != internalErrorText {
		t.Errorf("error result = %q, want the internal-error text and not the store error", text)
	}
	if strings.Contains(text, "must have at least") {
		t.Errorf("reported a violation computed from a failed count: %s", text)
	}
}

// TestHandleAnalyzeCardinality_TruncatedScanFails covers the second defect
// TKT-CICJSN names: the deleted copy did `if err != nil { break }` on the
// ListEntities iterator.
//
// A truncated scan is the INVENTING kind of failure, not the merely-missing
// kind, so it aborts exactly like a failed count. A subject the scan never
// read is not a subject with zero relations: drop it and every min bound it
// would have violated goes unreported, while the tool still claims a complete
// check. That is a clean bill of health for a graph nobody looked at, which is
// worse than an error. The under-count-only reasoning this test used to cite
// applies to analyses that scan for findings, not to one that derives
// violations from a subject population.
func TestHandleAnalyzeCardinality_TruncatedScanFails(t *testing.T) {
	t.Parallel()

	meta, st := makeTestFixture(t)
	one := 1
	meta.Relations["addresses"] = metamodel.RelationDef{
		Label: "addresses", From: []string{"decision"}, To: []string{"requirement"},
		MinOutgoing: &one,
	}

	deps := newTestDeps(t, meta, st)
	deps.Reads.Store = newFailingListReader(t, deps.Reads.Store, errors.New("scan interrupted"))

	srv := &Server{logger: slog.New(slog.DiscardHandler)}
	setDeps(srv, deps)

	result, err := srv.handleAnalyzeCardinality(context.Background(), &mcpgo.CallToolRequest{})
	if err != nil {
		t.Fatalf("unexpected transport error: %v", err)
	}
	if !isErrorResult(result) {
		t.Fatalf("a truncated scan must fail the call, got: %s", getResultText(t, result))
	}
	text := getResultText(t, result)
	if text != internalErrorText {
		t.Errorf("error result = %q, want the internal-error text and not the store error", text)
	}
	if strings.Contains(text, "must have at least") {
		t.Errorf("reported a violation computed from a truncated scan: %s", text)
	}
}

// failingListReader yields the iterator error on the first row, so nothing
// is ever scanned.
//
// GraphReader must be non-nil, for the same reason as failingCountReader.
// Build one with newFailingListReader.
type failingListReader struct {
	GraphReader
	err error
}

func newFailingListReader(t *testing.T, base GraphReader, err error) failingListReader {
	t.Helper()
	if base == nil {
		t.Fatal("failingListReader needs a non-nil base reader")
	}
	return failingListReader{GraphReader: base, err: err}
}

func (f failingListReader) ListEntities(
	context.Context, store.EntityQuery,
) iter.Seq2[*entity.Entity, error] {
	return func(yield func(*entity.Entity, error) bool) {
		yield(nil, f.err)
	}
}

// TestHandleAnalyzeCardinality_IncomingUsesInverseLabel pins how an incoming
// bound declared through an inverse id is reported (BUG-XWNYBPO): `relation`
// is the relation that declares the bound, `inverse` the inverse id, and the
// message reads from the subject's side and names both. Both surfaces render
// through CardinalityViolation.Message(), so the sentence is the one `rela
// analyze cardinality` prints.
func TestHandleAnalyzeCardinality_IncomingUsesInverseLabel(t *testing.T) {
	t.Parallel()

	meta, st := makeTestFixture(t)
	one := 1
	meta.Relations["addresses"] = metamodel.RelationDef{
		Label: "addresses", From: []string{"decision"}, To: []string{"requirement"},
		MinIncoming: &one,
		Inverse:     &metamodel.InverseDef{ID: "addressed-by"},
	}

	deps := newTestDeps(t, meta, st)
	srv := &Server{logger: slog.New(slog.DiscardHandler)}
	setDeps(srv, deps)

	result, err := srv.handleAnalyzeCardinality(context.Background(), &mcpgo.CallToolRequest{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	text := getResultText(t, result)

	var payload struct {
		Results []struct {
			EntityID string `json:"entity_id"`
			Relation string `json:"relation"`
			Inverse  string `json:"inverse"`
			Message  string `json:"message"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatalf("parse payload %q: %v", text, err)
	}
	violations := payload.Results
	// REQ-002 and REQ-003 have no incoming `addresses` edge; REQ-001 does.
	if len(violations) != 2 {
		t.Fatalf("want 2 violations, got %d: %s", len(violations), text)
	}
	for _, v := range violations {
		if v.Relation != "addresses" || v.Inverse != "addressed-by" {
			t.Errorf("%s: relation %q inverse %q, want addresses and addressed-by", v.EntityID, v.Relation, v.Inverse)
		}
		if !strings.Contains(v.Message, "'addressed-by' (inverse of 'addresses')") {
			t.Errorf("%s: message does not name the inverse and its relation: %s", v.EntityID, v.Message)
		}
	}
}
