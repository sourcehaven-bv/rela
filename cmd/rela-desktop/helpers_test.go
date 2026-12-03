package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Sourcehaven-BV/rela/pkg/localbackend"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
)

// openTestProject writes a set-up project and opens it; the test closes it.
func openTestProject(t *testing.T) *relaapp.LocalProject {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, root, "schema.yaml", testSchema)
	writeTestFile(t, root, "data-entry.yaml", testDataEntry)
	if err := relaapp.PrepareProcess(); err != nil {
		t.Fatal(err)
	}
	lp, err := relaapp.OpenLocal(context.Background(), localbackend.Opener{}, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lp.Close() })
	return lp
}

const (
	testSchema    = "version: \"1.0\"\nentities:\n  doc:\n    label: Document\n    id_prefix: DOC\n    id_type: sequential\n    properties:\n      title:\n        type: string\n"
	testDataEntry = "app:\n  name: Test\n"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
