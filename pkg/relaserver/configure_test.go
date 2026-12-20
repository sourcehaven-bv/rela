//go:build !postgres && !memorybackend && !sqlite

package relaserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/configedit"
	"github.com/Sourcehaven-BV/rela/internal/configtree"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
)

const cfgTask = `---
id: TSK-001
type: task
title: First
notes: hello
state: doing
---
`

// newConfigProject writes a project the Configure space can edit and
// returns its directory.
func newConfigProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"schema.yaml":               cfgSchema,
		"app.yaml":                  cfgDataEntry,
		"acl.yaml":                  cfgACL,
		"entities/tasks/TSK-001.md": cfgTask,
	} {
		p := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}
	return dir
}

// configServer starts a server over a fresh project with --config-editing.
func configServer(t *testing.T) (srv *server, dir string) {
	t.Helper()
	return configServerACL(t, cfgACL)
}

// configServerACL is configServer with acl as the project's acl.yaml.
func configServerACL(t *testing.T, acl string) (srv *server, dir string) {
	t.Helper()
	dir = newConfigProject(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "acl.yaml"), []byte(acl), 0o644))
	return startConfigServer(t, dir), dir
}

// startConfigServer starts a server with --config-editing over the
// project in dir and closes it when the test ends.
func startConfigServer(t *testing.T, dir string) *server {
	t.Helper()
	f := &serverFlags{
		projectDir: dir, bind: "127.0.0.1", port: "8080",
		principalHeader: "X-User", jwtHeader: "X-Auth-Assertion", configEditing: true,
	}
	svc, err := discoverProject(f)
	require.NoError(t, err)
	srv, err := newServer(context.Background(), f, svc, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		g := srv.cur.Load()
		waitRetired(t, srv)
		g.haltScheduler()
		g.app.StopWatching()
		_ = g.svc.Close()
	})
	return srv
}

func TestConfigure_Gate(t *testing.T) {
	srv, _ := configServer(t)
	// No user: the ACL middleware answers 401 before the Configure gate
	// runs (BUG-C8DHGF).
	for user, want := range map[string]int{
		"bob": http.StatusForbidden, "": http.StatusUnauthorized, "ada": http.StatusOK,
	} {
		rec := call(t, srv, user, http.MethodGet, httpapi.ConfigurePath, nil)
		require.Equal(t, want, rec.Code, "user %q: %s", user, rec.Body.String())
	}
}

// TestConfigure_RenameSwitchesServer saves a property rename through the
// real wiring: the migration runs, the server switches to the new schema
// without a restart, and the old generation is retired and closed.
func TestConfigure_RenameSwitchesServer(t *testing.T) {
	srv, dir := configServer(t)
	first := srv.cur.Load()

	version, schema := snapshotSchema(t, srv)
	props := taskProperties(t, schema)
	for i, k := range props.Keys {
		if k == "notes" {
			props.Keys[i] = "remarks"
		}
	}
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	draft := configedit.Draft{
		BaseVersion: version, Schema: raw,
		Renames: []configedit.Rename{{EntityType: "task", From: "notes", To: "remarks"}},
	}
	rec := call(t, srv, "ada", http.MethodPost, httpapi.ConfigurePath+"/save", draft)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var res configedit.Result
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
	require.True(t, res.Saved)
	require.False(t, res.Incomplete)
	require.NotNil(t, res.Migration)

	next := srv.cur.Load()
	require.NotSame(t, first, next, "the save switched generations")
	require.True(t, first.retired.Load())
	_, ok := next.svc.Meta().Entities["task"].Properties["remarks"]
	require.True(t, ok, "the new generation serves the new schema")

	e, err := next.svc.Store().GetEntity(context.Background(), entity.Ref{ID: "TSK-001"})
	require.NoError(t, err)
	require.Equal(t, "hello", e.Properties["remarks"])
	require.NotContains(t, e.Properties, "notes")

	applied, err := os.ReadFile(filepath.Join(dir, "migrations", "applied.json"))
	require.NoError(t, err)
	require.Contains(t, string(applied), res.Migration.File)

	// The service outlives the rebuild: a second save goes through the new
	// generation.
	version, schema = snapshotSchema(t, srv)
	taskProperties(t, schema).Set("due", mapOf("type", "date"))
	raw, err = json.Marshal(schema)
	require.NoError(t, err)
	rec = call(t, srv, "ada", http.MethodPost, httpapi.ConfigurePath+"/save",
		configedit.Draft{BaseVersion: version, Schema: raw})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.True(t, next.retired.Load())

	waitRetired(t, srv)
	require.Zero(t, first.inflight.Load())
}

