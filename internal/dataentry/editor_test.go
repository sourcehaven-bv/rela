package dataentry

import (
	"strings"
	"testing"
)

// editorCSSEntry is the reserved per-app path the bundle links its
// stylesheet from (httpapi's appEditorCSSEntry).
const editorCSSEntry = "_rela-editor.css"

// TestAppEditorBundleEmbedded verifies the editor bundle, WHEN BUILT, defines
// the custom element and links its stylesheet. The bundle is a gitignored
// build artifact and the CI Test job does not build the frontend, so it skips
// on a clean checkout.
func TestAppEditorBundleEmbedded(t *testing.T) {
	js, css := (&UI{}).EditorBundle()
	if len(js) == 0 {
		t.Skip("editor bundle not built (run: cd frontend && npx vite build --config vite.editor.config.ts)")
	}
	if !strings.Contains(string(js), "rela-editor") {
		t.Error("editor bundle does not define the rela-editor custom element")
	}
	// The bundle LINKS its stylesheet rather than inlining it: an injected
	// <style> is blocked by the app CSP (no 'unsafe-inline') and the editor
	// renders unstyled. Assert the reference so a build that reverts to
	// inlining fails here rather than silently shipping a broken editor.
	if !strings.Contains(string(js), editorCSSEntry) {
		t.Errorf("editor bundle must reference the reserved stylesheet path %q", editorCSSEntry)
	}
	if len(css) == 0 {
		t.Fatal("editor stylesheet not embedded")
	}
	// The editor ships no webfont, so nothing may reintroduce an @font-face
	// pointing at an asset that is no longer built or served.
	if strings.Contains(string(css), "@font-face") {
		t.Error("editor stylesheet must not declare an @font-face: the toolbar glyphs are inline SVG")
	}
}
