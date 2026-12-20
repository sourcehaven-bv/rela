package fsstore_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/internal/storage/storagetest"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/fsstore"
)

// caseDisk is a disk for the case-only rename tests: the case-insensitive
// fake, which fails on every OS with the old code, and a real directory,
// which is case-insensitive on a default macOS or Windows install.
type caseDisk struct {
	name string
	open func(t *testing.T) (storage.FS, string)
}

var caseDisks = []caseDisk{
	{"case-insensitive fake", func(*testing.T) (storage.FS, string) {
		return storage.NewSafeFS(storagetest.NewCaseInsensitiveFS(storage.NewMemFS())), "/"
	}},
	{"real directory", func(t *testing.T) (storage.FS, string) {
		t.Helper()
		return storage.NewSafeFS(storage.NewOsFS()), t.TempDir()
	}},
}

func openCaseStore(t *testing.T, fsys storage.FS, root string) *fsstore.FSStore {
	t.Helper()
	rooted, err := rooted.New(fsys, root)
	require.NoError(t, err)
	cfg := newConfig(storage.NewMemFS())
	cfg.FS = fsys
	cfg.Rooted = rooted
	s, err := fsstore.New(cfg)
	require.NoError(t, err)
	return s
}

// diskFiles lists the file names under root, relative to it.
func diskFiles(t *testing.T, fsys storage.FS, root string) []string {
	t.Helper()
	var out []string
	require.NoError(t, fsys.Walk(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		if !strings.HasPrefix(rel, ".rela/") {
			out = append(out, rel)
		}
		return nil
	}))
	slices.Sort(out)
	return out
}

// TestRenameFamily_CaseOnly_KeepsFiles pins BUG-XU5O0WO: a rename that
// changes only the case of an id must leave every file of the family on
// disk under the new spelling. The old code wrote the new name and then
// removed the old one, which on a case-insensitive disk is the same file.
func TestRenameFamily_CaseOnly_KeepsFiles(t *testing.T) {
	for _, disk := range caseDisks {
		t.Run(disk.name, func(t *testing.T) {
			ctx := context.Background()
			fsys, root := disk.open(t)
			s := openCaseStore(t, fsys, root)

			def := entity.New("REQ-a", "requirement")
			def.Properties["title"] = "Keep me"
			require.NoError(t, s.CreateEntity(ctx, def))
			draft := entity.New("REQ-a", "requirement")
			draft.Face = mustPtr(t, "draft")
			draft.Properties["title"] = "Draft"
			require.NoError(t, s.CreateEntity(ctx, draft))
			require.NoError(t, s.CreateEntity(ctx, entity.New("SOL-1", "solution")))
			for _, k := range []entity.RelationKey{
				{From: "SOL-1", Type: "implements", To: "REQ-a"},
				{From: "REQ-a", Type: "refines", To: "REQ-a"},
			} {
				_, err := s.CreateRelation(ctx, k, nil)
				require.NoError(t, err)
			}
			require.NoError(t, s.AttachFamilyFile(ctx, "REQ-a", "file", "a.txt", strings.NewReader("data")))

			_, err := s.RenameFamily(ctx, "REQ-a", "REQ-A")
			require.NoError(t, err)

			want := []string{
				"attachments/REQ-A/file/a.txt",
				"entities/requirements/REQ-A.md",
				"entities/requirements/REQ-A@draft.md",
				"entities/solutions/SOL-1.md",
				"relations/REQ-A--refines--REQ-A.md",
				"relations/SOL-1--implements--REQ-A.md",
			}
			assert.Equal(t, want, diskFiles(t, fsys, root))
			require.NoError(t, s.Close())

			s2 := openCaseStore(t, fsys, root)
			defer func() { require.NoError(t, s2.Close()) }()
			got, err := s2.GetEntity(ctx, entity.Ref{ID: "REQ-A"})
			require.NoError(t, err)
			assert.Equal(t, "Keep me", got.Properties["title"])
			_, err = s2.GetEntity(ctx, entity.Ref{ID: "REQ-A", Face: mustPtr(t, "draft")})
			require.NoError(t, err)
			_, err = s2.GetRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-A"})
			require.NoError(t, err)
		})
	}
}

