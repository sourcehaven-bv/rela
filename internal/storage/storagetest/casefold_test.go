package storagetest_test

import (
	"io"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/storagetest"
)

func names(t *testing.T, fsys storage.FS, dir string) []string {
	t.Helper()
	entries, err := fsys.ReadDir(dir)
	require.NoError(t, err)
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// TestCaseInsensitiveFS pins the APFS rules the fake copies, measured on
// macOS with os.Rename and os.WriteFile.
func TestCaseInsensitiveFS(t *testing.T) {
	newFS := func(t *testing.T) *storagetest.CaseInsensitiveFS {
		t.Helper()
		c := storagetest.NewCaseInsensitiveFS(storage.NewMemFS())
		require.NoError(t, c.MkdirAll("/Dir/sub", 0o755))
		require.NoError(t, c.WriteFile("/Dir/REQ-a.md", []byte("a"), 0o644))
		return c
	}

	t.Run("lookups fold case", func(t *testing.T) {
		c := newFS(t)
		data, err := c.ReadFile("/dir/req-A.md")
		require.NoError(t, err)
		assert.Equal(t, "a", string(data))
		_, err = c.Stat("/DIR/REQ-A.md")
		require.NoError(t, err)
		r, err := c.Open("/dir/REQ-A.MD")
		require.NoError(t, err)
		got, err := io.ReadAll(r)
		require.NoError(t, err)
		require.NoError(t, r.Close())
		assert.Equal(t, "a", string(got))
		assert.Equal(t, []string{"REQ-a.md", "sub"}, names(t, c, "/dir"))
	})

	t.Run("write keeps the stored spelling", func(t *testing.T) {
		c := newFS(t)
		require.NoError(t, c.WriteFile("/Dir/REQ-A.md", []byte("b"), 0o644))
		assert.Equal(t, []string{"REQ-a.md", "sub"}, names(t, c, "/Dir"))
	})

	t.Run("rename to own case variant changes the spelling", func(t *testing.T) {
		c := newFS(t)
		require.NoError(t, c.Rename("/Dir/REQ-a.md", "/dir/REQ-A.md"))
		assert.Equal(t, []string{"REQ-A.md", "sub"}, names(t, c, "/Dir"))
		require.NoError(t, c.Rename("/Dir/REQ-A.md", "/Dir/REQ-A.md"))
		assert.Equal(t, []string{"REQ-A.md", "sub"}, names(t, c, "/Dir"))
	})

	t.Run("rename onto another entry keeps its spelling", func(t *testing.T) {
		c := newFS(t)
		require.NoError(t, c.WriteFile("/Dir/tmp", []byte("t"), 0o644))
		require.NoError(t, c.Rename("/Dir/tmp", "/Dir/REQ-A.md"))
		assert.Equal(t, []string{"REQ-a.md", "sub"}, names(t, c, "/Dir"))
		data, err := c.ReadFile("/Dir/REQ-a.md")
		require.NoError(t, err)
		assert.Equal(t, "t", string(data))
	})

	t.Run("remove and walk fold case", func(t *testing.T) {
		c := newFS(t)
		var walked []string
		require.NoError(t, c.Walk("/dir", func(p string, _ fs.DirEntry, err error) error {
			walked = append(walked, p)
			return err
		}))
		assert.Contains(t, walked, "/Dir/REQ-a.md")
		require.NoError(t, c.Remove("/dir/req-a.md"))
		assert.Equal(t, []string{"sub"}, names(t, c, "/Dir"))
		_, err := c.Getwd()
		require.NoError(t, err)
	})
}
