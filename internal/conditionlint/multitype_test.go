package conditionlint

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func multiTypeMeta() *metamodel.Metamodel {
	return &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"ticket": {Properties: map[string]metamodel.PropertyDef{
				"status": {Type: metamodel.PropertyTypeString},
				"due":    {Type: metamodel.PropertyTypeDate},
			}},
			"bug": {Properties: map[string]metamodel.PropertyDef{
				"status": {Type: metamodel.PropertyTypeString},
			}},
		},
	}
}

func multiTypeList(condition string) *dataentryconfig.Config {
	return &dataentryconfig.Config{Lists: map[string]dataentryconfig.List{
		"inbox": {
			ListTypes: dataentryconfig.ListTypes{EntityTypes: []string{"ticket", "bug"}},
			Condition: condition,
		},
	}}
}

func TestCompileViewConditions_MultiTypeListPerType(t *testing.T) {
	progs, problems := CompileViewConditions(multiTypeList("entity.status ~= 'done'"), multiTypeMeta())
	require.Empty(t, problems)
	require.Len(t, progs, 2)
	for _, typ := range []string{"ticket", "bug"} {
		require.Contains(t, progs, ViewConditionKey{ViewConditionList, dataentryconfig.ListConditionID("inbox", typ)})
	}
	require.NotContains(t, progs, ViewConditionKey{ViewConditionList, "inbox"})
}

func TestCompileViewConditions_MultiTypeListFailsOnOneType(t *testing.T) {
	_, problems := CompileViewConditions(multiTypeList("entity.due ~= nil"), multiTypeMeta())
	require.Len(t, problems, 1)
	require.Contains(t, problems[0], `entity type "bug"`)
}

func TestViewConditionMatchers_MultiTypeListBindsItsType(t *testing.T) {
	cfg := multiTypeList("entity.status ~= 'done'")
	lookup, problems := ViewConditionMatchers(cfg, multiTypeMeta())
	require.Empty(t, problems)
	m, ok := lookup(string(ViewConditionList), dataentryconfig.ListConditionID("inbox", "bug"))
	require.True(t, ok)
	require.Equal(t, "bug", m.EntityType())
}

// TestCompileViewConditions_MultiTypeQueryPerType pins that the `where:` and
// each mark of a query compile for each of its types, under an id per type, and
// that a problem on one type names it.
func TestCompileViewConditions_MultiTypeQueryPerType(t *testing.T) {
	types := []string{"ticket", "bug"}
	q := dataentryconfig.Query{
		EntityTypes: types, Where: "entity.status ~= 'done'", Marks: map[string]string{"late": "entity.status == 'late'"},
	}
	cfg := &dataentryconfig.Config{Queries: map[string]dataentryconfig.Query{"mine": q}}
	lookup, problems := ViewConditionMatchers(cfg, multiTypeMeta())
	require.Empty(t, problems)
	for _, typ := range types {
		for kind, id := range map[ViewConditionKind]string{
			ViewConditionQuery: "mine", ViewConditionQueryMark: dataentryconfig.QueryMarkConditionID("mine", "late"),
		} {
			m, ok := lookup(string(kind), q.ConditionID(id, typ))
			require.True(t, ok, "%s for %s", id, typ)
			require.Equal(t, typ, m.EntityType())
			_, ok = lookup(string(kind), id)
			require.False(t, ok, "%s without a type", id)
		}
	}

	q.Where, q.Marks = "entity.due ~= nil", map[string]string{"late": "entity.due ~= nil"}
	cfg.Queries["mine"] = q
	_, problems = CompileViewConditions(cfg, multiTypeMeta())
	require.Len(t, problems, 2)
	for _, p := range problems {
		require.Contains(t, p, `entity type "bug"`)
	}
}
