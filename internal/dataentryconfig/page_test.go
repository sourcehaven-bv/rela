package dataentryconfig

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestValidatePages(t *testing.T) {
	meta := testMetamodel()
	lists := map[string]List{"tickets": {EntityType: "ticket"}}
	pages := func(mut func(*Page)) map[string]Page {
		p := Page{PageHeader: PageHeader{Label: "Tickets"}, Tabs: []PageTab{
			{ID: "table", Label: "Table", List: "tickets"},
			{ID: "home", Label: "Home", Dashboard: DefaultDashboard},
		}}
		if mut != nil {
			mut(&p)
		}
		return map[string]Page{"tickets": p}
	}
	tab := func(mut func(*PageTab)) func(*Page) {
		return func(p *Page) { mut(&p.Tabs[0]) }
	}

	cases := []struct {
		name    string
		pages   map[string]Page
		nav     []NavigationEntry
		spaces  []Space
		wantErr string // substring; "" means expect success
	}{
		{"valid", pages(func(p *Page) {
			p.Icon = "folder"
			p.Tabs[0].Icon = "list"
			p.Tabs[0].Permission = "tickets:read"
		}), []NavigationEntry{{Page: "tickets", Icon: "folder", Permission: "p"}}, nil, ""},
		{"nav entry without a label", pages(nil), []NavigationEntry{{Page: "tickets"}}, nil, ""},
		{"invalid page id", map[string]Page{"Tickets": pages(nil)["tickets"]}, nil, nil,
			`pages[Tickets]: invalid id "Tickets"`},
		{"missing label", pages(func(p *Page) { p.Label = " " }), nil, nil, "pages[tickets]: label is required"},
		{"unknown icon", pages(func(p *Page) { p.Icon = "nope" }), nil, nil, `pages[tickets]: unknown icon "nope"`},
		{"no tabs", pages(func(p *Page) { p.Tabs = nil }), nil, nil, "pages[tickets]: tabs is required"},
		{"tab without id", pages(tab(func(t *PageTab) { t.ID = "" })), nil, nil,
			"pages[tickets].tabs[0]: id is required"},
		{"tab id with a slash", pages(tab(func(t *PageTab) { t.ID = "a/b" })), nil, nil,
			`pages[tickets].tabs[0]: invalid id "a/b"`},
		{"duplicate tab id", pages(func(p *Page) { p.Tabs[1].ID = "table" }), nil, nil,
			"pages[tickets].tabs[table]: duplicate id"},
		{"tab without label", pages(tab(func(t *PageTab) { t.Label = "" })), nil, nil,
			"pages[tickets].tabs[table]: label is required"},
		{"tab with unknown icon", pages(tab(func(t *PageTab) { t.Icon = "nope" })), nil, nil,
			`pages[tickets].tabs[table]: unknown icon "nope"`},
		{"tab names no view", pages(tab(func(t *PageTab) { t.List = "" })), nil, nil,
			"pages[tickets].tabs[table]: names no view"},
		{"tab names two views", pages(tab(func(t *PageTab) { t.Dashboard = DefaultDashboard })), nil, nil,
			"pages[tickets].tabs[table]: names more than one view"},
		{"unknown list", pages(tab(func(t *PageTab) { t.List = "nope" })), nil, nil,
			`pages[tickets].tabs[table]: references unknown list "nope"`},
		{"unknown kanban", pages(tab(func(t *PageTab) { t.List, t.Kanban = "", "nope" })), nil, nil,
			`pages[tickets].tabs[table]: references unknown kanban "nope"`},
		{"unknown gantt", pages(tab(func(t *PageTab) { t.List, t.Gantt = "", "nope" })), nil, nil,
			`pages[tickets].tabs[table]: references unknown gantt "nope"`},
		{"unknown calendar", pages(tab(func(t *PageTab) { t.List, t.Calendar = "", "nope" })), nil, nil,
			`pages[tickets].tabs[table]: references unknown calendar "nope"`},
		{"unknown document", pages(tab(func(t *PageTab) { t.List, t.Document = "", "nope" })), nil, nil,
			`pages[tickets].tabs[table]: references unknown document "nope"`},
		{"steps page with prompts", pages(func(p *Page) {
			p.Mode = PageModeSteps
			p.Tabs[0].Prompt = "Wat kan er misgaan?"
			p.Tabs[1].Prompt = strings.Repeat("é", maxPagePromptLen)
		}), nil, nil, ""},
		{"explicit tabs mode", pages(func(p *Page) { p.Mode = PageModeTabs }), nil, nil, ""},
		{"unknown mode", pages(func(p *Page) { p.Mode = "slides" }), nil, nil,
			`pages[tickets]: unknown mode "slides" (valid: tabs, steps)`},
		{"prompt on a tabs page", pages(tab(func(t *PageTab) { t.Prompt = "Why?" })), nil, nil,
			"pages[tickets].tabs[table]: prompt needs mode: steps on the page"},
		{"prompt too long", pages(func(p *Page) {
			p.Mode = PageModeSteps
			p.Tabs[0].Prompt = strings.Repeat("a", maxPagePromptLen+1)
		}), nil, nil, "pages[tickets].tabs[table]: prompt is longer than 280 characters"},
		{"prompt with a newline", pages(func(p *Page) {
			p.Mode = PageModeSteps
			p.Tabs[0].Prompt = "one\ntwo"
		}), nil, nil, "pages[tickets].tabs[table]: prompt contains the invisible or control character U+000A"},
		{"prompt with a direction override", pages(func(p *Page) {
			p.Mode = PageModeSteps
			p.Tabs[0].Prompt = "abc\u202edef"
		}), nil, nil, "prompt contains the invisible or control character U+202E"},
		{"prompt with a line separator", pages(func(p *Page) {
			p.Mode = PageModeSteps
			p.Tabs[0].Prompt = "one\u2028two"
		}), nil, nil, "prompt contains the invisible or control character U+2028"},
		{"prompt with an emoji sequence", pages(func(p *Page) {
			p.Mode = PageModeSteps
			p.Tabs[0].Prompt = "\U0001F469\u200D\U0001F4BB Who owns this?"
		}), nil, nil, ""},
		{"prompt on a tab without id", pages(func(p *Page) {
			p.Tabs[0].ID = ""
			p.Tabs[0].Prompt = "Why?"
		}), nil, nil, "pages[tickets].tabs[0]: prompt needs mode: steps"},
		{"walk and done_when on a steps list tab", pages(func(p *Page) {
			p.Mode = PageModeSteps
			p.Tabs[0].Walk = true
			p.Tabs[0].DoneWhen = "entity.status == 'done'"
		}), nil, nil, ""},
		{"walk on a tabs page", pages(tab(func(t *PageTab) { t.Walk = true })), nil, nil,
			"pages[tickets].tabs[table]: walk needs mode: steps on the page"},
		{"done_when on a tabs page", pages(tab(func(t *PageTab) { t.DoneWhen = "true" })), nil, nil,
			"pages[tickets].tabs[table]: done_when needs mode: steps on the page"},
		{"walk on a dashboard tab", pages(func(p *Page) {
			p.Mode = PageModeSteps
			p.Tabs[1].Walk = true
		}), nil, nil, "pages[tickets].tabs[home]: walk needs a list tab"},
		{"done_when on a dashboard tab", pages(func(p *Page) {
			p.Mode = PageModeSteps
			p.Tabs[1].DoneWhen = "true"
		}), nil, nil, "pages[tickets].tabs[home]: done_when needs a list tab"},
		{"blank done_when", pages(func(p *Page) {
			p.Mode = PageModeSteps
			p.Tabs[0].DoneWhen = "  "
		}), nil, nil, "pages[tickets].tabs[table]: done_when is blank"},
		{"nav entry names an unknown page", pages(nil), []NavigationEntry{{Label: "X", Page: "nope"}}, nil,
			`navigation: references unknown page "nope"`},
		{"nav status counts the first tab", pages(nil), []NavigationEntry{{Page: "tickets",
			Status: []NavStatusRule{{Tone: "new", Label: "{count} new"}}}}, nil, ""},
		{"nav status needs a list as the first tab", pages(func(p *Page) { p.Tabs[0], p.Tabs[1] = p.Tabs[1], p.Tabs[0] }),
			[]NavigationEntry{{Label: "T", Page: "tickets", Status: []NavStatusRule{{Tone: "new", Label: "x"}}}}, nil,
			`navigation "T": status on a page entry needs the page's first tab to be a list`},
		{"flyout on a page entry", pages(nil), []NavigationEntry{{Label: "T", Page: "tickets", NavPlacement: NavPlacement{Open: NavOpenFlyout}}}, nil,
			`navigation "T": open: flyout is only supported on a list entry or named dashboard`},
		{"space home is a page", pages(nil), nil,
			[]Space{{ID: "crm", Label: "CRM", Home: &NavigationEntry{Page: "tickets"}}}, ""},
		{"space home names an unknown page", pages(nil), nil,
			[]Space{{ID: "crm", Label: "CRM", Home: &NavigationEntry{Page: "nope"}}},
			`spaces[crm].home: references unknown page "nope"`},
		{"space navigation names an unknown page", pages(nil), nil,
			[]Space{{ID: "crm", Label: "CRM", Navigation: []NavigationEntry{{Page: "nope"}}}},
			`spaces[crm]: navigation: references unknown page "nope"`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{Lists: lists, Pages: tc.pages, Navigation: tc.nav, Spaces: tc.spaces}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected success, got error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
		})
	}
}

