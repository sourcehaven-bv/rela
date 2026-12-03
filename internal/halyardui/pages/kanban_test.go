package pages

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/vloothuis-lieuwes/halyard-components/go/vocab"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/server"

	"github.com/Sourcehaven-BV/rela/internal/halyardui/source"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// fakeBoard serves a grouped read of tasks and records writes.
type fakeBoard struct {
	res      *v1.ListResponse
	listErr  error
	lastQ    url.Values
	patches  []source.Patch
	patchErr error
	creates  []source.Create
}

func (f *fakeBoard) Schema(context.Context) (*v1.Schema, error) {
	return &v1.Schema{
		Entities: map[string]v1.EntityType{"task": {Plural: "tasks", Primary: "name", Properties: map[string]v1.PropertyDef{
			"name":   {Type: "string"},
			"status": {Type: "status", Required: true},
			"prio":   {Type: "enum", Values: []string{"hi", "lo"}, Labels: map[string]string{"hi": "High"}},
		}}},
		Types: map[string]v1.CustomType{"status": {Values: []string{"todo", "doing", "done"},
			Labels: map[string]string{"todo": "To do"}}},
	}, nil
}

func (f *fakeBoard) Entity(context.Context, string, string, source.Read) (*v1.Entity, error) {
	return nil, &source.APIError{Status: http.StatusNotFound}
}

func (f *fakeBoard) List(_ context.Context, plural string, q url.Values, _ source.Read) (*v1.ListResponse, error) {
	f.lastQ = q
	if f.listErr != nil {
		return nil, f.listErr
	}
	if plural != "tasks" {
		return nil, &source.APIError{Status: http.StatusNotFound}
	}
	return f.res, nil
}

func (f *fakeBoard) PatchEntity(_ context.Context, _, id string, p source.Patch) (*v1.Entity, error) {
	f.patches = append(f.patches, p)
	if f.patchErr != nil {
		return nil, f.patchErr
	}
	return &v1.Entity{ID: id}, nil
}

func (f *fakeBoard) CreateEntity(_ context.Context, _ string, c source.Create) (*v1.Entity, error) {
	f.creates = append(f.creates, c)
	return &v1.Entity{ID: "T-new"}, nil
}

func task(id, status, prio string, update bool, allowed ...string) v1.Entity {
	props := map[string]any{"name": "Task " + id, "status": status}
	if prio != "" {
		props["prio"] = prio
	}
	ts := []v1.Transition{}
	for _, to := range []string{"todo", "doing", "done"} {
		ts = append(ts, v1.Transition{To: to, Allowed: slices.Contains(allowed, to)})
	}
	e := v1.Entity{
		ID: id, Type: "task", Properties: props, Actions: map[string]bool{"update": update},
		EditState: v1.EditState{
			Versions: &v1.FieldVersions{Properties: map[string]string{"status": "vs-" + id, "prio": "vp-" + id}},
		},
	}
	e.Transitions = &map[string][]v1.Transition{"status": ts}
	return e
}

func mustJSON(raw string, into any) {
	if err := json.Unmarshal([]byte(raw), into); err != nil {
		panic(err)
	}
}

func plainBoard() *fakeBoard {
	return &fakeBoard{res: &v1.ListResponse{
		Data:    []v1.Entity{task("T1", "todo", "", true, "doing"), task("T2", "todo", "", false), task("T3", "", "", true, "todo")},
		Actions: map[string]bool{"create": true},
		Meta: v1.ListMeta{Groups: []v1.ListGroup{
			{Key: map[string]*string{"status": new("todo")}, Total: 7, IDs: []string{"T1", "T2"}},
			{Key: map[string]*string{"status": nil}, Total: 1, IDs: []string{"T3"}},
			{Key: map[string]*string{"status": new("")}, Total: 2},
			{Key: map[string]*string{"status": new("gone")}, Total: 4},
		}},
	}}
}

func kanbanCfg(swim bool) *v1.Config {
	cfg := &v1.Config{}
	raw := `{"kanbans":{"b":{"entity":"task","title":"Board","column_property":"status","quick_add":true,
		"card":{"title":"name","fields":[{"property":"prio"},{"comments":true}]}}}}`
	if swim {
		raw = `{"kanbans":{"b":{"entity":"task","title":"Board","column_property":"status","swimlane_property":"prio",
			"cell_colors":{"todo":{"hi":{"color":"error","label":"Hot"}}},"card":{"title":"name"}}}}`
	}
	mustJSON(raw, cfg)
	return cfg
}