// TestConfigure_KeepsProposals pins that a save, which opens the store again,
// keeps the proposal store of the serving generation. A new one would forget
// the held ids until the next restart.
func TestConfigure_KeepsProposals(t *testing.T) {
	srv, _ := configServer(t)
	first := srv.cur.Load()
	kept := appbuild.ProposalStore(first.svc)
	require.NotNil(t, kept)

	version, schema := snapshotSchema(t, srv)
	taskProperties(t, schema).Set("due", mapOf("type", "date"))
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	rec := call(t, srv, "ada", http.MethodPost, httpapi.ConfigurePath+"/save",
		configedit.Draft{BaseVersion: version, Schema: raw})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	next := srv.cur.Load()
	require.NotSame(t, first, next)
	require.Same(t, kept, appbuild.ProposalStore(next.svc))
	waitRetired(t, srv)
}

func TestValidateConfigEditing(t *testing.T) {
	withACL := newConfigProject(t)
	noACL := newConfigProject(t)
	require.NoError(t, os.Remove(filepath.Join(noACL, "acl.yaml")))

	cases := []struct {
		name    string
		dir     string
		flags   serverFlags
		envUser string
		wantErr string
	}{
		{name: "header identity", dir: withACL, flags: serverFlags{principalHeader: "X-User"}},
		{name: "env identity", dir: withACL, flags: serverFlags{bind: "127.0.0.1"}, envUser: "ada"},
		// RELA_DEV_USER verifies nobody, so it must not reach the network.
		{name: "env identity beyond loopback", dir: withACL, flags: serverFlags{bind: "0.0.0.0"}, envUser: "ada",
			wantErr: "not a verified identity"},
		{name: "header identity beyond loopback", dir: withACL,
			flags: serverFlags{bind: "0.0.0.0", principalHeader: "X-User"}},
		{name: "read-only", dir: withACL, flags: serverFlags{principalHeader: "X-User", readOnly: true},
			wantErr: "--read-only"},
		{name: "no acl.yaml", dir: noACL, flags: serverFlags{principalHeader: "X-User"}, wantErr: "acl.yaml"},
		{name: "no identity", dir: withACL, wantErr: "identity source"},
		{name: "blank env identity", dir: withACL, flags: serverFlags{bind: "127.0.0.1"}, envUser: " ",
			wantErr: "identity source"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.flags
			f.projectDir = tc.dir
			svc, err := discoverProject(&f)
			require.NoError(t, err)
			t.Cleanup(func() { _ = svc.Close() })
			err = validateConfigEditing(&f, svc, identityHeader, tc.envUser)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

// A UI posts to its own route and calls Configure through the host's
// loopback transport with the same context. Only the outer POST is counted.
func TestPause_NestedConfigure(t *testing.T) {
	srv, _ := configServer(t)
	g := srv.cur.Load()
	configure := nestedConfigure(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		assert.Zero(t, g.writes.Load())
		assert.Positive(t, g.inflight.Load())
		resume, err := srv.pause(r.Context(), g)
		if assert.NoError(t, err) {
			resume()
		}
	}))
	// Dispatch through the serving generation, as a mounted UI would.
	g.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.EqualValues(t, 1, g.writes.Load())
		req := httptest.NewRequestWithContext(r.Context(), http.MethodPost, httpapi.ConfigurePath+"/save", http.NoBody)
		configure.ServeHTTP(w, req)
		assert.EqualValues(t, 1, g.writes.Load())
	})
	require.True(t, g.serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/submit", http.NoBody)))
	require.Zero(t, g.writes.Load())
}

