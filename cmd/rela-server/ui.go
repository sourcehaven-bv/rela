//go:build !headless

package main

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/Sourcehaven-BV/rela/internal/dataentry/serverui"
	"github.com/Sourcehaven-BV/rela/pkg/relaserver"
)

// uiOptions serves the embedded web UI, or exits 1 when the binary embeds
// no SPA.
// Serving the UI from rela-server is deprecated in favor of rela-deck, so
// it logs that once at start.
//
// coverage-ignore-func: main function - entry point
func uiOptions() (opts []relaserver.Option, code int) {
	opts, err := serverui.Options(os.Args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "rela-server:", err)
		return nil, 1
	}
	if opts != nil {
		slog.Warn("serving the web UI from rela-server is deprecated; run rela-deck instead, " +
			"which takes the same flags. A later release makes rela-server API-only.")
	}
	return opts, 0
}
