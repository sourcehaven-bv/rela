package projectsetup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModelPackage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "example")
	require.Error(t, NewPackage(dir, "../bad"))
	require.NoDirExists(t, dir)
	require.NoError(t, NewPackage(dir, "crm"))
	require.ErrorIs(t, NewPackage(dir, "other"), os.ErrExist)
	info, err := InspectPackage(t.Context(), dir)
	require.NoError(t, err)
	require.Equal(t, []string{"crm.item"}, info.Entities)
	require.Equal(t, "0.1.0", info.Version)
	require.Equal(t, "crm", info.Package)
}

func TestModelPackageRefusals(t *testing.T) {
	const broken = `namespace: crm
entities:
  item:
    id_type: manual
    properties:
      title: {type: string, computed: "("}
`
	for name, tc := range map[string]struct{ file, data string }{
		"computed":     {packageSchema, broken},
		"extra":        {"flows.yaml", "triggers: []"},
		"capabilities": {manifestFile, "package: crm\nversion: 1.0.0\ncapabilities: {}"},
		"version":      {manifestFile, "package: crm\nversion: 1"},
		"mismatch":     {manifestFile, "package: other\nversion: 1.0.0"},
		"multi":        {manifestFile, "package: crm\nversion: 1.0.0\n---\nx: 1"},
		"include":      {packageSchema, "namespace: crm\nincludes: [../outside.yaml]"},
		"schema":       {packageSchema, "namespace: crm\nentities: {test: {id_type: invalid}}"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "example")
			require.NoError(t, NewPackage(dir, "crm"))
			require.NoError(t, os.WriteFile(filepath.Join(dir, tc.file), []byte(tc.data), 0600))
			_, err := InspectPackage(t.Context(), dir)
			require.Error(t, err)
		})
	}
}

func TestModelPackageSymlink(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "crm")
	require.NoError(t, NewPackage(dir, "crm"))
	src, dst := filepath.Join(dir, packageSchema), filepath.Join(root, "outside")
	require.NoError(t, os.Rename(src, dst))
	if err := os.Symlink(dst, src); err != nil {
		t.Skip(err)
	}
	_, err := InspectPackage(t.Context(), dir)
	require.ErrorContains(t, err, "regular file")
}
