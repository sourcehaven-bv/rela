package localdir

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
)

func TestInitAndFind(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "a", "proj")
	assert.False(t, IsProject(dir))
	require.Error(t, InitProject(dir))
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, InitProject(dir))
	require.Error(t, InitProject(dir))
	schema, err := os.ReadFile(filepath.Join(dir, project.SchemaFile))
	require.NoError(t, err)
	assert.Equal(t, metamodel.DefaultMetamodelYAML(), string(schema))
	assert.True(t, IsProject(dir))
	assert.Equal(t, []string{dir}, FindProjects(root))
}
