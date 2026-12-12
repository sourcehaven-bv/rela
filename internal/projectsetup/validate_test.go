package projectsetup_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/Sourcehaven-BV/rela/internal/dataentry/uiconfig" // registers the quick_entry check
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/migration"
	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
	"github.com/Sourcehaven-BV/rela/internal/storage"
)

func TestValidateWithFS_NoProject(t *testing.T) {
	fs := storage.NewMemFS()
	_, err := projectsetup.ValidateWithFS(context.Background(), "/missing", fs)
	if err == nil {
		t.Fatal("expected error for missing project, got nil")
	}
}

func TestValidateWithFS_ValidatesScheduledMailReferences(t *testing.T) {
	t.Parallel()
	fs := storage.NewMemFS()
	root := "/proj"
	if _, err := projectsetup.InitializeWithFS(root, fs); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := fs.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("schema.yaml", `entities:
  person:
    label: Person
    id_type: manual
    properties:
      email: {type: string}
`)
	write("mail-templates.yaml", `mail_templates:
  digest:
    subject: Digest
    address_property: email
`)
	write("schedules.yaml", `tasks:
  - name: digest
    template: missing
    every: day
    for_each: {entity_type: person}
`)
	result, err := projectsetup.ValidateWithFS(context.Background(), root, fs)
	if err != nil {
		t.Fatal(err)
	}
	if result.SchedulesError == nil {
		t.Fatalf("expected unknown template error; metamodel=%v mail=%v", result.MetamodelError, result.MailTemplatesError)
	}
}

func TestValidateWithFS_ComputedCycle(t *testing.T) {
	fs := storage.NewMemFS()
	root := "/proj"
	if _, err := projectsetup.InitializeWithFS(root, fs); err != nil {
		t.Fatalf("init: %v", err)
	}
	const schema = `version: "1.0"
entities:
  item:
    label: Item
    id_prefix: ITEM-
    id_type: sequential
    properties:
      a: {type: integer, computed: "entity.b + 1"}
      b: {type: integer, computed: "entity.a + 1"}
`
	if err := fs.WriteFile(filepath.Join(root, "schema.yaml"), []byte(schema), 0o644); err != nil {
		t.Fatalf("write schema: %v", err)
	}
	result, err := projectsetup.ValidateWithFS(context.Background(), root, fs)
	if err != nil {
		t.Fatalf("ValidateWithFS: %v", err)
	}
	if result.MetamodelError == nil || !strings.Contains(result.MetamodelError.Error(), "cycle") {
		t.Fatalf("MetamodelError = %v, want computed cycle", result.MetamodelError)
	}
}

func TestValidateWithFS_ValidProject(t *testing.T) {
	fs := storage.NewMemFS()
	root := "/proj"
	if _, err := projectsetup.InitializeWithFS(root, fs); err != nil {
		t.Fatalf("init: %v", err)
	}

	result, err := projectsetup.ValidateWithFS(context.Background(), root, fs)
	if err != nil {
		t.Fatalf("ValidateWithFS: %v", err)
	}
	if !result.MetamodelValid {
		t.Errorf("MetamodelValid = false, err = %v", result.MetamodelError)
	}
	if result.HasErrors() {
		t.Errorf("HasErrors() = true, want false")
	}
}

