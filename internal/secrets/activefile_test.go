package secrets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestActiveProjectFile(t *testing.T) {
	t.Setenv(credentialsDirEnv, "")
	root := t.TempDir()
	relaDir := filepath.Join(root, cacheDirName)
	if err := os.MkdirAll(relaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	projectFile := filepath.Join(relaDir, ConfigFile)

	if got := ActiveProjectFile(""); got != "" {
		t.Errorf("no project: got %q, want none", got)
	}
	if got := ActiveProjectFile(root); got != "" {
		t.Errorf("no secrets file: got %q, want none", got)
	}
	if err := os.Mkdir(projectFile, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := ActiveProjectFile(root); got != "" {
		t.Errorf("directory in place of the file: got %q, want none", got)
	}
	if err := os.Remove(projectFile); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projectFile, []byte("k: v\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ActiveProjectFile(root); got != projectFile {
		t.Errorf("project file: got %q, want %q", got, projectFile)
	}

	credDir := t.TempDir()
	t.Setenv(credentialsDirEnv, credDir)
	writeCredential(t, credDir, relaDir, "k: v\n", 0o400)
	want := filepath.Join(credDir, CredentialName(relaDir))
	if got := ActiveProjectFile(root); got != want {
		t.Errorf("credential: got %q, want %q", got, want)
	}
}
