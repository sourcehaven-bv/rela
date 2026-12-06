//go:build sqlite

package httpapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

// A structured grouped search count is one native grouped read on sqlite,
// and the rows it reads do not grow with the store.
func TestQueryBudget_SearchGroupsIsOneGroupedRead_SQLite(t *testing.T) {
	run := func(pad int) *storetest.Counting {
		app, counting, d, ctx := newBudgetAppPadded(t, 10, pad, sqliteStore(t), budgetMeta())
		counting.Reset()
		resp, rec := searchAs(ctx, t, app, d, "type:ticket&limit=1&group_by=status")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NotEmpty(t, resp.Meta.Groups)
		require.Equal(t, 1, counting.Calls()["GraphGroupHeaders"], counting.String())
		return counting
	}
	storetest.AssertScaleFree(t, func(pad int) (storetest.Cost, string) {
		c := run(pad)
		return c.Cost(), c.String()
	})
}
