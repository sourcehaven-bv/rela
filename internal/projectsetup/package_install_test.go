package projectsetup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

func installExample(t *testing.T, schema string) (dir, pkg string) {
	t.Helper()
	dir, pkg = t.TempDir(), filepath.Join(t.TempDir(), "example")
	require.NoError(t, NewPackage(pkg, "crm"))
	require.NoError(t, os.WriteFile(filepath.Join(dir, packageSchema), []byte(schema), 0600))
	return dir, pkg
}

func TestInstallPackage(t *testing.T) {
	for _, include := range []string{"", "includes: []\n", "includes: [extra.yaml] # keep\n", "includes:\n  - extra.yaml # keep\n"} {
		t.Run(include, func(t *testing.T) {
			schema := "# Project\nversion: \"1.0\"\n" + include + "entities: {}\n"
			dir, pkg := installExample(t, schema)
			require.NoError(t, os.WriteFile(filepath.Join(dir, "extra.yaml"), []byte("entities: {}\n"), 0600))
			plan, err := InstallPackage(t.Context(), dir, pkg, "")
			require.NoError(t, err)
			require.False(t, plan.Applied)
			require.Len(t, plan.Approval, 64)
			require.NoFileExists(t, filepath.Join(dir, plan.Include))
			files, err := os.ReadDir(dir)
			require.NoError(t, err)
			require.Len(t, files, 2)
			root := filepath.Join(dir, packageSchema)
			before, err := os.ReadFile(root)
			require.NoError(t, err)
			require.Equal(t, schema, string(before))
			result, err := InstallPackage(t.Context(), dir, pkg, plan.Approval)
			require.NoError(t, err)
			require.True(t, result.Applied)
			data, err := os.ReadFile(root)
			require.NoError(t, err)
			require.Contains(t, string(data), plan.Include)
			require.Contains(t, string(data), "# Project")
			if len(include) > 16 {
				require.Contains(t, string(data), "extra.yaml")
			}
			_, err = InstallPackage(t.Context(), dir, pkg, plan.Approval)
			require.Error(t, err)
		})
	}
}

func TestInstallPackageRefusals(t *testing.T) {
	for _, name := range []string{"schema", "source", "include", "existing", "lock", "temp", "stale"} {
		t.Run(name, func(t *testing.T) {
			schema := "version: \"1.0\"\nincludes: [other.yaml]\nentities: {}\n"
			dir, pkg := installExample(t, schema)
			other := filepath.Join(dir, "other.yaml")
			require.NoError(t, os.WriteFile(other, []byte("entities: {}\n"), 0600))
			plan, err := InstallPackage(t.Context(), dir, pkg, "")
			require.NoError(t, err)
			dest := filepath.Join(dir, plan.Include)
			root := filepath.Join(dir, packageSchema)
			target := map[string]string{"source": filepath.Join(pkg, packageSchema), "include": other, "schema": root, "existing": dest, "lock": filepath.Join(dir, ".rela-package.lock"), "temp": filepath.Join(dir, ".rela-package-schema.tmp")}[name]
			if target != "" {
				f, openErr := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
				require.NoError(t, openErr)
				_, err = f.WriteString("# local edits\n")
				require.NoError(t, err)
				require.NoError(t, f.Close())
			} else {
				plan.Approval = "wrong"
			}
			_, err = InstallPackage(t.Context(), dir, pkg, plan.Approval)
			require.Error(t, err)
			if name != "existing" {
				require.NoFileExists(t, dest)
			}
			if target != "" {
				b, e := os.ReadFile(target)
				require.NoError(t, e)
				require.Contains(t, string(b), "# local edits")
			}
			if name != "schema" {
				b, e := os.ReadFile(root)
				require.NoError(t, e)
				require.Equal(t, schema, string(b))
			}
		})
	}
}

func TestPackageInstallInvalidSchema(t *testing.T) {
	for _, schema := range []string{"version: \"1.0\"\n---\nentities: {}", "version: \"1.0\"\nentities:\n  crm.item: {label: Collision, id_type: manual}\n", "version: \"1.0\"\nincludes: [missing.yaml]"} {
		dir, pkg := installExample(t, schema)
		_, err := InstallPackage(t.Context(), dir, pkg, "")
		require.Error(t, err, schema)
	}
}

func TestPublishPackageChecksChangedInclude(t *testing.T) {
	dir, _ := installExample(t, "version: \"1.0\"\n")
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer root.Close()
	other := filepath.Join(dir, "other.yaml")
	require.NoError(t, os.WriteFile(other, []byte("edited"), 0600))
	f := packageOverlay{FS: storage.NewOsFS(), inputs: map[string][]byte{other: []byte("original")}}
	err = f.publish(root, "example.yaml", []byte("package"), []byte("proposed"), 0600)
	require.ErrorContains(t, err, "changed during installation")
	require.NoFileExists(t, filepath.Join(dir, "example.yaml"))
	require.NoFileExists(t, filepath.Join(dir, ".rela-package-schema.tmp"))
	data, err := root.ReadFile(packageSchema)
	require.NoError(t, err)
	require.Equal(t, "version: \"1.0\"\n", string(data))
}

func TestPackageInstallRefusesLinkedRoot(t *testing.T) {
	dir, pkg := installExample(t, "version: \"1.0\"\n")
	schema := filepath.Join(dir, packageSchema)
	target := filepath.Join(t.TempDir(), "target.yaml")
	require.NoError(t, os.Rename(schema, target))
	if err := os.Symlink(target, schema); err != nil {
		t.Skip(err)
	}
	_, err := InstallPackage(t.Context(), dir, pkg, "")
	require.ErrorContains(t, err, "regular schema.yaml")
}
