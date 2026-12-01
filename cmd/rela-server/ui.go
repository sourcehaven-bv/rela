//go:build !headless

package main

import (
	"fmt"
	"os"

	"github.com/Sourcehaven-BV/rela/internal/dataentry"
	"github.com/Sourcehaven-BV/rela/pkg/relaserver"
)

// uiOptions serves the embedded web UI. It returns exit code 1 when the
// embedded SPA is missing, so a broken build fails at startup; the tenant
// admin command serves nothing and skips the check.
//
// coverage-ignore-func: main function - entry point
func uiOptions() (opts []relaserver.Option, code int) {
	if len(os.Args) > 1 && os.Args[1] == "tenant" {
		return nil, 0
	}
	if err := dataentry.CheckEmbeddedSPA(); err != nil {
		fmt.Fprintln(os.Stderr, "rela-server: embedded SPA check failed:", err)
		return nil, 1
	}
	return []relaserver.Option{
		relaserver.WithUI(dataentry.Builder()),
		relaserver.WithCollab(dataentry.EmbeddedBuildID()),
		relaserver.WithTenantShell(dataentry.TenantShell),
	}, 0
}
