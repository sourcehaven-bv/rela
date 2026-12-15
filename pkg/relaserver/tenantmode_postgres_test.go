//go:build postgres

package relaserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
	"github.com/Sourcehaven-BV/rela/internal/tenant"
	"github.com/Sourcehaven-BV/rela/internal/tenanthost"
)

const tenantSchema = `version: "1.0"
entities:
  task:
    label: Task
    plural: tasks
    id_prefix: TSK
    id_type: sequential
    properties:
      title:
        type: string
        required: true
`

const tenantACL = `roles:
  editor:
    read: [task]
    create: [task]
    update: [task]
assignments:
  ada: editor
`

// orgVerifier stands in for jwtauth: "tok-<org>" verifies as ada in that
// org. Everything else is rejected.
type orgVerifier struct{}

func (orgVerifier) VerifyAssertion(_ context.Context, raw string) (httpapi.AssertedIdentity, error) {
	org, ok := strings.CutPrefix(raw, "tok-")
	if !ok {
		return httpapi.AssertedIdentity{}, errors.New("bad signature")
	}
	return httpapi.AssertedIdentity{Subject: "ada", OrgID: org}, nil
}

// tenantDeployment is a tenant-mode deployment over a private database:
// two orgs created with `rela-server tenant create`, as in production.
type tenantDeployment struct {
	dir, base string
	env       func(string) string
}

// newTenantDeployment writes the project and creates org-a and org-b
// through the tenant command.
func newTenantDeployment(t *testing.T) tenantDeployment {
	t.Helper()
	return newTenantDeploymentWith(t, nil)
}

// newTenantDeploymentWith is newTenantDeployment with extra project files,
// which replace the defaults of the same name.
func newTenantDeploymentWith(t *testing.T, extra map[string]string) tenantDeployment {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"schema.yaml": tenantSchema,
		"app.yaml":    "app:\n  name: Tasks\n",
		"acl.yaml":    tenantACL,
	}
	maps.Copy(files, extra)
	for name, body := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	}
	base := backendtest.Database(t)
	d := tenantDeployment{dir: dir, base: base, env: func(k string) string {
		if k == "RELA_DATABASE_URL" {
			return base
		}
		return ""
	}}
	for _, org := range []string{"org-a", "org-b"} {
		code, _, stderr := d.run(t, "", "create", "-project", dir, org)
		require.Equal(t, 0, code, stderr)
	}
	return d
}

// run runs `rela-server tenant ARGS` against the deployment.
func (d tenantDeployment) run(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	tio := productionTenantIO()
	tio.in, tio.out, tio.err, tio.getenv = strings.NewReader(stdin), &out, &errOut, d.env
	tio.user = func() string { return "tester" }
	code = runTenant(t.Context(), args, tio)
	return code, out.String(), errOut.String()
}

