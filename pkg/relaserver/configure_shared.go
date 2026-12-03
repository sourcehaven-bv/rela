//go:build memorybackend || sqlite

package relaserver

import (
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
)

// configEditingRefusal is empty: the sqlite and memory builds serve
// --config-editing by re-assembling over the store that is already open.
// The sqlite store holds a process lock a second open cannot take, and a
// second memory store would start empty.
const configEditingRefusal = ""

// prepareServices re-assembles the serving generation's store under the
// configuration as it now reads, the way the MCP schema reload does.
func prepareServices(s *server) (*appbuild.Services, error) {
	old := s.cur.Load().svc
	base, err := appbuild.NewSharedBase(old.Base().Config(), discoverOptions(s.f)...)
	if err != nil {
		return nil, err
	}
	next, err := base.ForReassembly(old).Assemble(old.Store(), old.Searcher(), old.VisibleSearcher(), nil)
	if err != nil {
		return nil, err
	}
	if err := appbuild.RequireSyncBackend(next); err != nil {
		next.CloseAssembly()
		return nil, err
	}
	return next, nil
}

// releaseServices stops the background workers of services that no longer
// serve and leaves the shared store open: every generation uses the one the
// first opened, and the process exit releases it.
func releaseServices(svc *appbuild.Services) { svc.CloseAssembly() }
