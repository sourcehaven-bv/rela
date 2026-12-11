package archguard

import (
	"os"
	"path/filepath"
	"testing"
)

// The web UI, the desktop app and their tests live in the rela-deck
// repository (DEC-QN21QLD, TKT-K1ZZX93), which builds against rela's pkg/
// only. extractedUIRoots are the paths they had here.
var extractedUIRoots = []string{
	"internal/dataentry", "internal/docscapture", "cmd/rela-desktop", "cmd/rela-deck",
	"frontend", "e2e",
}

// TestUIStaysInRelaDeck pins that none of the extracted paths comes back. A
// UI change belongs in rela-deck; what it needs from rela goes under pkg/.
func TestUIStaysInRelaDeck(t *testing.T) {
	t.Parallel()
	for _, root := range extractedUIRoots {
		if _, err := os.Stat(filepath.Join(repoRoot, root)); err == nil {
			t.Errorf("%s exists: the UI lives in the rela-deck repository", root)
		}
	}
}