// rela validate refuses a connections.yaml that assembly would refuse, and
// accepts a project without one (TKT-01KZSO).
func TestValidateWithFS_Connections(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		body    string // "" leaves the file out
		wantErr string
	}{
		{name: "absent"},
		{name: "valid", body: `connections:
  svc:
    token_url: https://auth.example.com/token
    client_id_secret: svc_id
    client_secret_secret: svc_secret
    style: rfc6749
    user_agent: "test (ops@example.com)"
`},
		{name: "unknown key", body: "connections:\n  svc:\n    tokn_url: x\n", wantErr: "tokn_url"},
		{name: "http token url", body: `connections:
  svc:
    token_url: http://auth.example.com/token
    client_id_secret: svc_id
    client_secret_secret: svc_secret
    style: rfc6749
    user_agent: "test (ops@example.com)"
`, wantErr: "https"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fs := storage.NewMemFS()
			root := "/proj"
			if _, err := projectsetup.InitializeWithFS(root, fs); err != nil {
				t.Fatal(err)
			}
			if tc.body != "" {
				if err := fs.WriteFile(filepath.Join(root, "connections.yaml"), []byte(tc.body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			result, err := projectsetup.ValidateWithFS(context.Background(), root, fs)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantErr == "" {
				if result.ConnectionsError != nil {
					t.Fatalf("ConnectionsError = %v, want nil", result.ConnectionsError)
				}
				return
			}
			if result.ConnectionsError == nil || !strings.Contains(result.ConnectionsError.Error(), tc.wantErr) {
				t.Fatalf("ConnectionsError = %v, want one naming %q", result.ConnectionsError, tc.wantErr)
			}
		})
	}
}

func TestValidateWithFS_Subscriptions(t *testing.T) {
	t.Parallel()
	const valid = `subscriptions:
  news:
    url: https://example.com/feed.xml
    every: 1h
    find: {type: requirement, match: [title], values: {title: "{{item.title}}"}}
    create_if_missing: {}
`
	for _, tc := range []struct{ name, body, wantErr string }{
		{name: "absent"},
		{name: "valid", body: valid},
		{name: "unknown type", body: strings.Replace(valid, "requirement", "post", 1), wantErr: `"post"`},
		{name: "every too short", body: strings.Replace(valid, "1h", "1m", 1), wantErr: "minimum"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fs := storage.NewMemFS()
			root := "/proj"
			if _, err := projectsetup.InitializeWithFS(root, fs); err != nil {
				t.Fatal(err)
			}
			if tc.body != "" {
				if err := fs.WriteFile(filepath.Join(root, "subscriptions.yaml"), []byte(tc.body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			result, err := projectsetup.ValidateWithFS(context.Background(), root, fs)
			if err != nil {
				t.Fatal(err)
			}
			got := result.SubscriptionsError
			if tc.wantErr == "" && got != nil {
				t.Fatalf("SubscriptionsError = %v, want nil", got)
			}
			if tc.wantErr != "" && (got == nil || !strings.Contains(got.Error(), tc.wantErr)) {
				t.Fatalf("SubscriptionsError = %v, want one naming %q", got, tc.wantErr)
			}
		})
	}
}

// TestValidateWithFS_RemotesStandAlone pins that remotes.yaml is checked on its
// own: a broken subscriptions.yaml neither hides nor repeats on its line.
func TestValidateWithFS_RemotesStandAlone(t *testing.T) {
	t.Parallel()
	fs := storage.NewMemFS()
	root := "/proj"
	if _, err := projectsetup.InitializeWithFS(root, fs); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"subscriptions.yaml": "subscriptions:\n  news: {url: https://example.com/f, every: 1h, find: {type: nosub}}\n",
		"remotes.yaml": "remotes:\n  cat:\n    url: https://example.com\n    credential: {secret: remote_credential.cat}\n" +
			"    entities:\n      x: {type: noremote, ref: r}\n",
	}
	for name, body := range files {
		if err := fs.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := projectsetup.ValidateWithFS(context.Background(), root, fs)
	if err != nil {
		t.Fatal(err)
	}
	got := result.RemotesError
	if got == nil || !strings.Contains(got.Error(), "noremote") || strings.Contains(got.Error(), "nosub") {
		t.Fatalf("RemotesError = %v", got)
	}
}

// TestValidateWithFS_Imports pins that every mapping file in imports/ is
// parsed against the schema, and that other files there are left alone.
func TestValidateWithFS_Imports(t *testing.T) {
	t.Parallel()
	fs := storage.NewMemFS()
	root := "/proj"
	if _, err := projectsetup.InitializeWithFS(root, fs); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"imports/bad.yaml":  "entities:\n  x: {type: noimport, select: $, key: k}\n",
		"imports/notes.txt": "not a mapping",
		"imports/old.yml":   "entities: {}\n",
	}
	for name, body := range files {
		if err := fs.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := fs.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := projectsetup.ValidateWithFS(context.Background(), root, fs)
	if err != nil {
		t.Fatal(err)
	}
	got := result.ImportsError
	if got == nil || !strings.Contains(got.Error(), "imports/bad.yaml") || !strings.Contains(got.Error(), "noimport") ||
		!strings.Contains(got.Error(), "imports/old.yml: rename") || strings.Contains(got.Error(), "notes") {

		t.Fatalf("ImportsError = %v", got)
	}
}

func TestValidateResult_HasErrors(t *testing.T) {
	cases := []struct {
		name string
		r    projectsetup.ValidateResult
		want bool
	}{
		{"clean", projectsetup.ValidateResult{}, false},
		{"metamodel err", projectsetup.ValidateResult{MetamodelError: errExample}, true},
		{"data-entry err", projectsetup.ValidateResult{DataEntryError: errExample}, true},
		{"mail err", projectsetup.ValidateResult{MailTemplatesError: errExample}, true},
		{"schedules err", projectsetup.ValidateResult{SchedulesError: errExample}, true},
		{"connections err", projectsetup.ValidateResult{ConnectionsError: errExample}, true},
		{"subscriptions err", projectsetup.ValidateResult{SubscriptionsError: errExample}, true},
		{"imports err", projectsetup.ValidateResult{ImportsError: errExample}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.r.HasErrors(); got != tc.want {
				t.Errorf("HasErrors() = %v, want %v", got, tc.want)
			}
		})
	}
}

type sentinel struct{ msg string }

func (s sentinel) Error() string { return s.msg }

var errExample = sentinel{msg: "x"}

// TestValidateWithFS_FaceGrammar pins that `rela validate` checks the
// face NAME GRAMMAR, not just world structure (TKT-WAV8XP).
//
// The two halves live in different packages: the loader validates world
// structure, while the grammar is enforced by the compiler, because
// metamodel may not import entity under arch-lint. Every validation entry
// point therefore has to call both — and this is the command whose entire
// job is answering "is my schema valid?". Before the compiler call was
// added, `validate` reported "All configuration files are valid" on a
// schema that failed at startup for every other command, which is the
// worst possible direction for a pre-commit or CI gate.
func TestValidateWithFS_FaceGrammar(t *testing.T) {
	const schema = `version: "1.0"
entities:
  page:
    label: Page
    plural: pages
    id_prefix: "PAGE-"
    id_type: sequential
    properties:
      title: {type: string}
    faces:
      %s: {default: true}
      published: {}
`

	validateOver := func(t *testing.T, faceName string) *projectsetup.ValidateResult {
		t.Helper()
		fs := storage.NewMemFS()
		root := "/proj"
		if _, err := projectsetup.InitializeWithFS(root, fs); err != nil {
			t.Fatalf("init: %v", err)
		}
		body := fmt.Sprintf(schema, faceName)
		if err := fs.WriteFile(root+"/schema.yaml", []byte(body), 0o644); err != nil {
			t.Fatalf("write schema: %v", err)
		}
		result, err := projectsetup.ValidateWithFS(context.Background(), root, fs)
		if err != nil {
			t.Fatalf("ValidateWithFS: %v", err)
		}
		return result
	}

	t.Run("a legal face name validates", func(t *testing.T) {
		result := validateOver(t, "draft")
		if !result.MetamodelValid {
			t.Fatalf("MetamodelValid = false, err = %v", result.MetamodelError)
		}
	})

	t.Run("an illegal face name fails validation", func(t *testing.T) {
		// `Draft` is rejected by the grammar (no uppercase). The loader's
		// structural checks pass it; only the compiler catches it.
		result := validateOver(t, "Draft")
		if result.MetamodelValid {
			t.Fatal("validate must reject an invalid face name")
		}
		if !result.HasErrors() {
			t.Error("HasErrors() = false, want true")
		}
		if result.MetamodelError == nil {
			t.Fatal("MetamodelError must be set")
		}
		if !strings.Contains(result.MetamodelError.Error(), "Draft") {
			t.Errorf("error must name the offending face, got: %v", result.MetamodelError)
		}
	})
}

// noChannelTypes is a realtime configuration that declares no channel
// type, so every busy field or column names an unknown type.
type noChannelTypes struct{}

func (noChannelTypes) ChannelTypeNames() []string { return nil }
func (noChannelTypes) MessageType(string, string) (dataentryconfig.MessageFacts, bool) {
	return dataentryconfig.MessageFacts{}, false
}
func (noChannelTypes) BusyFacts(string) (dataentryconfig.BusyFacts, bool) {
	return dataentryconfig.BusyFacts{}, false
}

// TestCheckChannels pins that only a non-empty channels: section, a kanban
// busy field or a list busy column is checked, and that realtime off makes
// it a warning.
func TestCheckChannels(t *testing.T) {
	for _, data := range []string{
		"", "version: \"1.0\"\n", "channels: {}\n", "channels: [broken",
		"kanbans:\n  board:\n    card:\n      fields: [{ property: title }]\n",
	} {
		if projectsetup.HasRealtimePresentation([]byte(data)) {
			t.Errorf("HasRealtimePresentation(%q) = true", data)
		}
		if errs, warnings := projectsetup.CheckChannels([]byte(data), nil); errs != nil || warnings != nil {
			t.Errorf("CheckChannels(%q) = %v, %v", data, errs, warnings)
		}
	}
	for _, data := range []string{
		"channels:\n  room: {}\n",
		"kanbans:\n  board:\n    entity_type: ticket\n    card:\n      fields: [{ busy: run }]\n",
		// A list busy column alone (TKT-TU3XH4).
		"lists:\n  all:\n    entity_type: ticket\n    columns: [{ property: title }, { busy: run }]\n",
	} {
		if !projectsetup.HasRealtimePresentation([]byte(data)) {
			t.Fatalf("HasRealtimePresentation missed %q", data)
		}
		errs, warnings := projectsetup.CheckChannels([]byte(data), nil)
		if len(errs) != 0 || len(warnings) != 1 {
			t.Fatalf("realtime off, %q: errs %v, warnings %v", data, errs, warnings)
		}
	}
	// TKT-TU3XH4: a list busy column alone, with realtime on, is checked
	// and its unknown type is an error.
	list := "lists:\n  all:\n    entity_type: ticket\n    columns: [{ property: title }, { busy: nope }]\n"
	errs, _ := projectsetup.CheckChannels([]byte(list), noChannelTypes{})
	want := `list "all": column[1]: realtime.yaml declares no channel type "nope"`
	if len(errs) != 1 || errs[0] != want {
		t.Fatalf("CheckChannels(list) errs = %v, want [%s]", errs, want)
	}
}

// rela validate refuses data-entry.yaml syntax that rela-server refuses at
// load, and reports it as the same migration error (TKT-BDKE4K).
func TestValidateWithFS_DeprecatedDataEntry(t *testing.T) {
	t.Parallel()
	const list = "lists:\n  persons:\n    entity_type: person\n    columns:\n      - property: name\n        link: %s\n"
	tests := []struct {
		name       string
		dataEntry  string
		deprecated bool
	}{
		{"list column link true", fmt.Sprintf(list, "true"), true},
		{"view section link true", "views:\n  overview:\n    sections:\n      - source: self\n        link: true\n", true},
		{"list column link detail", fmt.Sprintf(list, "detail"), false},
	}
	// A view section with link: detail may still be invalid for other reasons;
	// it only must not count as deprecated.
	t.Run("view section link detail", func(t *testing.T) {
		t.Parallel()
		mm, err := metamodel.Parse([]byte("entities:\n  person:\n    label: Person\n    id_type: manual\n    properties:\n      name: {type: string}\n"))
		if err != nil {
			t.Fatal(err)
		}
		err = projectsetup.CheckDataEntry([]byte("views:\n  overview:\n    sections:\n      - source: self\n        link: detail\n"), mm)
		if migration.IsMigrationError(err) {
			t.Errorf("link: detail reported as deprecated: %v", err)
		}
	})
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fs := storage.NewMemFS()
			root := "/proj"
			if _, err := projectsetup.InitializeWithFS(root, fs); err != nil {
				t.Fatal(err)
			}
			write := func(name, body string) {
				t.Helper()
				if err := fs.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write("schema.yaml", "entities:\n  person:\n    label: Person\n    id_type: manual\n"+
				"    properties:\n      name: {type: string}\n")
			write("data-entry.yaml", tc.dataEntry)

			result, err := projectsetup.ValidateWithFS(context.Background(), root, fs)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.deprecated {
				if result.HasErrors() || !result.DataEntryValid {
					t.Fatalf("want valid, got data-entry error %v", result.DataEntryError)
				}
				return
			}
			if !migration.IsMigrationError(result.DataEntryError) {
				t.Fatalf("DataEntryError = %v, want a migration error", result.DataEntryError)
			}
			for _, want := range []string{"link: detail", "rela migrate"} {
				if !strings.Contains(result.DataEntryError.Error(), want) {
					t.Errorf("error %q does not contain %q", result.DataEntryError, want)
				}
			}
			if !result.HasErrors() || result.DataEntryValid {
				t.Errorf("HasErrors() = %v, DataEntryValid = %v; want true, false", result.HasErrors(), result.DataEntryValid)
			}
		})
	}
}

