//go:build headless

package dataentry

import (
	"testing"
)

// TestHeadless_NoEmbeddedUI pins that a headless build compiles in no UI
// bytes, and that the startup check and the tenant-free shell agree.
func TestHeadless_NoEmbeddedUI(t *testing.T) {
	if err := CheckEmbeddedSPA(); err == nil {
		t.Error("CheckEmbeddedSPA() = nil, want an error: a headless build embeds no SPA")
	}
	if id := EmbeddedBuildID(); id != "" {
		t.Errorf("EmbeddedBuildID() = %q, want empty", id)
	}
	if b, _ := (&UI{}).EditorBundle(); b != nil {
		t.Errorf("editor bundle embedded (%d bytes), want none", len(b))
	}
	if h := StaticShell(ShellBoot{}); h != nil {
		t.Error("StaticShell() != nil in a headless build, want nil")
	}
}

func TestHeadless_BuilderIsNil(t *testing.T) {
	if Builder() != nil {
		t.Fatal("Builder() != nil in a headless build, want nil")
	}
}
