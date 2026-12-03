package pages

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/server"

	"github.com/Sourcehaven-BV/rela/internal/halyardui/source"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// Routes is the route table: one route per lens path of the design. Every
// route but the entity route is a stub that draws the baseline vocabulary;
// the lens slices replace them.
func Routes() []Route {
	return []Route{
		configStub("list/{id}", "list", func(c *v1.Config, id string) (string, bool) { return titled(c.Lists, id) }),
		configStub("kanban/{id}", "board", func(c *v1.Config, id string) (string, bool) { return titled(c.Kanbans, id) }),
		configStub("gantt/{id}", "timeline", func(c *v1.Config, id string) (string, bool) { return titled(c.Gantts, id) }),
		configStub("calendar/{id}", "timeline",
			func(c *v1.Config, id string) (string, bool) { return titled(c.Calendars, id) }),
		configStub("grid/{id}", "table", func(c *v1.Config, id string) (string, bool) { return titled(c.Grids, id) }),
		configStub("sankey/{id}", "sankey", func(c *v1.Config, id string) (string, bool) { return titled(c.Sankeys, id) }),
		configStub("form/{id}", "form", func(c *v1.Config, id string) (string, bool) { return titled(c.Forms, id) }),
		configStub("form/{id}/{entity}", "form",
			func(c *v1.Config, id string) (string, bool) { return titled(c.Forms, id) }),
		configStub("dashboard", "dashboard", func(*v1.Config, string) (string, bool) { return "Dashboard", true }),
		configStub("dashboard/{id}", "dashboard",
			func(c *v1.Config, id string) (string, bool) { return titled(c.Dashboards, id) }),
		configStub("document/{id}", "document",
			func(c *v1.Config, id string) (string, bool) { return titled(c.Documents, id) }),
		configStub("document/{id}/{entity}", "document",
			func(c *v1.Config, id string) (string, bool) { return titled(c.Documents, id) }),
		configStub("p/{id}", "tabs", func(c *v1.Config, id string) (string, bool) { return titled(c.Pages, id) }),
		configStub("p/{id}/...", "tabs", func(c *v1.Config, id string) (string, bool) { return titled(c.Pages, id) }),
		configStub("search", "search", func(*v1.Config, string) (string, bool) { return "Search", true }),
		{Pattern: "entity/{type}/{id}", Build: buildEntity, Submit: submitEntity},
	}
}

// titled reports whether id is a key of m and its title, the id when the
// config sets none.
func titled[T any](m map[string]T, id string) (string, bool) {
	v, ok := m[id]
	if !ok {
		return "", false
	}
	var head struct {
		Title string `json:"title"`
		Label string `json:"label"`
	}
	if b, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(b, &head)
	}
	switch {
	case head.Title != "":
		return head.Title, true
	case head.Label != "":
		return head.Label, true
	}
	return id, true
}

// configStub is a route whose config entry must exist; it draws a stub.
func configStub(pattern, lens string, lookup func(*v1.Config, string) (string, bool)) Route {
	return Route{Pattern: pattern, Build: func(_ context.Context, in Input) (Built, error) {
		if in.Config == nil {
			return Built{}, server.ErrNotFound
		}
		title, ok := lookup(in.Config, in.Args["id"])
		if !ok {
			return Built{}, server.ErrNotFound
		}
		return Built{Page: stubPage(title, lens)}, nil
	}}
}

// entityBlock is the id of the entity stub's one block.
const entityBlock = "entity"

func buildEntity(ctx context.Context, in Input) (Built, error) {
	plural, err := pluralOf(ctx, in)
	if err != nil {
		return Built{}, err
	}
	id := in.Args["id"]
	e, err := in.Reads.Entity(ctx, plural, id, in.Target.Read)
	if err != nil {
		return Built{}, ReadError(err)
	}
	live := in.Target.Read.AsOf == ""
	built := Built{Page: entityPage(e, live)}
	if live {
		built.Live = []uihost.LiveSub{{Key: entityBlock, Path: source.EntityPath(plural, id, in.Target.Read)}}
	}
	return built, nil
}

func pluralOf(ctx context.Context, in Input) (string, error) {
	schema, err := in.Reads.Schema(ctx)
	if err != nil {
		return "", ReadError(err)
	}
	def, ok := schema.Entities[in.Args["type"]]
	if !ok || def.Plural == "" {
		return "", server.ErrNotFound
	}
	return def.Plural, nil
}

// entityPage draws e as one entry under a section. When editable, each
// field rela lets the user write gets a field action.
func entityPage(e *v1.Entity, editable bool) *halyard.Page {
	title := e.Title
	if title == "" {
		title = e.ID
	}
	names := slices.Sorted(maps.Keys(e.Properties))
	entry := baseline.EntryV1{Text: e.Content, Fields: make([]baseline.Field, 0, len(names))}
	var edit []string
	for _, name := range names {
		f := baseline.Field{Label: name, Value: valueText(e.Properties[name])}
		if editable && writable(e, name) {
			f.Field = name
			edit = append(edit, name)
		}
		entry.Fields = append(entry.Fields, f)
	}
	block := halyard.Block{ID: entityBlock, Type: baseline.TypeEntryV1, Label: title, Props: entry.Encode()}
	if e.Versions != nil {
		block.V = e.Versions.Properties
	}
	p := &halyard.Page{
		Title: title, Subject: entityBlock, Blocks: []halyard.Block{block},
		Markup: []halyard.Markup{{ID: "main", Kind: baseline.TypeSectionV1, Label: e.Type,
			Start: entityBlock, End: entityBlock}},
	}
	if len(edit) > 0 {
		p.Blocks[0].Class = entityBlock
		p.Classes = map[string]halyard.Class{entityBlock: {Edit: edit}}
		for _, name := range edit {
			p.Actions = append(p.Actions, setAction(name, valueText(e.Properties[name])))
		}
	}
	return p
}

func writable(e *v1.Entity, name string) bool {
	if !e.Actions["update"] {
		return false
	}
	if e.FieldAffordances == nil {
		return true
	}
	f, ok := (*e.FieldAffordances)[name]
	return !ok || f.Writable == nil || *f.Writable
}

func setAction(name, value string) halyard.Action {
	return halyard.Action{
		ID: "set:" + name, Label: "Set " + name,
		Scope:   halyard.Scope{Level: halyard.LevelField, Field: name, Target: &halyard.Target{ID: entityBlock}},
		Touches: []string{name}, Optimistic: "set", Submit: true,
		Form: []halyard.Input{{Name: "value", Label: name, Type: "text", Value: value}},
	}
}

func valueText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func submitEntity(ctx context.Context, in Input, _ *halyard.Page, a *halyard.Action,
	s *halyard.Submit) (*halyard.Outcome, error) {
	value, ok := s.Values["value"]
	if a.Scope.Level != halyard.LevelField || !ok {
		return Refused(halyard.Problem{Code: halyard.CodeInvalid, Subject: s.Subject, Detail: "A value is required."}), nil
	}
	plural, err := pluralOf(ctx, in)
	if err != nil {
		return nil, err
	}
	pre := map[string]string{}
	for _, f := range a.Touches {
		if t, ok := s.Preconditions[f]; ok {
			pre[f] = t
		}
	}
	e, err := in.Writes.PatchEntity(ctx, plural, in.Args["id"], source.Patch{
		Properties: map[string]any{a.Scope.Field: value}, Preconditions: pre,
		Read: source.Read{World: in.Target.Read.World},
	})
	if err != nil {
		return WriteOutcome(s.Subject, err)
	}
	return Stored(s.Subject, e.Warnings), nil
}
