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