func buildBoard(t *testing.T, f *fakeBoard, cfg *v1.Config, path string) Built {
	t.Helper()
	r, err := New(f, f)
	if err != nil {
		t.Fatal(err)
	}
	target, err := ParseTarget(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.Build(context.Background(), cfg, target)
	if err != nil {
		t.Fatalf("build %s: %v", path, err)
	}
	return b
}

func markupByID(p *halyard.Page, id string) *halyard.Markup {
	for i := range p.Markup {
		if p.Markup[i].ID == id {
			return &p.Markup[i]
		}
	}
	return nil
}

func blockByID(p *halyard.Page, id string) *halyard.Block {
	for i := range p.Blocks {
		if p.Blocks[i].ID == id {
			return &p.Blocks[i]
		}
	}
	return nil
}

func actionByID(p *halyard.Page, id string) *halyard.Action {
	for i := range p.Actions {
		if p.Actions[i].ID == id {
			return &p.Actions[i]
		}
	}
	return nil
}

func TestKanban_Lanes(t *testing.T) {
	f := plainBoard()
	b := buildBoard(t, f, kanbanCfg(false), "/kanban/b?q=+x+&filter[prio]=hi&filter[a b]=x&group_by=evil&world=w")
	if ok, code := vocab.CheckLens(b.Page); !ok {
		t.Fatalf("board shape: %s", code)
	}
	want := url.Values{"kanban_id": {"b"}, "group_by": {"status"}, "per_group": {"25"},
		"field_verdicts": {"status"}, "q": {"x"}, "filter[prio]": {"hi"}, "comment_counts": {"true"}}
	if f.lastQ.Encode() != want.Encode() {
		t.Errorf("query %s, want %s", f.lastQ.Encode(), want.Encode())
	}
	tests := []struct {
		lane, label string
		count       int64
		cards       int
	}{
		{"lane:todo", "To do", 7, 2},
		{"lane:doing", "doing", 0, 0},
		{"lane:", "Other", 7, 1},
	}
	for _, tc := range tests {
		m := markupByID(b.Page, tc.lane)
		if m == nil {
			t.Fatalf("no lane %s", tc.lane)
		}
		if m.Label != tc.label || vocab.DecodeMarkup(m).Count != tc.count {
			t.Errorf("%s: label %q count %d, want %q %d", tc.lane, m.Label, vocab.DecodeMarkup(m).Count,
				tc.label, tc.count)
		}
	}
	if markupByID(b.Page, "lane:gone") != nil {
		t.Error("a value outside the columns got a lane")
	}
	if b.Live != nil {
		t.Error("a board read with q has a live subscription, which rela refuses")
	}
	if actionByID(b.Page, "more") == nil {
		t.Error("no more action on a lane with more rows than cards")
	}
	c := blockByID(b.Page, "T1")
	if c == nil || c.Label != "Task T1" {
		t.Fatalf("card T1 = %+v", c)
	}
}

func TestKanban_LiveAndMore(t *testing.T) {
	f := plainBoard()
	b := buildBoard(t, f, kanbanCfg(false), "/kanban/b?per_group=80")
	if len(b.Live) != 1 || !strings.HasPrefix(b.Live[0].Path, "/api/v1/tasks?") {
		t.Fatalf("live = %+v", b.Live)
	}
	live, _ := url.Parse(b.Live[0].Path)
	if live.Query().Encode() != f.lastQ.Encode() {
		t.Errorf("live query %s, read query %s", live.RawQuery, f.lastQ.Encode())
	}
	more := actionByID(b.Page, "more")
	if more == nil || !strings.Contains(more.To, "per_group=100") {
		t.Errorf("more = %+v, want per_group capped at 100", more)
	}
	b = buildBoard(t, f, kanbanCfg(false), "/kanban/b?per_group=100")
	if actionByID(b.Page, "more") != nil {
		t.Error("more offered at the cap")
	}
}

func TestKanban_Swimlanes(t *testing.T) {
	f := &fakeBoard{res: &v1.ListResponse{
		Data: []v1.Entity{task("T1", "todo", "hi", true, "doing")},
		Meta: v1.ListMeta{GroupsTruncated: true, Groups: []v1.ListGroup{
			{Key: map[string]*string{"status": new("todo"), "prio": new("hi")}, Total: 1, IDs: []string{"T1"}},
		}},
	}}
	b := buildBoard(t, f, kanbanCfg(true), "/kanban/b")
	if ok, code := vocab.CheckLens(b.Page); !ok {
		t.Fatalf("board shape: %s", code)
	}
	if got := f.lastQ.Get("per_group"); got != "25" {
		t.Errorf("per_group %s", got)
	}
	hot := markupByID(b.Page, "lane:hi:todo")
	if hot == nil || hot.Label != "To do (Hot)" || len(hot.Decor) != 1 {
		t.Fatalf("cell lane = %+v", hot)
	}
	if c := vocab.DecodeMarkup(markupByID(b.Page, "lane:lo:todo")).Count; c != -1 {
		t.Errorf("lane left out of a truncated read has count %d, want -1", c)
	}
	if g := markupByID(b.Page, "group:0"); g == nil || g.Label != "High" {
		t.Errorf("swimlane = %+v", g)
	}
	drops := b.Page.Classes[blockByID(b.Page, "T1").Class].Drop
	want := []string{"lane:hi:doing", "lane:lo:todo", "lane::todo"}
	for _, w := range want {
		if !slices.Contains(drops, w) {
			t.Errorf("drops %v lack %s", drops, w)
		}
	}
	for _, no := range []string{"lane:hi:done", "lane:hi:"} {
		if slices.Contains(drops, no) {
			t.Errorf("drops %v hold %s", drops, no)
		}
	}
}

func TestLaneCap(t *testing.T) {
	cols := make([]laneValue, 4)
	tests := []struct {
		name  string
		swims int
		want  int
	}{
		{"no swimlanes", 0, 100},
		{"three swimlanes", 3, 83},
		{"many cells", 300, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := boardSpec{columns: cols}
			if tc.swims > 0 {
				s.swim, s.swims = "p", make([]laneValue, tc.swims)
			}
			if got := laneCap(s); got != tc.want {
				t.Errorf("laneCap = %d, want %d", got, tc.want)
			}
		})
	}
}

