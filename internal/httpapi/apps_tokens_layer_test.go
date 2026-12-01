package httpapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTokensCSSNeverLayered pins DECISION 1 of TKT-3DBK6I: the `:root` token
// declarations must NEVER be wrapped in `@layer`, on either side of the
// SPA/app boundary.
//
// tokens.css is served into two different cascade environments: the SPA
// (alongside the rest of rela's CSS, which IS layered) and custom-app iframes
// as `_rela.css` (where there is no other rela CSS at all). Layering it would
// not order the tokens against anything inside an iframe — it would merely
// demote them beneath every unlayered rule the app author writes, weakening
// the contract in exactly the place it exists to serve.
//
// TestAppTokensCSSInSyncWithFrontend asserts the two copies are byte-identical;
// this asserts that neither is layered, so "identical" also means "behaves
// identically". Without this, wrapping the SPA copy at build time would leave
// that test green while silently voiding its guarantee.
func TestTokensCSSNeverLayered(t *testing.T) {
	frontend, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "styles", "tokens.css"))
	if err != nil {
		t.Fatalf("read frontend tokens.css: %v", err)
	}
	for _, tc := range []struct{ name, css string }{
		{"frontend/src/styles/tokens.css", string(frontend)},
		{"internal/httpapi/apps_tokens.css", appTokensCSS},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if strings.Contains(tc.css, "@layer") {
				t.Errorf("%s contains @layer — token declarations must stay unlayered "+
					"so they behave identically in the SPA and in custom-app iframes "+
					"(see TKT-3DBK6I DECISION 1 / RR-XOTMPN)", tc.name)
			}
		})
	}
}
