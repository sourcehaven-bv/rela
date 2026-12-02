//go:build headless

package dataentry

import "embed"

// staticFiles and appEditorDist are empty in a headless build: no SPA, no
// static assets and no custom-app editor bundle are compiled in.
var (
	staticFiles   embed.FS
	appEditorDist embed.FS
)

// Headless reports whether this binary was built with the `headless` tag,
// which compiles in no UI.
const Headless = true
