package relaserver

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/script"
)

// TestShellConfig hands the tenant shell the shared data-entry.yaml, and
// nil without one (BUG-21N3J4N).
func TestShellConfig(t *testing.T) {
	cases := []struct {
		name      string
		dataEntry string
		want      string
	}{
		{"named", "app:\n  name: Sourcehaven\n  language: en\n", "app:\n  name: Sourcehaven\n  language: en\n"},
		{"no file", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			schema := "entities:\n  note:\n    id_type: sequential\n    id_prefix: N\n    label: Note\n    properties:\n      title: {type: string}\n"
			if err := os.WriteFile(filepath.Join(dir, "schema.yaml"), []byte(schema), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.dataEntry != "" {
				if err := os.WriteFile(filepath.Join(dir, "data-entry.yaml"), []byte(tc.dataEntry), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			base, err := appbuild.DiscoverSharedBase(dir, script.NewEngine())
			if err != nil {
				t.Fatal(err)
			}
			got := shellConfig(context.Background(), base)
			if string(got) != tc.want || (tc.want == "" && got != nil) {
				t.Errorf("shellConfig = %q, want %q", got, tc.want)
			}
		})
	}
}
