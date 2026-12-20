package affordances_test

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
)

// TestWriteGate_HiddenFields pins that the gate names exactly the fields the
// read verdicts hide, which a changeset review compares never.
func TestWriteGate_HiddenFields(t *testing.T) {
	t.Parallel()
	w := newVariantWorld(t, `
roles:
  viewer:
    read: [task, person]
    visible:
      task:
        - field: title
assignments:
  alice: viewer
`)
	g, err := affordances.NewWriteGate(w.resolver)
	if err != nil {
		t.Fatal(err)
	}
	ctx := w.ctxFor(t, "user")
	got := g.HiddenFields(ctx, w.ismsTask)
	for _, name := range []string{"salary", "due"} {
		if _, ok := got[name]; !ok {
			t.Errorf("%s is not hidden", name)
		}
	}
	if _, ok := got["title"]; ok {
		t.Error("title is hidden")
	}
	if _, ok := got[acl.ContentField]; ok {
		t.Error("a visible: block hides the body; canonical.EntityETag must then drop it")
	}
}
