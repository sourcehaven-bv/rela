// rela-server runs the rela API server: the REST API, live events and remote
// MCP, without a web UI. rela-deck is the same server with the web UI.
//
// Usage:
//
//	rela-server [-project .] [-port 8080] [-bind 127.0.0.1] [-allowed-origin URL]...
//
// The program is [relaserver.Main].
package main

import (
	"context"
	"os"

	"github.com/Sourcehaven-BV/rela/pkg/relaserver"
)

// coverage-ignore-func: main function - entry point
func main() {
	os.Exit(relaserver.Main(context.Background(), os.Args))
}
