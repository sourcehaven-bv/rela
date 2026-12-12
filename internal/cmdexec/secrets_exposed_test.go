package cmdexec

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/secrets"
)

type secretsLayout struct {
	system, project, relaDir, credDir string
}

func newSecretsLayout(t *testing.T) secretsLayout {
	t.Helper()
	t.Setenv("CREDENTIALS_DIRECTORY", "")
	base := t.TempDir()
	l := secretsLayout{
		system:  filepath.Join(base, "usr"),
		credDir: filepath.Join(base, "credentials"),
	}
	l.project = filepath.Join(l.system, "src", "app")
	l.relaDir = filepath.Join(l.project, ".rela")
	for _, d := range []string{l.relaDir, l.credDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	setSystemPaths(t, []string{filepath.Join(base, "lib"), l.system})
	return l
}

func (l secretsLayout) writeProjectFile(t *testing.T) string {
	t.Helper()
	f := filepath.Join(l.relaDir, secrets.ConfigFile)
	if err := os.WriteFile(f, []byte("k: v\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func (l secretsLayout) useCredential(t *testing.T) {
	t.Helper()
	f := filepath.Join(l.credDir, secrets.CredentialName(l.relaDir))
	if err := os.WriteFile(f, []byte("k: v\n"), 0o400); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", l.credDir)
}

func TestCheckProjectNotExposed_Secrets(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(t *testing.T, l secretsLayout)
		wantErr string
	}{
		{"no secrets file", func(*testing.T, secretsLayout) {}, ""},
		{"secrets file under a system path", func(t *testing.T, l secretsLayout) {
			t.Helper()
			l.writeProjectFile(t)
		}, "systemd credential"},
		{"secrets in a credential", func(t *testing.T, l secretsLayout) {
			t.Helper()
			l.useCredential(t)
		}, ""},
		{"credential with a leftover secrets file", func(t *testing.T, l secretsLayout) {
			t.Helper()
			l.writeProjectFile(t)
			l.useCredential(t)
		}, "delete the file"},
		{"secrets file symlinked into a system path", func(t *testing.T, l secretsLayout) {
			t.Helper()
			target := l.writeProjectFile(t)
			moved := filepath.Join(l.credDir, "secrets.yaml")
			if err := os.Rename(target, moved); err != nil {
				t.Fatal(err)
			}
			setSystemPaths(t, []string{l.credDir})
			if err := os.Symlink(moved, target); err != nil {
				t.Fatal(err)
			}
		}, "systemd credential"},
		{"credential under an operator read path", func(t *testing.T, l secretsLayout) {
			t.Helper()
			l.useCredential(t)
			paths := []string{l.credDir}
			hostReadOnly[PurposeCheck].Store(&paths)
			t.Cleanup(func() { hostReadOnly[PurposeCheck].Store(nil) })
		}, PurposeCheck.readPathsSetting()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := newSecretsLayout(t)
			tc.setup(t, l)
			err := CheckProjectNotExposed(l.project)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("CheckProjectNotExposed = %v, want nil", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("CheckProjectNotExposed = %v, want an error naming %q", err, tc.wantErr)
			}
		})
	}
}

func setSystemPaths(t *testing.T, paths []string) {
	t.Helper()
	old := sandboxSystemPaths
	sandboxSystemPaths = slices.Clone(paths)
	t.Cleanup(func() { sandboxSystemPaths = old })
}
