//go:build !headless

package main

import (
	"fmt"
	"os"

	"github.com/Sourcehaven-BV/rela/internal/dataentry/serverui"
	"github.com/Sourcehaven-BV/rela/pkg/relaserver"
)

// uiOptions serves the embedded web UI, or exits 1 when the binary embeds
// no SPA. The tenant admin command serves nothing and skips the check.
// Serving the UI from rela-server is deprecated in favour of rela-deck, so
// it logs that once at start.
//
// coverage-ignore-func: main function - entry point
func uiOptions() (opts []relaserver.Option, code int) {
	if len(os.Args) > 1 && os.Args[1] == "tenant" {
		return nil, 0
	}
	opts, err := serverui.Options()
	if err != nil {
		fmt.Fprintln(os.Stderr, "rela-server:", err)
		return nil, 1
	}
	fmt.Fprintln(os.Stderr, "rela-server: serving the web UI from rela-server is deprecated; "+
		"run rela-deck instead, which takes the same flags. A later release makes rela-server API-only.")
	return opts, 0
}