// eraseOnceClosed runs `tenant erase ARGS` until the tenant is no longer
// locked. A host closes a revoked tenant in the background, so its lock can
// outlive Revalidate. Any other result is returned at once, and a tenant that
// stays locked returns the refusal after the deadline.
func (d tenantDeployment) eraseOnceClosed(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	args = append([]string{"erase", "-project", d.dir}, args...)
	deadline := time.Now().Add(30 * time.Second)
	for {
		code, stdout, stderr = d.run(t, stdin, args...)
		locked := code != 0 && strings.Contains(stderr, tenant.ErrTenantInUse.Error())
		if !locked || time.Now().After(deadline) {
			return code, stdout, stderr
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// host builds tenant mode over the deployment, with the production wiring
// except for the JWKS-backed verifier.
func (d tenantDeployment) host(t *testing.T) *tenantHost {
	t.Helper()
	return d.hostWith(t, tenantFlags{})
}

// hostWith is host with the tenant flags of tf. Tenant mode is on.
func (d tenantDeployment) hostWith(t *testing.T, tf tenantFlags) *tenantHost {
	t.Helper()
	return d.hostFlags(t, tf, nil)
}

// hostFlags is hostWith with edit applied to the server flags.
func (d tenantDeployment) hostFlags(t *testing.T, tf tenantFlags, edit func(*serverFlags)) *tenantHost {
	t.Helper()
	f := &serverFlags{projectDir: d.dir, bind: "127.0.0.1", port: "8080", jwtHeader: "X-Auth-Assertion", tenant: tf}
	f.tenant.enabled = true
	if edit != nil {
		edit(f)
	}
	shared, err := appbuild.DiscoverSharedBase(d.dir, script.NewEngine(), discoverOptions(f)...)
	require.NoError(t, err)
	resolver, err := tenant.NewClusterResolver(t.Context(), d.base)
	require.NoError(t, err)
	require.NoError(t, resolver.Check(t.Context()))

	s := &server{f: f, addr: "127.0.0.1:8080", mode: identityJWT, assertion: tenanthost.ReuseAssertion(orgVerifier{})}
	writer, err := tenant.NewProvisioner(d.base, tenant.AuditRoot(shared.CacheDir()))
	require.NoError(t, err)
	prov, err := provisionConfig(tf, writer, lifecycleRecorder{cacheDir: shared.CacheDir()})
	require.NoError(t, err)
	th, err := s.tenantHost(shared, resolver, tenantOptions{resident: 4, provision: prov}, orgVerifier{})
	require.NoError(t, err)
	th.resolver = resolver
	t.Cleanup(th.close)
	return th
}

// newTestTenantHost builds tenant mode over two freshly created tenants.
func newTestTenantHost(t *testing.T) *tenantHost {
	t.Helper()
	return newTenantDeployment(t).host(t)
}

func tenantCall(t *testing.T, th *tenantHost, token, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = th.addr
	req.Header.Set("Origin", "http://"+th.addr)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Auth-Assertion", token)
	}
	rec := httptest.NewRecorder()
	th.handler.ServeHTTP(rec, req)
	return rec
}

// TestTenantMode_TenantsCannotSeeEachOther is the acceptance test of
// TKT-D6MF3SW: through the HTTP API, with the production wiring, a task one
// tenant writes is invisible to the other, in a read by id, a list and a
// search.
func TestTenantMode_TenantsCannotSeeEachOther(t *testing.T) {
	th := newTestTenantHost(t)

	create := func(token, title string) string {
		rec := tenantCall(t, th, token, http.MethodPost, "/api/v1/tasks",
			map[string]any{"properties": map[string]any{"title": title}})
		require.Contains(t, []int{http.StatusOK, http.StatusCreated}, rec.Code, rec.Body.String())
		var out struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		require.NotEmpty(t, out.ID, rec.Body.String())
		return out.ID
	}
	idA := create("tok-org-a", "alpha secret")
	create("tok-org-b", "beta secret")

	// Read by id: A's task exists for A and not for B.
	require.Equal(t, http.StatusOK,
		tenantCall(t, th, "tok-org-a", http.MethodGet, "/api/v1/tasks/"+idA, nil).Code)

	for _, tc := range []struct{ token, own, foreign string }{
		{"tok-org-a", "alpha secret", "beta secret"},
		{"tok-org-b", "beta secret", "alpha secret"},
	} {
		list := tenantCall(t, th, tc.token, http.MethodGet, "/api/v1/tasks", nil)
		require.Equal(t, http.StatusOK, list.Code, list.Body.String())
		require.Contains(t, list.Body.String(), tc.own)
		require.NotContains(t, list.Body.String(), tc.foreign, "CROSS-TENANT LEAK in the list")

		search := tenantCall(t, th, tc.token, http.MethodGet, "/api/v1/_search?q=secret", nil)
		require.Equal(t, http.StatusOK, search.Code, search.Body.String())
		require.NotContains(t, search.Body.String(), tc.foreign, "CROSS-TENANT LEAK in search")
	}

	// The two tasks got ids from separate sequences, so the same id can name
	// a different task in B; what must hold is that B never sees A's title.
	other := tenantCall(t, th, "tok-org-b", http.MethodGet, "/api/v1/tasks/"+idA, nil)
	require.NotContains(t, other.Body.String(), "alpha secret", "CROSS-TENANT LEAK by id")
}

// TestTenantMode_FailsClosedOverRealTenants checks the denials with real
// tenants behind the host: none opens a store.
func TestTenantMode_FailsClosedOverRealTenants(t *testing.T) {
	th := newTestTenantHost(t)
	require.Equal(t, http.StatusUnauthorized,
		tenantCall(t, th, "", http.MethodGet, "/api/v1/tasks", nil).Code)
	require.Equal(t, http.StatusUnauthorized,
		tenantCall(t, th, "forged", http.MethodGet, "/api/v1/tasks", nil).Code)
	require.Equal(t, http.StatusForbidden,
		tenantCall(t, th, "tok-org-z", http.MethodGet, "/api/v1/tasks", nil).Code)
	require.Equal(t, http.StatusForbidden,
		tenantCall(t, th, "tok-", http.MethodGet, "/api/v1/tasks", nil).Code)
	require.Equal(t, 0, th.registry.Resident(), "a denial opened a tenant")

	// The shell loads without a tenant.
	require.Equal(t, http.StatusOK, tenantCall(t, th, "", http.MethodGet, "/", nil).Code)
	require.Equal(t, 0, th.registry.Resident())
}

// TestTenantMode_CreateServeSuspendErase is the lifecycle acceptance test of
// TKT-HF5KE12: tenants made with `tenant create` are served, a suspended
// one is refused and closed, and an erased one is gone with its data, while
// the other tenant is untouched.
func TestTenantMode_CreateServeSuspendErase(t *testing.T) {
	d := newTenantDeployment(t)
	th := d.host(t)
	post := func(token string) int {
		return tenantCall(t, th, token, http.MethodPost, "/api/v1/tasks",
			map[string]any{"properties": map[string]any{"title": "x"}}).Code
	}
	require.Contains(t, []int{http.StatusOK, http.StatusCreated}, post("tok-org-a"))
	require.Contains(t, []int{http.StatusOK, http.StatusCreated}, post("tok-org-b"))

	code, out, stderr := d.run(t, "", "show", "-project", d.dir, "org-a")
	require.Equal(t, 0, code, stderr)
	require.Contains(t, out, "active")

	// Suspend: the next request is refused, and revalidation closes it.
	code, _, stderr = d.run(t, "", "suspend", "-project", d.dir, "org-a")
	require.Equal(t, 0, code, stderr)
	require.Equal(t, http.StatusForbidden, tenantCall(t, th, "tok-org-a", http.MethodGet, "/api/v1/tasks", nil).Code)
	th.registry.Revalidate(t.Context())
	require.Equal(t, 1, th.registry.Resident(), "the suspended tenant stayed open")

	// Erasing is refused while a server holds the tenant; org-b is open, so
	// erasing it first fails and records the attempt.
	code, _, stderr = d.run(t, "", "erase", "-project", d.dir, "-force", "org-b")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "locked")
	code, _, _ = d.run(t, "", "resume", "-project", d.dir, "org-b")
	require.Equal(t, 1, code, "an erasing tenant was resumed")

	// Erase org-a with the typed confirmation.
	schemaA, err := tenant.SchemaFor("org-a")
	require.NoError(t, err)
	auditA := filepath.Join(tenant.AuditRoot(filepath.Join(d.dir, ".rela")), schemaA)
	require.NoError(t, os.MkdirAll(auditA, 0o750))
	code, out, stderr = d.eraseOnceClosed(t, "org-a\n", "org-a")
	require.Equal(t, 0, code, stderr)
	require.Contains(t, out, "dropped")
	require.NotContains(t, out+stderr, d.base, "the output carries the DSN")
	_, err = os.Stat(auditA)
	require.ErrorIs(t, err, os.ErrNotExist)
	code, out, _ = d.run(t, "", "show", "-project", d.dir, "org-a")
	require.Equal(t, 0, code)
	require.Contains(t, out, "erased at ")
	require.NotContains(t, out, "does not exist")
	// Erasing again, as on another server host, removes that host's audit
	// directory and leaves the tombstone.
	require.NoError(t, os.MkdirAll(auditA, 0o750))
	code, out, stderr = d.run(t, "", "erase", "-project", d.dir, "-force", "org-a")
	require.Equal(t, 0, code, stderr)
	require.Contains(t, out, "audit directory removed")
	_, err = os.Stat(auditA)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Equal(t, http.StatusForbidden, tenantCall(t, th, "tok-org-a", http.MethodGet, "/api/v1/tasks", nil).Code)

	rec, err := os.ReadFile(filepath.Join(d.dir, ".rela", "audit", erasureLog))
	require.NoError(t, err)
	require.Contains(t, string(rec), `"ok":true`)
	require.Contains(t, string(rec), `"ok":false`)

	// org-b was never erased: its row is erasing, so it is no longer served.
	// The host closes it on revalidation, and the erase can then finish.
	th.registry.Revalidate(t.Context())
	require.Equal(t, 0, th.registry.Resident())
	code, _, stderr = d.eraseOnceClosed(t, "", "-force", "org-b")
	require.Equal(t, 0, code, stderr)
}

// TestTenantCommand_CreateRefusals pins the create refusals over a real
// database: a second create, and a schema that exists without a row.
func TestTenantCommand_CreateRefusals(t *testing.T) {
	d := newTenantDeployment(t)
	code, _, stderr := d.run(t, "", "create", "-project", d.dir, "org-a")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "already exists")

	schema, err := tenant.SchemaFor("org-c")
	require.NoError(t, err)
	conn, err := pgstore.ConnectDirect(t.Context(), d.base)
	require.NoError(t, err)
	defer func() { _ = conn.Close(context.Background()) }()
	_, err = conn.Exec(t.Context(), "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize())
	require.NoError(t, err)
	code, _, stderr = d.run(t, "", "create", "-project", d.dir, "org-c")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "-adopt")
	code, _, stderr = d.run(t, "", "create", "-project", d.dir, "-adopt", "org-c")
	require.Equal(t, 0, code, stderr)
}

