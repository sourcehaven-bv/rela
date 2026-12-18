//go:build postgres

package httpapi

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/store"
)

func init() {
	queryRowsStores["postgres"] = func(t *testing.T) store.Store {
		t.Helper()
		_, dsn := conflictTestSchema(t)
		return openPGStore(t, dsn)
	}
}

func TestQueryParam_RelationAsOf(t *testing.T) {
	_, dsn := conflictTestSchema(t)
	testRelationParamAsOf(t, openPGStore(t, dsn))
}
