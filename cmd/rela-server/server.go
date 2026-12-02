// rela-server runs the data entry web application as a standalone HTTP server.
//
// Usage:
//
//	rela-server [-project .] [-port 8080] [-bind 127.0.0.1] [-allowed-origin URL]...
//
// The program is [relaserver.Main]; this main only chooses the UI. A build with
// the `headless` tag serves the API without the web UI.
package main

import (
	"context"
	"os"

	"github.com/Sourcehaven-BV/rela/pkg/relaserver"
)

// coverage-ignore-func: main function - entry point
func main() {
	opts, code := uiOptions()
	if code != 0 {
		os.Exit(code)
	}
	os.Exit(relaserver.Main(context.Background(), os.Args, opts...))
}
