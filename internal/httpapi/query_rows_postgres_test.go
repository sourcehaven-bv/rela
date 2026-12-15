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