// TestRefuseTenantDeployment_TenantDatabase pins that a server without
// tenant mode refuses a database that serves tenants.
func TestRefuseTenantDeployment_TenantDatabase(t *testing.T) {
	d := newTenantDeployment(t)
	err := refuseTenantDeployment(t.Context(), d.dir, d.env)
	require.ErrorIs(t, err, tenant.ErrTenantDatabase)
}

// TestTenantMode_RevokeRacesLastRelease runs a revalidation against the
// last release of a suspended tenant on a real resident: the tenant closes,
// and after a resume it is served by a fresh resident. Revoke and Close may
// both end the app's streams; tenantResident.retire makes that happen once.
func TestTenantMode_RevokeRacesLastRelease(t *testing.T) {
	d := newTenantDeployment(t)
	th := d.host(t)
	for range 3 {
		lease, err := th.registry.Acquire(t.Context(), "org-a")
		require.NoError(t, err)
		code, _, stderr := d.run(t, "", "suspend", "-project", d.dir, "org-a")
		require.Equal(t, 0, code, stderr)

		var wg sync.WaitGroup
		wg.Go(func() { th.registry.Revalidate(t.Context()) })
		wg.Go(lease.Release)
		wg.Wait()
		require.Eventually(t, func() bool { return th.registry.Resident() == 0 }, 5*time.Second, 10*time.Millisecond)

		code, _, stderr = d.run(t, "", "resume", "-project", d.dir, "org-a")
		require.Equal(t, 0, code, stderr)
		// The revoked resident may still be closing; the next acquire
		// opens a fresh one once it has.
		require.Eventually(t, func() bool {
			l, err := th.registry.Acquire(t.Context(), "org-a")
			if err != nil {
				return false
			}
			l.Release()
			return true
		}, 5*time.Second, 20*time.Millisecond)
	}
}