func submitBoard(t *testing.T, f *fakeBoard, cfg *v1.Config, s *halyard.Submit) *halyard.Outcome {
	t.Helper()
	s.Path = "/kanban/b"
	b := buildBoard(t, f, cfg, s.Path)
	out, err := Submit(context.Background(), b, s)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestKanban_Move(t *testing.T) {
	tests := []struct {
		name     string
		subject  string
		target   string
		pre      map[string]string
		patchErr error
		code     string
		props    map[string]string
	}{
		{name: "allowed", subject: "T1", target: "lane:doing", pre: map[string]string{"status": "vs-T1"},
			props: map[string]string{"status": "doing"}},
		{name: "transition denied", subject: "T1", target: "lane:done", code: halyard.CodeUnknownAction},
		{name: "no update", subject: "T2", target: "lane:doing", code: halyard.CodeUnknownAction},
		{name: "required to other", subject: "T1", target: "lane:", code: halyard.CodeUnknownAction},
		{name: "missing token", subject: "T1", target: "lane:doing", code: halyard.CodeStale},
		{name: "stale at rela", subject: "T1", target: "lane:doing", pre: map[string]string{"status": "old"},
			patchErr: &source.APIError{Status: http.StatusPreconditionFailed}, code: halyard.CodeStale},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := plainBoard()
			f.patchErr = tc.patchErr
			out := submitBoard(t, f, kanbanCfg(false), &halyard.Submit{Action: "move", Subject: tc.subject,
				Target: tc.target, Preconditions: tc.pre})
			if tc.code != "" {
				if out.Outcome != halyard.Refused || out.Refused[0].Code != tc.code {
					t.Fatalf("outcome %+v, want refused %s", out, tc.code)
				}
				return
			}
			if out.Outcome != halyard.Stored || len(f.patches) != 1 {
				t.Fatalf("outcome %+v, patches %d", out, len(f.patches))
			}
			p := f.patches[0]
			if len(p.Properties) != len(tc.props) || p.Properties["status"] != tc.props["status"] ||
				p.Preconditions["status"] != tc.pre["status"] {

				t.Errorf("patch %+v", p)
			}
		})
	}
}

func TestKanban_MoveSwimlaneOnly(t *testing.T) {
	f := &fakeBoard{res: &v1.ListResponse{
		Data: []v1.Entity{task("T1", "todo", "hi", true)},
		Meta: v1.ListMeta{Groups: []v1.ListGroup{
			{Key: map[string]*string{"status": new("todo"), "prio": new("hi")}, Total: 1, IDs: []string{"T1"}},
		}},
	}}
	out := submitBoard(t, f, kanbanCfg(true), &halyard.Submit{Action: "move", Subject: "T1",
		Target: "lane:lo:todo", Preconditions: map[string]string{"prio": "vp-T1", "status": "vs-T1"}})
	if out.Outcome != halyard.Stored || len(f.patches) != 1 {
		t.Fatalf("outcome %+v", out)
	}
	p := f.patches[0]
	if len(p.Properties) != 1 || p.Properties["prio"] != "lo" || len(p.Preconditions) != 1 {
		t.Errorf("patch %+v, want prio only", p)
	}
}

