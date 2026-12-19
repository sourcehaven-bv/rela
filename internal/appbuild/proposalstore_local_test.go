//go:build !postgres

package appbuild_test

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// proposalStoreFor returns the proposal store that goes with the backend of this
// build. dsn is unused here.
func proposalStoreFor(t *testing.T, _ string) proposals.Store {
	t.Helper()
	return appbuildtest.ProposalStore(t)
}
