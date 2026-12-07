package serverui

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/dataentry"
)

func TestOptions_TenantCommandGetsNone(t *testing.T) {
	opts, err := Options([]string{"rela-deck", "tenant", "list"})
	if err != nil || opts != nil {
		t.Fatalf("Options(tenant) = %v, %v; want no options and no error", opts, err)
	}
}

func TestOptions_FollowsEmbeddedSPA(t *testing.T) {
	opts, err := Options([]string{"rela-deck", "-project", "."})
	if spaErr := dataentry.CheckEmbeddedSPA(); spaErr != nil {
		if err == nil {
			t.Fatalf("Options succeeded without an embedded SPA (%v)", spaErr)
		}
		return
	}
	if err != nil {
		t.Fatalf("Options: %v", err)
	}
	if len(opts) != 3 {
		t.Fatalf("Options returned %d options, want UI, collab and tenant shell", len(opts))
	}
}
