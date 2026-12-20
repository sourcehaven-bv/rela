//go:build postgres

package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/jobs"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
	"github.com/Sourcehaven-BV/rela/internal/tenant"
)

// The tests in this file are the acceptance tests of TKT-M3SHYE0: two
// tenants on one database, one shared config, and each operator entry point
// acting in exactly the tenant it names.

const tenantEntrySchema = `entities:
  note:
    label: Note
    id_type: short
    id_prefix: "NOTE-"
    properties:
      title: {type: string, required: true}
relations: {}
`

// writeTwoTenantProject writes a project with a scheduled task that creates
// one note, and creates two tenants in a private database with the
// provisioner, as `rela-server tenant create` does. Tenant mode and the base
// DSN come from the environment, as in production.
func writeTwoTenantProject(t *testing.T) (root, schemaA, schemaB string) {
	t.Helper()
	base := backendtest.Database(t)
	t.Setenv("RELA_DATABASE_URL", base)
	t.Setenv(tenant.EnvTenantMode, "1")

	root = t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "scripts"), 0o750))
	for name, body := range map[string]string{
		"schema.yaml":      tenantEntrySchema,
		"schedules.yaml":   "tasks:\n  - name: tick\n    script: tick.lua\n    every: 1h\n",
		"scripts/tick.lua": `rela.create_entity("note", { title = "scheduled" })`,
	} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0o600))
	}
	p, err := tenant.NewProvisioner(base, tenant.AuditRoot(filepath.Join(root, ".rela")))
	require.NoError(t, err)
	a, err := p.Create(t.Context(), "org-a", tenant.CreateOptions{})
	require.NoError(t, err)
	b, err := p.Create(t.Context(), "org-b", tenant.CreateOptions{})
	require.NoError(t, err)
	return root, a.Schema, b.Schema
}

func openTenantForTest(t *testing.T, root, org string) *appbuild.Services {
	t.Helper()
	svc, closer, err := openProject(root, org)
	require.NoError(t, err)
	t.Cleanup(func() { _ = closer.Close() })
	return svc
}

func openSchedulerForTest(t *testing.T, root, org string) *appbuild.Services {
	t.Helper()
	svc, closer, err := openProjectForCommand(root, org, true)
	require.NoError(t, err)
	t.Cleanup(func() { _ = closer.Close() })
	return svc
}

func noteTitles(t *testing.T, svc *appbuild.Services) []string {
	t.Helper()
	var out []string
	for e, err := range svc.Store().ListEntities(context.Background(),
		store.EntityQuery{Type: "note", Faces: store.InWorld(store.TrivialScope())}) {
		require.NoError(t, err)
		title, _ := e.Properties["title"].(string)
		out = append(out, title)
	}
	return out
}

