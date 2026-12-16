package dataentryconfig

import (
	"strings"
	"testing"
	"time"
)

func TestValidateChangeLog(t *testing.T) {
	tests := []struct {
		name string
		cfg  ChangeLogConfig
		want string
	}{
		{name: "empty block", cfg: ChangeLogConfig{}},
		{name: "zero combine is off", cfg: ChangeLogConfig{CombineWithin: "0"}},
		{name: "valid", cfg: ChangeLogConfig{CombineWithin: "10m", HideProperties: []string{"sync_hash"}}},
		{name: "not a duration", cfg: ChangeLogConfig{CombineWithin: "soon"}, want: "is not a duration"},
		{name: "too short", cfg: ChangeLogConfig{CombineWithin: "500ms"}, want: "must be from"},
		{name: "too long", cfg: ChangeLogConfig{CombineWithin: "25h"}, want: "must be from"},
		{name: "managed name", cfg: ChangeLogConfig{HideProperties: []string{"_order"}}, want: "managed"},
		{name: "empty name", cfg: ChangeLogConfig{HideProperties: []string{""}}, want: "may not name"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := validateChangeLog("ticket", &tc.cfg)
			if tc.want == "" {
				if len(errs) != 0 {
					t.Fatalf("errs = %v, want none", errs)
				}
				return
			}
			if len(errs) != 1 || !strings.Contains(errs[0], tc.want) {
				t.Fatalf("errs = %v, want one containing %q", errs, tc.want)
			}
		})
	}
}

func TestChangeLogConfigDefaults(t *testing.T) {
	var none *ChangeLogConfig
	if none.CombineDuration() != 0 || !none.ValuesShown() {
		t.Error("a missing block combines nothing and shows values")
	}
	off := false
	c := &ChangeLogConfig{CombineWithin: "10m", ShowValues: &off}
	if c.CombineDuration() != 10*time.Minute || c.ValuesShown() {
		t.Errorf("got %v %v", c.CombineDuration(), c.ValuesShown())
	}
}
