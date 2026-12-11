// rela-docs renders a Markdown manual with embedded rela Lua islands (field
// tables, enum meanings, lifecycle/relation diagrams, role matrices) to
// resolved Markdown. The program is [reladocs.Main].
//
// This binary links no web UI and no browser, so screenshot{} and page{}
// islands fail with a clear error. rela-deck-docs, built in the rela-deck
// repository, links both.
//
// Usage:
//
//	rela-docs build <manual.md> [--out out.md] [--strict] [--project .]
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/Sourcehaven-BV/rela/pkg/reladocs"
)

// Version is set at build time.
var Version = "dev"

// coverage-ignore-func: main function - entry point, tested via integration tests
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := reladocs.Main(ctx, os.Args, reladocs.WithVersion(Version))
	stop()
	os.Exit(code)
}
