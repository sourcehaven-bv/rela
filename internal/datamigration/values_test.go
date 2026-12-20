package datamigration

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// A computed expression that hands a stored value to a host function gets an
// error quoting it back. That error must not print the value unless
// ShowValues is set.
func TestRecomputeComputed_ErrorHidesStoredValue(t *testing.T) {
	for _, show := range []bool{false, true} {
		t.Run(fmt.Sprintf("show=%v", show), func(t *testing.T) {
			from := metaV1()
			to := metaV1()
			for _, m := range []*metamodel.Metamodel{from, to} {
				m.Entities["task"].Properties["unit"] = metamodel.PropertyDef{Type: "string"}
				m.Entities["task"].Properties["due"] = metamodel.PropertyDef{Type: "date"}
			}
			to.Entities["task"].Properties["next"] = metamodel.PropertyDef{
				Type: "date", Computed: "date_add(entity.due, 1, entity.unit)",
			}
			st := seedStore(t)
			e := getEntity(t, st, "TSK-1")
			e.Properties["unit"] = "Jansen"
			e.Properties["due"] = "2026-01-01"
			if err := st.UpdateEntity(t.Context(), e); err != nil {
				t.Fatal(err)
			}
			f := mustParse(t, testName("computed"), mustFileYAML(t, from, to,
				"  - recompute_computed: {entity: task}\n"))
			r := newTestRunner(t, Deps{Store: st, Meta: to, ShowValues: show})
			_, err := r.Run(t.Context(), []*File{f}, false)
			if err == nil {
				t.Fatal("Run succeeded, want the date_add error")
			}
			if got := strings.Contains(err.Error(), "Jansen"); got != show {
				t.Fatalf("error contains the value = %v, want %v: %v", got, show, err)
			}
			if !strings.Contains(err.Error(), "TSK-1") {
				t.Fatalf("error does not name the entity: %v", err)
			}
		})
	}
}
