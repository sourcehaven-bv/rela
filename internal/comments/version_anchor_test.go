package comments

import "testing"

func TestVersionAnchor(t *testing.T) {
	for _, ref := range []string{"-1/body", "0/title", "1", "1/", "02/title", "x/title"} {
		if (Anchor{Kind: AnchorVersion, Ref: ref}).Validate() == nil {
			t.Errorf("accepted %q", ref)
		}
	}
	if err := (Anchor{Kind: AnchorVersion, Ref: "3/link/id/email"}).Validate(); err != nil {
		t.Fatal(err)
	}
}
