package pages

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/server"

	"github.com/Sourcehaven-BV/rela/internal/halyardui/source"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// fakeRela serves one ticket and records the last read and patch.
type fakeRela struct {
	entity   *v1.Entity
	readErr  error
	patchErr error
	lastRead source.Read
	patches  []source.Patch
}

func (f *fakeRela) Schema(context.Context) (*v1.Schema, error) {
	return &v1.Schema{
		Entities: map[string]v1.EntityType{"ticket": {Plural: "tickets", Properties: map[string]v1.PropertyDef{
			"title": {Type: "string"}, "points": {Type: "integer"}, "secret": {Type: "string"},
			"state": {Type: "enum"}, "level": {Type: "level"}, "tags": {Type: "string", List: true},
			"done": {Type: "boolean"}, "due": {Type: "date"},
		}}},
		Types: map[string]v1.CustomType{"level": {Values: []string{"low", "high"}}},
	}, nil
}

func (f *fakeRela) Entity(_ context.Context, plural, id string, rd source.Read) (*v1.Entity, error) {
	f.lastRead = rd
	if f.readErr != nil {
		return nil, f.readErr
	}
	if plural != "tickets" || id != f.entity.ID {
		return nil, &source.APIError{Status: http.StatusNotFound}
	}
	return f.entity, nil
}

func (f *fakeRela) PatchEntity(_ context.Context, _, _ string, p source.Patch) (*v1.Entity, error) {
	f.patches = append(f.patches, p)
	if f.patchErr != nil {
		return nil, f.patchErr
	}
	return &v1.Entity{ID: f.entity.ID, Warnings: []v1.Warning{{Code: "w", Path: "/properties/title", Detail: "d"}}}, nil
}

func ticket(update bool) *v1.Entity {
	no := false
	return &v1.Entity{
		ID: "TKT-1", Type: "ticket", Title: "One",
		Properties: map[string]any{"title": "One", "points": 3, "secret": "s", "state": "open", "level": "low",
			"tags": []string{"a"}, "done": true, "due": "2026-01-01", "extra": "x"},
		Actions: map[string]bool{"update": update},
		EditState: v1.EditState{
			FieldAffordances: &map[string]v1.FieldAffordance{"secret": {Writable: &no}},
			Versions:         &v1.FieldVersions{Properties: map[string]string{"title": "v1", "points": "v2"}},
		},
	}
}

func TestParseTarget(t *testing.T) {
	tests := []struct {
		path  string
		segs  []string
		space string
		read  source.Read
	}{
		{path: "/entity/ticket/TKT-1", segs: []string{"entity", "ticket", "TKT-1"}},
		{path: "/entity/ticket/TKT%201?world=w&as_of=t", segs: []string{"entity", "ticket", "TKT 1"},
			read: source.Read{World: "w", AsOf: "t"}},
		{path: "/s/team/list/open/", segs: []string{"list", "open"}, space: "team"},
		{path: "/", segs: []string{}},
	}
	for _, tc := range tests {
		got, err := ParseTarget(tc.path)
		if err != nil || len(got.Segs) != len(tc.segs) || !slices.Equal(got.Segs, tc.segs) && len(tc.segs) > 0 ||
			got.Space != tc.space || got.Read != tc.read {

			t.Errorf("ParseTarget(%q) = %+v %v, want segs %v space %q read %+v", tc.path, got, err, tc.segs, tc.space, tc.read)
		}
	}
	for _, path := range []string{"", "relative", "//host/x", "/a/../b", "/a/./b", "/a//b", "/a/%00", "/a/%2Fb",
		"/a/%zz", "/a#frag", "/" + strings.Repeat("a", maxPathBytes)} {
		if got, err := ParseTarget(path); !errors.Is(err, server.ErrNotFound) {
			t.Errorf("ParseTarget(%q) = %+v %v, want ErrNotFound", path, got, err)
		}
	}
}