// TestTenantScheduler_WritesOnlyIntoItsTenant is acceptance criterion 1:
// `rela --tenant org-a scheduler` runs org-a's schedule, and the note it
// writes, the run state it records and the audit records it leaves are all
// in org-a. org-b sees none of them.
func TestTenantScheduler_WritesOnlyIntoItsTenant(t *testing.T) {
	root, schemaA, schemaB := writeTwoTenantProject(t)
	svcA := openSchedulerForTest(t, root, "org-a")
	svcB := openTenantForTest(t, root, "org-b")
	require.Equal(t, schemaA, searchPathSchema(t, svcA), "org-a's services land in org-a's schema")
	require.Equal(t, schemaB, searchPathSchema(t, svcB), "org-b's services land in org-b's schema")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bind, err := appbuild.IdentityBinder(svcA)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- (&SchedulerCmd{}).Run(ctx, svcA, bind) }()

	settled := func() bool {
		got, loadErr := svcA.Scheduler().SchedulerState().Load(context.Background(), []string{"tick"})
		if loadErr != nil {
			return false
		}
		ts, ok := got["tick"]
		return ok && ts.Active == nil && !ts.LastRun.IsZero()
	}
	require.Eventually(t, settled, 10*time.Second, 20*time.Millisecond, "org-a's task did not run")
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("scheduler did not stop")
	}

	assert.Equal(t, []string{"scheduled"}, noteTitles(t, svcA), "the task writes into the tenant it ran for")
	assert.Empty(t, noteTitles(t, svcB), "the task must not write into another tenant")

	stateB, err := svcB.Scheduler().SchedulerState().Load(context.Background(), []string{"tick"})
	require.NoError(t, err)
	assert.Empty(t, stateB, "run state must stay in the tenant's own schema")

	// Closing writes the audit records that are still queued.
	require.NoError(t, svcA.Close())
	require.NoError(t, svcB.Close())
	var audited []string
	for _, e := range tenantAuditLog(t, root, "org-a") {
		if s := e.Record.Subject; e.Record.Op == audit.OpCreateEntity && s != nil {
			audited = append(audited, s.Type)
		}
	}
	assert.Equal(t, []string{"note"}, audited, "the write is audited in org-a's log")
	assert.Empty(t, tenantAuditLog(t, root, "org-b"), "org-b's log records nothing for org-a's run")
	files, err := filepath.Glob(filepath.Join(root, ".rela", "audit", "*.jsonl"))
	require.NoError(t, err)
	assert.Empty(t, files, "nothing is audited in the single-store sink")
}

// tenantAuditLog opens org's services again and returns the records in its
// database audit log.
func tenantAuditLog(t *testing.T, root, org string) []audit.Entry {
	t.Helper()
	log := openTenantForTest(t, root, org).AuditLog()
	require.NotNil(t, log, "a tenant keeps its audit log in the database")
	entries, err := log.Records(t.Context(), 0, 100)
	require.NoError(t, err)
	return entries
}

// searchPathSchema returns the first schema of the services' search_path.
func searchPathSchema(t *testing.T, svc *appbuild.Services) string {
	t.Helper()
	cfg, err := pgx.ParseConfig(svc.Base().Config().DatabaseURL)
	require.NoError(t, err)
	schema := cfg.RuntimeParams["search_path"]
	for i, r := range schema {
		if r == ',' {
			return schema[:i]
		}
	}
	return schema
}

// TestTenantMCP_SeesOnlyItsTenant pins acceptance criterion 2 for stdio MCP:
// a session opened for org-b reads org-b's store, not org-a's.
func TestTenantMCP_SeesOnlyItsTenant(t *testing.T) {
	root, _, _ := writeTwoTenantProject(t)
	svcA := openTenantForTest(t, root, "org-a")

	bind, err := appbuild.IdentityBinder(svcA)
	require.NoError(t, err)
	ctx, err := bind(principal.With(context.Background(),
		principal.Principal{User: "operator", Tool: principal.ToolCLI}))
	require.NoError(t, err)
	note := entity.New("", "note")
	note.SetString("title", "alpha")
	_, err = svcA.EntityManager().CreateEntity(ctx, note, entity.CreateOptions{})
	require.NoError(t, err)

	mcpB, err := newMCPServices(root, "org-b", "")
	require.NoError(t, err)
	t.Cleanup(func() { _ = mcpB.Close() })
	assert.Empty(t, noteTitles(t, mcpB.current()), "an MCP session for org-b must not see org-a's notes")

	mcpA, err := newMCPServices(root, "org-a", "")
	require.NoError(t, err)
	t.Cleanup(func() { _ = mcpA.Close() })
	assert.Equal(t, []string{"alpha"}, noteTitles(t, mcpA.current()))
}