func TestKanban_Add(t *testing.T) {
	f := plainBoard()
	out := submitBoard(t, f, kanbanCfg(false), &halyard.Submit{Action: "add", Subject: "lane:doing",
		Values: map[string]any{"title": " New "}})
	if out.Outcome != halyard.Stored || out.Focus != "T-new" || len(f.creates) != 1 {
		t.Fatalf("outcome %+v", out)
	}
	if got := f.creates[0].Properties; len(got) != 2 || got["name"] != "New" || got["status"] != "doing" {
		t.Errorf("create %+v", got)
	}
	f = plainBoard()
	_ = submitBoard(t, f, kanbanCfg(false), &halyard.Submit{Action: "add", Subject: "lane:",
		Values: map[string]any{"title": "x"}})
	if len(f.creates) != 1 || f.creates[0].Properties["status"] != nil {
		t.Errorf("create in Other = %+v", f.creates)
	}
	f = plainBoard()
	out = submitBoard(t, f, kanbanCfg(false), &halyard.Submit{Action: "add", Subject: "lane:doing",
		Values: map[string]any{"title": "  "}})
	if out.Outcome != halyard.Refused || len(f.creates) != 0 {
		t.Errorf("empty title: %+v", out)
	}
}

func TestKanban_NoAddWithoutQuickAddOrCreate(t *testing.T) {
	f := plainBoard()
	f.res.Actions = nil
	b := buildBoard(t, f, kanbanCfg(false), "/kanban/b")
	if actionByID(b.Page, "add") != nil {
		t.Error("add offered without create")
	}
}

func TestKanban_ReadOnlyAsOf(t *testing.T) {
	b := buildBoard(t, plainBoard(), kanbanCfg(false), "/kanban/b?as_of=2026-01-01T00:00:00Z")
	if b.Submit != nil || b.Live != nil || actionByID(b.Page, "move") != nil || len(b.Page.Classes) != 0 {
		t.Errorf("as_of board has write actions: %+v", b.Page.Actions)
	}
}

func TestKanban_StubsAndErrors(t *testing.T) {
	tests := []struct {
		name  string
		extra func(*v1.Config)
	}{
		{"columns_from", func(c *v1.Config) {
			mustJSON(`{"kanbans":{"b":{"entity":"task","columns_from":{"relation":"r"}}}}`, c)
		}},
		{"wall", func(c *v1.Config) {
			mustJSON(`{"kanbans":{"b":{"entity":"task","column_property":"status","layout":"wall"}}}`, c)
		}},
		{"static filters", func(c *v1.Config) {
			mustJSON(`{"kanbans":{"b":{"entity":"task","column_property":"status",
				"filters":[{"property":"prio","operator":"=","value":"hi"}]}}}`, c)
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := plainBoard()
			cfg := &v1.Config{}
			tc.extra(cfg)
			b := buildBoard(t, f, cfg, "/kanban/b")
			if b.Page.Lens != "" || b.Submit != nil || f.lastQ != nil {
				t.Errorf("not a stub: lens %q", b.Page.Lens)
			}
		})
	}
	r, _ := New(plainBoard(), plainBoard())
	tgt, _ := ParseTarget("/kanban/nope")
	if _, err := r.Build(context.Background(), kanbanCfg(false), tgt); !errors.Is(err, server.ErrNotFound) {
		t.Errorf("unknown board: %v", err)
	}
	f := plainBoard()
	f.listErr = &source.APIError{Status: http.StatusBadRequest}
	tgt, _ = ParseTarget("/kanban/b")
	r, _ = New(f, f)
	if _, err := r.Build(context.Background(), kanbanCfg(false), tgt); !errors.Is(err, server.ErrNotFound) {
		t.Errorf("refused grouped read: %v", err)
	}
}

func TestSplitUnset(t *testing.T) {
	p := splitUnset(source.Patch{Properties: map[string]string{"status": "doing", "prio": "", "area": ""}})
	if len(p.Properties) != 1 || p.Properties["status"] != "doing" || !slices.Equal(p.Unset, []string{"area", "prio"}) {
		t.Errorf("patch %+v", p)
	}
}
