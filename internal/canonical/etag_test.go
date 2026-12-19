package canonical_test

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/canonical"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

func etagRow(body string) *entity.Entity {
	return &entity.Entity{ID: "T-1", Type: "ticket", Content: body, Properties: map[string]any{
		"title": "t", "secret": "s",
	}}
}

// TestEntityETag_HiddenBody pins that a hidden body never reaches the
// validator, and that a visible body gives the validator served before.
func TestEntityETag_HiddenBody(t *testing.T) {
	hidden := map[string]struct{}{canonical.BodyField: {}}
	if canonical.EntityETag(etagRow("one"), hidden, nil) != canonical.EntityETag(etagRow("two"), hidden, nil) {
		t.Error("a change of a hidden body changes the validator")
	}
	redacted := etagRow("one")
	redacted.Redacted = []string{canonical.BodyField}
	other := etagRow("two")
	other.Redacted = redacted.Redacted
	if canonical.EntityETag(redacted, nil, nil) != canonical.EntityETag(other, nil, nil) {
		t.Error("a change of a redacted body changes the validator")
	}
	if canonical.EntityETag(etagRow("one"), nil, nil) == canonical.EntityETag(etagRow("two"), nil, nil) {
		t.Error("a change of a visible body keeps the validator")
	}
	e := etagRow("one")
	if got, want := canonical.EntityETag(e, nil, nil), canonical.ViewETag(canonical.SumEntity(*e), e.Content, nil); got != want {
		t.Errorf("visible body: got %s, want the served %s", got, want)
	}
	only := map[string]struct{}{"secret": {}}
	view := *e
	view.Properties = map[string]any{"title": "t"}
	if got, want := canonical.EntityETag(e, only, nil), canonical.ViewETag(canonical.SumEntity(view), e.Content, nil); got != want {
		t.Errorf("hidden property: got %s, want %s", got, want)
	}
}
