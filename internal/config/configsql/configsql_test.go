package configsql_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/config"

	"github.com/Sourcehaven-BV/rela/internal/config/configsql"
	"github.com/Sourcehaven-BV/rela/internal/sqlitedb"
)

// The config.Loader conformance is DECLARED in configsql.go (var _ ...), not
// asserted here: this package may import config, so the compiler checks it
// directly and no test is needed to stand in for a type system.

// newLoader opens a database and returns a Loader over it.
//
// It goes through sqlitedb.Open rather than sql.Open because that is what
// creates the project_files table and stamps the schema version — owning the
// FILE is sqlitedb's job, while reading config out of it is this package's.
// Only the *sql.DB crosses the boundary.
func newLoader(t *testing.T) (*configsql.Loader, context.Context) {
	t.Helper()
	ctx := context.Background()
	conn, err := sqlitedb.Open(ctx, sqlitedb.Options{
		Path: filepath.Join(t.TempDir(), "cfg.db"),
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	l, err := configsql.New(conn.DB())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return l, ctx
}

func TestLoader_RoundTrip(t *testing.T) {
	l, ctx := newLoader(t)
	want := []byte("entity_types:\n  - ticket\n")

	if err := l.Put(ctx, "schema.yaml", want); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := l.Load(ctx, "schema.yaml")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("Load = %q, want %q", got, want)
	}

	// Put replaces rather than duplicating: config is loaded as a set.
	if putErr := l.Put(ctx, "schema.yaml", []byte("replaced")); putErr != nil {
		t.Fatalf("Put again: %v", putErr)
	}
	got, err = l.Load(ctx, "schema.yaml")
	if err != nil {
		t.Fatalf("Load after replace: %v", err)
	}
	if string(got) != "replaced" {
		t.Errorf("Load after replace = %q, want %q", got, "replaced")
	}
}

func TestLoader_MissingIsNotExist(t *testing.T) {
	l, ctx := newLoader(t)

	// A layered loader falls through to the next source on exactly this error
	// and nothing else, so a different one here would make a baked-in file
	// shadow the one on disk.
	if _, err := l.Load(ctx, "absent.yaml"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error %v is not fs.ErrNotExist-compatible", err)
	}
}

func TestLoader_List(t *testing.T) {
	l, ctx := newLoader(t)
	for _, p := range []string{
		"scripts/zeta.lua",
		"scripts/alpha.lua",
		"scripts/nested/deep.lua",
		"templates/other.md",
		"scriptsnotadir.yaml",
	} {
		if err := l.Put(ctx, p, []byte("x")); err != nil {
			t.Fatalf("Put %s: %v", p, err)
		}
	}

	got, err := l.List(ctx, "scripts")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	// Sorted, scoped to the directory, non-recursive — and "scriptsnotadir"
	// must not match, which a bare prefix comparison without the separator
	// would get wrong.
	want := []string{"alpha.lua", "zeta.lua"}
	if !slices.Equal(got, want) {
		t.Errorf("List = %v, want %v", got, want)
	}
}

func TestLoader_ListAbsentDirIsEmpty(t *testing.T) {
	l, ctx := newLoader(t)

	// A project with no scripts/ is ordinary, not an error — the same
	// asymmetry the filesystem loader has, and the one datamigration.LoadDir
	// relies on to tell "no migrations" from "unreadable migrations".
	got, err := l.List(ctx, "scripts")
	if err != nil {
		t.Fatalf("List of an absent directory: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("List = %v, want empty", got)
	}
}

func TestLoader_ListTreatsDirAsLiteral(t *testing.T) {
	l, ctx := newLoader(t)
	for _, p := range []string{"a_b/one.lua", "axb/two.lua"} {
		if err := l.Put(ctx, p, []byte("x")); err != nil {
			t.Fatalf("Put %s: %v", p, err)
		}
	}

	// A LIKE- or GLOB-based implementation would treat the caller's dir as a
	// pattern, so "a_b" would also match "axb" ('_' being LIKE's
	// single-character wildcard). The literal prefix comparison keeps a
	// directory name a directory name.
	got, err := l.List(ctx, "a_b")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if !slices.Equal(got, []string{"one.lua"}) {
		t.Errorf("List = %v, want [one.lua]; the directory must be matched literally", got)
	}
}

func TestLoader_Paths(t *testing.T) {
	l, ctx := newLoader(t)
	for _, p := range []string{"schema.yaml", "scripts/a.lua", "acl.yaml"} {
		if err := l.Put(ctx, p, []byte("x")); err != nil {
			t.Fatalf("Put %s: %v", p, err)
		}
	}

	got, err := l.Paths(ctx)
	if err != nil {
		t.Fatalf("Paths: %v", err)
	}
	want := []string{"acl.yaml", "schema.yaml", "scripts/a.lua"}
	if !slices.Equal(got, want) {
		t.Errorf("Paths = %v, want %v", got, want)
	}
}

func TestLoader_RejectsUnsafeNames(t *testing.T) {
	l, ctx := newLoader(t)

	// The two backends must accept and reject exactly the same set. A name
	// that works on disk but fails once baked in would break a project at
	// load time that was fine the day before.
	for _, tc := range []struct{ name, input string }{
		{"empty", ""},
		{"NUL", "a\x00b.yaml"},
		{"control character", "a\x1fb.yaml"},
		{"backslash", `sub\file.yaml`},
		{"absolute", "/secret.yaml"},
		{"parent traversal", "../secret.yaml"},
		{"embedded traversal", "sub/../../secret.yaml"},
		{"dot segment", "./file.yaml"},
		{"empty segment", "sub//file.yaml"},
		{"drive letter", "C:secret.yaml"},
		{"hidden file", ".env"},
		{"hidden directory", ".rela/secrets.yaml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := l.Load(ctx, tc.input); err == nil {
				t.Errorf("Load(%q) should be rejected", tc.input)
			}
			if _, err := l.List(ctx, tc.input); err == nil {
				t.Errorf("List(%q) should be rejected", tc.input)
			}
			if err := l.Put(ctx, tc.input, nil); err == nil {
				t.Errorf("Put(%q) should be rejected", tc.input)
			}
		})
	}
}