// TestTenantMode_LazyProvisioning is the acceptance test of TKT-TNPRV8 over
// a real database: a verified org with no tenant is answered 202, its
// tenant is created in the background, and it is served afterwards without
// a restart. With provisioning off the same org stays a 403.
func TestTenantMode_LazyProvisioning(t *testing.T) {
	d := newTenantDeployment(t)

	off := d.host(t)
	require.Equal(t, http.StatusForbidden,
		tenantCall(t, off, "tok-org-new", http.MethodGet, "/api/v1/tasks", nil).Code)

	th := d.hostWith(t, tenantFlags{provision: "lazy"})
	first := tenantCall(t, th, "tok-org-new", http.MethodGet, "/api/v1/tasks", nil)
	require.Equal(t, http.StatusAccepted, first.Code, first.Body.String())
	require.JSONEq(t, `{"status":"provisioning"}`, first.Body.String())

	deadline := time.Now().Add(time.Minute)
	for {
		rec := tenantCall(t, th, "tok-org-new", http.MethodGet, tenanthost.StatusPath, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		if strings.Contains(rec.Body.String(), "active") {
			break
		}
		require.True(t, time.Now().Before(deadline), "tenant not provisioned in time: %s", rec.Body.String())
		time.Sleep(50 * time.Millisecond)
	}
	requireLifecycleLine(t, d.dir, `"operator":"system:provision"`, `"action":"create"`, `"org_id":"org-new"`,
		`"schema":"`+mustSchema(t, "org-new")+`"`, `"ok":true`)
	rec := tenantCall(t, th, "tok-org-new", http.MethodPost, "/api/v1/tasks",
		map[string]any{"properties": map[string]any{"title": "fresh"}})
	require.Contains(t, []int{http.StatusOK, http.StatusCreated}, rec.Code, rec.Body.String())
	list := tenantCall(t, th, "tok-org-a", http.MethodGet, "/api/v1/tasks", nil)
	require.NotContains(t, list.Body.String(), "fresh", "CROSS-TENANT LEAK after provisioning")

	// Erased, the org is never provisioned again on its own: the next
	// request is a plain 403, not a 202 that recreates it.
	code, _, _ := d.run(t, "", "erase", "-project", d.dir, "-force", "org-new")
	require.Equal(t, 1, code, "the erase ran while the host held the tenant")
	th.registry.Revalidate(t.Context())
	code, _, stderr := d.eraseOnceClosed(t, "", "-force", "org-new")
	require.Equal(t, 0, code, stderr)
	after := tenantCall(t, th, "tok-org-new", http.MethodGet, "/api/v1/tasks", nil)
	require.Equal(t, http.StatusForbidden, after.Code, after.Body.String())
	after = tenantCall(t, th, "tok-org-new", http.MethodGet, tenanthost.StatusPath, nil)
	require.Equal(t, http.StatusForbidden, after.Code, after.Body.String())

	// Only the operator's explicit recreate brings it back, empty.
	code, _, stderr = d.run(t, "", "create", "-project", d.dir, "org-new")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "-recreate")
	code, _, stderr = d.run(t, "", "create", "-project", d.dir, "-recreate", "org-new")
	require.Equal(t, 0, code, stderr)
	list = tenantCall(t, th, "tok-org-new", http.MethodGet, "/api/v1/tasks", nil)
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	require.NotContains(t, list.Body.String(), "fresh", "the recreated tenant kept data from before the erasure")
}

