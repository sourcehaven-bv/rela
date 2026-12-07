package migration

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// runUISectionsMigration detects on src, then applies even when nothing
// was detected, and returns the document before and after the apply.
func runUISectionsMigration(t *testing.T, src string) (detected bool, before, after string) {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	m := &UISectionsToUIDeckMigration{}
	b, err := encodeNode(&doc)
	if err != nil {
		t.Fatal(err)
	}
	detected = m.Detect(&doc)
	if root := GetDocumentRoot(&doc); root != nil && root.Kind == yaml.MappingNode {
		if applyErr := m.Apply(&doc); applyErr != nil {
			t.Fatalf("apply: %v", applyErr)
		}
	}
	a, err := encodeNode(&doc)
	if err != nil {
		t.Fatal(err)
	}
	if m.Detect(&doc) {
		t.Errorf("still detected after apply:\n%s", a)
	}
	return detected, string(b), string(a)
}

func TestUISectionsToUIDeck(t *testing.T) {
	cases := []struct {
		name, in string
		detect   bool
		want     string
	}{
		{
			name:   "both keys",
			detect: true,
			in: `version: "1.0"
app:
  name: x
  about:
    version: "2026.11"
quick_entry:
  form: f
forms: {}
`,
			want: `version: "1.0"
app:
  name: x
ui:
  deck:
    quick_entry:
      form: f
    about:
      version: "2026.11"
forms: {}
`,
		},
		{
			name:   "about only goes last and empty app is removed",
			detect: true,
			in: `app:
  about:
    links: []
forms: {}
`,
			want: `forms: {}
ui:
  deck:
    about:
      links: []
`,
		},
		{
			name:   "merges into an existing ui.deck",
			detect: true,
			in: `ui:
  sail:
    x: 1
  deck:
    about:
      version: v
quick_entry:
  form: f
`,
			want: `ui:
  sail:
    x: 1
  deck:
    about:
      version: v
    quick_entry:
      form: f
`,
		},
		{
			name:   "null ui and null deck are filled",
			detect: true,
			in: `ui:
quick_entry: {form: f}
`,
			want: `ui:
  deck:
    quick_entry: {form: f}
`,
		},
		{
			name:   "an app that was already empty stays",
			detect: true,
			in: `app: {}
quick_entry: {form: f}
`,
			want: `app: {}
ui:
  deck:
    quick_entry: {form: f}
`,
		},
		{
			name:   "null sources are removed",
			detect: true,
			in: `quick_entry:
app:
  name: x
  about:
`,
			want: `app:
  name: x
`,
		},
		{
			name:   "conflict leaves both",
			detect: false,
			in: `quick_entry: {form: a}
app: {about: {version: a}}
ui: {deck: {quick_entry: {form: b}, about: {version: b}}}
`,
		},
		{
			name:   "one conflict, one move",
			detect: true,
			in: `quick_entry: {form: a}
app: {about: {version: a}}
ui: {deck: {quick_entry: {form: b}}}
`,
			want: `quick_entry: {form: a}
ui: {deck: {quick_entry: {form: b}, about: {version: a}}}
`,
		},
		{name: "ui not a map", detect: false, in: "quick_entry: {form: a}\nui: [x]\n"},
		{name: "ui.deck not a map", detect: false, in: "quick_entry: {form: a}\nui: {deck: 3}\n"},
		{name: "app not a map", detect: false, in: "app: [about]\n"},
		{name: "nothing to move", detect: false, in: "ui: {deck: {quick_entry: {form: a}}}\n"},
		{name: "empty document", detect: false, in: ""},
		{name: "not a mapping", detect: false, in: "- a\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			detected, before, after := runUISectionsMigration(t, tc.in)
			if detected != tc.detect {
				t.Fatalf("detected = %v, want %v", detected, tc.detect)
			}
			switch {
			case tc.detect && after != tc.want:
				t.Errorf("got:\n%s\nwant:\n%s", after, tc.want)
			case !tc.detect && after != before:
				t.Errorf("an undetected document changed:\n%s\nto:\n%s", before, after)
			}
		})
	}
}

func TestUISectionsToUIDeck_KeepsComments(t *testing.T) {
	detected, _, out := runUISectionsMigration(t, `# head
app:
  name: x
  # the About dialog
  about:
    version: v # inline
# quick entry for today
quick_entry:
  form: f
`)
	if !detected {
		t.Fatal("not detected")
	}
	for _, want := range []string{"# head", "# the About dialog", "# inline", "# quick entry for today"} {
		if !strings.Contains(out, want) {
			t.Errorf("comment %q lost:\n%s", want, out)
		}
	}
}

func TestUISectionsToUIDeck_Registered(t *testing.T) {
	m, err := MigrateBytes("data-entry.yaml", []byte("quick_entry: {form: f}\n"), FileTypeDataEntry, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(m.Data), "deck:") || len(m.Applied) != 1 ||
		m.Applied[0].Migration.Name() != "ui-sections-to-ui-deck" {

		t.Fatalf("MigrateBytes = %q, %v", m.Data, m.Applied)
	}
}

func TestUISectionsToUIDeck_ApplyRefusesEmptyDocument(t *testing.T) {
	if err := (&UISectionsToUIDeckMigration{}).Apply(&yaml.Node{}); err == nil {
		t.Error("Apply on an empty document = nil, want an error")
	}
}
