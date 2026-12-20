//go:build postgres

package httpapi

import "testing"

// The date range comparison on the postgres SQL rendering (TKT-E647BLK).
func TestListPushdown_DateRangeMatchesGoPath_Postgres(t *testing.T) {
	_, dsn := conflictTestSchema(t)
	assertDateRangeMatchesGoPath(t, openPGStore(t, dsn), false)
}
