package cmdexec

import (
	"strings"
	"testing"
)

func TestDarwinWrapGrantsNoConnectsForReadOnly(t *testing.T) {
	dir := t.TempDir()
	argv, err := darwinSandbox{}.Wrap([]string{"true"}, Spec{WritableDir: dir, ReadOnly: []string{dir + "-project"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(argv[2], "-project") {
		t.Errorf("profile names the read-only path: %s", argv[2])
	}
}