// TestCheckDataEntry_QuickEntryShortcut pins that the check Configure runs
// on a draft (TKT-24L1H36) rejects an OS-wide shortcut before it can be
// saved and registered by the desktop app.
func TestCheckDataEntry_QuickEntryShortcut(t *testing.T) {
	t.Parallel()
	mm, err := metamodel.Parse([]byte("entities:\n  todo:\n    label: Todo\n    id_type: manual\n    properties:\n      title: {type: string}\n"))
	if err != nil {
		t.Fatal(err)
	}
	const tmpl = "forms:\n  new_todo:\n    entity_type: todo\n    fields:\n      - property: title\n" +
		"ui:\n  deck:\n    quick_entry:\n      form: new_todo\n      shortcut: %s\n"
	if err = projectsetup.CheckDataEntry(fmt.Appendf(nil, tmpl, "CmdOrCtrl+Shift+Space"), mm); err != nil {
		t.Fatalf("valid shortcut refused: %v", err)
	}
	err = projectsetup.CheckDataEntry(fmt.Appendf(nil, tmpl, "Cmd+V"), mm)
	if err == nil || !strings.Contains(err.Error(), "Shift or Alt") {
		t.Fatalf("Cmd+V accepted or wrong error: %v", err)
	}
}

// TestMigrateDataEntry pins the in-memory migration Configure reads
// data-entry.yaml through (TKT-HTMV6G1).
func TestMigrateDataEntry(t *testing.T) {
	t.Parallel()
	out, applied, err := projectsetup.MigrateDataEntry([]byte("quick_entry: {form: f}\n"))
	if err != nil || !strings.Contains(string(out), "deck:") || strings.Join(applied, ",") != "ui-sections-to-ui-deck" {
		t.Fatalf("MigrateDataEntry = %q, %v, %v", out, applied, err)
	}
	if _, applied, err := projectsetup.MigrateDataEntry([]byte("ui: {deck: {}}\n")); err != nil || applied != nil {
		t.Fatalf("current layout: %v, %v", applied, err)
	}
}