// TestPause_HoldsRecordWrites pins the write freeze a save puts on the
// serving generation: writes get 503, reads and the Configure API pass, and
// resume lifts it.
func TestPause_HoldsRecordWrites(t *testing.T) {
	srv, _ := configServer(t)
	g := srv.cur.Load()
	write := func() int {
		return call(t, srv, "ada", http.MethodPost, "/api/v1/entities/task",
			map[string]any{"properties": map[string]any{"title": "new"}}).Code
	}

	resume, err := srv.pause(context.Background(), g)
	require.NoError(t, err)
	require.Equal(t, http.StatusServiceUnavailable, write())
	require.Equal(t, http.StatusOK, call(t, srv, "ada", http.MethodGet, httpapi.ConfigurePath, nil).Code)
	resume()
	require.NotEqual(t, http.StatusServiceUnavailable, write())

	// A write still running when the deadline passes refuses the pause, and
	// the refusal leaves nothing frozen.
	g.writes.Add(1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = srv.pause(ctx, g)
	g.writes.Add(-1)
	require.Error(t, err)
	require.False(t, g.frozen.Load())
}

// TestConfigure_SwapUnderLoad saves while reads run, and pins that every
// request is answered by one generation or the other, never dropped.
func TestConfigure_SwapUnderLoad(t *testing.T) {
	srv, _ := configServer(t)
	stop := make(chan struct{})
	bad := make(chan int, 1)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				req := httptest.NewRequest(http.MethodGet, "/api/v1/_me", http.NoBody)
				req.Host = srv.addr
				req.Header.Set("Origin", "http://"+srv.addr)
				req.Header.Set("X-User", "ada")
				rec := httptest.NewRecorder()
				srv.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					select {
					case bad <- rec.Code:
					default:
					}
				}
			}
		})
	}

	version, schema := snapshotSchema(t, srv)
	taskProperties(t, schema).Set("due", mapOf("type", "date"))
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	rec := call(t, srv, "ada", http.MethodPost, httpapi.ConfigurePath+"/save",
		configedit.Draft{BaseVersion: version, Schema: raw})
	close(stop)
	wg.Wait()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	select {
	case code := <-bad:
		t.Fatalf("a request during the swap got %d", code)
	default:
	}
}

// TestConfigure_RemoveUsedOptionMigrates removes a choice option a record
// uses, maps it to another, and checks the whole chain on a real server: the
// written migration, the applied list, the record's value and the audit log.
func TestConfigure_RemoveUsedOptionMigrates(t *testing.T) {
	srv, dir := configServer(t)

	version, schema := snapshotSchema(t, srv)
	types, _ := schema.Get("types")
	st, _ := types.(*configtree.Map).Get("status")
	st.(*configtree.Map).Set("values", []any{"open", "done"})
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	draft := configedit.Draft{
		BaseVersion: version, Schema: raw, MigrationTitle: "Fold doing into done",
		Values: []configedit.ValueMapping{{EntityType: "task", Property: "state", From: "doing", To: "done"}},
	}
	rec := call(t, srv, "ada", http.MethodPost, httpapi.ConfigurePath+"/save", draft)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var res configedit.Result
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
	require.True(t, res.Saved)
	require.False(t, res.Incomplete)
	require.NotNil(t, res.Migration)

	written, err := os.ReadFile(filepath.Join(dir, "migrations", res.Migration.File))
	require.NoError(t, err)
	require.Contains(t, string(written), "map_values")
	applied, err := os.ReadFile(filepath.Join(dir, "migrations", "applied.json"))
	require.NoError(t, err)
	require.Contains(t, string(applied), res.Migration.File)

	e, err := srv.cur.Load().svc.Store().GetEntity(context.Background(), entity.Ref{ID: "TSK-001"})
	require.NoError(t, err)
	require.Equal(t, "done", e.Properties["state"])

	require.Contains(t, auditLog(t, dir), `"data-migration"`)
}

