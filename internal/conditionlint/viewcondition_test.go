package conditionlint

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// vcMeta mirrors the atlas `taak` shape the feature was designed against: an
// enum-ish status plus an OPTIONAL completion date, which is what makes the
// motivating rule disjunctive.
func vcMeta() *metamodel.Metamodel {
	return &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"taak": {Properties: map[string]metamodel.PropertyDef{
				"status":      {Type: metamodel.PropertyTypeString},
				"afgerond_op": {Type: metamodel.PropertyTypeDate},
				"labels":      {Type: metamodel.PropertyTypeString, List: true},
			}},
		},
	}
}

func TestCompileViewConditions(t *testing.T) {
	tests := []struct {
		name      string
		cfg       *dataentryconfig.Config
		wantProgs int
		wantProb  string // substring; empty means "no problems"
	}{
		{
			name: "the atlas board rule compiles",
			cfg: &dataentryconfig.Config{Kanbans: map[string]dataentryconfig.Kanban{
				"taken_bord": {
					EntityType: "taak",
					Condition: "entity.status ~= 'gereed' or (entity.afgerond_op ~= nil " +
						"and days_between(today(), entity.afgerond_op) <= 2)",
				},
			}},
			wantProgs: 1,
		},
		{
			name: "a list condition compiles",
			cfg: &dataentryconfig.Config{Lists: map[string]dataentryconfig.List{
				"open": {EntityType: "taak", Condition: "entity.status ~= 'gereed'"},
			}},
			wantProgs: 1,
		},
		{
			name: "current_user is available",
			cfg: &dataentryconfig.Config{Lists: map[string]dataentryconfig.List{
				"mine": {EntityType: "taak", Condition: "is_current_user(entity.status)"},
			}},
			wantProgs: 1,
		},
		{
			name: "no condition compiles nothing and is not an error",
			cfg: &dataentryconfig.Config{Lists: map[string]dataentryconfig.List{
				"plain": {EntityType: "taak"},
			}},
			wantProgs: 0,
		},
		{
			name: "an unknown attribute is a problem, naming the view",
			cfg: &dataentryconfig.Config{Lists: map[string]dataentryconfig.List{
				"typo": {EntityType: "taak", Condition: "entity.stats ~= 'gereed'"},
			}},
			wantProb: `lists["typo"]: condition does not compile against entity type "taak"`,
		},
		{
			// The trap an author hits first: `!=` is filter syntax, the
			// condition dialect is Lua, so this must fail loudly at load.
			name: "the filter-dialect != spelling is refused",
			cfg: &dataentryconfig.Config{Kanbans: map[string]dataentryconfig.Kanban{
				"board": {EntityType: "taak", Condition: "entity.status != 'gereed'"},
			}},
			wantProb: `kanbans["board"]: condition does not compile`,
		},
		{
			name: "a non-boolean condition is refused",
			cfg: &dataentryconfig.Config{Lists: map[string]dataentryconfig.List{
				"scalar": {EntityType: "taak", Condition: "entity.status"},
			}},
			wantProb: `lists["scalar"]: condition does not compile`,
		},
		{
			name: "an unknown entity type is reported, not panicked on",
			cfg: &dataentryconfig.Config{Lists: map[string]dataentryconfig.List{
				"ghost": {EntityType: "nope", Condition: "entity.status ~= 'x'"},
			}},
			wantProb: `lists["ghost"]: condition does not compile against entity type "nope"`,
		},
		{
			name: "a missing entity_type says so rather than erroring obscurely",
			cfg: &dataentryconfig.Config{Lists: map[string]dataentryconfig.List{
				"bare": {Condition: "entity.status ~= 'x'"},
			}},
			wantProb: `lists["bare"]: condition requires entity_type to be set`,
		},
		{
			name: "related() over an unknown relation is refused",
			cfg: &dataentryconfig.Config{Kanbans: map[string]dataentryconfig.Kanban{
				"board": {EntityType: "taak", Condition: "related(entity, 'blocks')"},
			}},
			wantProb: `kanbans["board"]: related: `,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			progs, problems := CompileViewConditions(tc.cfg, vcMeta())
			if tc.wantProb != "" {
				require.NotEmpty(t, problems, "expected a problem")
				require.Contains(t, problems[0], tc.wantProb)
				return
			}
			require.Empty(t, problems)
			require.Len(t, progs, tc.wantProgs)
		})
	}
}

