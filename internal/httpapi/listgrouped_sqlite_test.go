//go:build sqlite

package httpapi

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/store"
)

// TestQueryBudget_GroupedListIsOneRead_SQLite pins the native grouped read:
// one statement for every group, not growing with the store.
func TestQueryBudget_GroupedListIsOneRead_SQLite(t *testing.T) {
	assertGroupedBudget(t, func() store.Store { return sqliteStore(t) }, "GraphGroupHeaders", true, groupedQuery)
}

// A count summary keeps the native grouped read and stays scale-free.
func TestQueryBudget_GroupedCountSummaryIsOneRead_SQLite(t *testing.T) {
	assertGroupedBudget(t, func() store.Store { return sqliteStore(t) }, "GraphGroupHeaders", true,
		groupedQuery+"&summary=count")
}
