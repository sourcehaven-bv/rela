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
// data-entry.yaml also links the checks of Deck's `ui.deck:` block
// (TKT-YW5N8WQ, TKT-HTMV6G1). Without them dataentryconfig.ValidateConfig
// accepts that block unchecked, with only a warning. rela-server is exempt:
// it is headless (TKT-ZKO3QA8), so it accepts another UI's block that way.
func TestBinariesLinkUIConfigChecks(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	for _, main := range goList(t, "", "./../../cmd/...") {
		if strings.HasSuffix(main, "/cmd/rela-server") {
			continue
		}
		deps := goList(t, "", "-deps", main)
		if slices.Contains(deps, dataentryConfigPkg) && !slices.Contains(deps, uiConfigPkg) {
			t.Errorf("%s links dataentryconfig but not uiconfig", main)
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