// TestConfigure_NewTypeSurvivesRestart adds an entity type with a plural,
// creates a record of it, and checks that the record sits in its own folder
// and is found by a server started afresh on the same project.
func TestConfigure_NewTypeSurvivesRestart(t *testing.T) {
	srv, dir := configServer(t)
	// acl.yaml is not edited in the app; the save's rebuild reads it from disk.
	acl := strings.Replace(strings.ReplaceAll(cfgACL, "[task]", "[task, project]"),
		"    permissions:", "    create: [project]\n    permissions:", 1)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "acl.yaml"), []byte(acl), 0o644))

	version, schema := snapshotSchema(t, srv)
	entities, _ := schema.Get("entities")
	entities.(*configtree.Map).Set("project", mapOf(
		"label", "Project", "plural", "projects", "id_prefix", "PRJ", "id_type", "sequential",
		"properties", mapOf("title", mapOf("type", "string", "required", true)),
	))
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	rec := call(t, srv, "ada", http.MethodPost, httpapi.ConfigurePath+"/save",
		configedit.Draft{BaseVersion: version, Schema: raw})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = call(t, srv, "ada", http.MethodPost, "/api/v1/projects", map[string]any{
		"properties": map[string]any{"title": "Launch"},
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	matches, err := filepath.Glob(filepath.Join(dir, "entities", "projects", "PRJ-*.md"))
	require.NoError(t, err)
	require.Len(t, matches, 1, "the record is stored in the type's own folder")

	// The replaced generation closes after the record was written; what it
	// leaves behind must not hide the record from the next start.
	waitRetired(t, srv)
	f := &serverFlags{projectDir: dir, bind: "127.0.0.1", port: "8080", principalHeader: "X-User"}
	svc, err := discoverProject(f)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	id := strings.TrimSuffix(filepath.Base(matches[0]), ".md")
	e, err := svc.Store().GetEntity(context.Background(), entity.Ref{ID: id})
	require.NoError(t, err)
	require.Equal(t, "Launch", e.Properties["title"])
}

// auditLog returns everything in the project's audit log directory.
func auditLog(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	files, err := filepath.Glob(filepath.Join(dir, ".rela", "audit", "*"))
	require.NoError(t, err)
	for _, f := range files {
		data, err := os.ReadFile(f)
		require.NoError(t, err)
		b.Write(data)
	}
	return b.String()
}

// TestConfigure_PreviewCompilesExpressions pins that a malformed expression
// is reported at preview, where the screen can show it, and that saving the
// same draft writes nothing.
func TestConfigure_PreviewCompilesExpressions(t *testing.T) {
	srv, dir := configServer(t)
	before, err := os.ReadFile(filepath.Join(dir, "schema.yaml"))
	require.NoError(t, err)

	version, schema := snapshotSchema(t, srv)
	schema.Set("validations", []any{mapOf(
		"name", "needs-title", "entity_type", "task", "then_condition", "entity.title ==",
	)})
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	draft := configedit.Draft{BaseVersion: version, Schema: raw}

	// A preview answers 200 with the problems; a refused save answers 422.
	for op, status := range map[string]int{"/preview": http.StatusOK, "/save": http.StatusUnprocessableEntity} {
		rec := call(t, srv, "ada", http.MethodPost, httpapi.ConfigurePath+op, draft)
		require.Equal(t, status, rec.Code, rec.Body.String())
		var res configedit.Result
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
		require.False(t, res.Saved, op)
		require.Len(t, res.Problems, 1, op)
		require.Contains(t, res.Problems[0].Message, `validation "needs-title"`, op)
	}
	after, err := os.ReadFile(filepath.Join(dir, "schema.yaml"))
	require.NoError(t, err)
	require.Equal(t, string(before), string(after))
}

// TestConfigure_PrepareRefusesSyncWithoutHistory pins the startup sync check
// on the Configure rebuild: on the fs build, which keeps no version history,
// a schema on disk that declares a sync-managed external ref does not build
// a candidate, and the server keeps serving the old generation.
func TestConfigure_PrepareRefusesSyncWithoutHistory(t *testing.T) {
	srv, dir := configServer(t)
	first := srv.cur.Load()

	schema := strings.Replace(cfgSchema, "      notes:\n",
		"      basecamp:\n        type: external_ref\n        system: basecamp\n        sync: true\n      notes:\n", 1)
	require.NotEqual(t, cfgSchema, schema)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "schema.yaml"), []byte(schema), 0o644))

	cand, err := configureHost{s: srv}.Prepare(context.Background())
	require.Nil(t, cand)
	var verr *configedit.ValidationError
	require.ErrorAs(t, err, &verr)
	require.Len(t, verr.Problems, 1)
	require.Contains(t, verr.Problems[0], "task.basecamp")
	require.Contains(t, verr.Problems[0], "version history")
	require.Same(t, first, srv.cur.Load())
}

