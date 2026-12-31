//go:build sqlite

package localbackend

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDocumentReplica(t *testing.T) {
	useTestDocumentsRoot(t)
	document := func(t *testing.T, src string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "Copy.rela")
		require.NoError(t, NewDocument(t.Context(), src, path))
		return path
	}
	t.Run("rows", func(t *testing.T) { testReplicaRows(t, document) })
	t.Run("edges", func(t *testing.T) { testReplicaEdge(t, document) })
}
