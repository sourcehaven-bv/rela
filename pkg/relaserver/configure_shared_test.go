//go:build memorybackend || sqlite

package relaserver

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/configedit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
)

// sharedConfigServer starts a --config-editing server over dir, whose
// project files the caller has written, and creates one task.
func sharedConfigServer(t *testing.T, dir string) (srv *server, taskID string) {
	t.Helper()
	f := &serverFlags{
		projectDir: dir, bind: "127.0.0.1", port: "8080",
		principalHeader: "X-User", jwtHeader: "X-Auth-Assertion", configEditing: true,
	}
	svc, err := discoverProject(f)
	require.NoError(t, err)
	srv, err = newServer(context.Background(), f, svc, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		g := srv.cur.Load()
		waitRetired(t, srv)
		g.haltScheduler()
		g.app.StopWatching()
		g.svc.CloseAssembly()
		_ = svc.Close()
	})
	return srv, createTask(t, srv, map[string]any{"title": "First", "notes": "hello", "state": "doing"})
}

func createTask(t *testing.T, srv *server, props map[string]any) string {
	t.Helper()
	rec := call(t, srv, "ada", http.MethodPost, "/api/v1/tasks", map[string]any{
		"properties": props,
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var e struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &e))
	require.NotEmpty(t, e.ID)
	return e.ID
}

var sharedACL = strings.Replace(cfgACL, "    write: [task]", "    create: [task]\n    write: [task]", 1)

func writeProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
	}
	return dir
}

func diskProject(t *testing.T) string {
	t.Helper()
	return writeProject(t, map[string]string{
		"schema.yaml": cfgSchema, "data-entry.yaml": cfgDataEntry, "acl.yaml": sharedACL,
	})
}

// renameNotes saves a draft that renames task.notes to remarks.
func renameNotes(t *testing.T, srv *server) configedit.Result {
	t.Helper()
	version, schema := snapshotSchema(t, srv)
	props := taskProperties(t, schema)
	for i, k := range props.Keys {
		if k == "notes" {
			props.Keys[i] = "remarks"
		}
	}
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	rec := call(t, srv, "ada", http.MethodPost, httpapi.ConfigurePath+"/save", configedit.Draft{
		BaseVersion: version, Schema: raw,
		Renames: []configedit.Rename{{EntityType: "task", From: "notes", To: "remarks"}},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var res configedit.Result
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
	require.True(t, res.Saved)
	require.False(t, res.Incomplete)
	require.NotNil(t, res.Migration)
	return res
}

func TestConfigureShared_SaveMigratesAndReloads(t *testing.T) {
	srv, id := sharedConfigServer(t, diskProject(t))
	first := srv.cur.Load()

	res := renameNotes(t, srv)

	next := srv.cur.Load()
	require.NotSame(t, first, next)
	require.True(t, first.retired.Load())
	require.Contains(t, next.svc.Meta().Entities["task"].Properties, "remarks")
	e, err := next.svc.Store().GetEntity(context.Background(), entity.Ref{ID: id})
	require.NoError(t, err)
	require.Equal(t, "hello", e.Properties["remarks"])
	require.NotContains(t, e.Properties, "notes")

	st, err := next.svc.MigState().Load(context.Background())
	require.NoError(t, err)
	require.Contains(t, st.AppliedNames(), res.Migration.File)

	waitRetired(t, srv)
	createTask(t, srv, map[string]any{"title": "After the save", "remarks": "x"})

	version, schema := snapshotSchema(t, srv)
	taskProperties(t, schema).Set("due", mapOf("type", "date"))
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	rec := call(t, srv, "ada", http.MethodPost, httpapi.ConfigurePath+"/save",
		configedit.Draft{BaseVersion: version, Schema: raw})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, srv.cur.Load().svc.Meta().Entities["task"].Properties, "due")
}

func TestConfigureShared_StaleVersionConflicts(t *testing.T) {
	srv, _ := sharedConfigServer(t, diskProject(t))
	version, schema := snapshotSchema(t, srv)
	renameNotes(t, srv)

	taskProperties(t, schema).Set("due", mapOf("type", "date"))
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	rec := call(t, srv, "ada", http.MethodPost, httpapi.ConfigurePath+"/save",
		configedit.Draft{BaseVersion: version, Schema: raw})
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
}

func TestConfigureShared_RefusedSaveKeepsStoreOpen(t *testing.T) {
	srv, id := sharedConfigServer(t, diskProject(t))
	first := srv.cur.Load()
	version, schema := snapshotSchema(t, srv)
	taskProperties(t, schema).Set("broken", mapOf("type", "no-such-type"))
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	rec := call(t, srv, "ada", http.MethodPost, httpapi.ConfigurePath+"/save",
		configedit.Draft{BaseVersion: version, Schema: raw})
	require.GreaterOrEqual(t, rec.Code, 400, rec.Body.String())
	require.Same(t, first, srv.cur.Load())

	createTask(t, srv, map[string]any{"title": "Still writable"})
	_, err = first.svc.Store().GetEntity(context.Background(), entity.Ref{ID: id})
	require.NoError(t, err)
}

func TestConfigureShared_GateUnchanged(t *testing.T) {
	srv, _ := sharedConfigServer(t, diskProject(t))
	rec := call(t, srv, "bob", http.MethodGet, httpapi.ConfigurePath, nil)
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())

	version, schema := snapshotSchema(t, srv)
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	rec = call(t, srv, "bob", http.MethodPost, httpapi.ConfigurePath+"/save",
		configedit.Draft{BaseVersion: version, Schema: raw})
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
}
