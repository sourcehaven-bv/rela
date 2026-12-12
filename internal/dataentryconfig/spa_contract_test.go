package dataentryconfig

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// spaContract is what the web UI must agree with: names this package accepts
// in data-entry.yaml that the SPA renders or binds. rela-deck's tests read
// testdata/spa_contract.json from the pinned rela module and compare it with
// the SPA (its locale files, NAMED_COLORS, BUCKET_ORDER and the list keyboard
// handler). A name on one side only validates here and does nothing there.
type spaContract struct {
	UILanguages      []string `json:"ui_languages"`
	ColorNames       []string `json:"color_names"`
	DateBucketKeys   []string `json:"date_bucket_keys"`
	ReservedListKeys []string `json:"reserved_list_keys"`
}

// TestSPAContractFixture pins testdata/spa_contract.json to this package.
// Regenerate with UPDATE_GOLDENS=1.
func TestSPAContractFixture(t *testing.T) {
	want := spaContract{
		UILanguages:      slices.Sorted(slices.Values(SupportedUILanguages)),
		ColorNames:       slices.Sorted(maps.Keys(ColorNames)),
		DateBucketKeys:   DateBucketKeys,
		ReservedListKeys: reservedListKeyOrder,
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