// `pages:` is a known top-level key and a tab keeps its YAML order.
func TestPages_ParseFromYAML(t *testing.T) {
	data := []byte(`version: "1.0"
lists:
  tickets: {entity_type: ticket}
pages:
  tickets:
    label: Tickets
    icon: folder
    tabs:
      - { id: table, list: tickets, label: Table, walk: true, done_when: "entity.status == 'done'" }
      - { id: home, dashboard: true, label: Home, permission: admin:read, prompt: "Where are we?" }
    mode: steps
navigation:
  - page: tickets
`)
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if err := ValidateConfig(data, &cfg, testMetamodel()); err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	page := cfg.Pages["tickets"]
	if len(page.Tabs) != 2 || page.Tabs[0].ID != "table" || page.Tabs[1].Permission != "admin:read" {
		t.Fatalf("tabs = %+v", page.Tabs)
	}
	if !page.IsSteps() || page.Tabs[1].Prompt != "Where are we?" {
		t.Errorf("mode = %q, prompt = %q", page.Mode, page.Tabs[1].Prompt)
	}
	if !page.Tabs[0].Walk || page.Tabs[0].DoneWhen != "entity.status == 'done'" {
		t.Errorf("walk = %v, done_when = %q", page.Tabs[0].Walk, page.Tabs[0].DoneWhen)
	}
	if cfg.Navigation[0].Page != "tickets" {
		t.Errorf("navigation = %+v", cfg.Navigation)
	}
}

