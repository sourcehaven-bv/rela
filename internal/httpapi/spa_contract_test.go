package httpapi

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// spaContract is what the web UI must agree with from this package: the
// chrome placeholders an operator may write (the SPA's worldText.ts
// substitutes them) and the frozen --font-size-* steps of _rela.css (the
// SPA's scales.css must declare the same values, TKT-PF4E6S). rela-deck reads
// testdata/spa_contract.json from the pinned rela module and compares.
type spaContract struct {
	ChromePlaceholders []string          `json:"chrome_placeholders"`
	FrozenTypography   map[string]string `json:"frozen_typography"`
}

// TestSPAContractFixture pins testdata/spa_contract.json to this package.
// Regenerate with UPDATE_GOLDENS=1.
func TestSPAContractFixture(t *testing.T) {
	want := spaContract{ChromePlaceholders: metamodel.ChromePlaceholders, FrozenTypography: map[string]string{}}
	goCSS := appCSSSource(nil)
	for _, name := range frozenTypographySteps {
		v, ok := cssDeclValue(goCSS, name)
		if !ok {
			t.Fatalf("appTypographyCSS is missing frozen step %s", name)
		}
		want.FrozenTypography[name] = v
	}
	raw, err := json.MarshalIndent(want, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	path := filepath.Join("testdata", "spa_contract.json")
	if os.Getenv("UPDATE_GOLDENS") == "1" {
		if werr := os.WriteFile(path, raw, 0o600); werr != nil {
			t.Fatal(werr)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v; regenerate with UPDATE_GOLDENS=1", path, err)
	}
	if !bytes.Equal(got, raw) {
		t.Errorf("%s is stale; regenerate with UPDATE_GOLDENS=1 and update rela-deck's SPA to match", path)
	}
}