// A list and a kanban may share an id; the key must keep them apart so a
// diagnostic points at the right one and neither program is overwritten.
func TestCompileViewConditions_ListAndKanbanShareAnID(t *testing.T) {
	cfg := &dataentryconfig.Config{
		Lists: map[string]dataentryconfig.List{
			"taken": {EntityType: "taak", Condition: "entity.status ~= 'gereed'"},
		},
		Kanbans: map[string]dataentryconfig.Kanban{
			"taken": {EntityType: "taak", Condition: "entity.status ~= 'todo'"},
		},
	}
	progs, problems := CompileViewConditions(cfg, vcMeta())
	require.Empty(t, problems)
	require.Len(t, progs, 2)
	require.Contains(t, progs, ViewConditionKey{ViewConditionList, "taken"})
	require.Contains(t, progs, ViewConditionKey{ViewConditionKanban, "taken"})
}

func TestCompileViewConditions_NilInputs(t *testing.T) {
	progs, problems := CompileViewConditions(nil, vcMeta())
	require.Nil(t, progs)
	require.Empty(t, problems)

	progs, problems = CompileViewConditions(&dataentryconfig.Config{}, nil)
	require.Nil(t, progs)
	require.Empty(t, problems)
}

// An action's when compiles once per type in available_on (TKT-VVS16W).
func TestCompileViewConditions_ActionWhen(t *testing.T) {
	scope := &dataentryconfig.ActionScope{EntityTypes: []string{"taak"}}
	tests := []struct {
		name     string
		action   dataentryconfig.Action
		wantProg bool
		wantProb string
	}{
		{
			name:     "compiles against the listed type",
			action:   dataentryconfig.Action{Script: "a.lua", AvailableOn: scope, When: "entity.status == 'open'"},
			wantProg: true,
		},
		{
			name:     "current_user is available",
			action:   dataentryconfig.Action{Script: "a.lua", AvailableOn: scope, When: "is_current_user(entity.status)"},
			wantProg: true,
		},
		{
			name:     "unknown property is a problem",
			action:   dataentryconfig.Action{Script: "a.lua", AvailableOn: scope, When: "entity.nope == 'x'"},
			wantProb: `actions["regen"]: when does not compile against entity type "taak"`,
		},
		{
			name:     "syntax error is a problem",
			action:   dataentryconfig.Action{Script: "a.lua", AvailableOn: scope, When: "entity.status =="},
			wantProb: "when does not compile",
		},
		{
			name:     "related() is refused",
			action:   dataentryconfig.Action{Script: "a.lua", AvailableOn: scope, When: "related(entity, 'blocks')"},
			wantProb: "is not available in an action's when",
		},
		{
			name:   "when without available_on is left to structural validation",
			action: dataentryconfig.Action{Script: "a.lua", When: "entity.status == 'open'"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &dataentryconfig.Config{Actions: map[string]dataentryconfig.Action{"regen": tc.action}}
			progs, problems := CompileViewConditions(cfg, vcMeta())
			key := ViewConditionKey{ViewConditionAction, dataentryconfig.ActionConditionID("regen", "taak")}
			if tc.wantProb != "" {
				require.Len(t, problems, 1)
				require.Contains(t, problems[0], tc.wantProb)
				return
			}
			require.Empty(t, problems)
			_, has := progs[key]
			require.Equal(t, tc.wantProg, has)
		})
	}
}

// A condition that does not compile leaves the lookup holding every condition
// that did. The broken surface is absent and named in the problems.
func TestViewConditionMatchers_PartialOnProblems(t *testing.T) {
	tests := []struct {
		name      string
		cfg       *dataentryconfig.Config
		good, bad ViewConditionKey
	}{
		{
			name: "list beside a broken list",
			cfg: &dataentryconfig.Config{Lists: map[string]dataentryconfig.List{
				"good":   {EntityType: "taak", Condition: "entity.status == 'open'"},
				"broken": {EntityType: "taak", Condition: "entity.staus == 'open'"},
			}},
			good: ViewConditionKey{ViewConditionList, "good"},
			bad:  ViewConditionKey{ViewConditionList, "broken"},
		},
		{
			name: "kanban beside a broken list",
			cfg: &dataentryconfig.Config{
				Lists: map[string]dataentryconfig.List{
					"broken": {EntityType: "taak", Condition: "entity.staus == 'open'"},
				},
				Kanbans: map[string]dataentryconfig.Kanban{
					"good": {EntityType: "taak", Condition: "entity.status == 'open'"},
				},
			},
			good: ViewConditionKey{ViewConditionKanban, "good"},
			bad:  ViewConditionKey{ViewConditionList, "broken"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lookup, problems := ViewConditionMatchers(tc.cfg, vcMeta())
			require.Len(t, problems, 1)
			require.Contains(t, problems[0], tc.bad.String())
			require.NotNil(t, lookup)
			_, ok := lookup(string(tc.good.Kind), tc.good.ID)
			require.True(t, ok, "the good condition is still compiled")
			_, ok = lookup(string(tc.bad.Kind), tc.bad.ID)
			require.False(t, ok, "the broken condition is absent")
		})
	}
}

