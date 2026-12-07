// rela-deck runs Rela Deck: the rela server with its web UI.
//
// Usage:
//
//	rela-deck [-project .] [-port 8080] [-bind 127.0.0.1] [-allowed-origin URL]...
//
// It takes the flags and environment of rela-server; the program is
// [relaserver.Main]. This main adds the web UI (DEC-QN21QLD).
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/Sourcehaven-BV/rela/internal/dataentry/serverui"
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

// uiOptions serves the embedded web UI, or exits 1 when the binary embeds
// no SPA. The tenant admin command serves nothing and skips the check.
//
// coverage-ignore-func: main function - entry point
func uiOptions() (opts []relaserver.Option, code int) {
	if len(os.Args) > 1 && os.Args[1] == "tenant" {
		return nil, 0
	}
	opts, err := serverui.Options()
	if err != nil {
		fmt.Fprintln(os.Stderr, "rela-deck:", err)
		return nil, 1
	}
	return opts, 0
}
