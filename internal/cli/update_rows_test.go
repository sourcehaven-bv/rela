package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
)

func TestUpdateCmd_RowsBuildPatch(t *testing.T) {
	want := map[string][]entity.RowOp{"lines": {
		{Op: entity.RowUpdate, Key: "a", Values: map[string]any{"qty": float64(3)}},
		{Op: entity.RowRemove, Key: "b"},
	}}
	js := `{"lines":[{"op":"update","key":"a","values":{"qty":3}},{"op":"remove","key":"b"}]}`
	path := filepath.Join(t.TempDir(), "rows.json")
	if err := os.WriteFile(path, []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []UpdateCmd{
		{ID: "TASK-1", Rows: js},
		{ID: "TASK-1", RowsFile: path, Title: "t"},
	} {
		got := buildPatch(t, cmd)
		if !reflect.DeepEqual(got.Rows, want) {
			t.Errorf("Rows = %#v, want %#v", got.Rows, want)
		}
	}
}

func TestUpdateCmd_RowsFlagErrors(t *testing.T) {
	tests := []struct {
		name string
		cmd  UpdateCmd
		want string
	}{
		{"malformed", UpdateCmd{ID: "TASK-1", Rows: `{"lines":[{"op":"remove","kye":"a"}]}`}, "invalid rows ops"},
		{"both sources", UpdateCmd{ID: "TASK-1", Rows: `{}`, RowsFile: "x"}, "both --rows and --rows-file"},
		{"stdin twice", UpdateCmd{ID: "TASK-1", RowsFile: "-", BodyFile: "-"}, "cannot both read stdin"},
		{"also set by -P", UpdateCmd{ID: "TASK-1", Property: []string{"lines=x"},
			Rows: `{"lines":[{"op":"remove","key":"a"}]}`}, "also set or unset"},
		{"also unset by -U", UpdateCmd{ID: "TASK-1", Unset: []string{"lines"},
			Rows: `{"lines":[{"op":"remove","key":"a"}]}`}, "also set or unset"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			captureOut(t)
			p := &capturingPatcher{}
			err := tc.cmd.Run(context.Background(), &writeServices{readServices: taskStore(t), EntityManager: p})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if p.called != 0 {
				t.Error("a refused invocation reached the write path")
			}
		})
	}
}

type rowOpFailingPatcher struct{ capturingPatcher }

func (r *rowOpFailingPatcher) PatchEntity(
	_ context.Context, _ string, _ entity.Patch,
) (*entity.UpdateResult, error) {
	return nil, fmt.Errorf("%w: lines: op 1 (remove): no row has key \"zz\"", entitymanager.ErrRowOp)
}

func TestUpdateCmd_RowOpErrorIsClear(t *testing.T) {
	captureOut(t)
	err := (&UpdateCmd{ID: "TASK-1", Rows: `{"lines":[{"op":"remove","key":"zz"}]}`}).Run(
		context.Background(), &writeServices{readServices: taskStore(t), EntityManager: &rowOpFailingPatcher{}})
	if !errors.Is(err, entitymanager.ErrRowOp) || !strings.Contains(err.Error(), "--rows") ||
		!strings.Contains(err.Error(), "nothing was written") {

		t.Fatalf("err = %v", err)
	}
}