// The matcher for an action key evaluates against the type encoded in its id.
func TestViewConditionMatchers_ActionWhen(t *testing.T) {
	cfg := &dataentryconfig.Config{Actions: map[string]dataentryconfig.Action{"regen": {
		Script: "a.lua", When: "entity.status == 'open'",
		AvailableOn: &dataentryconfig.ActionScope{EntityTypes: []string{"taak"}},
	}}}
	lookup, problems := ViewConditionMatchers(cfg, vcMeta())
	require.Empty(t, problems)
	m, ok := lookup(string(ViewConditionAction), dataentryconfig.ActionConditionID("regen", "taak"))
	require.True(t, ok)
	require.Equal(t, "taak", m.EntityType())
}

// A navigation status rule compiles against the entity type of the list its
// entry opens, is keyed by entry key and rule index, and a bad one names the
// entry and rule rather than an opaque key.
func TestCompileViewConditions_NavStatus(t *testing.T) {
	cfg := &dataentryconfig.Config{
		Lists: map[string]dataentryconfig.List{"taken": {EntityType: "taak"}},
		Navigation: []dataentryconfig.NavigationEntry{
			{NavGroup: dataentryconfig.NavGroup{Group: "Werk", Items: []dataentryconfig.NavigationEntry{
				{Label: "Mijn taken", List: "taken", Status: []dataentryconfig.NavStatusRule{
					{Tone: "error", Label: "{count}", Condition: "is_current_user(entity.status)"},
					{Tone: "new", Label: "{count}"}, // no condition: nothing to compile
				}},
			}}},
		},
	}
	progs, problems := CompileViewConditions(cfg, vcMeta())
	require.Empty(t, problems)
	require.Len(t, progs, 1)
	require.Contains(t, progs, ViewConditionKey{ViewConditionNavStatus, "0.0#0"})

	lookup, problems := ViewConditionMatchers(cfg, vcMeta())
	require.Empty(t, problems)
	m, ok := lookup(string(ViewConditionNavStatus), "0.0#0")
	require.True(t, ok)
	require.Equal(t, "taak", m.entityType)

	cfg.Navigation[0].Items[0].Status[1].Condition = "entity.staus == 'x'"
	_, problems = CompileViewConditions(cfg, vcMeta())
	require.Len(t, problems, 1)
	require.Contains(t, problems[0], `navigation["Mijn taken"].status[1]: condition does not compile`)
}

// A steps-page tab's done_when compiles against its list's entity type, is
// keyed by page and tab, and a bad one names both.
func TestCompileViewConditions_PageDone(t *testing.T) {
	cfg := &dataentryconfig.Config{
		Lists: map[string]dataentryconfig.List{"taken": {EntityType: "taak"}},
		Pages: map[string]dataentryconfig.Page{"sessie": {
			Mode: dataentryconfig.PageModeSteps,
			Tabs: []dataentryconfig.PageTab{
				{ID: "risicos", List: "taken", DoneWhen: "entity.status == 'klaar'"},
				{ID: "rest", List: "taken"},
			},
		}},
	}
	key := ViewConditionKey{ViewConditionPageDone, dataentryconfig.PageDoneConditionID("sessie", "risicos")}
	progs, problems := CompileViewConditions(cfg, vcMeta())
	require.Empty(t, problems)
	require.Len(t, progs, 1)
	require.Contains(t, progs, key)

	lookup, problems := ViewConditionMatchers(cfg, vcMeta())
	require.Empty(t, problems)
	m, ok := lookup(string(ViewConditionPageDone), key.ID)
	require.True(t, ok)
	require.Equal(t, "taak", m.entityType)

	cfg.Pages["sessie"].Tabs[0].DoneWhen = "entity.staus == 'x'"
	_, problems = CompileViewConditions(cfg, vcMeta())
	require.Len(t, problems, 1)
	require.Contains(t, problems[0], "pages[sessie].tabs[risicos].done_when: condition does not compile")
}

