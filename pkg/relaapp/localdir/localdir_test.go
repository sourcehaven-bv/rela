package localdir

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInitAndFind(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "a", "proj")
	assert.False(t, IsProject(dir))
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, InitProject(dir))
	assert.True(t, IsProject(dir))
	assert.Equal(t, []string{dir}, FindProjects(root))
}
