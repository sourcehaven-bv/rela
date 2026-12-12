package cmdexec

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/secrets"
)

func TestCheckProjectNotExposed_SecretsUnderReadablePath(t *testing.T) {
	t.Setenv("CREDENTIALS_DIRECTORY", "")
	base := t.TempDir()
	system := filepath.Join(base, "usr")
	project := filepath.Join(system, "src", "app")
	relaDir := filepath.Join(project, ".rela")
	if err := os.MkdirAll(relaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	setSystemPaths(t, []string{filepath.Join(base, "lib"), system})

	if err := CheckProjectNotExposed(project); err != nil {
		t.Fatalf("no secrets file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(relaDir, secrets.ConfigFile), []byte("k: v\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := CheckProjectNotExposed(project)
	if err == nil || !strings.Contains(err.Error(), "systemd credentials") {
		t.Fatalf("secrets under a system path: err = %v, want a refusal", err)
	}

	credDir := filepath.Join(base, "credentials")
	if mkErr := os.MkdirAll(credDir, 0o700); mkErr != nil {
		t.Fatal(mkErr)
	}
	name := secrets.CredentialName(relaDir)
	if wErr := os.WriteFile(filepath.Join(credDir, name), []byte("k: v\n"), 0o400); wErr != nil {
		t.Fatal(wErr)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", credDir)
	if cErr := CheckProjectNotExposed(project); cErr != nil {
		t.Fatalf("secrets from a systemd credential: %v", cErr)
	}

	paths := []string{credDir}
	hostReadOnly[PurposeCheck].Store(&paths)
	t.Cleanup(func() { hostReadOnly[PurposeCheck].Store(nil) })
	if cErr := CheckProjectNotExposed(project); cErr == nil {
		t.Fatal("credential under an operator read path: want a refusal")
	}
}

func setSystemPaths(t *testing.T, paths []string) {
	t.Helper()
	old := sandboxSystemPaths
	sandboxSystemPaths = slices.Clone(paths)
	t.Cleanup(func() { sandboxSystemPaths = old })
}