func TestMatchPattern(t *testing.T) {
	tests := []struct {
		pattern string
		segs    []string
		args    map[string]string
	}{
		{"entity/{type}/{id}", []string{"entity", "ticket", "TKT-1"}, map[string]string{"type": "ticket", "id": "TKT-1"}},
		{"entity/{type}/{id}", []string{"entity", "ticket"}, nil},
		{"entity/{type}/{id}", []string{"entity", "ticket", "a", "b"}, nil},
		{"p/{id}/...", []string{"p", "x", "a", "b"}, map[string]string{"id": "x", "...": "a/b"}},
		{"p/{id}/...", []string{"p", "x"}, nil},
		{"search", []string{"list"}, nil},
	}
	for _, tc := range tests {
		args, ok := matchPattern(tc.pattern, tc.segs)
		if ok != (tc.args != nil) || (ok && !mapsEqual(args, tc.args)) {
			t.Errorf("matchPattern(%q, %v) = %v %t, want %v", tc.pattern, tc.segs, args, ok, tc.args)
		}
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestReadError(t *testing.T) {
	other := errors.New("transport")
	tests := []struct {
		err  error
		want error
	}{
		{&source.APIError{Status: http.StatusNotFound}, server.ErrNotFound},
		{&source.APIError{Status: http.StatusBadRequest}, server.ErrNotFound},
		{&source.APIError{Status: http.StatusGone}, server.ErrNotFound},
		{&source.APIError{Status: http.StatusForbidden}, server.ErrForbidden},
		{&source.APIError{Status: http.StatusUnauthorized}, nil},
		{other, other},
	}
	for _, tc := range tests {
		got := ReadError(tc.err)
		if tc.want == nil {
			if errors.Is(got, server.ErrNotFound) || errors.Is(got, server.ErrForbidden) {
				t.Errorf("ReadError(%v) = %v, want an internal error", tc.err, got)
			}
			continue
		}
		if !errors.Is(got, tc.want) {
			t.Errorf("ReadError(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

func TestWriteOutcome(t *testing.T) {
	tests := []struct {
		name  string
		err   error
		codes []string
		paths []string
	}{
		{"stale", &source.APIError{Status: http.StatusPreconditionFailed, Conflicts: &v1.FieldConflicts{
			Properties: map[string]v1.Conflict{"b": {}, "a": {}}}},
			[]string{halyard.CodeStale, halyard.CodeStale}, []string{"/fields/a", "/fields/b"}},
		{"stale without fields", &source.APIError{Status: http.StatusPreconditionFailed},
			[]string{halyard.CodeStale}, []string{""}},
		{"forbidden", &source.APIError{Status: http.StatusForbidden, Title: "Needs x"},
			[]string{halyard.CodeForbidden}, []string{""}},
		{"not found", &source.APIError{Status: http.StatusNotFound}, []string{halyard.CodeNotFound}, []string{""}},
		{"conflict", &source.APIError{Status: http.StatusConflict}, []string{halyard.CodeConflict}, []string{""}},
		{"invalid", &source.APIError{Status: http.StatusUnprocessableEntity, Errors: []v1.FieldError{
			{Source: v1.ErrorSource{Pointer: "/properties/points"}, Message: "not a number"},
			{Source: v1.ErrorSource{Pointer: "/content"}, Detail: "too long"}}},
			[]string{halyard.CodeInvalid, halyard.CodeInvalid}, []string{"/fields/points", "/content"}},
		{"invalid without fields", &source.APIError{Status: http.StatusBadRequest},
			[]string{halyard.CodeInvalid}, []string{""}},
		{"edge refused", &source.APIError{Status: http.StatusUnauthorized}, nil, nil},
		{"transport", errors.New("down"), nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, err := WriteOutcome("entity", tc.err)
			if tc.codes == nil {
				if err == nil {
					t.Fatalf("WriteOutcome = %+v, want an error", out)
				}
				return
			}
			if err != nil || out.Outcome != halyard.Refused || len(out.Refused) != len(tc.codes) {
				t.Fatalf("WriteOutcome = %+v %v", out, err)
			}
			for i, p := range out.Refused {
				if p.Code != tc.codes[i] || p.Path != tc.paths[i] || p.Subject != "entity" || p.Detail == "" {
					t.Errorf("problem %d = %+v, want %s at %q", i, p, tc.codes[i], tc.paths[i])
				}
			}
		})
	}
}

func TestEntityPage(t *testing.T) {
	r := &fakeRela{entity: ticket(true)}
	router, err := New(r, r)
	if err != nil {
		t.Fatal(err)
	}
	build := func(path string) Built {
		t.Helper()
		tg, err := ParseTarget(path)
		if err != nil {
			t.Fatal(err)
		}
		b, err := router.Build(context.Background(), nil, tg)
		if err != nil {
			t.Fatalf("Build(%s) = %v", path, err)
		}
		return b
	}
	b := build("/entity/ticket/TKT-1?world=w")
	p := b.Page
	if got := p.Classes["entity"].Edit; !slices.Equal(got, []string{"level", "state", "title"}) {
		t.Errorf("editable fields = %v, want the string, enum and custom type ones: not the unwritable secret, "+
			"the number, bool, date, list or undeclared ones", got)
	}
	if len(p.Actions) != 3 || p.Blocks[0].V["title"] != "v1" || r.lastRead.World != "w" {
		t.Errorf("page = %+v, read %+v", p, r.lastRead)
	}
	if len(b.Live) != 1 || b.Live[0].Path != "/api/v1/tickets/TKT-1?world=w" {
		t.Errorf("live = %+v", b.Live)
	}
	if b := build("/entity/ticket/TKT-1?as_of=2026-01-01"); len(b.Live) != 0 || len(b.Page.Actions) != 0 {
		t.Errorf("as_of page = %+v live %+v, want no actions and no live subscription", b.Page, b.Live)
	}
	r.entity = ticket(false)
	if p := build("/entity/ticket/TKT-1").Page; len(p.Actions) != 0 || p.Classes != nil {
		t.Errorf("page without update = %+v, want no actions", p)
	}
	for _, path := range []string{"/entity/nosuch/TKT-1", "/entity/ticket/TKT-2", "/list/x"} {
		tg, _ := ParseTarget(path)
		if _, err := router.Build(context.Background(), nil, tg); !errors.Is(err, server.ErrNotFound) {
			t.Errorf("Build(%s) = %v, want ErrNotFound", path, err)
		}
	}
}

func TestSubmitEntity(t *testing.T) {
	r := &fakeRela{entity: ticket(true)}
	router, _ := New(r, r)
	tg, _ := ParseTarget("/entity/ticket/TKT-1?world=w")
	built, err := router.Build(context.Background(), nil, tg)
	if err != nil {
		t.Fatal(err)
	}
	submit := func(s halyard.Submit) *halyard.Outcome {
		t.Helper()
		out, err := Submit(context.Background(), built, &s)
		if err != nil {
			t.Fatalf("Submit = %v", err)
		}
		return out
	}
	if out := submit(halyard.Submit{Path: "/entity/ticket/TKT-1", Action: "set:title", Subject: "entity",
		Field: "title", Values: map[string]any{"value": 3.0}, Preconditions: map[string]string{"title": "v1"}}); out.Outcome != halyard.Refused || len(r.patches) != 0 {
		t.Fatalf("non-text value: Submit = %+v, patches %d, want refused and no write", out, len(r.patches))
	}
	out := submit(halyard.Submit{Path: "/entity/ticket/TKT-1", Action: "set:title", Subject: "entity", Field: "title",
		Values: map[string]any{"value": "Two"}, Preconditions: map[string]string{"title": "v1", "points": "v2"}})
	if out.Outcome != halyard.Stored || len(out.Warnings) != 1 || out.Warnings[0].Path != "/fields/title" {
		t.Fatalf("Submit = %+v, want stored with the warning on /fields/title", out)
	}
	got := r.patches[0]
	if got.Properties["title"] != "Two" || len(got.Preconditions) != 1 || got.Preconditions["title"] != "v1" ||
		got.Read.World != "w" {

		t.Errorf("patch = %+v, want title only, its token and the world", got)
	}
	if out := submit(halyard.Submit{Action: "set:title", Subject: "entity", Field: "title"}); out.Outcome != halyard.Refused ||
		out.Refused[0].Code != halyard.CodeInvalid {

		t.Errorf("Submit without a value = %+v, want invalid", out)
	}
	for name, pre := range map[string]map[string]string{"no token": nil, "empty token": {"title": ""}} {
		out := submit(halyard.Submit{Action: "set:title", Subject: "entity", Field: "title",
			Values: map[string]any{"value": "x"}, Preconditions: pre})
		if out.Outcome != halyard.Refused || out.Refused[0].Code != halyard.CodeStale || out.Refused[0].Path != "/fields/title" {
			t.Errorf("Submit with %s on a field the page versioned = %+v, want stale on /fields/title", name, out)
		}
	}
	if out := submit(halyard.Submit{Action: "set:state", Subject: "entity", Field: "state",
		Values: map[string]any{"value": "closed"}}); out.Outcome != halyard.Stored {
		t.Errorf("Submit without a token on a field the page did not version = %+v, want stored", out)
	}
	for _, field := range []string{"secret", "points"} {
		if out := submit(halyard.Submit{Action: "set:" + field, Subject: "entity", Field: field,
			Values: map[string]any{"value": "x"}}); out.Refused[0].Code != halyard.CodeUnknownAction {
			t.Errorf("Submit on %s = %+v, want unknown_action", field, out)
		}
	}
	r.patchErr = &source.APIError{Status: http.StatusPreconditionFailed}
	if out := submit(halyard.Submit{Action: "set:title", Subject: "entity", Field: "title",
		Values: map[string]any{"value": "x"}, Preconditions: map[string]string{"title": "v0"}}); out.Refused[0].Code != halyard.CodeStale {
		t.Errorf("Submit on a 412 = %+v, want stale", out)
	}
	if len(r.patches) != 3 {
		t.Errorf("patches = %d, want 3: refusals before the write send none", len(r.patches))
	}
}

func TestSubmit_PageWithoutHandler(t *testing.T) {
	page := stubPage("x", "list")
	page.Actions = []halyard.Action{{ID: "go", Submit: true}}
	out, err := Submit(context.Background(), Built{Page: page}, &halyard.Submit{Action: "go"})
	if err != nil || out.Refused[0].Code != halyard.CodeUnknownAction {
		t.Fatalf("Submit on a page without Submit = %+v %v", out, err)
	}
	r := &fakeRela{entity: ticket(true)}
	if _, err := NewWith(nil, r, nil); err == nil {
		t.Error("NewWith(nil reader) = nil error")
	}
}

func TestShellAndStubs(t *testing.T) {
	if s := Shell(nil); s.Title != "rela" || len(s.Nav) != 0 {
		t.Errorf("Shell(nil) = %+v", s)
	}
	cfg := &v1.Config{App: v1.AppConfig{Name: "Acme"}, Lists: map[string]v1.List{"b": {}, "a": {}}}
	cfg.Lists["b"] = beeList()
	s := Shell(cfg)
	var paths []string
	for _, n := range s.Nav {
		paths = append(paths, n.Label+"="+n.Path)
	}
	if s.Title != "Acme" || !slices.Equal(paths, []string{"Dashboard=/dashboard", "a=/list/a", "Bees=/list/b", "Search=/search"}) {
		t.Errorf("Shell = %q %v", s.Title, paths)
	}
	r := &fakeRela{entity: ticket(true)}
	router, _ := New(r, r)
	for path, want := range map[string]string{"/list/b": "Bees", "/list/a": "a", "/search": "Search"} {
		tg, _ := ParseTarget(path)
		b, err := router.Build(context.Background(), cfg, tg)
		if err != nil || b.Page.Title != want {
			t.Errorf("Build(%s) = %+v %v, want title %q", path, b.Page, err, want)
		}
	}
	tg, _ := ParseTarget("/list/b")
	if _, err := router.Build(context.Background(), nil, tg); !errors.Is(err, server.ErrNotFound) {
		t.Errorf("Build without config = %v, want ErrNotFound", err)
	}
}

func TestValueText(t *testing.T) {
	for in, want := range map[any]string{nil: "", "s": "s", 3: "3", true: "true"} {
		if got := valueText(in); got != want {
			t.Errorf("valueText(%v) = %q, want %q", in, got, want)
		}
	}
}

func beeList() v1.List {
	var l v1.List
	l.Title = "Bees"
	return l
}
