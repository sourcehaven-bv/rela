package dataentryconfig

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/pkg/uihost/viewconfig"
)

func TestValidateChangeLog(t *testing.T) {
	tests := []struct {
		name string
		cfg  viewconfig.ChangeLog
		want string
	}{
		{name: "empty block", cfg: viewconfig.ChangeLog{}},
		{name: "zero combine is off", cfg: viewconfig.ChangeLog{CombineWithin: "0"}},
		{name: "valid", cfg: viewconfig.ChangeLog{CombineWithin: "10m", HideProperties: []string{"sync_hash"}}},
		{name: "not a duration", cfg: viewconfig.ChangeLog{CombineWithin: "soon"}, want: "is not a duration"},
		{name: "too short", cfg: viewconfig.ChangeLog{CombineWithin: "500ms"}, want: "must be from"},
		{name: "too long", cfg: viewconfig.ChangeLog{CombineWithin: "25h"}, want: "must be from"},
		{name: "managed name", cfg: viewconfig.ChangeLog{HideProperties: []string{"_order"}}, want: "managed"},
		{name: "empty name", cfg: viewconfig.ChangeLog{HideProperties: []string{""}}, want: "may not name"},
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
