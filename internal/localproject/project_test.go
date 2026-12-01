package localproject

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSchema = `version: "1.0"
entities:
  doc:
    label: Document
    id_prefix: DOC
    id_type: sequential
    properties:
      title:
        type: string
        required: true
`

const testDataEntry = `app:
  name: Test
`

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

// openTest opens root as a local project and closes it with the test.
func openTest(t *testing.T, root string) *Project {
	t.Helper()
	p, err := Open(root, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// A load that fails after the services opened releases the database, so
// fixing the cause and opening again works.
func TestDatabaseProject_FailedLoadReleasesTheDatabase(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "schema.yaml", testSchema)
	writeTestFile(t, root, "data-entry.yaml", "app: [\n")
	_, err := Open(root, nil)
	require.Error(t, err)

	writeTestFile(t, root, "data-entry.yaml", testDataEntry)
	openTest(t, root)
}

// The desktop wires the same services onto the app as the server: a list's
// condition: narrows its rows instead of failing as "not compiled".
func TestDesktop_ListConditionApplies(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "schema.yaml", testSchema)
	writeTestFile(t, root, "data-entry.yaml", testDataEntry+`lists:
  first_only:
    entity_type: doc
    condition: "entity.title == 'First'"
`)
	writeTestFile(t, root, "entities/docs/DOC-1.md", "---\nid: DOC-1\ntype: doc\ntitle: First\n---\n")
	writeTestFile(t, root, "entities/docs/DOC-2.md", "---\nid: DOC-2\ntype: doc\ntitle: Second\n---\n")
	h := openTest(t, root).Handler(nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/docs?list_id=first_only", http.NoBody))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp struct {
		Data []struct{ ID string } `json:"data"`
	}
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	require.Len(t, resp.Data, 1, rec.Body.String())
	assert.Equal(t, "DOC-1", resp.Data[0].ID)
}

// An acl.yaml does not restrict the desktop user: a project with one that
// grants nothing still opens and serves its API, even with no OS user name
// to attribute requests to, which the ACL would refuse.
func TestDesktop_IgnoresACL(t *testing.T) {
	t.Setenv("USER", "")
	t.Setenv("RELA_DATAENTRY_USER", "")
	root := t.TempDir()
	writeTestFile(t, root, "schema.yaml", testSchema)
	writeTestFile(t, root, "data-entry.yaml", testDataEntry)
	writeTestFile(t, root, "acl.yaml", "roles:\n  nobody: {}\n")
	h := openTest(t, root).Handler(nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/_schema", http.NoBody))
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

// A project with a schema but no data-entry.yaml anywhere still asks for
// setup.
func TestDatabaseProject_NeedsSetupWithoutDataEntry(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "schema.yaml", testSchema)
	p := openTest(t, root)
	require.True(t, p.NeedsSetup())
	require.Nil(t, p.UIConfig())
}
