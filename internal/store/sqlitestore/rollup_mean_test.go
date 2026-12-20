package sqlitestore

import "testing"

func TestRollupMean_RefusesMalformedText(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", "1,2", "x,1,2", "1,1,0", "1,1,x", "1"} {
		if _, err := meanIntegers(text, 2); err == nil {
			t.Errorf("meanIntegers(%q) = nil error, want a refusal", text)
		}
	}
	if _, err := meanDecimals("not json", 2); err == nil {
		t.Error("meanDecimals(malformed) = nil error, want a refusal")
	}
	if got, err := meanIntegers("0,7,2", 2); err != nil || got != "3.50" {
		t.Errorf("meanIntegers(0,7,2) = %v, %v; want 3.50", got, err)
	}
}
