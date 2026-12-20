//go:build postgres

package pgstore

import "testing"

func TestRollupMean_RefusesMalformedText(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", "7", "x,2", "7,0", "7,x", "7,-1"} {
		if _, err := meanValue(text, 2); err == nil {
			t.Errorf("meanValue(%q) = nil error, want a refusal", text)
		}
	}
	if got, err := meanValue("7.5,2", 2); err != nil || got != "3.75" {
		t.Errorf("meanValue(7.5,2) = %v, %v; want 3.75", got, err)
	}
}
