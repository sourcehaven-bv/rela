//go:build sqlite

package cli

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/sqlitedb"
)

func TestDBBackupRestore(t *testing.T) {
	dir := t.TempDir()
	src, backup, restored := filepath.Join(dir, "db"), filepath.Join(dir, "backup"), filepath.Join(dir, "restored")
	db, err := sqlitedb.Open(t.Context(), sqlitedb.Options{Path: src})
	require.NoError(t, err)
	require.NoError(t, db.Close())
	_, stderr, code := runCLIProcess(t, nil, "db", "backup", src, backup)
	require.Zerof(t, code, "%s", stderr)
	_, stderr, code = runCLIProcess(t, nil, "db", "restore", backup, restored)
	require.Zerof(t, code, "%s", stderr)
	require.FileExists(t, restored)
	_, _, code = runCLIProcess(t, nil, "db", "restore", backup, src)
	require.NotZero(t, code)
}