// Only list tabs with done_when are entries, each with its list's type; a tab
// with an unknown list is left to validatePages.
func TestPageDoneEntries(t *testing.T) {
	cfg := &Config{
		Lists: map[string]List{"tickets": {EntityType: "ticket"}},
		Pages: map[string]Page{
			"b": {Tabs: []PageTab{
				{ID: "one", List: "tickets", DoneWhen: "true"},
				{ID: "two", List: "tickets"},
				{ID: "three", List: "nope", DoneWhen: "true"},
			}},
			"a": {Tabs: []PageTab{{ID: "x", List: "tickets", DoneWhen: "false"}}},
		},
	}
	got := PageDoneEntries(cfg)
	if len(got) != 2 || got[0].Page != "a" || got[1].Tab.ID != "one" || got[1].EntityType != "ticket" {
		t.Fatalf("entries = %+v", got)
	}
	if PageDoneConditionID("a", "x") != "a/x" {
		t.Errorf("id = %q", PageDoneConditionID("a", "x"))
	}
	if PageDoneEntries(nil) != nil {
		t.Error("nil config has entries")
	}
}

// A page entry's status counts over the list of the page's first tab.
func TestNavStatusEntries_PageList(t *testing.T) {
	status := []NavStatusRule{{Tone: "new", Label: "x"}}
	cfg := &Config{
		Pages: map[string]Page{"work": {PageHeader: PageHeader{Label: "Work"}, Tabs: []PageTab{{ID: "t", Label: "T", List: "tickets"}}}},
		Navigation: []NavigationEntry{
			{Label: "Plain", List: "bugs", Status: status},
			{Page: "work", Status: status},
		},
	}
	entries := NavStatusEntries(cfg)
	if len(entries) != 2 || entries[0].List != "bugs" || entries[1].List != "tickets" {
		t.Fatalf("entries = %+v", entries)
	}
	if got := cfg.NavEntryList(NavigationEntry{Page: "nope"}); got != "" {
		t.Errorf("unknown page list = %q", got)
	}
}