// cfgRealtime reads task.state, so a schema that drops the status enum or the
// property breaks it.
const cfgRealtime = `version: 1
channel_types:
  room:
    attach_to: [task]
    roles:
      member: { from: attached }
    message_types:
      note:
        properties: { state: { type: status } }
        post: [member]
`

// TestConfigure_RealtimeAgainstCandidateSchema pins that the Configure save
// validates realtime.yaml against the candidate schema: a schema that breaks
// it is refused at preview and save with a problem naming realtime.yaml, and
// the rebuild refuses it too, so the old generation keeps serving.
func TestConfigure_RealtimeAgainstCandidateSchema(t *testing.T) {
	srv, dir := configServer(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "realtime.yaml"), []byte(cfgRealtime), 0o644))

	broken := strings.Replace(cfgSchema, "types:\n  status:\n    values: [open, doing, done]\n", "", 1)
	broken = strings.Replace(broken, "      state:\n        type: status\n", "", 1)
	require.NotEqual(t, cfgSchema, broken)

	_, err := configureHost{s: srv}.Validate([]byte(broken), []byte(cfgDataEntry), nil)
	var verr *configedit.ValidationError
	require.ErrorAs(t, err, &verr)
	require.Len(t, verr.Problems, 1)
	require.Contains(t, verr.Problems[0], "realtime.yaml: channel_types.room.message_types.note.properties.state.type")

	_, err = configureHost{s: srv}.Validate([]byte(cfgSchema), []byte(cfgDataEntry), nil)
	require.NoError(t, err)

	first := srv.cur.Load()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "schema.yaml"), []byte(broken), 0o644))
	cand, err := configureHost{s: srv}.Prepare(context.Background())
	require.Nil(t, cand)
	require.ErrorAs(t, err, &verr)
	require.Contains(t, verr.Problems[0], "realtime.yaml")
	require.Same(t, first, srv.cur.Load())
}

// TestConfigure_ChannelsAgainstRealtime pins that the Configure preview
// checks app.yaml's channels: section against realtime.yaml.
func TestConfigure_ChannelsAgainstRealtime(t *testing.T) {
	srv, dir := configServer(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "realtime.yaml"), []byte(cfgRealtime), 0o644))
	host := configureHost{s: srv}

	ok := cfgDataEntry + "channels:\n  room:\n    messages:\n      note:\n        fields: [{ property: state }]\n"
	_, err := host.Validate([]byte(cfgSchema), []byte(ok), nil)
	require.NoError(t, err)

	bad := cfgDataEntry + "channels:\n  room:\n    messages:\n      note:\n        fields: [{ property: nope }]\n"
	_, err = host.Validate([]byte(cfgSchema), []byte(bad), nil)
	var verr *configedit.ValidationError
	require.ErrorAs(t, err, &verr)
	require.Len(t, verr.Problems, 1)
	require.Contains(t, verr.Problems[0], `app.yaml: channels.room.messages.note.fields[0]: message type note declares no property "nope"`)
}