// requireLifecycleLine fails unless a line of the project's lifecycle log
// contains every one of want.
func requireLifecycleLine(t *testing.T, dir string, want ...string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, ".rela", "audit", lifecycleLog))
	require.NoError(t, err)
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		if containsAll(line, want) {
			return
		}
	}
	t.Fatalf("no lifecycle record with %v in:\n%s", want, raw)
}

func mustSchema(t *testing.T, orgID string) string {
	t.Helper()
	schema, err := tenant.SchemaFor(orgID)
	require.NoError(t, err)
	return schema
}

func containsAll(s string, subs []string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}

// TestTenantMode_IDPChangesAreRecorded pins that a suspension and a resume
// the IdP causes are written to the lifecycle log under the system actor,
// as an operator's are under the operator's name, and that a call that
// changes nothing writes nothing.
func TestTenantMode_IDPChangesAreRecorded(t *testing.T) {
	d := newTenantDeployment(t)
	writer, err := tenant.NewProvisioner(d.base, tenant.AuditRoot(filepath.Join(d.dir, ".rela")))
	require.NoError(t, err)
	a := idpSuspensionAdapter{w: writer, log: lifecycleRecorder{cacheDir: filepath.Join(d.dir, ".rela")}}

	changed, err := a.SuspendForIDP(t.Context(), "org-a")
	require.NoError(t, err)
	require.True(t, changed)
	requireLifecycleLine(t, d.dir, `"operator":"system:idp"`, `"action":"suspend"`, `"org_id":"org-a"`, `"ok":true`)
	before, err := os.ReadFile(filepath.Join(d.dir, ".rela", "audit", lifecycleLog))
	require.NoError(t, err)

	changed, err = a.SuspendForIDP(t.Context(), "org-a")
	require.NoError(t, err)
	require.False(t, changed)
	after, err := os.ReadFile(filepath.Join(d.dir, ".rela", "audit", lifecycleLog))
	require.NoError(t, err)
	require.Equal(t, string(before), string(after), "a suspension that changed nothing was recorded")

	changed, err = a.ResumeForIDP(t.Context(), "org-a")
	require.NoError(t, err)
	require.True(t, changed)
	requireLifecycleLine(t, d.dir, `"operator":"system:idp"`, `"action":"resume"`, `"org_id":"org-a"`, `"ok":true`)
}

