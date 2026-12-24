package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// The schema's notice reaches every client on the entity type, and the key is
// absent for a type without one.
func TestToV1EntityType_Notice(t *testing.T) {
	meta := &metamodel.Metamodel{}
	const notice = "This type is deprecated; use Project instead."

	set := toV1EntityType(meta, "task", metamodel.EntityDef{Label: "Task", TypeDocs: metamodel.TypeDocs{Notice: notice}})
	if set.Notice != notice {
		t.Errorf("Notice = %q, want %q", set.Notice, notice)
	}

	unset := toV1EntityType(meta, "task", metamodel.EntityDef{Label: "Task"})
	raw, err := json.Marshal(unset)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"notice"`) {
		t.Errorf("wire carries notice without a schema value: %s", raw)
	}
}