// TestConfigure_BusyFieldAgainstRealtime pins that a Configure save checks
// a kanban busy field (TKT-21G6JS) and a list busy column (TKT-TU3XH4)
// against realtime.yaml, also without a channels: section.
func TestConfigure_BusyFieldAgainstRealtime(t *testing.T) {
	srv, dir := configServer(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "realtime.yaml"), []byte(cfgRealtime), 0o644))
	host := configureHost{s: srv}

	bad := cfgDataEntry + "kanbans:\n  board:\n    entity_type: task\n    column_property: state\n" +
		"    card:\n      fields: [{ busy: nope }]\n"
	_, err := host.Validate([]byte(cfgSchema), []byte(bad), nil)
	var verr *configedit.ValidationError
	require.ErrorAs(t, err, &verr)
	require.Len(t, verr.Problems, 1)
	require.Contains(t, verr.Problems[0],
		`app.yaml: kanban "board": card.fields[0]: realtime.yaml declares no channel type "nope"`)

	list := cfgDataEntry + "lists:\n  tasks:\n    entity_type: task\n" +
		"    columns: [{ property: title }, { busy: nope }]\n"
	_, err = host.Validate([]byte(cfgSchema), []byte(list), nil)
	require.ErrorAs(t, err, &verr)
	require.Len(t, verr.Problems, 1)
	require.Contains(t, verr.Problems[0],
		`app.yaml: list "tasks": column[1]: realtime.yaml declares no channel type "nope"`)
}

// TestConfigure_DeprecatedDataEntry pins that the Configure preview reports
// deprecated app.yaml syntax as one problem per detection. It names
// the fix rather than `rela migrate`, which rewrites files on disk and cannot
// change an edit that is not saved yet (TKT-BDKE4K).
func TestConfigure_DeprecatedDataEntry(t *testing.T) {
	srv, _ := configServer(t)
	bad := cfgDataEntry + "lists:\n  tasks:\n    entity_type: task\n    columns:\n      - property: title\n        link: true\n"
	_, err := configureHost{s: srv}.Validate([]byte(cfgSchema), []byte(bad), nil)
	var verr *configedit.ValidationError
	require.ErrorAs(t, err, &verr)
	require.Len(t, verr.Problems, 1)
	require.Equal(t, "app.yaml: deprecated syntax: Convert link: true to link: detail in app.yaml",
		verr.Problems[0])
}

// TestConfigure_PrepareRefusesBrokenHook pins that a flows.yaml hook that does
// not load stops the rebuild, so the previous generation keeps serving, and
// that a hook that loads is accepted.
func TestConfigure_PrepareRefusesBrokenHook(t *testing.T) {
	srv, dir := configServer(t)
	first := srv.cur.Load()
	flows := "hooks:\n  task:\n    script: scripts/hooks/task.lua\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "flows.yaml"), []byte(flows), 0o644))

	cand, err := configureHost{s: srv}.Prepare(context.Background())
	require.Nil(t, cand)
	require.ErrorContains(t, err, "hooks.task")
	require.Same(t, first, srv.cur.Load())

	require.NoError(t, os.MkdirAll(filepath.Join(dir, "scripts", "hooks"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "scripts", "hooks", "task.lua"),
		[]byte(`entity.title = string.lower(entity.title or "")`), 0o644))
	cand, err = configureHost{s: srv}.Prepare(context.Background())
	require.NoError(t, err)
	require.NotNil(t, cand)
}

// TestConfigure_NoticeChecked pins that a Configure edit of an entity type's
// notice goes through the schema load, so its length and character checks
// apply to the editable key too.
func TestConfigure_NoticeChecked(t *testing.T) {
	srv, _ := configServer(t)
	host := configureHost{s: srv}
	withNotice := func(n string) []byte {
		return []byte(strings.Replace(cfgSchema, "    label: Task\n", "    label: Task\n    notice: \""+n+"\"\n", 1))
	}

	_, err := host.Validate(withNotice("Tasks are deprecated."), []byte(cfgDataEntry), nil)
	require.NoError(t, err)

	_, err = host.Validate(withNotice(`use \u202Eevil`), []byte(cfgDataEntry), nil)
	var verr *configedit.ValidationError
	require.ErrorAs(t, err, &verr)
	require.Contains(t, verr.Problems[0], "notice contains the invisible or control character U+202E")
}
