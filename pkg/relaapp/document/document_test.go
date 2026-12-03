package document

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDocument_NonDocuments(t *testing.T) {
	dir := t.TempDir()
	assert.False(t, IsDocument(dir))
	assert.False(t, IsDocument(filepath.Join(dir, "missing.rela")))
}

func TestDocument_SupportedAndName(t *testing.T) {
	path := filepath.Join("dir", "plan.rela")
	want := path
	if Supported() {
		want = "plan"
	}
	assert.Equal(t, want, Name(path))
}
