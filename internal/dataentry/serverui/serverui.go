// Package serverui is the web UI wiring of the rela server, shared by
// rela-deck and by rela-server until rela-server drops the UI
// (DEC-QN21QLD), so the two binaries cannot drift apart.
package serverui

import (
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/dataentry"
	"github.com/Sourcehaven-BV/rela/pkg/relaserver"
)

// Options returns the relaserver options that serve the embedded web UI
// for the command line args. The tenant admin command serves nothing, so
// it gets no options. Otherwise it fails when the binary embeds no SPA, so
// a broken build stops at start.
func Options(args []string) ([]relaserver.Option, error) {
	if len(args) > 1 && args[1] == "tenant" {
		return nil, nil
	}
	if err := dataentry.CheckEmbeddedSPA(); err != nil {
		return nil, fmt.Errorf("embedded SPA check failed: %w", err)
	}
	return []relaserver.Option{
		relaserver.WithUI(dataentry.Builder()),
		relaserver.WithCollab(dataentry.EmbeddedBuildID()),
		relaserver.WithTenantShell(dataentry.TenantShell),
	}, nil
}
