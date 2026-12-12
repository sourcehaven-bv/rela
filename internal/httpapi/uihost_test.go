package httpapi

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/rootfs"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

func TestUIHost_PermSettingsEditMatchesACL(t *testing.T) {
	if uihost.PermSettingsEdit != acl.PermSettingsEdit {
		t.Errorf("uihost.PermSettingsEdit = %q, acl.PermSettingsEdit = %q", uihost.PermSettingsEdit, acl.PermSettingsEdit)
	}
}

// mapAssets serves a fstest.MapFS as ProjectAssets and records every name read.
type mapAssets struct {
	fs    fstest.MapFS
	names *[]string
}

func (m mapAssets) Load(_ context.Context, name string) ([]byte, error) { return m.fs.ReadFile(name) }
func (m mapAssets) Dirs(context.Context, string) ([]string, error)      { return nil, nil }
func (m mapAssets) Open(_ context.Context, name string) (fs.File, error) {
	*m.names = append(*m.names, name)
	return m.fs.Open(name)
}
func (m mapAssets) Stat(_ context.Context, name string) (fs.FileInfo, error) {
	*m.names = append(*m.names, name)
	return m.fs.Stat(name)
}

// TestCustomFiles_RootedAtCustom pins that Host.Files reads only under
// custom/ and refuses a name that is not a valid fs path before the read.
func TestCustomFiles_RootedAtCustom(t *testing.T) {
	var names []string
	files := customFiles{mapAssets{fs: fstest.MapFS{
		"custom/a.css": {Data: []byte("a")},
		"schema.yaml":  {Data: []byte("secret")},
	}, names: &names}}
	ctx := context.Background()
	f, err := files.Open(ctx, "a.css")
	if err != nil {
		t.Fatalf("Open(a.css) = %v", err)
	}
	_ = f.Close()
	if _, err := files.Stat(ctx, "a.css"); err != nil {
		t.Fatalf("Stat(a.css) = %v", err)
	}
	for _, name := range []string{"../schema.yaml", "/schema.yaml", ".", "", "a/../../schema.yaml", ".env", "fonts/.hidden/x.woff2"} {
		if _, err := files.Open(ctx, name); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("Open(%q) = %v, want a refusal", name, err)
		}
		if _, err := files.Stat(ctx, name); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("Stat(%q) = %v, want a refusal", name, err)
		}
	}
	for _, n := range names {
		if n != "custom/a.css" {
			t.Errorf("read %q, want only names under custom/", n)
		}
	}
}

func TestSchemaSummary(t *testing.T) {
	meta, err := metamodel.Parse([]byte(`version: "1"
types:
  level:
    base: enum
    values: [low, high]
entities:
  ticket:
    label: Ticket
    id_prefix: TKT
    properties:
      status: {type: enum, values: [open, closed]}
      level: {type: level}
  feature:
    label: Feature
    id_prefix: FEAT
    properties:
      status: {type: enum, values: [open, shipped, shipped]}
relations:
  tracked-by:
    label: tracked by
    from: [ticket]
    to: [feature, ticket]
`))
	if err != nil {
		t.Fatal(err)
	}
	got := schemaSummary(meta)
	if !slices.Equal(got.EntityTypes, []string{"feature", "ticket"}) {
		t.Errorf("EntityTypes = %v", got.EntityTypes)
	}
	names := make([]string, 0, len(got.Properties))
	for _, p := range got.Properties {
		names = append(names, p.Name)
	}
	if want := []string{"level", "status"}; !slices.Equal(names, want) {
		t.Errorf("property order = %v, want %v", names, want)
	}
	byName := map[string]uihost.PropertySummary{}
	for _, p := range got.Properties {
		byName[p.Name] = p
	}
	if v := byName["status"].Values; len(v) != 3 || !slices.Contains(v, "shipped") || !slices.Contains(v, "closed") {
		t.Errorf("status values = %v, want open, closed and shipped merged", v)
	}
	if v := byName["level"].Values; !slices.Equal(v, []string{"low", "high"}) {
		t.Errorf("level values = %v, want the custom type's", v)
	}
	if len(got.Relations) != 1 || got.Relations[0].Label != "tracked by" ||
		!slices.Equal(got.Relations[0].TargetTypes, []string{"feature", "ticket"}) {

		t.Errorf("Relations = %+v", got.Relations)
	}
}

// TestCustomFiles_RefusesEscapingSymlink pins that Host.Files over the real
// rooted project filesystem refuses a custom/ entry that is a symlink out of
// the project, for both Open and Stat.
func TestCustomFiles_RefusesEscapingSymlink(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.css")
	if err := os.WriteFile(secret, []byte("TOPSECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "custom"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(root, "custom", "leak.css")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	files := customFiles{rootfs.New(root)}
	ctx := context.Background()
	if f, err := files.Open(ctx, "leak.css"); err == nil {
		_ = f.Close()
		t.Error("Open followed a symlink out of the project")
	}
	if _, err := files.Stat(ctx, "leak.css"); err == nil {
		t.Error("Stat followed a symlink out of the project")
	}
}

// TestStreamKey pins Host.StreamKey: the stamped user for a context that
// passed the /api/ edge, one shared key for every caller without a named
// user, and a refusal without the edge or the stashed principal.
func TestStreamKey(t *testing.T) {
	stashed := func(p principal.Principal) context.Context {
		return context.WithValue(context.Background(), replayPrincipalKey{}, p)
	}
	edge := func(ctx context.Context) context.Context { return withAPIEdge(ctx, nowFunc(), false) }
	tests := []struct {
		name string
		ctx  func() context.Context
		want string
	}{
		{"named", func() context.Context {
			return edge(stashed(principal.Principal{User: "alice", Tool: principal.ToolHalyard}))
		}, "user:alice"},
		{"unknown", func() context.Context { return edge(stashed(principal.Principal{User: principal.Unknown})) },
			anonymousStreamKey},
		{"empty", func() context.Context { return edge(stashed(principal.Principal{})) }, anonymousStreamKey},
		{"no edge", func() context.Context { return stashed(principal.Principal{User: "alice"}) }, ""},
		{"no principal", func() context.Context { return edge(context.Background()) }, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := streamKey(tc.ctx())
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Errorf("streamKey = %q %v, want %q", got, err, tc.want)
			}
		})
	}
}
