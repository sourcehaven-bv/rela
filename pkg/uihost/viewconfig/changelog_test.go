package viewconfig

import (
	"testing"
	"time"
)

func TestChangeLogDefaults(t *testing.T) {
	var none *ChangeLog
	if none.CombineDuration() != 0 || !none.ValuesShown() {
		t.Error("a missing block combines nothing and shows values")
	}
	off := false
	c := &ChangeLog{CombineWithin: "10m", ShowValues: &off}
	if c.CombineDuration() != 10*time.Minute || c.ValuesShown() {
		t.Errorf("got %v %v", c.CombineDuration(), c.ValuesShown())
	}
}

func TestChangeLogCombineDuration(t *testing.T) {
	for _, raw := range []string{"", "0", "invalid"} {
		c := &ChangeLog{CombineWithin: raw}
		if got := c.CombineDuration(); got != 0 {
			t.Errorf("CombineWithin %q returned %v, want zero", raw, got)
		}
	}
}
