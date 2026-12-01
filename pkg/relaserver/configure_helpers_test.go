//go:build !postgres

package relaserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/configedit"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
)

const cfgSchema = `version: "1.0"
types:
  status:
    values: [open, doing, done]
entities:
  task:
    label: Task
    id_prefix: TSK
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      notes:
        type: string
      state:
        type: status
`

const cfgDataEntry = `app:
  name: Tasks
`

const cfgACL = `roles:
  admin:
    read: [task]
    write: [task]
    permissions: [config:edit]
  viewer:
    read: [task]
assignments:
  ada: admin
  bob: viewer
`

func waitRetired(t *testing.T, srv *server) {
	t.Helper()
	srv.mu.Lock()
	done := srv.retiring
	srv.mu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(drainLimit + 5*time.Second):
		t.Fatal("the replaced generation was not retired")
	}
}

func call(t *testing.T, srv *server, user, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = srv.addr
	req.Header.Set("Origin", "http://"+srv.addr)
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("X-User", user)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

// snapshotSchema reads the Configure snapshot and returns its version and
// schema tree.
func snapshotSchema(t *testing.T, srv *server) (string, *configedit.Map) {
	t.Helper()
	rec := call(t, srv, "ada", http.MethodGet, httpapi.ConfigurePath, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var snap struct {
		Version string          `json:"version"`
		Schema  json.RawMessage `json:"schema"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &snap))
	tree, err := configedit.UnmarshalTree(snap.Schema)
	require.NoError(t, err)
	return snap.Version, tree.(*configedit.Map)
}

func taskProperties(t *testing.T, schema *configedit.Map) *configedit.Map {
	t.Helper()
	ents, _ := schema.Get("entities")
	task, _ := ents.(*configedit.Map).Get("task")
	props, _ := task.(*configedit.Map).Get("properties")
	return props.(*configedit.Map)
}

func mapOf(kv ...any) *configedit.Map {
	m := &configedit.Map{}
	for i := 0; i < len(kv); i += 2 {
		m.Set(kv[i].(string), kv[i+1])
	}
	return m
}
