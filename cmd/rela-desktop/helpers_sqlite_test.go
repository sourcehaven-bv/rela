//go:build sqlite

package main

import (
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
