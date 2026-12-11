package docs

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/pkg/doccapture"
)

// lookupRegion checks a doc-language region name against
// [doccapture.RegionNames].
//
// A manual names a region, never a CSS selector: a selector that stops
// matching looks exactly like a region with nothing in it, so assertions
// would pass for the wrong reason. The UI's capturer maps names to markup.
// An unknown name is an error naming the valid set, so a typo never reaches
// the browser.
func lookupRegion(name string) (string, error) {
	if !slices.Contains(doccapture.RegionNames(), name) {
		return "", fmt.Errorf(
			"unknown region %q — a region is a NAME from a closed set, never a CSS "+
				"selector. Known regions: %s", name, strings.Join(regionNames(), ", "))
	}
	return name, nil
}

// regionNames lists the vocabulary, sorted, for a failure message.
func regionNames() []string {
	out := doccapture.RegionNames()
	slices.Sort(out)
	return out
}
