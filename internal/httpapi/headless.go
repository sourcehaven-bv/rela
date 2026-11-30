//go:build !headless

package httpapi

// Headless reports whether this binary was built with the `headless` tag, which
// leaves out the web UI: the Vue SPA and the custom-app editor bundle. The REST
// API, SSE events and remote MCP are served either way.
const Headless = false