// TestTenantMCP_CloseReleasesTheSchemaLock pins that closing an MCP session
// releases its tenant's schema lock: erasure takes the lock exclusively and
// is refused while any session holds it shared.
func TestTenantMCP_CloseReleasesTheSchemaLock(t *testing.T) {
	root, schemaA, _ := writeTwoTenantProject(t)
	mcpA, err := newMCPServices(root, "org-a", "")
	require.NoError(t, err)

	held := func() bool {
		conn, err := pgstore.ConnectDirect(context.Background(), os.Getenv("RELA_TEST_DATABASE_URL"))
		require.NoError(t, err)
		defer func() { _ = conn.Close(context.Background()) }()
		var n int
		require.NoError(t, conn.QueryRow(context.Background(),
			`SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND mode = 'ShareLock'
			   AND classid = $1::oid AND objid = hashtext($2)::oid`,
			int64(0x72656c61), schemaA).Scan(&n))
		return n > 0
	}
	require.True(t, held(), "an open MCP session holds its tenant's schema lock")
	// The pin is a socket, which Go closes on garbage collection, so a leaked
	// pin would release the lock eventually anyway. Check the closer is the
	// tenant's, and allow the backend only a moment to exit.
	w, isTenant := mcpA.closeOrigin.(watchedTenant)
	require.True(t, isTenant, "a tenant session must close through its watcher")
	_, isOpened := w.opened.(*tenant.Opened)
	require.True(t, isOpened, "a tenant session must close through the tenant.Opened")
	require.NoError(t, mcpA.Close())
	require.Eventually(t, func() bool { return !held() }, 500*time.Millisecond, 10*time.Millisecond,
		"closing the session must release the schema lock")
}

// TestTenantDB_RefusesAMissingSchema pins that `rela db migrate` in tenant
// mode checks the tenant's schema before it migrates. A schema that does not
// exist is skipped by search_path, so an unchecked migration would create
// rela's tables in public.
func TestTenantDB_RefusesAMissingSchema(t *testing.T) {
	root, schemaA, _ := writeTwoTenantProject(t)
	db := os.Getenv("RELA_DATABASE_URL")
	conn, err := pgstore.ConnectDirect(context.Background(), db)
	require.NoError(t, err)
	defer func() { _ = conn.Close(context.Background()) }()
	_, err = conn.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schemaA}.Sanitize()+" CASCADE")
	require.NoError(t, err)

	oldPath, oldOrg := projectPath, tenantOrg
	projectPath, tenantOrg = root, "org-a"
	t.Cleanup(func() { projectPath, tenantOrg = oldPath, oldOrg })

	err = runDBMigrate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not exist")

	var n int
	require.NoError(t, conn.QueryRow(context.Background(),
		"SELECT count(*) FROM pg_tables WHERE schemaname = 'public'").Scan(&n))
	assert.Zero(t, n, "a refused migration must leave public without tables")

	tenantOrg = ""
	require.ErrorIs(t, runDBMigrate(), tenant.ErrTenantRequired)
}

// TestTenantSelect_RefusesUnservedTenants pins the CLI's selection against
// a real control table: an unknown, suspended or erasing org opens nothing.
func TestTenantSelect_RefusesUnservedTenants(t *testing.T) {
	root, _, _ := writeTwoTenantProject(t)
	p, err := tenant.NewProvisioner(os.Getenv("RELA_DATABASE_URL"), tenant.AuditRoot(filepath.Join(root, ".rela")))
	require.NoError(t, err)
	require.NoError(t, p.Suspend(t.Context(), "org-b"))

	for _, org := range []string{"org-c", "org-b"} {
		svc, closer, err := openProject(root, org)
		require.ErrorIs(t, err, tenant.ErrUnknownTenant, "org %q", org)
		assert.Nil(t, svc)
		assert.Nil(t, closer)
		require.ErrorIs(t, checkTenantMode("list", root, org, os.Getenv), tenant.ErrUnknownTenant)
	}
	require.NoError(t, checkTenantMode("list", root, "org-a", os.Getenv))
}

// TestSingleStore_RefusesATenantDatabase pins that without tenant mode the
// CLI refuses to open a database that serves tenants, rather than serve
// `public` to whoever forgot the switch.
func TestSingleStore_RefusesATenantDatabase(t *testing.T) {
	root, _, _ := writeTwoTenantProject(t)
	t.Setenv(tenant.EnvTenantMode, "")
	_, _, err := openProject(root, "")
	require.ErrorIs(t, err, tenant.ErrTenantDatabase)
}