// An entity page: entity_type, badge and a scope on every tab.
func TestValidateEntityPages(t *testing.T) {
	meta := testMetamodel()
	base := func() *Config {
		return &Config{
			Lists:   map[string]List{"tickets": {EntityType: "ticket"}, "cats": {EntityType: "category"}},
			Kanbans: map[string]Kanban{"board": {EntityType: "ticket", ColumnProperty: "status"}},
			Gantts: map[string]Gantt{"plan": {
				Title: "Plan", Hierarchy: []string{"blocks"},
				Sources: map[string]GanttSource{"ticket": {Label: "title"}},
			}},
			Documents: map[string]DocumentConfig{
				"report":        {Script: "report.lua"},
				"cat_report":    {Script: "report.lua", EntityType: "category"},
				"ticket_report": {Script: "report.lua", EntityType: "ticket"},
			},
			Dashboards: map[string]DashboardConfig{
				"plain": {Title: "Plain"},
				"cat_home": {Title: "Category", EntityType: "category", Cards: []DashboardCard{{
					Title: "Tickets", List: "tickets", Display: "count",
					Scope: &PageTabScope{Relation: "belongs-to", Direction: DirectionIncoming},
				}}},
			},
		}
	}
	root := &PageTabScope{Root: true}
	page := func(mut func(*Page)) map[string]Page {
		p := Page{PageHeader: PageHeader{Label: "Category", EntityType: "category", Badge: "name"}, Tabs: []PageTab{
			{ID: "table", Label: "Table", List: "tickets",
				Scope: &PageTabScope{Relation: "belongs-to", Direction: DirectionIncoming}},
			{ID: "board", Label: "Board", Kanban: "board", Scope: &PageTabScope{Relation: "belongs-to"}},
		}}
		if mut != nil {
			mut(&p)
		}
		return map[string]Page{"cat": p}
	}
	ganttPage := func(scope *PageTabScope) map[string]Page {
		return map[string]Page{"tk": {PageHeader: PageHeader{Label: "Ticket", EntityType: "ticket"}, Tabs: []PageTab{
			{ID: "plan", Label: "Plan", Gantt: "plan", Scope: scope},
		}}}
	}

	cases := []struct {
		name    string
		pages   map[string]Page
		mut     func(*Config)
		wantErr string // substring; "" means expect success
	}{
		{"valid", page(nil), nil, ""},
		{"gantt rooted at the anchor", ganttPage(&PageTabScope{Root: true}), nil, ""},
		{"unknown entity type", page(func(p *Page) { p.EntityType = "nope" }), nil,
			`pages[cat]: unknown entity_type "nope"`},
		{"badge not a property", page(func(p *Page) { p.Badge = "nope" }), nil,
			`pages[cat]: badge property "nope" not in metamodel`},
		{"badge without entity type", page(func(p *Page) { p.EntityType = ""; p.Tabs = p.Tabs[:0] }), nil,
			"pages[cat]: badge needs entity_type"},
		{"scope on a plain page", map[string]Page{"t": {PageHeader: PageHeader{Label: "T"}, Tabs: []PageTab{
			{ID: "a", Label: "A", List: "tickets", Scope: &PageTabScope{Relation: "belongs-to"}},
		}}}, nil, "pages[t].tabs[a]: scope needs entity_type"},
		{"tab without scope", page(func(p *Page) { p.Tabs[0].Scope = nil }), nil,
			"pages[cat].tabs[table]: scope is required on an entity page"},
		{"root on a list", page(func(p *Page) { p.Tabs[0].Scope = &PageTabScope{Root: true} }), nil,
			"pages[cat].tabs[table]: scope: root is only for a gantt tab"},
		{"unknown relation", page(func(p *Page) { p.Tabs[0].Scope.Relation = "nope" }), nil,
			`pages[cat].tabs[table]: scope.relation "nope" not in metamodel`},
		{"wrong direction", page(func(p *Page) { p.Tabs[0].Scope.Direction = DirectionOutgoing }), nil,
			`pages[cat].tabs[table]: scope.relation "belongs-to" does not connect "category" to "ticket" outgoing`},
		{"relation that misses the row type", page(func(p *Page) { p.Tabs[0].List = "cats" }), nil,
			`does not connect "category" to "category" incoming`},
		{"ambiguous direction", map[string]Page{"tk": {PageHeader: PageHeader{Label: "T", EntityType: "ticket"}, Tabs: []PageTab{
			{ID: "a", Label: "A", List: "tickets", Scope: &PageTabScope{Relation: "blocks"}},
		}}}, nil, "pages[tk].tabs[a]: scope needs an explicit `direction:`"},
		{"walk scope", page(func(p *Page) { p.Tabs[0].Scope = &PageTabScope{Along: []string{"belongs-to", "blocks*"}, MaxDepth: 5} }), nil, ""},
		{"walk scope on a kanban", page(func(p *Page) { p.Tabs[1].Scope = &PageTabScope{Along: []string{"belongs-to", "blocks*"}, MaxDepth: 5} }), nil, ""},
		{"walk of one segment needs no depth", page(func(p *Page) { p.Tabs[0].Scope = &PageTabScope{Along: []string{"belongs-to"}, MaxDepth: 0} }), nil, ""},
		{"walk repeat without depth", page(func(p *Page) { p.Tabs[0].Scope = &PageTabScope{Along: []string{"belongs-to", "blocks*"}, MaxDepth: 0} }), nil,
			"pages[cat].tabs[table]: scope: a repeated segment needs max_depth, from 1 to 32"},
		{"walk depth over the cap", page(func(p *Page) { p.Tabs[0].Scope = &PageTabScope{Along: []string{"belongs-to", "blocks*"}, MaxDepth: 33} }), nil,
			"scope: max_depth 33 is outside 1 to 32"},
		{"walk depth below its segments", page(func(p *Page) { p.Tabs[0].Scope = &PageTabScope{Along: []string{"belongs-to", "blocks"}, MaxDepth: 1} }), nil,
			"scope: max_depth 1 is less than the 2 segments walked once"},
		{"walk with a relation", page(func(p *Page) {
			p.Tabs[0].Scope = &PageTabScope{Along: []string{"belongs-to"}, Relation: "belongs-to"}
		}), nil, "scope.along cannot be combined with scope.relation or scope.direction"},
		{"walk over an unknown relation", page(func(p *Page) { p.Tabs[0].Scope = &PageTabScope{Along: []string{"nope"}, MaxDepth: 0} }), nil,
			`scope: along segment "nope": unknown relation "nope"`},
		{"walk that cannot stand on its near side", page(func(p *Page) { p.Tabs[0].Scope = &PageTabScope{Along: []string{"blocks"}, MaxDepth: 0} }), nil,
			`scope: along segment "blocks": its near side (ticket) accepts none of category`},
		{"walk that misses the row type", page(func(p *Page) {
			p.Tabs[0].List = "cats"
			p.Tabs[0].Scope = &PageTabScope{Along: []string{"belongs-to"}, MaxDepth: 0}
		}), nil, `scope.along [belongs-to] does not end at "category"`},
		{"walk that reaches the row type mid-way", page(func(p *Page) {
			p.Tabs[0].Scope = &PageTabScope{Along: []string{"belongs-to", "relates-to"}, MaxDepth: 0}
		}), nil,
			`scope.along segment "belongs-to" reaches "ticket" before the walk can end`},
		{"walk on a multi-type list", page(func(p *Page) {
			p.Tabs[0].List = "mixed"
			p.Tabs[0].Scope = &PageTabScope{Along: []string{"belongs-to"}, MaxDepth: 0}
		}),
			func(c *Config) {
				c.Lists["mixed"] = List{ListTypes: ListTypes{EntityTypes: []string{"ticket", "category"}}}
			},
			"scope.along needs a list of one entity type"},
		{"detail tab", page(func(p *Page) {
			p.Tabs = append(p.Tabs, PageTab{ID: "detail", Label: "Detail", Detail: true, Scope: root})
		}), nil, ""},
		{"detail page", page(func(p *Page) {
			p.ReplacesDetail = true
			p.Tabs = append(p.Tabs, PageTab{ID: "detail", Label: "Detail", Detail: true, Scope: root})
		}), nil, ""},
		{"detail tab without root", page(func(p *Page) {
			p.Tabs = append(p.Tabs, PageTab{ID: "detail", Label: "Detail", Detail: true})
		}), nil, "pages[cat].tabs[detail]: a detail tab needs scope: root"},
		{"detail tab with another view", page(func(p *Page) {
			p.Tabs[0].Detail = true
		}), nil, "pages[cat].tabs[table]: names more than one view"},
		{"two detail tabs", page(func(p *Page) {
			p.Tabs = append(p.Tabs,
				PageTab{ID: "d1", Label: "D1", Detail: true, Scope: root},
				PageTab{ID: "d2", Label: "D2", Detail: true, Scope: root})
		}), nil, "pages[cat]: more than one detail tab"},
		{"detail tab on a plain page", map[string]Page{"t": {PageHeader: PageHeader{Label: "T"}, Tabs: []PageTab{
			{ID: "a", Label: "A", Detail: true},
		}}}, nil, "pages[t].tabs[a]: detail needs entity_type on the page"},
		{"replaces_detail without a detail tab", page(func(p *Page) { p.ReplacesDetail = true }), nil,
			"pages[cat]: replaces_detail needs a tab with detail: true"},
		{"two detail pages for one type", func() map[string]Page {
			pages := page(func(p *Page) {
				p.ReplacesDetail = true
				p.Tabs = append(p.Tabs, PageTab{ID: "detail", Label: "Detail", Detail: true, Scope: root})
			})
			pages["cat2"] = pages["cat"]
			return pages
		}(), nil, `pages[cat2]: entity_type "category" already has a detail page (pages[cat])`},
		{"entity document tab", page(func(p *Page) {
			p.Tabs = append(p.Tabs, PageTab{ID: "doc", Label: "Doc", Document: "cat_report", Scope: root})
		}), nil, ""},
		{"entity dashboard tab", page(func(p *Page) {
			p.Tabs = append(p.Tabs, PageTab{ID: "home", Label: "Home", Dashboard: "cat_home", Scope: root})
		}), nil, ""},
		{"document tab without root", page(func(p *Page) {
			p.Tabs = append(p.Tabs, PageTab{ID: "doc", Label: "Doc", Document: "cat_report"})
		}), nil, "pages[cat].tabs[doc]: a document or dashboard tab on an entity page needs scope: root"},
		{"document tab with a relation scope", page(func(p *Page) {
			p.Tabs = append(p.Tabs, PageTab{ID: "doc", Label: "Doc", Document: "cat_report",
				Scope: &PageTabScope{Relation: "belongs-to"}})
		}), nil, "pages[cat].tabs[doc]: a document or dashboard tab on an entity page needs scope: root"},
		{"standalone document tab", page(func(p *Page) {
			p.Tabs = append(p.Tabs, PageTab{ID: "doc", Label: "Doc", Document: "report", Scope: root})
		}), nil, `pages[cat].tabs[doc]: document "report" must have entity_type "category"`},
		{"document of another type", page(func(p *Page) {
			p.Tabs = append(p.Tabs, PageTab{ID: "doc", Label: "Doc", Document: "ticket_report", Scope: root})
		}), nil, `pages[cat].tabs[doc]: document "ticket_report" must have entity_type "category"`},
		{"entity document on a plain page", map[string]Page{"t": {PageHeader: PageHeader{Label: "T"}, Tabs: []PageTab{
			{ID: "doc", Label: "Doc", Document: "cat_report"},
		}}}, nil, `pages[t].tabs[doc]: document "cat_report" has entity_type "category" so it cannot be a navigation entry`},
		{"default dashboard tab", page(func(p *Page) {
			p.Tabs = append(p.Tabs, PageTab{ID: "home", Label: "Home", Dashboard: DefaultDashboard, Scope: root})
		}), nil, "pages[cat].tabs[home]: the default dashboard has no entity_type"},
		{"plain dashboard tab", page(func(p *Page) {
			p.Tabs = append(p.Tabs, PageTab{ID: "home", Label: "Home", Dashboard: "plain", Scope: root})
		}), nil, `pages[cat].tabs[home]: dashboard "plain" must have entity_type "category"`},
		{"dashboard tab without root", page(func(p *Page) {
			p.Tabs = append(p.Tabs, PageTab{ID: "home", Label: "Home", Dashboard: "cat_home"})
		}), nil, "pages[cat].tabs[home]: a document or dashboard tab on an entity page needs scope: root"},
		{"entity dashboard on a plain page", map[string]Page{"t": {PageHeader: PageHeader{Label: "T"}, Tabs: []PageTab{
			{ID: "home", Label: "Home", Dashboard: "cat_home"},
		}}}, nil, `pages[t].tabs[home]: dashboard "cat_home" has entity_type "category" so it cannot be a navigation entry`},
		{"calendar tab", page(func(p *Page) {
			p.Tabs = append(p.Tabs, PageTab{ID: "cal", Label: "Cal", Calendar: "due", Scope: root})
		}), func(c *Config) {
			c.Calendars = map[string]Calendar{"due": {}}
		}, "pages[cat].tabs[cal]: an entity page can only show list, kanban, gantt, document, dashboard and detail tabs"},
		{"nav entry names an entity dashboard", page(nil), func(c *Config) {
			c.Navigation = []NavigationEntry{{Label: "H", Dashboard: "cat_home"}}
		}, `dashboard "cat_home" has entity_type "category" so it cannot be a navigation entry`},
		{"gantt without root", ganttPage(&PageTabScope{Relation: "blocks"}), nil,
			"pages[tk].tabs[plan]: a gantt tab on an entity page needs scope: root"},
		{"gantt without a source for the anchor", ganttPage(&PageTabScope{Root: true}), func(c *Config) {
			g := c.Gantts["plan"]
			g.Sources = map[string]GanttSource{"category": {Label: "name"}}
			c.Gantts["plan"] = g
		}, `gantt "plan" has no source for "ticket"`},
		{"gantt hierarchy never leaves the anchor", ganttPage(&PageTabScope{Root: true}), func(c *Config) {
			g := c.Gantts["plan"]
			g.Hierarchy = []string{"belongs-to"}
			g.Sources = map[string]GanttSource{"ticket": {Label: "title"}, "category": {Label: "name"}}
			c.Gantts["plan"] = g
			c.Pages["tk"] = Page{PageHeader: PageHeader{Label: "C", EntityType: "category"}, Tabs: []PageTab{
				{ID: "plan", Label: "Plan", Gantt: "plan", Scope: &PageTabScope{Root: true}},
			}}
		}, `no hierarchy relation of gantt "plan" runs from "category"`},
		{"nav entry names an entity page", page(nil), func(c *Config) {
			c.Navigation = []NavigationEntry{{Label: "C", Page: "cat"}}
		}, `navigation: page "cat" has entity_type "category" so it cannot be a navigation destination`},
		{"space home names an entity page", page(nil), func(c *Config) {
			c.Spaces = []Space{{ID: "crm", Label: "CRM", Home: &NavigationEntry{Page: "cat"}}}
		}, `spaces[crm].home: page "cat" has entity_type "category"`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base()
			cfg.Pages = tc.pages
			if tc.mut != nil {
				tc.mut(cfg)
			}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected success, got error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
		})
	}
}

