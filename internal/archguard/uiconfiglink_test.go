package archguard

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const (
	dataentryConfigPkg = "github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	uiConfigPkg        = "github.com/Sourcehaven-BV/rela/internal/dataentry/uiconfig"
)

// TestBinariesLinkUIConfigChecks pins that every binary which can validate
// data-entry.yaml also links the checks of the keys only the web UI reads
// (TKT-YW5N8WQ). Without them dataentryconfig.ValidateConfig refuses those
// keys, so a binary that drops the link would refuse a valid file.
func TestBinariesLinkUIConfigChecks(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	mains := goList(t, "", "./../../cmd/...")
	for _, tags := range []string{"", "headless"} {
		for _, main := range mains {
			deps := goList(t, tags, "-deps", main)
			if slices.Contains(deps, dataentryConfigPkg) && !slices.Contains(deps, uiConfigPkg) {
				t.Errorf("%s (tags %q) links dataentryconfig but not uiconfig", main, tags)
			}
		}
	}
}

func goList(t *testing.T, tags string, args ...string) []string {
	t.Helper()
	argv := append([]string{"list", "-tags", tags}, args...)
	cmd := exec.Command("go", argv...)
	cmd.Env = os.Environ()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go %s: %v", strings.Join(argv, " "), err)
	}
	return strings.Fields(string(out))
}
