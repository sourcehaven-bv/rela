package entitymanager

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// The sweep over the proposals must not look again while the hook that moves them
// along with a rename can still be running.
func TestAliasHookEndsBeforeTheSecondLook(t *testing.T) {
	if aliasHookWait >= proposals.SecondLook {
		t.Fatalf("the hook may take %v, and the sweep looks again after %v", aliasHookWait, proposals.SecondLook)
	}
}