// TestRenameFamily_OtherID_RemovesOldFiles keeps the ordinary rename
// honest on the same disks: the old names must be gone.
func TestRenameFamily_OtherID_RemovesOldFiles(t *testing.T) {
	for _, disk := range caseDisks {
		t.Run(disk.name, func(t *testing.T) {
			ctx := context.Background()
			fsys, root := disk.open(t)
			s := openCaseStore(t, fsys, root)
			defer func() { require.NoError(t, s.Close()) }()

			require.NoError(t, s.CreateEntity(ctx, entity.New("REQ-a", "requirement")))
			require.NoError(t, s.CreateEntity(ctx, entity.New("SOL-1", "solution")))
			_, err := s.CreateRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-a"}, nil)
			require.NoError(t, err)

			_, err = s.RenameFamily(ctx, "REQ-a", "REQ-b")
			require.NoError(t, err)
			assert.Equal(t, []string{
				"entities/requirements/REQ-b.md",
				"entities/solutions/SOL-1.md",
				"relations/SOL-1--implements--REQ-b.md",
			}, diskFiles(t, fsys, root))
		})
	}
}

// TestRenameFamily_SameID_KeepsFile pins that renaming an id to itself
// never removes the file it has just written.
func TestRenameFamily_SameID_KeepsFile(t *testing.T) {
	for _, disk := range caseDisks {
		t.Run(disk.name, func(t *testing.T) {
			ctx := context.Background()
			fsys, root := disk.open(t)
			s := openCaseStore(t, fsys, root)
			defer func() { require.NoError(t, s.Close()) }()

			require.NoError(t, s.CreateEntity(ctx, entity.New("REQ-a", "requirement")))
			_, err := s.RenameFamily(ctx, "REQ-a", "REQ-a")
			require.NoError(t, err)
			assert.Equal(t, []string{"entities/requirements/REQ-a.md"}, diskFiles(t, fsys, root))
		})
	}
}

// TestReplaceEntityFamily_CaseInsensitiveDisk pins that a conversion keeps
// its row on a case-insensitive disk: the target is another type
// directory, so the source remove never hits the target file.
func TestReplaceEntityFamily_CaseInsensitiveDisk(t *testing.T) {
	for _, disk := range caseDisks {
		t.Run(disk.name, func(t *testing.T) {
			ctx := context.Background()
			fsys, root := disk.open(t)
			s := openCaseStore(t, fsys, root)
			defer func() { require.NoError(t, s.Close()) }()

			require.NoError(t, s.CreateEntity(ctx, entity.New("REQ-a", "requirement")))
			converted := entity.New("REQ-a", "solution")
			require.NoError(t, s.ReplaceEntityFamily(ctx, "REQ-a", []store.FamilyReplacement{
				{SourceFace: entity.Face(""), Entity: converted},
			}))
			assert.Equal(t, []string{path.Join("entities", "solutions", "REQ-a.md")}, diskFiles(t, fsys, root))
		})
	}
}

// failWrites fails every WriteFile whose path contains substr.
type failWrites struct {
	storage.FS
	substr string
}

func (f failWrites) WriteFile(p string, data []byte, perm os.FileMode) error {
	if strings.Contains(p, f.substr) {
		return errors.New("simulated full disk")
	}
	return f.FS.WriteFile(p, data, perm)
}

// TestRenameFamily_CaseOnly_FailedWriteRenamesBack pins that a case-only
// rename whose rewrite fails leaves the file under its old name, where the
// index still finds it.
func TestRenameFamily_CaseOnly_FailedWriteRenamesBack(t *testing.T) {
	ctx := context.Background()
	inner := storagetest.NewCaseInsensitiveFS(storage.NewMemFS())
	s := openCaseStore(t, inner, "/")
	e := entity.New("REQ-a", "requirement")
	e.Properties["title"] = "Keep me"
	require.NoError(t, s.CreateEntity(ctx, e))
	require.NoError(t, s.Close())

	s = openCaseStore(t, failWrites{FS: inner, substr: "REQ-A"}, "/")
	defer func() { require.NoError(t, s.Close()) }()
	_, err := s.RenameFamily(ctx, "REQ-a", "REQ-A")
	require.Error(t, err)

	assert.Equal(t, []string{"entities/requirements/REQ-a.md"}, diskFiles(t, inner, "/"))
	got, err := s.GetEntity(ctx, entity.Ref{ID: "REQ-a"})
	require.NoError(t, err)
	assert.Equal(t, "Keep me", got.Properties["title"])
}
