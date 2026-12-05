// rela-halyard runs rela's HTTP server with the Halyard UI: the Halyard API
// at /api/halyard/ next to rela's own API, and its embedded web client at /.
//
// Usage:
//
//	rela-halyard [-project .] [-port 8080] [-bind 127.0.0.1] [-allowed-origin URL]...
//
// The program is [relaserver.Main]; this main only chooses the UI.
package main

import (
	"context"
	"os"

	// The checks of the data-entry.yaml keys only the web UIs read: without
	// them the server refuses a valid file (TKT-YW5N8WQ).
	_ "github.com/Sourcehaven-BV/rela/internal/dataentry/uiconfig"
	"github.com/Sourcehaven-BV/rela/internal/halyardui"
	"github.com/Sourcehaven-BV/rela/pkg/relaserver"
)

// coverage-ignore-func: main function - entry point
func main() {
	os.Exit(relaserver.Main(context.Background(), os.Args, relaserver.WithUI(halyardui.Builder())))
}
