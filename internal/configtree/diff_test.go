package configtree

import (
	"reflect"
	"testing"
)

func TestDiff_ClassifiesEveryChange(t *testing.T) {
	cases := []struct {
		name          string
		file          File
		before, after string
		want          []Change
	}{
		{
			name:   "editable label change",
			file:   SchemaFile,
			before: "entities:\n  ticket:\n    label: Ticket\n",
			after:  "entities:\n  ticket:\n    label: Issue\n",
			want: []Change{{File: SchemaFile, Path: "entities.ticket.label", Ref: "entities.ticket.label",
				Kind: Changed, Class: Editable}},
		},
		{
			name:   "locked addition",
			file:   SchemaFile,
			before: "entities: {}\n",
			after:  "entities: {}\ntransforms:\n  pdf:\n    command: [pandoc]\n",
			want: []Change{{File: SchemaFile, Path: "transforms.pdf.command", Ref: "transforms.pdf.command",
				Kind: Added, Class: Locked}},
		},
		{
			name:   "protective removal",
			file:   DataEntryFile,
			before: "navigation:\n  - label: Admin\n    permission: admin\n",
			after:  "navigation: []\n",
			want: []Change{{File: DataEntryFile, Path: "navigation.0", Ref: "navigation.[label=Admin]",
				Kind: Removed, Class: Protective}},
		},
		{
			name:   "file without allowlist is locked",
			file:   "acl.yaml",
			before: "roles: {}\n",
			after:  "roles:\n  viewer:\n    read: [ticket]\n",
			want: []Change{{File: "acl.yaml", Path: "roles.viewer.read", Ref: "roles.viewer.read",
				Kind: Added, Class: Locked}},
		},
		{
			name:   "list item without identity is positional",
			file:   "acl.yaml",
			before: "rules: []\n",
			after:  "rules:\n  - when: x\n",
			want: []Change{{File: "acl.yaml", Path: "rules.0.when", Ref: "rules.[0].when",
				Kind: Added, Class: Locked}},
		},
		{
			name:   "no change",
			file:   SchemaFile,
			before: "entities:\n  ticket:\n    label: Ticket\n",
			after:  "entities:\n  ticket:\n    label: Ticket\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Diff(tc.file, readTree(t, []byte(tc.before)), readTree(t, []byte(tc.after)))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestDiff_FromNothingAddsEveryLeaf(t *testing.T) {
	after := readTree(t, []byte("entities:\n  ticket:\n    label: Ticket\n    properties:\n      title: {type: string}\n"))
	got := Diff(SchemaFile, nil, after)
	paths := make([]string, len(got))
	for i, c := range got {
		if c.Kind != Added {
			t.Errorf("%s: kind %s, want added", c.Path, c.Kind)
		}
		paths[i] = c.Path
	}
	want := []string{"entities.ticket.label", "entities.ticket.properties.title.type"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("paths %v, want %v", paths, want)
	}
}

func TestCheckEdit_KeepsOnlyNonEditable(t *testing.T) {
	before := readTree(t, []byte("entities:\n  ticket:\n    label: Ticket\n"))
	after := readTree(t, []byte("entities:\n  ticket:\n    label: Issue\ntransforms:\n  pdf:\n    command: [pandoc]\n"))
	got := CheckEdit(SchemaFile, before, after)
	want := []Violation{{File: SchemaFile, Path: "transforms.pdf.command", Change: "added"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
