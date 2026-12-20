package appbuild

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
)

type mapTable map[string][]byte

func (m mapTable) Load(_ context.Context, name string) ([]byte, error) {
	if b, ok := m[name]; ok {
		return b, nil
	}
	return nil, fs.ErrNotExist
}

func (m mapTable) Put(_ context.Context, name string, content []byte) error {
	m[name] = content
	return nil
}

func (m mapTable) Delete(_ context.Context, name string) error {
	delete(m, name)
	return nil
}

func TestLayeredConfigFiles_WriteLandsWhereReadResolves(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "acl.yaml"), []byte("disk"), 0o644))
	disk, err := rooted.New(storage.NewOsFS(), dir)
	require.NoError(t, err)
	table := mapTable{"schema.yaml": []byte("table"), "acl.yaml": []byte("shadowed")}
	files := &layeredConfigFiles{disk: disk, table: table}

	got, err := files.ReadFile("acl.yaml")
	require.NoError(t, err)
	require.Equal(t, "disk", string(got))
	got, err = files.ReadFile("schema.yaml")
	require.NoError(t, err)
	require.Equal(t, "table", string(got))

	require.NoError(t, files.WriteFile("acl.yaml", []byte("disk2"), 0o644))
	require.NoError(t, files.WriteFile("schema.yaml", []byte("table2"), 0o644))
	require.NoError(t, files.MkdirAll("migrations", 0o755))
	require.NoError(t, files.WriteFile("migrations/1-x.yaml", []byte("m"), 0o644))

	onDisk, err := os.ReadFile(filepath.Join(dir, "acl.yaml"))
	require.NoError(t, err)
	require.Equal(t, "disk2", string(onDisk))
	require.Equal(t, "shadowed", string(table["acl.yaml"]))
	require.Equal(t, "table2", string(table["schema.yaml"]))
	require.Equal(t, "m", string(table["migrations/1-x.yaml"]))
	_, err = os.Stat(filepath.Join(dir, "schema.yaml"))
	require.ErrorIs(t, err, fs.ErrNotExist)
	_, err = os.Stat(filepath.Join(dir, "migrations"))
	require.ErrorIs(t, err, fs.ErrNotExist)

	require.NoError(t, files.Remove("migrations/1-x.yaml"))
	require.NotContains(t, table, "migrations/1-x.yaml")
	require.NoError(t, files.Remove("acl.yaml"))
	_, err = os.Stat(filepath.Join(dir, "acl.yaml"))
	require.ErrorIs(t, err, fs.ErrNotExist)
}

type validatingTable struct{ mapTable }

func (v validatingTable) Put(ctx context.Context, name string, content []byte) error {
	if name == "../x" {
		return fs.ErrInvalid
	}
	return v.mapTable.Put(ctx, name, content)
}

func TestLayeredConfigFiles_RefusesEscape(t *testing.T) {
	disk, err := rooted.New(storage.NewOsFS(), t.TempDir())
	require.NoError(t, err)
	files := &layeredConfigFiles{disk: disk, table: validatingTable{mapTable{}}}
	require.Error(t, files.WriteFile("../x", []byte("x"), 0o644))
	require.Error(t, files.Remove("../x"))
}
