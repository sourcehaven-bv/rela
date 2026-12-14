package entitymanager

import (
	"context"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// hideAllACL shows no row to anyone.
type hideAllACL struct{ acl.NopACL }

func (hideAllACL) ReadableFacesByType(context.Context, map[string][]string) (map[string]acl.FaceVerdicts, error) {
	return map[string]acl.FaceVerdicts{}, nil
}

// TestTailSource_HiddenRow pins RR-LZP7M63: a named tail the caller cannot
// read is judged as a hidden face, never on what it stores.
func TestTailSource_HiddenRow(t *testing.T) {
	t.Parallel()
	st := memstore.New()
	row := entity.New("POL-1", "policy")
	row.Face = "draft"
	if err := st.CreateEntity(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		gate   acl.ACL
		hidden bool
	}{{acl.NopACL{}, false}, {hideAllACL{}, true}} {
		m := &Manager{deps: Deps{Store: st, ACL: tc.gate}, fieldGate: true}
		got, err := tailSource(context.Background(), m, row.Ref(), nil)
		if err != nil || len(got) != 1 || got[0].HiddenFace != tc.hidden {
			t.Errorf("%T: sources = %+v, err = %v, want HiddenFace = %v", tc.gate, got, err, tc.hidden)
		}
	}
}