func TestValidateWithFS_BrokenValidationRule(t *testing.T) {
	fs := storage.NewMemFS()
	root := "/proj"
	if _, err := projectsetup.InitializeWithFS(root, fs); err != nil {
		t.Fatalf("init: %v", err)
	}
	const schema = `version: "1.0"
entities:
  item:
    label: Item
    id_prefix: ITEM-
    id_type: sequential
    properties:
      title: {type: string}
validations:
  - name: needs-parent
    entity_type: item
    description: Items need a parent
    then: ["count_relations(entity, 'parent')>=1"]
`
	if err := fs.WriteFile(filepath.Join(root, "schema.yaml"), []byte(schema), 0o644); err != nil {
		t.Fatalf("write schema: %v", err)
	}
	result, err := projectsetup.ValidateWithFS(context.Background(), root, fs)
	if err != nil {
		t.Fatalf("ValidateWithFS: %v", err)
	}
	if result.MetamodelError == nil || !strings.Contains(result.MetamodelError.Error(), `validation "needs-parent"`) {
		t.Fatalf("MetamodelError = %v, want the broken rule named", result.MetamodelError)
	}
}

func TestValidateWithFS_TransformReadPaths(t *testing.T) {
	fs := storage.NewSafeFS(storage.NewOsFS())
	root := t.TempDir()
	if _, err := projectsetup.InitializeWithFS(root, fs); err != nil {
		t.Fatalf("init: %v", err)
	}
	schema := filepath.Join(root, "schema.yaml")
	data, err := os.ReadFile(schema)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, []byte(`
transforms:
  pdf:
    sandbox:
      read: [templates/pdf/]
    command: [pandoc, -H, "{project}/templates/pdf/header.tex", -o, "{out}", "{in}"]
    produces: application/pdf
`)...)
	if writeErr := os.WriteFile(schema, data, 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}

	result, err := projectsetup.ValidateWithFS(context.Background(), root, fs)
	if err != nil {
		t.Fatal(err)
	}
	if result.TransformsError == nil || !strings.Contains(result.TransformsError.Error(), `transform "pdf"`) {
		t.Fatalf("TransformsError = %v, want a missing-path error", result.TransformsError)
	}

	if mkErr := os.MkdirAll(filepath.Join(root, "templates", "pdf"), 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	result, err = projectsetup.ValidateWithFS(context.Background(), root, fs)
	if err != nil {
		t.Fatal(err)
	}
	if result.TransformsError != nil || result.HasErrors() {
		t.Errorf("TransformsError = %v, MetamodelError = %v", result.TransformsError, result.MetamodelError)
	}
}