// TestTenantDB_TargetsTheNamedProject pins that a db command takes the
// project, and so the schema its indexes are derived from, from --project
// rather than from the working directory.
func TestTenantDB_TargetsTheNamedProject(t *testing.T) {
	root, _, _ := writeTwoTenantProject(t)
	t.Chdir(t.TempDir())

	db, err := resolveDSN(root, "org-a")
	require.NoError(t, err)
	defer db.release()
	require.NotEmpty(t, db.root)
	want, err := filepath.EvalSymlinks(root)
	require.NoError(t, err)
	got, err := filepath.EvalSymlinks(db.root)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

// TestDB_RefusesATenantDatabaseOutsideAProject pins that `rela db migrate`
// run outside the project directory, without tenant mode, refuses a
// database that already serves tenants. Its $RELA_DATABASE_URL is
// then the base DSN, and migrating it would put rela's tables in public.
func TestDB_RefusesATenantDatabaseOutsideAProject(t *testing.T) {
	db := backendtest.Database(t)
	t.Setenv("RELA_DATABASE_URL", db)
	t.Chdir(t.TempDir())
	oldPath, oldOrg := projectPath, tenantOrg
	projectPath, tenantOrg = "", ""
	t.Cleanup(func() { projectPath, tenantOrg = oldPath, oldOrg })

	conn, err := pgstore.ConnectDirect(context.Background(), db)
	require.NoError(t, err)
	defer func() { _ = conn.Close(context.Background()) }()
	publicTables := func() int {
		var n int
		require.NoError(t, conn.QueryRow(context.Background(),
			"SELECT count(*) FROM pg_tables WHERE schemaname = 'public'").Scan(&n))
		return n
	}

	_, err = conn.Exec(context.Background(),
		"CREATE SCHEMA tenant_x; CREATE TABLE tenant_x.schema_version (version int)")
	require.NoError(t, err)
	require.ErrorIs(t, runDBMigrate(), tenant.ErrLooksLikeTenantDatabase)
	assert.Zero(t, publicTables(), "a refused migration must leave public without tables")

	// A single-store database is migrated outside a project as before.
	_, err = conn.Exec(context.Background(), "DROP SCHEMA tenant_x CASCADE")
	require.NoError(t, err)
	require.NoError(t, runDBMigrate())
	assert.NotZero(t, publicTables(), "a single-store database is migrated in its own schema")
}

// TestTenantOpen_ErrorNamesNoPassword pins that a failed tenant lookup does
// not echo the base DSN's password: pgx redacts it from its own message.
func TestTenantOpen_ErrorNamesNoPassword(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "schema.yaml"), []byte(tenantEntrySchema), 0o600))
	const secret = "s3cret-pw"
	t.Setenv(tenant.EnvTenantMode, "1")
	t.Setenv("RELA_DATABASE_URL", "postgres://u:"+secret+"@tenant-db.invalid/rela?connect_timeout=1")

	_, _, err := openProject(root, "org-a")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), secret)
	assert.Contains(t, err.Error(), "org-a")
}

// TestTenantCLI_StopsWhenSuspended pins that a long-running tenant process,
// such as the scheduler or stdio MCP, stops when its tenant is suspended,
// so it neither keeps serving it nor blocks its erasure (RR-7EKSK1I).
func TestTenantCLI_StopsWhenSuspended(t *testing.T) {
	root, _, _ := writeTwoTenantProject(t)
	refused := make(chan string, 1)
	oldRefused, oldInterval := tenantRefused, tenantWatchInterval
	tenantRefused = func(org string, _ error) { refused <- org }
	tenantWatchInterval = 10 * time.Millisecond
	t.Cleanup(func() { tenantRefused, tenantWatchInterval = oldRefused, oldInterval })

	_, closer, err := openProject(root, "org-a")
	require.NoError(t, err)
	defer func() { _ = closer.Close() }()

	select {
	case org := <-refused:
		t.Fatalf("an active tenant %q was reported as refused", org)
	case <-time.After(100 * time.Millisecond):
	}

	p, err := tenant.NewProvisioner(os.Getenv("RELA_DATABASE_URL"), tenant.AuditRoot(filepath.Join(root, ".rela")))
	require.NoError(t, err)
	require.NoError(t, p.Suspend(t.Context(), "org-a"))
	select {
	case org := <-refused:
		assert.Equal(t, "org-a", org)
	case <-time.After(10 * time.Second):
		t.Fatal("the process never learned that its tenant was suspended")
	}
}

