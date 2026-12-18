package httpapi

import (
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
// rela-deck copies apps_tokens.css into its SPA byte for byte and checks the
// copy against it; this asserts the source is not layered, so the copy is not
// either.
func TestTokensCSSNeverLayered(t *testing.T) {
	if strings.Contains(appTokensCSS, "@layer") {
		t.Errorf("internal/httpapi/apps_tokens.css contains @layer — token declarations must stay unlayered " +
			"so they behave identically in the SPA and in custom-app iframes " +
			"(see TKT-3DBK6I DECISION 1 / RR-XOTMPN)")
	}
}
