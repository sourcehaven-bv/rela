package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// storedName is a recognizable stored value: a surname, as personal data in a
// real store would be. `migrate data` output reaches deploy logs, so it must
// never print it unless the operator passes --show-values.
const storedName = "Jansen"

func valuesTestMeta() *metamodel.Metamodel {
	meta := migrateTestMeta()
	def := meta.Entities["task"]
	def.Properties["due"] = metamodel.PropertyDef{Type: "date"}
	meta.Entities["task"] = def
	return meta
}

// runMigrateWithStoredName seeds TSK-1 holding storedName in owner and due,
// runs one migration step over it, and returns stdout and the error text, which
// the CLI prints on stderr. migrations/fail.lua raises an error quoting owner;
// migrations/print.lua prints it.
func runMigrateWithStoredName(t *testing.T, step string, cmd *MigrateDataCmd) (stdout, stderr string) {
	t.Helper()
	meta := valuesTestMeta()
	svc, root := migrateTestServices(t, meta)
	baselineEmpty(t, svc)
	if err := svc.Store.CreateEntity(t.Context(), &entity.Entity{
		ID: "TSK-1", Type: "task",
		Properties: map[string]any{"title": "one", "owner": storedName, "due": storedName},
	}); err != nil {
		t.Fatal(err)
	}
	writeMigration(t, root, "20261220120000-values.yaml", meta, step)
	scripts := map[string]string{
		"fail.lua":  `function migrate(e) error("bad owner " .. e.properties.owner) end`,
		"print.lua": `function migrate(e) print(e.properties.owner) return nil end`,
	}
	for name, src := range scripts {
		if err := os.WriteFile(filepath.Join(root, "migrations", name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stdout, err := captureStdout(t, func() error { return cmd.Run(t.Context(), svc) })
	if err != nil {
		stderr = err.Error()
	}
	return stdout, stderr
}

func TestMigrateData_OutputHidesStoredValues(t *testing.T) {
	cases := []struct {
		name     string
		step     string
		wantErr  bool
		wantText string
	}{
		{
			name:     "convert note",
			step:     "  - convert: {entity: task, property: owner, to_type: integer}\n",
			wantText: "TSK-1: cannot convert a stored value",
		},
		{
			name:     "canonicalize_dates note",
			step:     "  - canonicalize_dates: {entity: task}\n",
			wantText: "TSK-1: task.due: cannot read a stored value",
		},
		{
			name:     "lua print",
			step:     "  - lua: {entity: task, script: migrations/print.lua}\n",
			wantText: "task ← migrations/print.lua",
		},
		{
			name:     "lua error quoting a value",
			step:     "  - lua: {entity: task, script: migrations/fail.lua}\n",
			wantErr:  true,
			wantText: "TSK-1: migrate(): the script raised an error at line 1",
		},
	}
	for _, tc := range cases {
		for _, apply := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/apply=%v", tc.name, apply), func(t *testing.T) {
				stdout, stderr := runMigrateWithStoredName(t, tc.step, &MigrateDataCmd{Apply: apply})
				if tc.wantErr != (stderr != "") {
					t.Fatalf("error = %q, want error: %v", stderr, tc.wantErr)
				}
				if strings.Contains(stdout, storedName) || strings.Contains(stderr, storedName) {
					t.Fatalf("output prints the stored value:\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
				}
				if !strings.Contains(stdout+stderr, tc.wantText) {
					t.Fatalf("output lacks %q:\nstdout:\n%s\nstderr:\n%s", tc.wantText, stdout, stderr)
				}
			})
		}
	}
}

func TestMigrateData_ShowValuesPrintsStoredValues(t *testing.T) {
	for _, step := range []string{
		"  - convert: {entity: task, property: owner, to_type: integer}\n",
		"  - canonicalize_dates: {entity: task}\n",
		"  - lua: {entity: task, script: migrations/fail.lua}\n",
		"  - lua: {entity: task, script: migrations/print.lua}\n",
	} {
		for _, apply := range []bool{false, true} {
			cmd := &MigrateDataCmd{Apply: apply, ShowValues: true}
			stdout, stderr := runMigrateWithStoredName(t, step, cmd)
			if !strings.Contains(stdout+stderr, storedName) {
				t.Fatalf("--show-values (apply=%v) did not print the value for %q:\nstdout:\n%s\nstderr:\n%s",
					apply, step, stdout, stderr)
			}
		}
	}
}
