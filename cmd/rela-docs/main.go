// rela-docs renders a Markdown manual with embedded rela Lua islands (field
// tables, enum meanings, lifecycle/relation diagrams, role matrices, and live
// screenshot{} captures) to resolved Markdown. The program is
// [reladocs.Main]; this binary links the web UI and a headless Chrome.
//
// It is a separate binary from `rela` on purpose: the screenshot{} island
// drives a headless Chrome via internal/docscapture, which links a
// browser-automation library (~15 MB). Shipping docs build here keeps that
// dependency out of the default `rela` / `rela-server` binaries.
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

	"github.com/Sourcehaven-BV/rela/internal/dataentry"
	"github.com/Sourcehaven-BV/rela/internal/docscapture"
	"github.com/Sourcehaven-BV/rela/pkg/reladocs"
)

// Version is set at build time.
var Version = "dev"

// coverage-ignore-func: main function - entry point, tested via integration tests
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := reladocs.Main(ctx, os.Args,
		reladocs.WithVersion(Version),
		reladocs.WithUI(dataentry.Builder()),
		reladocs.WithCapturer(docscapture.New),
	)
	stop()
	os.Exit(code)
}
