package entity

import "testing"

func TestVersionRef(t *testing.T) {
	for _, v := range []string{"R-2@review#2", "P-1#1"} {
		ref, err := ParseVersionRef(v)
		if err != nil || ref.String() != v {
			t.Errorf("%s: %v", v, err)
		}
	}
	for _, v := range []string{"#1", "R-2", "P@review#", "P#0", "P#01", "P#-1", "P#2147483648"} {
		if _, err := ParseVersionRef(v); err == nil {
			t.Errorf("accepted %q", v)
		}
	}
}
