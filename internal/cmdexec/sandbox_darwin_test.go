package cmdexec

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDarwinWrapGrantsNoConnectsForReadOnly(t *testing.T) {
	dir := t.TempDir()
	argv, err := darwinSandbox{}.Wrap([]string{"true"}, Spec{WritableDir: dir, ReadOnly: []string{dir + "-project"}})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.Index(argv, "-p")
	if i < 0 || i+1 >= len(argv) {
		t.Fatalf("no profile in %v", argv)
	}
	profile := argv[i+1]
	writable, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(profile, writable) {
		t.Fatalf("profile lacks the writable dir: %s", profile)
	}
	if strings.Contains(profile, "-project") {
		t.Errorf("profile names the read-only path: %s", profile)
	}
}