// Replace makes the given files the whole stored set, atomically: a name
// not in the new set is gone, and an invalid name changes nothing.
func TestLoader_Replace(t *testing.T) {
	l, ctx := newLoader(t)
	if err := l.Put(ctx, "scripts/old.lua", []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := l.Replace(ctx, map[string][]byte{
		"schema.yaml":     []byte("s"),
		"scripts/new.lua": []byte("n"),
	}); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	paths, err := l.Paths(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"schema.yaml", "scripts/new.lua"}; !slices.Equal(paths, want) {
		t.Fatalf("Paths = %v, want %v", paths, want)
	}

	if err := l.Replace(ctx, map[string][]byte{"ok.yaml": nil, "../bad": nil}); err == nil {
		t.Fatal("Replace accepted a traversal name")
	}
	if after, _ := l.Paths(ctx); !slices.Equal(after, paths) {
		t.Fatalf("a rejected Replace changed the set: %v", after)
	}
}

func TestLoader_StatAndDirs(t *testing.T) {
	l, ctx := newLoader(t)
	for name, body := range map[string]string{
		"apps/b/index.html":  "b",
		"apps/a/index.html":  "aa",
		"apps/a/sub/x.js":    "x",
		"apps/top.txt":       "t",
		"custom/theme.css":   "css",
		"appsx/c/index.html": "c",
	} {
		if err := l.Put(ctx, name, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}

	info, err := l.Stat(ctx, "apps/a/index.html")
	if err != nil || info.Size() != 2 || info.Name() != "index.html" || info.IsDir() || info.ModTime().IsZero() {
		t.Fatalf("Stat = %+v, %v", info, err)
	}
	if _, absentErr := l.Stat(ctx, "apps/absent"); !errors.Is(absentErr, fs.ErrNotExist) {
		t.Fatalf("Stat(absent) err = %v, want ErrNotExist", absentErr)
	}
	if _, travErr := l.Stat(ctx, "../x"); travErr == nil {
		t.Fatal("Stat accepted a traversal name")
	}

	dirs, err := l.Dirs(ctx, "apps")
	if err != nil || !slices.Equal(dirs, []string{"a", "b"}) {
		t.Fatalf("Dirs(apps) = %v, %v; want [a b]", dirs, err)
	}
	if absent, absentErr := l.Dirs(ctx, "absent"); absentErr != nil || len(absent) != 0 {
		t.Fatalf("Dirs(absent) = %v, %v", absent, absentErr)
	}
	if _, travErr := l.Dirs(ctx, "../x"); travErr == nil {
		t.Fatal("Dirs accepted a traversal name")
	}
}

// A directory name with non-ASCII characters lists its files and
// subdirectories: the prefix is compared as bytes, not characters.
func TestLoader_ListNonASCIIDirectory(t *testing.T) {
	l, ctx := newLoader(t)
	for _, name := range []string{"apps/café/index.html", "apps/café/sub/x.js"} {
		if err := l.Put(ctx, name, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if files, err := l.List(ctx, "apps/café"); err != nil || len(files) != 1 || files[0] != "index.html" {
		t.Fatalf("List = %v, %v; want [index.html]", files, err)
	}
	if dirs, err := l.Dirs(ctx, "apps/café"); err != nil || len(dirs) != 1 || dirs[0] != "sub" {
		t.Fatalf("Dirs = %v, %v; want [sub]", dirs, err)
	}
}

func TestLoader_Delete(t *testing.T) {
	l, ctx := newLoader(t)
	if err := l.Put(ctx, "schema.yaml", []byte("x")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := l.Delete(ctx, "schema.yaml"); err != nil {
			t.Fatalf("Delete: %v", err)
		}
	}
	if _, err := l.Load(ctx, "schema.yaml"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Load after Delete = %v, want ErrNotExist", err)
	}
	if err := l.Delete(ctx, "../x"); err == nil {
		t.Fatal("Delete accepted a traversal")
	}
}

func TestLoader_RenamedFile(t *testing.T) {
	l, ctx := newLoader(t)
	if err := l.Put(ctx, "data-entry.yaml", []byte("x: 1\n")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if _, err := l.Load(ctx, "app.yaml"); !errors.Is(err, config.ErrRenamedFile) {
		t.Errorf("err = %v, want config.ErrRenamedFile", err)
	}
}

// TestLoader_Rename pins that a rename moves the stored file, never
// replaces a stored target, reports a missing source, and refuses an
// invalid path.
func TestLoader_Rename(t *testing.T) {
	for _, tc := range []struct {
		name     string
		stored   map[string]string
		from, to string
		wantErr  error
		wantApp  string
	}{
		{"moves", map[string]string{"data-entry.yaml": "old"}, "data-entry.yaml", "app.yaml", nil, "old"},
		{"missing source", nil, "data-entry.yaml", "app.yaml", configsql.ErrNotStored, ""},
		{"stored target kept", map[string]string{"data-entry.yaml": "old", "app.yaml": "new"},
			"data-entry.yaml", "app.yaml", configsql.ErrStoredExists, "new"},
		{"invalid from", nil, "../x", "app.yaml", errAny, ""},
		{"invalid to", map[string]string{"data-entry.yaml": "old"}, "data-entry.yaml", "/abs", errAny, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, ctx := newLoader(t)
			for name, content := range tc.stored {
				if err := l.Put(ctx, name, []byte(content)); err != nil {
					t.Fatal(err)
				}
			}
			err := l.Rename(ctx, tc.from, tc.to)
			switch {
			case tc.wantErr == nil && err != nil:
				t.Fatalf("Rename: %v", err)
			case errors.Is(tc.wantErr, errAny) && err == nil:
				t.Fatal("an invalid path was accepted")
			case tc.wantErr != nil && !errors.Is(tc.wantErr, errAny) && !errors.Is(err, tc.wantErr):
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantApp != "" {
				if got, err := l.Load(ctx, "app.yaml"); err != nil || string(got) != tc.wantApp {
					t.Errorf("app.yaml = %q, %v; want %q", got, err, tc.wantApp)
				}
			}
		})
	}
}

// errAny marks a case that only needs some error.
var errAny = errors.New("any error")

// TestLoader_StoredOldName pins that a database storing only the old name is
// refused with [config.ErrRenamedStored], which still matches
// [config.ErrRenamedFile].
func TestLoader_StoredOldName(t *testing.T) {
	l, ctx := newLoader(t)
	if err := l.Put(ctx, "data-entry.yaml", []byte("old")); err != nil {
		t.Fatal(err)
	}
	_, err := l.Load(ctx, "app.yaml")
	if !errors.Is(err, config.ErrRenamedStored) || !errors.Is(err, config.ErrRenamedFile) {
		t.Fatalf("err = %v, want config.ErrRenamedStored", err)
	}
}

// TestLoader_RenameReadError pins that a failed check after an unchanged
// row is reported, not taken for a missing source.
func TestLoader_RenameReadError(t *testing.T) {
	l, ctx := newLoader(t)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	err := l.Rename(cancelled, "data-entry.yaml", "app.yaml")
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want a read error", err)
	}
}
