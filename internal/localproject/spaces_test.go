package localproject

import (
	"context"
	"errors"
	"io/fs"
	"testing"
)

type fakeLoader map[string]string

func (f fakeLoader) Load(_ context.Context, name string) ([]byte, error) {
	if v, ok := f[name]; ok {
		return []byte(v), nil
	}
	return nil, fs.ErrNotExist
}

type failingLoader struct{}

func (failingLoader) Load(context.Context, string) ([]byte, error) { return nil, errors.New("boom") }

func TestProjectSpaces(t *testing.T) {
	tests := []struct {
		name   string
		loader ConfigLoader
		want   []Space
	}{
		{name: "no loader", loader: nil},
		{name: "no file", loader: fakeLoader{}},
		{name: "read error", loader: failingLoader{}},
		{name: "bad yaml", loader: fakeLoader{"data-entry.yaml": "spaces: ["}},
		{
			name:   "spaces in order, unnamed dropped",
			loader: fakeLoader{"data-entry.yaml": "spaces:\n  - id: a\n    label: Alpha\n  - label: none\n  - id: b\n"},
			want:   []Space{{ID: "a", Label: "Alpha"}, {ID: "b"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Spaces(context.Background(), tc.loader)
			if len(got) != len(tc.want) {
				t.Fatalf("spaces = %+v; want %+v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("spaces[%d] = %+v; want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}
