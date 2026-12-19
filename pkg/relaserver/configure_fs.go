//go:build !memorybackend && !sqlite

package relaserver

import (
	"context"
	"errors"
	"log/slog"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
)

// configEditingRefusal is why this build cannot serve --config-editing, or
// empty when it can. The filesystem build rebuilds the store over the new
// schema while the old one still serves. Postgres runs as several nodes, and
// a save on one would change the schema under the others with no reload or
// migration fence.
const configEditingRefusal = configEditingRefusalPostgres

// prepareServices builds services over the files on disk for a Configure
// candidate, opening the store again. It keeps the proposal store and rate
// limit of the serving generation.
func prepareServices(s *server) (*appbuild.Services, error) {
	return discoverProject(s.f, appbuild.WithInMemorySearch(), appbuild.WithProposalsFrom(s.cur.Load().svc))
}

// releaseServices closes services that no longer serve, store included:
// each generation of this build opened its own.
func releaseServices(svc *appbuild.Services) {
	if err := svc.Close(); err != nil && !errors.Is(err, context.Canceled) {
		slog.Warn("closing services that no longer serve", "error", err)
	}
}
