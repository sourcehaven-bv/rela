package document

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDocument_NonDocuments(t *testing.T) {
	dir := t.TempDir()
	assert.False(t, IsDocument(dir))
	assert.False(t, IsDocument(filepath.Join(dir, "missing.rela")))
	if !Supported() {
		require.Error(t, Create(context.Background(), dir, filepath.Join(dir, "x.rela")))
		_, err := ExportData(context.Background(), dir, t.TempDir())
		require.Error(t, err)
	}
}
