//go:build !postgres

package relaserver

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/configtree"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
)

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

// snapshotSchema reads the Configure snapshot and returns its version and
// schema tree.
func snapshotSchema(t *testing.T, srv *server) (string, *configtree.Map) {
	t.Helper()
	rec := call(t, srv, "ada", http.MethodGet, httpapi.ConfigurePath, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var snap struct {
		Version string          `json:"version"`
		Schema  json.RawMessage `json:"schema"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &snap))
	tree, err := configtree.UnmarshalTree(snap.Schema)
	require.NoError(t, err)
	return snap.Version, tree.(*configtree.Map)
}

func taskProperties(t *testing.T, schema *configtree.Map) *configtree.Map {
	t.Helper()
	ents, _ := schema.Get("entities")
	task, _ := ents.(*configtree.Map).Get("task")
	props, _ := task.(*configtree.Map).Get("properties")
	return props.(*configtree.Map)
}

func mapOf(kv ...any) *configtree.Map {
	m := &configtree.Map{}
	for i := 0; i < len(kv); i += 2 {
		m.Set(kv[i].(string), kv[i+1])
	}
	return m
}
