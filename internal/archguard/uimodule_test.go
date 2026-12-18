package archguard

import (
	"os/exec"
	"strings"
	"testing"
)

// The web UI, the desktop app and their tests live in the rela-deck
// repository (DEC-QN21QLD, TKT-K1ZZX93), which builds against rela's pkg/
// only. extractedUIRoots are the paths they had here.
var extractedUIRoots = []string{
	"internal/dataentry", "internal/docscapture", "cmd/rela-desktop", "cmd/rela-deck",
	"frontend", "e2e",
}

// TestUIStaysInRelaDeck pins that git tracks no file under the extracted
// paths. Untracked leftovers such as node_modules do not count. A
// UI change belongs in rela-deck; what it needs from rela goes under pkg/.
func TestUIStaysInRelaDeck(t *testing.T) {
	t.Parallel()
	cmd := exec.Command("git", append([]string{"ls-files", "--"}, extractedUIRoots...)...)
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	for f := range strings.FieldsSeq(string(out)) {
		t.Errorf("%s is tracked: the UI lives in the rela-deck repository", f)
	}
}