// A status rule inside a space compiles like a top-level one, under a key
// prefixed with the space id, and a bad one names the space.
func TestCompileViewConditions_NavStatusInSpace(t *testing.T) {
	cfg := &dataentryconfig.Config{
		Lists: map[string]dataentryconfig.List{"taken": {EntityType: "taak"}},
		Spaces: []dataentryconfig.Space{{ID: "crm", Label: "CRM", Navigation: []dataentryconfig.NavigationEntry{
			{NavGroup: dataentryconfig.NavGroup{Group: "Werk", Items: []dataentryconfig.NavigationEntry{
				{Label: "Mijn taken", List: "taken", Status: []dataentryconfig.NavStatusRule{
					{Tone: "error", Label: "{count}", Condition: "is_current_user(entity.status)"},
				}},
			}}},
		}}},
	}
	progs, problems := CompileViewConditions(cfg, vcMeta())
	require.Empty(t, problems)
	require.Contains(t, progs, ViewConditionKey{ViewConditionNavStatus, "crm:0.0#0"})

	lookup, problems := ViewConditionMatchers(cfg, vcMeta())
	require.Empty(t, problems)
	m, ok := lookup(string(ViewConditionNavStatus), "crm:0.0#0")
	require.True(t, ok)
	require.Equal(t, "taak", m.entityType)

	cfg.Spaces[0].Navigation[0].Items[0].Status[0].Condition = "entity.staus == 'x'"
	_, problems = CompileViewConditions(cfg, vcMeta())
	require.Len(t, problems, 1)
	require.Contains(t, problems[0], `spaces[crm].navigation["Mijn taken"].status[0]: condition does not compile`)
}

// An llm action's relate candidates compile once per target type
// (TKT-4USH1HO).
func TestCompileViewConditions_LLMCandidates(t *testing.T) {
	meta := vcMeta()
	meta.Relations = map[string]metamodel.RelationDef{"links": {From: []string{"taak"}, To: []string{"taak"}}}
	action := func(cand string) dataentryconfig.Action {
		return dataentryconfig.Action{
			AvailableOn: &dataentryconfig.ActionScope{EntityTypes: []string{"taak"}},
			LLM: &dataentryconfig.LLMAction{Outputs: dataentryconfig.LLMOutputs{
				Relate: []dataentryconfig.LLMRelateOutput{{Relation: "links", Candidates: cand}},
			}},
		}
	}
	key := ViewConditionKey{ViewConditionLLMCandidate, dataentryconfig.LLMCandidateConditionID("ai", 0, "taak")}
	tests := []struct {
		name     string
		cand     string
		wantProg bool
		wantProb string
	}{
		{name: "compiles", cand: "entity.status ~= 'gereed'", wantProg: true},
		{name: "empty is absent", cand: ""},
		{name: "unknown property", cand: "entity.nope == 1", wantProb: "candidates does not compile"},
		{name: "related refused", cand: "related(entity, 'links')", wantProb: "is not available in llm.outputs"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &dataentryconfig.Config{Actions: map[string]dataentryconfig.Action{"ai": action(tc.cand)}}
			progs, problems := CompileViewConditions(cfg, meta)
			if tc.wantProb != "" {
				require.Len(t, problems, 1)
				require.Contains(t, problems[0], tc.wantProb)
				return
			}
			require.Empty(t, problems)
			_, has := progs[key]
			require.Equal(t, tc.wantProg, has)
			if has {
				require.Equal(t, "taak", entityTypeFor(cfg, key))
			}
		})
	}
}

func TestCompileViewConditions_ListGroups(t *testing.T) {
	grouped := func(cond string) *dataentryconfig.Config {
		return &dataentryconfig.Config{Lists: map[string]dataentryconfig.List{
			"taken": {EntityType: "taak",
				ListArrangement: dataentryconfig.ListArrangement{GroupBy: &dataentryconfig.ListGroupBy{
					Groups: []dataentryconfig.ListGroup{
						{ID: "done", Condition: cond}, {ID: "rest"},
					}}}},
		}}
	}
	progs, problems := CompileViewConditions(grouped("entity.afgerond_op ~= nil and entity.afgerond_op <= today()"), vcMeta())
	require.Empty(t, problems)
	require.Len(t, progs, 1)
	require.Contains(t, progs, ViewConditionKey{ViewConditionListGroup, dataentryconfig.ListGroupConditionID("taken", "done")})

	lookup, problems := ViewConditionMatchers(grouped("entity.status == 'gereed'"), vcMeta())
	require.Empty(t, problems)
	m, ok := lookup(string(ViewConditionListGroup), dataentryconfig.ListGroupConditionID("taken", "done"))
	require.True(t, ok)
	require.Equal(t, "taak", m.EntityType())

	_, problems = CompileViewConditions(grouped("entity.nope == 1"), vcMeta())
	require.Len(t, problems, 1)
	require.Contains(t, problems[0], `lists["taken"].group_by.groups[done]`)
}
