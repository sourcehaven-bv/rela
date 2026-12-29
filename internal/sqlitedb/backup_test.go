package sqlitedb

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVerifiedCopy(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	src := filepath.Join(root, "rela.db")
	db, err := Open(ctx, Options{Path: src})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.DB().ExecContext(ctx, `INSERT INTO entities(id,type,content,updated_at) VALUES('ONE','note','original','now')`)
	require.NoError(t, err)
	for _, suffix := range []string{".lock", "-journal", "-WAL", "-shm"} {
		require.ErrorContains(t, CopyVerified(ctx, src, src+suffix), "reserved")
	}
	backup := filepath.Join(root, "snapshot #1%.db")
	require.NoError(t, CopyVerified(ctx, src, backup))
	_, err = db.DB().ExecContext(ctx, "UPDATE entities SET content='later'")
	require.NoError(t, err)
	require.ErrorIs(t, CopyVerified(ctx, src, backup), os.ErrExist)
	dst := filepath.Join(root, "restored.db")
	require.NoError(t, CopyVerified(ctx, backup, dst))
	restored, err := Open(ctx, Options{Path: dst})
	require.NoError(t, err)
	defer restored.Close()
	var got string
	require.NoError(t, restored.DB().QueryRowContext(ctx, "SELECT content FROM entities WHERE id='ONE'").Scan(&got))
	require.Equal(t, "original", got)
}

func TestVerifiedCopyRefusesInvalidInput(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "source"), filepath.Join(root, "dest")
	require.Error(t, CopyVerified(t.Context(), src, dst))
	require.NoFileExists(t, src)
	require.NoError(t, os.WriteFile(src, []byte("broken"), 0600))
	require.Error(t, CopyVerified(t.Context(), src, dst))
	require.NoFileExists(t, dst)
	require.NoError(t, os.Remove(src))
	db, err := sql.Open("sqlite", src)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), "CREATE TABLE unrelated(n INTEGER)")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	require.ErrorContains(t, CopyVerified(t.Context(), src, dst), "rela database")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, CopyVerified(ctx, src, dst), context.Canceled)
	require.NoError(t, os.WriteFile(dst+"-wal", []byte("old"), 0600))
	require.ErrorIs(t, CopyVerified(t.Context(), src, dst), os.ErrExist)
	require.NoFileExists(t, dst)
}

func TestVerifiedCopyRejectsLookalike(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "other.db"), filepath.Join(root, "copy.db")
	db, err := sql.Open("sqlite", src)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), "PRAGMA user_version=1; CREATE TABLE entities(x); CREATE TABLE relations(x)")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	require.ErrorContains(t, CopyVerified(t.Context(), src, dst), "columns")
	require.NoFileExists(t, dst)
}
