package localbackend

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
)

const (
	testSchema    = "version: \"1.0\"\nentities:\n  doc:\n    label: Document\n    id_prefix: DOC\n    id_type: sequential\n    properties:\n      title:\n        type: string\n"
	testDataEntry = "app:\n  name: Test\n"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// newProject writes a project that is set up, or not, and returns its root.
func newProject(t *testing.T, setUp bool) string {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, root, "schema.yaml", testSchema)
	if setUp {
		writeTestFile(t, root, "data-entry.yaml", testDataEntry)
	}
	return root
}

func openLocal(t *testing.T, root string, opts ...relaapp.LocalOption) *relaapp.LocalProject {
	t.Helper()
	require.NoError(t, relaapp.PrepareProcess())
	l, err := relaapp.OpenLocal(context.Background(), Opener{}, root, opts...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	return l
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
