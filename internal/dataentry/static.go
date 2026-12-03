//go:build !headless

package dataentry

import "embed"

// staticFiles embeds the Vue SPA and static assets (favicon).
//
//go:embed all:static/*
var staticFiles embed.FS

// appEditorDist embeds the <rela-editor> bundle that custom apps load; see
// [UI.EditorBundle].
//
//go:embed all:app_editor_dist
var appEditorDist embed.FS

// Headless reports whether this binary was built with the `headless` tag,
// which compiles in no UI.
const Headless = false
