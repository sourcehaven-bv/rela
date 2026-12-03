//go:build sqlite

package main

import (
	"sync"
	"testing"

	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
)

// newTestDesktop returns a Desktop whose preferences are written under a
// temporary home, so loading a project does not touch the user's own.
func newTestDesktop(t *testing.T) *Desktop {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := relaapp.PrepareProcess(); err != nil {
		t.Fatal(err)
	}
	d := &Desktop{prefs: &Preferences{}, registry: newProjectRegistry()}
	t.Cleanup(d.releaseLoadedProject)
	return d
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