// saasDataEntry configures a shell command and git sync, which tenant mode
// must not serve.
const saasDataEntry = `app:
  name: Tasks
git:
  enabled: true
  branch: main
commands:
  touch:
    label: Touch
    script: touch command-ran
    context: global
    permission: command:touch
actions:
  probe:
    label: Probe
    script: probe.lua
    capabilities: {secrets: [token]}
`

// saasProbeAction reports what an action script sees of the host's secret.
const saasProbeAction = `local _, v = pcall(function() return rela.secrets.token end)
return {message = "saw: " .. tostring(v)}
`

// TestTenantMode_SaaSProfile is the acceptance test of TKT-3RWQ1PK over
// real tenants: commands are refused and not offered, git sync answers as
// not configured, declarative hooks need an assertion, the host's secrets
// and ai.yaml are withheld unless shared, and the remote MCP server has no
// Lua tools.
func TestTenantMode_SaaSProfile(t *testing.T) {
	d := newTenantDeploymentWith(t, map[string]string{
		"app.yaml":           saasDataEntry,
		".rela/secrets.yaml": "token: operator-token\n",
		"actions/probe.lua":  saasProbeAction,
		// ada may sync and run the command, so only tenant mode refuses them.
		"acl.yaml": strings.Replace(tenantACL, "    update: [task]\n",
			"    update: [task]\n    permissions: [git:sync, command:touch]\n", 1),
	})
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", filepath.Join(t.TempDir(), "none")}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = d.dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	th := d.hostFlags(t, tenantFlags{}, func(f *serverFlags) { f.remoteMCP = toggleOn })

	t.Run("commands are refused", func(t *testing.T) {
		rec := tenantCall(t, th, "tok-org-a", http.MethodPost, "/api/command/touch", nil)
		require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), "/errors/commands_disabled_in_tenant_mode")
		_, err := os.Stat(filepath.Join(d.dir, "command-ran"))
		require.ErrorIs(t, err, os.ErrNotExist, "the command ran")

		list := tenantCall(t, th, "tok-org-a", http.MethodGet, "/api/v1/_commands?page_type=dashboard", nil)
		require.Equal(t, http.StatusOK, list.Code, list.Body.String())
		require.NotContains(t, list.Body.String(), "touch", "tenant mode offers a command")
	})

	t.Run("git sync is off", func(t *testing.T) {
		rec := tenantCall(t, th, "tok-org-a", http.MethodPost, "/api/git/sync", nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), "git not configured")
		status := tenantCall(t, th, "tok-org-a", http.MethodGet, "/api/git/status", nil)
		require.Contains(t, status.Body.String(), `"available":false`)
	})

	t.Run("declarative hooks need an assertion", func(t *testing.T) {
		rec := tenantCall(t, th, "", http.MethodPost, "/hooks/deploy", map[string]any{})
		require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	})

	t.Run("host config", func(t *testing.T) {
		secretsOf := func(th *tenantHost) error {
			lease, err := th.registry.Acquire(t.Context(), "org-a")
			require.NoError(t, err)
			defer lease.Release()
			sec, err := lease.Value().opened.Services.LuaReadDeps().Host.Secrets("")
			if err == nil {
				require.Equal(t, "operator-token", sec["token"])
			}
			return err
		}
		err := secretsOf(th)
		require.ErrorIs(t, err, lua.ErrHostConfigWithheld)
		require.Contains(t, err.Error(), "-tenant-shared-host-config")

		shared := d.hostWith(t, tenantFlags{sharedHostConfig: true})
		require.NoError(t, secretsOf(shared), "-tenant-shared-host-config shares the secrets")
	})

	t.Run("an action script sees the host config withheld", func(t *testing.T) {
		rec := tenantCall(t, th, "tok-org-a", http.MethodPost, "/api/v1/_action/probe", map[string]any{})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), "-tenant-shared-host-config")
		require.NotContains(t, rec.Body.String(), "operator-token")
	})

	t.Run("remote MCP has no Lua tools", func(t *testing.T) {
		ts := httptest.NewServer(th.handler)
		t.Cleanup(ts.Close)
		client := mcpgo.NewClient(&mcpgo.Implementation{Name: "test", Version: "0"}, nil)
		cs, err := client.Connect(t.Context(), &mcpgo.StreamableClientTransport{
			Endpoint: ts.URL + httpapi.MCPPath, DisableStandaloneSSE: true,
			HTTPClient: &http.Client{Transport: assertionTransport{token: "tok-org-a", host: th.addr}},
		}, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = cs.Close() })
		tools, err := cs.ListTools(t.Context(), nil)
		require.NoError(t, err)
		require.NotEmpty(t, tools.Tools)
		for _, tool := range tools.Tools {
			require.False(t, strings.HasPrefix(tool.Name, "lua_"), "tenant mode's remote MCP lists %s", tool.Name)
		}
	})
}

