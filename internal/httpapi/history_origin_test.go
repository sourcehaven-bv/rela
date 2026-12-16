package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility/visibilitytest"
)

// originGate is a readGate that permits reading exactly the ids in allow, and
// can be made to fail, so the source-gating and its fail-closed branch are both
// reachable.
type originGate struct {
	allow map[string]bool
	err   error
	// calls counts PermitsReadMany invocations, so the batching claim is
	// testable rather than merely asserted in a comment.
	calls *int
}

func (g originGate) PermitsRead(_ context.Context, _, id string) (bool, error) {
	return g.allow[id], g.err
}

func (g originGate) permitsReadMany(_ context.Context, _ string, ids []string) (map[string]bool, error) {
	if g.calls != nil {
		*g.calls++
	}
	if g.err != nil {
		return nil, g.err
	}
	m := make(map[string]bool, len(ids))
	for _, id := range ids {
		m[id] = g.allow[id]
	}
	return m, nil
}

func (originGate) ReadQuery(context.Context, string) acl.ReadQueryResult {
	return acl.ReadQueryResult{AllowAll: true}
}

func (originGate) SearchScope(context.Context, []string) map[string]search.TypeScope {
	return nil
}
func (originGate) HoldsPermission(context.Context, string) bool            { return true }
func (originGate) HoldsPermissionOnAnyEntity(context.Context, string) bool { return true }
func (originGate) PermitsWorld(context.Context, string) (bool, error)      { return true, nil }

// TestGateOriginSources_HidesUnreadableSources is the security assertion for
// this feature.
//
// origin_source is an ENTITY ID and entity existence is a genuine secret (the
// row-level read rule: a denied GET is indistinguishable from a 404). A
// cross-entity copy names a row the reader may have no grant for, so echoing
// it back on the history endpoint would turn that endpoint into an existence
// oracle for any id that gets copied into something the caller CAN read.
//
// The definition name is deliberately NOT gated in the same way — it is
// operator-authored configuration, which the project rules say is not
// confidential.
func TestGateOriginSources_HidesUnreadableSources(t *testing.T) {
	visible := store.Origin{
		Kind: store.OriginCopy, Source: "POL-1", SourceFace: "draft",
		SourceType: "policy", Definition: "publish",
	}
	hidden := store.Origin{
		Kind: store.OriginCopy, Source: "SECRET-9", SourceFace: "draft",
		SourceType: "policy", Definition: "publish",
	}

	metas := []store.VersionMeta{{Version: 1, Origin: visible}, {Version: 2, Origin: hidden}}
	gate := originGate{allow: map[string]bool{"POL-1": true}}

	got := gateOriginSources(context.Background(), gate, metas)
	if got[0] != "POL-1@draft" {
		t.Errorf("readable source = %q, want %q", got[0], "POL-1@draft")
	}
	if _, present := got[1]; present {
		t.Errorf("an unreadable source leaked as %q; naming it confirms the row exists", got[1])
	}

	// And the rendered wire must carry the same distinction: the kind and the
	// DEFINITION still appear for the hidden case (configuration is not
	// secret) while the source id is simply absent.
	hiddenWire := originWire(hidden, got[1])
	if _, present := hiddenWire["source"]; present {
		t.Error("wire must omit an ungated source entirely, not null it")
	}
	if hiddenWire["definition"] != "publish" {
		t.Error("the copy definition name is configuration and stays visible")
	}
	if hiddenWire["kind"] != string(store.OriginCopy) {
		t.Error("the mechanism stays visible — only the ROW it names is gated")
	}
}

// TestGateOriginSources_FailsClosedOnGateError: a probe failure must withhold
// the label, not emit it. Failing closed loses a decoration; failing open
// leaks the existence of a row.
func TestGateOriginSources_FailsClosedOnGateError(t *testing.T) {
	metas := []store.VersionMeta{{Version: 1, Origin: store.Origin{
		Kind: store.OriginCopy, Source: "POL-1", SourceType: "policy",
	}}}
	gate := originGate{allow: map[string]bool{"POL-1": true}, err: errors.New("gate down")}

	if got := gateOriginSources(context.Background(), gate, metas); len(got) != 0 {
		t.Errorf("gate error must withhold every source label; got %v", got)
	}
}

// TestGateOriginSources_BatchesPerType pins that a long timeline costs one
// probe per distinct source TYPE, not one per version — the difference between
// a constant and an N+1 on an endpoint that returns a whole history.
func TestGateOriginSources_BatchesPerType(t *testing.T) {
	var metas []store.VersionMeta
	for i := range 20 {
		metas = append(metas, store.VersionMeta{Version: i + 1, Origin: store.Origin{
			Kind: store.OriginCopy, Source: "POL-1", SourceType: "policy",
		}})
	}
	calls := 0
	gate := originGate{allow: map[string]bool{"POL-1": true}, calls: &calls}

	gateOriginSources(context.Background(), gate, metas)
	if calls != 1 {
		t.Errorf("PermitsReadMany called %d times for 1 distinct source type, want 1", calls)
	}
}

