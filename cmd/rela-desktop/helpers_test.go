package main

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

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
	lp, err := relaapp.OpenLocal(context.Background(), LocalOpener{}, root)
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

// fakeKeychain is an in-memory keychain.
type fakeKeychain struct {
	mu    sync.Mutex
	items map[string]string
}

func newFakeKeychain() *fakeKeychain { return &fakeKeychain{items: map[string]string{}} }

func (f *fakeKeychain) Get(service, user string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.items[service+"|"+user]
	if !ok {
		return "", relaapp.ErrKeychainNotFound
	}
	return v, nil
}

func (f *fakeKeychain) Set(service, user, secret string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[service+"|"+user] = secret
	return nil
}

func (f *fakeKeychain) Delete(service, user string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.items[service+"|"+user]; !ok {
		return relaapp.ErrKeychainNotFound
	}
	delete(f.items, service+"|"+user)
	return nil
}
