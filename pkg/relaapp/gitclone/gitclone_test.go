package gitclone

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeKeychain struct {
	mu    sync.Mutex
	items map[string]string
}

func (f *fakeKeychain) Get(service, user string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.items[service+"|"+user]
	if !ok {
		return "", ErrKeychainNotFound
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
		return ErrKeychainNotFound
	}
	delete(f.items, service+"|"+user)
	return nil
}

func TestToken(t *testing.T) {
	kc := &fakeKeychain{items: map[string]string{}}
	assert.False(t, HasToken(kc))
	assert.False(t, HasToken(nil))
	require.NoError(t, MigrateToken(kc, ""))
	assert.False(t, HasToken(kc))
	require.NoError(t, MigrateToken(kc, "gho_x"))
	assert.True(t, HasToken(kc))
	require.NoError(t, ClearToken(kc))
	require.NoError(t, ClearToken(kc), "clearing twice is no error")
	assert.False(t, HasToken(kc))
	require.ErrorIs(t, ClearToken(nil), ErrNoKeychain)
	require.ErrorIs(t, MigrateToken(nil, "x"), ErrNoKeychain)
	require.ErrorIs(t, WaitDeviceFlow(context.Background(), nil, "id", DeviceCode{}), ErrNoKeychain)
	require.Error(t, WaitDeviceFlow(context.Background(), kc, "id", DeviceCode{}))
}

func TestClone_Refuses(t *testing.T) {
	ctx := context.Background()
	_, err := Clone(ctx, nil, Options{URL: "git@github.com:a/b.git", BaseDir: t.TempDir()})
	require.Error(t, err)
	_, err = Clone(ctx, nil, Options{URL: "https://github.com/a/b"})
	require.Error(t, err, "no base folder")
	assert.True(t, ValidURL("https://github.com/a/b"))
	assert.Equal(t, "b", RepoName("https://github.com/a/b.git"))
}

// Clone reports only project folders inside the clone.
func TestContained(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	in := []string{dir, filepath.Join(dir, "a"), filepath.Dir(dir), filepath.Join(dir, "..", "x"), dir + "-other"}
	assert.Equal(t, []string{dir, filepath.Join(dir, "a")}, contained(dir, in))
}

// A host other than github.com never receives the GitHub token.
func TestClone_OtherHostGetsNoToken(t *testing.T) {
	var mu sync.Mutex
	var requests, withAuth int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		if r.Header.Get("Authorization") != "" {
			withAuth++
		}
		mu.Unlock()
		http.NotFound(w, r)
	}))
	defer srv.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})

	kc := &fakeKeychain{items: map[string]string{}}
	require.NoError(t, MigrateToken(kc, "gho_secret"))
	base := t.TempDir()
	_, err := clone(context.Background(), kc, Options{URL: srv.URL + "/a/repo.git", BaseDir: base}, ca)
	require.Error(t, err)

	mu.Lock()
	defer mu.Unlock()
	assert.Positive(t, requests, "the server was asked")
	assert.Zero(t, withAuth, "no request carried an Authorization header")
	_, statErr := os.Stat(filepath.Join(base, "repo", ".git", "credentials"))
	assert.True(t, os.IsNotExist(statErr), "no credentials file is written")
}

func TestIsGitHub(t *testing.T) {
	for url, want := range map[string]bool{
		"https://github.com/a/b":           true,
		"https://GitHub.com:443/a/b":       true,
		"https://github.com.evil.test/a/b": false,
		"https://evil.test/github.com/a":   false,
		"https://gitlab.com/a/b":           false,
	} {
		assert.Equal(t, want, isGitHub(url), url)
	}
}
