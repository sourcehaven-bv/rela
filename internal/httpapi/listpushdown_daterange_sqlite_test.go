//go:build sqlite

package httpapi

import "testing"

// The date range comparison on the sqlite SQL rendering (TKT-E647BLK).
func TestListPushdown_DateRangeMatchesGoPath_SQLite(t *testing.T) {
	assertDateRangeMatchesGoPath(t, sqliteStore(t), false)
}
