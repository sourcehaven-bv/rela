package secrets

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestProjectFiles(t *testing.T) {
	t.Setenv(credentialsDirEnv, "")
	root := t.TempDir()
	relaDir := filepath.Join(root, cacheDirName)
	if err := os.MkdirAll(relaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	projectFile := filepath.Join(relaDir, ConfigFile)
	check := func(name string, want ...string) {
		t.Helper()
		if got := ProjectFiles(root); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}

	if got := ProjectFiles(""); got != nil {
		t.Errorf("no project: got %q, want none", got)
	}
	check("no secrets file")
	if err := os.Mkdir(projectFile, 0o700); err != nil {
		t.Fatal(err)
	}
	check("directory in place of the file")
	if err := os.Remove(projectFile); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projectFile, []byte("k: v\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check("project file", projectFile)

	credDir := t.TempDir()
	t.Setenv(credentialsDirEnv, credDir)
	writeCredential(t, credDir, relaDir, "k: v\n", 0o400)
	credential := filepath.Join(credDir, CredentialName(relaDir))
	check("credential with a leftover project file", projectFile, credential)
	if err := os.Remove(projectFile); err != nil {
		t.Fatal(err)
	}
	check("credential only", credential)
}