// TestOriginWire_DirectEditRendersNothing is the "manual edits are marked
// similarly" half of the user's request, at the wire.
//
// The marking is the ABSENCE of an origin block. There is deliberately no
// "kind": "manual" — a default label would make the unmarked case ambiguous
// between "typed by hand" and "written before this field existed", and the
// hand edit is already fully described by the `principal` the version already
// carries.
func TestOriginWire_DirectEditRendersNothing(t *testing.T) {
	if got := originWire(store.Origin{}, ""); got != nil {
		t.Errorf("a direct edit must render no origin block; got %v", got)
	}
}

func (g originGate) ReadableFacesMany(ctx context.Context, typ string, ids []string) (acl.FaceVerdicts, error) {
	return visibilitytest.IDVerdicts(g.permitsReadMany(ctx, typ, ids))
}

// publishedOriginGate is originGate whose verdict admits only the published
// face of every id it allows.
type publishedOriginGate struct{ originGate }

func (g publishedOriginGate) ReadableFacesMany(_ context.Context, _ string, ids []string) (acl.FaceVerdicts, error) {
	byID := make(map[string]acl.FaceVerdict, len(ids))
	for _, id := range ids {
		if g.allow[id] {
			byID[id] = acl.FacesVerdict("published")
		}
	}
	return acl.PerEntityVerdicts(byID), nil
}

// TestGateOriginSources_FaceLabelNeedsThatFace pins that a label naming a
// face is shown only when that face is readable. `POL-1@draft` would tell a
// reader who may read only the published face that the draft exists.
func TestGateOriginSources_FaceLabelNeedsThatFace(t *testing.T) {
	metas := []store.VersionMeta{
		{Version: 1, Origin: store.Origin{
			Kind: store.OriginCopy, Source: "POL-1", SourceFace: "draft", SourceType: "policy",
		}},
		{Version: 2, Origin: store.Origin{
			Kind: store.OriginCopy, Source: "POL-1", SourceFace: "published", SourceType: "policy",
		}},
	}
	gate := publishedOriginGate{originGate{allow: map[string]bool{"POL-1": true}}}

	got := gateOriginSources(context.Background(), gate, metas)
	if label, present := got[0]; present {
		t.Errorf("draft source labeled %q for a published-only reader", label)
	}
	if got[1] != "POL-1@published" {
		t.Errorf("published source = %q, want %q", got[1], "POL-1@published")
	}
}

// TestHistory_ProposedBy: the timeline and a single version name the proposer
// of an accepted change, and a direct write has no such key (TKT-OS513VI).
func TestHistory_ProposedBy(t *testing.T) {
	f := newFixture()
	tkt := entity.New("TKT-1", "ticket")
	f.AddNode(tkt)
	app := newAppFromParts(nil, testMeta(), f)
	direct, proposed := snapshot("ticket", "a", nil), snapshot("ticket", "b", nil)
	proposed.Version = 2
	proposed.Proposal = store.Proposal{Changeset: "CS-1", User: "bot", Tool: "mcp"}
	app.versions = historyStore{versions: map[string][]store.VersionSnapshot{"TKT-1": {direct, proposed}}}
	want := map[string]any{"changeset": "CS-1", "user": "bot", "tool": "mcp"}

	var list struct {
		Versions []map[string]any `json:"versions"`
	}
	if err := json.Unmarshal(doHistoryGet(app, "ticket", "TKT-1").Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Versions) != 2 {
		t.Fatalf("versions = %v, want 2", list.Versions)
	}
	if _, has := list.Versions[0]["proposed_by"]; has {
		t.Errorf("a direct write must omit proposed_by: %v", list.Versions[0])
	}
	if got := list.Versions[1]["proposed_by"]; !reflect.DeepEqual(got, any(want)) {
		t.Errorf("timeline proposed_by = %v, want %v", got, want)
	}

	var one map[string]any
	if err := json.Unmarshal(doHistoryGet(app, "ticket", "TKT-1/2").Body.Bytes(), &one); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(one["proposed_by"], any(want)) {
		t.Errorf("version proposed_by = %v, want %v", one["proposed_by"], want)
	}
}

func TestRelationHistory_ProposedBy(t *testing.T) {
	app := newRelHistoryApp(t)
	rel := app.versions.(relHistoryStore)
	key := bareRelKey("DEC-1", "addresses", "REQ-1")
	n := len(rel.versions[key])
	rel.versions[key][n-1].Proposal = store.Proposal{Changeset: "CS-1", User: "bot", Tool: "mcp"}
	for _, suffix := range []string{"", fmt.Sprintf("/%d", n)} {
		req := httptest.NewRequest(http.MethodGet,
			"/api/v1/_relation_history/decision/DEC-1/addresses/REQ-1"+suffix, http.NoBody)
		gate := perEndpointGate{allow: map[string]bool{"DEC-1": true, "REQ-1": true}}
		rec := httptest.NewRecorder()
		handleV1RelationHistory(app, rec, req.WithContext(withReadGate(context.Background(), gate)))
		if got := strings.Count(rec.Body.String(), `"proposed_by":{"changeset":"CS-1","tool":"mcp","user":"bot"}`); got != 1 {
			t.Errorf("%q names the proposer %d times, want 1: %s", suffix, got, rec.Body.String())
		}
	}
}
