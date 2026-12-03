package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/localproject"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
)

const notifySchema = `version: "1.0"
entities:
  taak:
    label: Taak
    plural: taken
    id_prefix: "TAAK-"
    id_type: sequential
    display_property: title
    properties:
      title:
        type: string
      status:
        type: string
`

const notifyYAML = `notifications:
  - id: open
    type: taak
    condition: "entity.status == 'open'"
badge:
  type: taak
  condition: "entity.status == 'open'"
`

// recorder collects what a notifier delivers and the badge it last set.
type recorder struct {
	mu        sync.Mutex
	delivered []string
	badgeSet  chan int
}

func (r *recorder) deliver(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.delivered = append(r.delivered, id)
}

func (r *recorder) setBadge(n int) { r.badgeSet <- n }

func (r *recorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.delivered...)
}

// waitBadge waits for the next badge update, which every evaluation ends in.
func waitBadge(t *testing.T, r *recorder) int {
	t.Helper()
	select {
	case n := <-r.badgeSet:
		return n
	case <-time.After(5 * time.Second):
		t.Fatal("no evaluation within 5s")
		return 0
	}
}

// openTest opens root as a local project and closes it with the test.
func openTest(t *testing.T, root string) *LocalBackend {
	t.Helper()
	p, err := openBackend(root, nil)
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
	_, err := openBackend(root, nil)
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

// Notices are evaluated as the desktop principal under a real ACL: a row
// that principal may not read gives no notice and is not counted in the
// badge.
func TestRunNotifier_HiddenRowGivesNoNotice(t *testing.T) {
	cases := []struct {
		name      string
		reads     string
		wantBadge int
		wantSent  int
	}{
		{name: "readable", reads: "[taak]", wantBadge: 2, wantSent: 1},
		{name: "hidden", reads: "[]", wantBadge: 0, wantSent: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("RELA_DATAENTRY_USER", "alice")
			root := t.TempDir()
			writeTestFile(t, root, "schema.yaml", notifySchema)
			writeTestFile(t, root, "desktop.yaml", notifyYAML)
			writeTestFile(t, root, "acl.yaml",
				"roles:\n  reader:\n    read: "+tc.reads+"\nassignments:\n  alice: reader\n")
			fsys, paths, err := localproject.DiscoverProject(root)
			require.NoError(t, err)
			svc, err := appbuild.New(appbuild.Config{FS: fsys, Paths: paths, Audit: desktopAudit, ScriptEngine: script.NewEngine()},
				appbuild.WithBackgroundAutomationJobs())
			require.NoError(t, err)
			t.Cleanup(func() { _ = svc.Close() })
			p := &LocalBackend{opened: root, fsys: fsys, paths: paths, svc: svc}
			ctx := context.Background()
			create := func(id string) {
				e := &entity.Entity{ID: id, Type: "taak", Properties: map[string]any{"title": id, "status": "open"}}
				require.NoError(t, svc.Store().CreateEntity(ctx, e))
			}
			create("TAAK-1")

			rec := &recorder{badgeSet: make(chan int, 16)}
			runCtx, cancel := context.WithCancel(ctx)
			done := make(chan error, 1)
			go func() {
				done <- p.RunNotifier(runCtx,
					func(n relaapp.Notice) { rec.deliver(n.EntityID) },
					func(n int) { rec.setBadge(n) })
			}()
			waitBadge(t, rec)
			create("TAAK-2")
			require.Equal(t, tc.wantBadge, waitBadge(t, rec))
			sent := rec.snapshot()
			require.Len(t, sent, tc.wantSent)
			cancel()
			require.NoError(t, <-done)
		})
	}
}
