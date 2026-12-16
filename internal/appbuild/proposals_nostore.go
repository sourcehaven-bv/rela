//go:build !postgres

package appbuild

import "github.com/Sourcehaven-BV/rela/internal/store"

// storeProposalsFor reports false outside the postgres build: those tiers
// keep proposals in the cache directory, for the reason storePilesFor gives.
func storeProposalsFor(_ store.Store) (proposalsShared, bool, error) {
	return proposalsShared{}, false, nil
}
