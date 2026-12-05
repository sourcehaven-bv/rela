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
		{Pattern: "entity/{type}/{id}", Build: buildEntity},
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
	schema, err := in.Reads.Schema(ctx)
	if err != nil {
		return Built{}, ReadError(err)
	}
	def, ok := schema.Entities[in.Args["type"]]
	if !ok || def.Plural == "" {
		return Built{}, server.ErrNotFound
	}
	id := in.Args["id"]
	e, err := in.Reads.Entity(ctx, def.Plural, id, in.Target.Read)
	if err != nil {
		return Built{}, ReadError(err)
	}
	if in.Target.Read.AsOf != "" {
		return Built{Page: entityPage(e, func(string) bool { return false })}, nil
	}
	editable := func(name string) bool { return writable(e, name) && settable(schema, def, name) }
	sub := entitySubmit{writes: in.Writes, plural: def.Plural, id: id, world: in.Target.Read.World}
	if e.Versions != nil {
		sub.tokens = e.Versions.Properties
	}
	return Built{
		Page:   entityPage(e, editable),
		Live:   []uihost.LiveSub{{Key: entityBlock, Path: source.EntityPath(def.Plural, id, in.Target.Read)}},
		Submit: sub.submit,
	}, nil
}

// entityPage draws e as one entry under a section. Each field editable
// reports true for gets a field action.
func entityPage(e *v1.Entity, editable func(name string) bool) *halyard.Page {
	title := e.Title
	if title == "" {
		title = e.ID
	}
	names := slices.Sorted(maps.Keys(e.Properties))
	entry := baseline.EntryV1{Text: e.Content, Fields: make([]baseline.Field, 0, len(names))}
	var edit []string
	for _, name := range names {
		f := baseline.Field{Label: name, Value: valueText(e.Properties[name])}
		if editable(name) {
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

// settable reports whether a set: action may write name of def: a single
// string, enum or custom type value. The action submits the text as typed,
// so a property of another type would be stored as a string.
func settable(schema *v1.Schema, def v1.EntityType, name string) bool {
	prop, ok := def.Properties[name]
	if !ok || prop.List {
		return false
	}
	switch prop.Type {
	case "string", "enum":
		return true
	}
	_, custom := schema.Types[prop.Type]
	return custom
}

func setAction(name, value string) halyard.Action {
	return halyard.Action{
		ID: "set:" + name, Label: "Set " + name,
		Scope:   halyard.Scope{Level: halyard.LevelField, Field: name, Target: &halyard.Target{ID: entityBlock}},
		Touches: []string{name}, Optimistic: "set", Submit: true,
		Form: []halyard.Input{{Name: "value", Label: name, Type: "text", Value: value}},
	}
}

// entitySubmit performs the set: actions of one built entity page, with
// the plural and the version tokens the build read.
type entitySubmit struct {
	writes Writer
	plural string
	id     string
	world  string
	tokens map[string]string
}

func (es entitySubmit) submit(ctx context.Context, a *halyard.Action, s *halyard.Submit) (*halyard.Outcome, error) {
	value, ok := s.Values["value"].(string)
	if a.Scope.Level != halyard.LevelField || !ok {
		return Refused(halyard.Problem{Code: halyard.CodeInvalid, Subject: s.Subject, Detail: "A value is required."}), nil
	}
	pre := map[string]string{}
	for _, f := range a.Touches {
		t, sent := s.Preconditions[f]
		if es.tokens[f] != "" && (!sent || t == "") {
			return Refused(halyard.Problem{Code: halyard.CodeStale, Path: "/fields/" + f, Subject: s.Subject,
				Detail: "The submit lacks the version you saw. Reload the page and try again."}), nil
		}
		if sent {
			pre[f] = t
		}
	}
	e, err := es.writes.PatchEntity(ctx, es.plural, es.id, source.Patch{
		Properties: map[string]string{a.Scope.Field: value}, Preconditions: pre,
		Read: source.Read{World: es.world},
	})
	if err != nil {
		return WriteOutcome(s.Subject, err)
	}
	return Stored(s.Subject, e.Warnings), nil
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