// TestTenantCLI_AppliesTheTenantProfile pins that `rela --tenant X
// scheduler` runs under tenant mode's SaaS profile (TKT-3RWQ1PK): the
// strict Lua HTTP policy refuses a loopback address, and the operator's
// secrets.yaml is withheld.
func TestTenantCLI_AppliesTheTenantProfile(t *testing.T) {
	root, _, _ := writeTwoTenantProject(t)
	t.Setenv(envLuaHTTPAllow, "")
	t.Setenv(envTenantSharedHostConfig, "")
	loopback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("reached"))
	}))
	t.Cleanup(loopback.Close)

	script := fmt.Sprintf(`local _, v = pcall(function() return rela.secrets.token end)
rela.create_entity("note", { title = "secret: " .. tostring(v) })
local _, err = http.get(%q)
rela.create_entity("note", { title = "http: " .. (err and err.kind or "reached") })
`, loopback.URL)
	for name, body := range map[string]string{
		"schedules.yaml": "tasks:\n  - name: tick\n    script: tick.lua\n    every: 1h\n" +
			"    capabilities: {http: true, secrets: [token]}\n",
		"scripts/tick.lua":   script,
		".rela/secrets.yaml": "token: operator-token\n",
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0o600))
	}

	svc := openSchedulerForTest(t, root, "org-a")
	policy, ok := lua.CurrentHTTPPolicy()
	require.True(t, ok, "opening a tenant installs the Lua HTTP policy")
	require.True(t, policy.Strict, "the CLI's Lua HTTP policy is strict in tenant mode")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bind, err := appbuild.IdentityBinder(svc)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- (&SchedulerCmd{}).Run(ctx, svc, bind) }()
	require.Eventually(t, func() bool { return len(noteTitles(t, svc)) == 2 }, 10*time.Second,
		20*time.Millisecond, "the task did not run")
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("scheduler did not stop")
	}

	titles := strings.Join(noteTitles(t, svc), "\n")
	assert.Contains(t, titles, "http: blocked", "a loopback address is refused in tenant mode")
	assert.Contains(t, titles, envTenantSharedHostConfig, "the secret read names the switch that shares it")
	assert.NotContains(t, titles, "operator-token", "the operator's secret is withheld")
}

func TestTenantCLI_LeavesPendingJobsForScheduler(t *testing.T) {
	root, _, _ := writeTwoTenantProject(t)
	cli := openTenantForTest(t, root, "org-a")
	requireProducerOnly(t, cli)
}

func TestTenantMCP_ReloadLeavesPendingJobsForScheduler(t *testing.T) {
	root, _, _ := writeTwoTenantProject(t)
	session, err := newMCPServices(root, "org-a", "")
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	before := session.current()
	_, err = reloadDeps(session)
	require.NoError(t, err)
	after := session.current()
	require.NotSame(t, before, after)
	requireProducerOnly(t, after)
}

func requireProducerOnly(t *testing.T, svc *appbuild.Services) {
	t.Helper()
	q := svc.Scheduler().Jobs()
	kind := jobs.NewKind("jobstest", "cli")
	claimed := make(chan struct{}, 1)
	require.NoError(t, q.Register(kind, func(context.Context, jobs.Job) error { claimed <- struct{}{}; return nil }))
	require.NoError(t, q.Enqueue(t.Context(), jobs.Job{Kind: kind, Retry: jobs.RetryNever}))
	select {
	case <-claimed:
		t.Fatal("CLI claimed a shared job")
	case <-time.After(time.Second):
	}
}