// `scope:` takes `root`, a relation mapping or an along mapping; anything
// else is a load error.
func TestPageTabScope_UnmarshalYAML(t *testing.T) {
	cases := []struct {
		name    string
		yaml    string
		want    PageTabScope
		wantErr string
	}{
		{"root", `root`, PageTabScope{Root: true}, ""},
		{"relation", `{relation: bestaat_uit, direction: outgoing}`,
			PageTabScope{Relation: "bestaat_uit", Direction: DirectionOutgoing}, ""},
		{"relation without direction", `{relation: bestaat_uit}`, PageTabScope{Relation: "bestaat_uit"}, ""},
		{"along", `{along: [contains, "subtask*"], max_depth: 4}`,
			PageTabScope{Along: []string{"contains", "subtask*"}, MaxDepth: 4}, ""},
		{"other scalar", `all`, PageTabScope{}, `invalid scope at line 1: "all"`},
		{"unknown key", `{relation: x, dir: outgoing}`, PageTabScope{}, `unknown key "dir"`},
		{"bad direction", `{relation: x, direction: up}`, PageTabScope{}, `invalid direction "up"`},
		{"sequence", `[root]`, PageTabScope{}, "must be \"root\" or a mapping"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got PageTabScope
			err := yaml.Unmarshal([]byte(tc.yaml), &got)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