// assertionTransport sends every request as the tenant's caller: with its
// assertion, and with the Host and Origin the server's security config
// accepts.
type assertionTransport struct{ token, host string }

func (a assertionTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host = a.host
	r.Header.Set("Origin", "http://"+a.host)
	r.Header.Set("X-Auth-Assertion", a.token)
	return http.DefaultTransport.RoundTrip(r)
}

// TestTenantMode_ReadOnlyTenantRefusesWrites pins the host's read-only
// wiring (TKT-59HWQ76): once the tenant API makes a tenant read-only, its
// next write through the production host is refused and its reads still
// work, while another tenant is untouched.
func TestTenantMode_ReadOnlyTenantRefusesWrites(t *testing.T) {
	d := newTenantDeployment(t)
	th := d.host(t)
	ctx := t.Context()
	writer, err := tenant.NewProvisioner(d.base, tenant.AuditRoot(t.TempDir()))
	require.NoError(t, err)
	task := func(title string) map[string]any {
		return map[string]any{"properties": map[string]any{"title": title}}
	}
	write := func(token, title string) *httptest.ResponseRecorder {
		return tenantCall(t, th, token, http.MethodPost, "/api/v1/tasks", task(title))
	}
	require.Contains(t, []int{http.StatusOK, http.StatusCreated}, write("tok-org-a", "before").Code)

	_, err = writer.Apply(ctx, "org-a", tenant.Change{State: new(tenant.StateReadOnly)})
	require.NoError(t, err)
	refused := write("tok-org-a", "during")
	require.Equal(t, http.StatusForbidden, refused.Code, refused.Body.String())
	require.Contains(t, refused.Body.String(), "tenant_read_only")
	list := tenantCall(t, th, "tok-org-a", http.MethodGet, "/api/v1/tasks", nil)
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	require.Contains(t, list.Body.String(), "before")
	require.NotContains(t, list.Body.String(), "during")
	require.Contains(t, []int{http.StatusOK, http.StatusCreated}, write("tok-org-b", "other").Code,
		"read-only reached another tenant")

	_, err = writer.Apply(ctx, "org-a", tenant.Change{State: new(tenant.StateActive)})
	require.NoError(t, err)
	require.Contains(t, []int{http.StatusOK, http.StatusCreated}, write("tok-org-a", "after").Code)
}
