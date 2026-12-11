package doccapture

import "testing"

func TestRegionNamesReturnsCopy(t *testing.T) {
	names := RegionNames()
	if len(names) == 0 {
		t.Fatal("no region names")
	}
	names[0] = "changed"
	if RegionNames()[0] == "changed" {
		t.Error("RegionNames exposes its backing array")
	}
}
