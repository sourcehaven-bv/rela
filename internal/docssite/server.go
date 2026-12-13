// Package docssite stands up a manual's scratch project and server for the
// rela-docs api{}, screenshot{} and page{} islands. It seeds a temp project
// with the manual's fixtures, serves the API (and a UI, when one is linked)
// from an httptest server, and maps a role header to a principal.
//
// It is a SEPARATE package from internal/docs: it pulls in appbuild and
// httpapi, which the core doc language must not carry. internal/docs depends
// on it only through the consumer-side docs.Capturer and docs.APIClient
// interfaces, injected by the CLI. The browser is not here: it is a
// [doccapture.Capturer] that ships with the UI (DEC-QN21QLD).
package docssite

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/cmdexec"
	"github.com/Sourcehaven-BV/rela/internal/docs"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/pkg/doccapture"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// roleHeader carries the requested ACL role from a browser navigation or an
// api{} request to the server's principal resolver, so one reused server can
// serve different `as=` roles across islands (DR-S1).
const roleHeader = doccapture.RoleHeader

// project holds a stood-up temp-project data-entry server: its temp dir, the
// appbuild services (closed on teardown), and the httptest server.
type project struct {
	dir string
	svc *appbuild.Services
	// scratchCleanup releases the throwaway BACKEND the temp project was
	// pointed at (a no-op on the fs build, a DROP SCHEMA on postgres). Separate
	// from removing dir, because on postgres the data does not live there.
	scratchCleanup func()
	server         *httptest.Server
	assignee       func(role string) principal.Principal
	// byRole is the role→user index behind assignee, kept so a caller can
	// distinguish an unknown role from a known one (see resolveRole).
	byRole map[string]string
	// seeded is how many seed ops have been applied to the store. The manual's
	// seed grows as create()/link() islands run; each screenshot{} passes the
	// FULL accumulated seed, so we apply only the new tail before capturing —
	// otherwise an entity created after the server stood up would be missing.
	seeded int
}

// syncSeed applies any seed ops beyond those already applied to the running
// store, so a screenshot{} of an entity created after standUp still renders.
//
// The watermark is POSITIONAL, which is only sound because docRuntime.seedOps is
// append-only: each call must pass the same prefix it passed last time, with new
// ops appended. If a caller ever rewrote or reordered the prefix, the already-
// applied ops would be skipped silently and every later assertion would be about
// a store that does not match the manual. Nothing in the type enforces this, so
// it is stated here.
func (p *project) syncSeed(ctx context.Context, seed []docs.SeedOp) error {
	if p.seeded > len(seed) {
		return fmt.Errorf("seed shrank from %d to %d ops: the seed must be append-only, "+
			"or already-applied ops are silently skipped", p.seeded, len(seed))
	}
	if p.seeded >= len(seed) {
		return nil
	}
	sctx, err := seedContext(ctx, p.svc, p.assignee(""))
	if err != nil {
		return err
	}
	if err := docs.ApplySeedWith(sctx, p.svc.Store(), p.svc.EntityManager(), seed[p.seeded:]); err != nil {
		return err
	}
	p.seeded = len(seed)
	return nil
}

// seedContext is the seed replay's request edge. It stamps the principal the
// seed writes as (the default-role user, so an `edit` in any island is
// authorized and attributed the same way) and resolves it into svc's ACL
// request scope.
func seedContext(ctx context.Context, svc *appbuild.Services, who principal.Principal) (context.Context, error) {
	bind, err := appbuild.IdentityBinder(svc)
	if err != nil {
		return ctx, err
	}
	out, err := bind(principal.With(ctx, who))
	if err != nil {
		return ctx, fmt.Errorf("resolve seed principal: %w", err)
	}
	return out, nil
}

// standUp copies the documented project's schema/config into a temp dir, seeds
// it by replaying the manual's create/link ops against the fsstore, and starts
// an httptest server. The server's principal resolver maps the per-request
// role header to a principal assigned that role in acl.yaml. ui is the UI the
// server mounts next to the API; nil serves the API only. The temp project
// opens with appbuild.At, never Discover: discovery walks upward and could
// open a real project above TMPDIR (TKT-SK2QQW). SetWorldNeighbors and
// SetNextActions are wired because figures show what they render.
func standUp(ctx context.Context, projectDir string, seed []docs.SeedOp, ui uihost.Builder) (*project, error) {
	tmp, err := os.MkdirTemp("", "rela-docscapture-*")
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(tmp, "project")
	//nolint:contextcheck // filesystem copy of static schema files is not request-scoped
	if cerr := copyProjectSchema(projectDir, dir); cerr != nil {
		_ = os.RemoveAll(tmp)
		return nil, cerr
	}

	scratchOpts, scratchCleanup, err := scratchBackend(ctx, dir)
	if err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}

	//nolint:contextcheck // project construction is not request-scoped
	svc, err := appbuild.At(dir, script.NewEngine(), scratchOpts...)
	if err != nil {
		scratchCleanup()
		_ = os.RemoveAll(tmp)
		return nil, fmt.Errorf("open temp project: %w", err)
	}

	assignee := buildRoleAssignee(dir)
	roles := roleIndex(dir)

	seedCtx, serr := seedContext(ctx, svc, assignee(""))
	if serr != nil {
		svc.Close()
		scratchCleanup()
		_ = os.RemoveAll(tmp)
		return nil, serr
	}

	if serr := docs.ApplySeedWith(seedCtx, svc.Store(), svc.EntityManager(), seed); serr != nil {
		svc.Close()
		scratchCleanup()
		_ = os.RemoveAll(tmp)
		return nil, fmt.Errorf("seed temp project: %w", serr)
	}

	app, err := httpapi.NewApp( //nolint:contextcheck // app construction is not request-scoped
		svc.FS(), svc.Paths(), svc.ProjectFiles(), svc.Templater(), svc.Meta(), svc.Store(), svc.Versions(),
		svc.EntityManager(), svc.Searcher(), svc.VisibleSearcher(), svc.ACL(),
		httpapi.NopFieldVerdictResolver{},
		svc.Audit(),
		svc.State(),
		httpapi.UngatedCommandAuthorizer(),
		appbuild.CompiledWorlds(svc),
	)
	if err != nil {
		svc.Close()
		scratchCleanup()
		_ = os.RemoveAll(tmp)
		return nil, fmt.Errorf("build data-entry app: %w", err)
	}
	if err := httpapi.SetWorldNeighbors(app, svc.Store(), appbuild.RelationScopes(svc)); err != nil {
		svc.Close()
		scratchCleanup()
		_ = os.RemoveAll(tmp)
		return nil, fmt.Errorf("wire world neighbors: %w", err)
	}

	if err := app.SetNextActions(svc.UserState(), appbuild.NextActionMatchers); err != nil {
		svc.Close()
		scratchCleanup()
		_ = os.RemoveAll(tmp)
		return nil, fmt.Errorf("wire next actions: %w", err)
	}

	if err := app.SetViewConditions(httpapi.AdaptViewConditions(appbuild.ViewConditions)); err != nil {
		svc.Close()
		scratchCleanup()
		_ = os.RemoveAll(tmp)
		return nil, fmt.Errorf("wire view conditions: %w", err)
	}

	app.SetPrincipalResolver(func(r *http.Request) principal.Principal {
		return assignee(r.Header.Get(roleHeader))
	})

	p := &project{
		dir: tmp, svc: svc, scratchCleanup: scratchCleanup,
		assignee: assignee, byRole: roles, seeded: len(seed),
	}
	p.server = httptest.NewServer(app.NewRouter(httpapi.WithUI(ui)))
	return p, nil
}

// close tears the project down. svc.Close must run before scratchCleanup:
// the scratch DROP SCHEMA waits on the store's own pool otherwise, and
// leaves the schema behind when its timeout runs out.
func (p *project) close() {
	if p == nil {
		return
	}
	if p.server != nil {
		p.server.Close()
	}
	if p.svc != nil {
		p.svc.Close()
	}
	if p.scratchCleanup != nil {
		p.scratchCleanup()
	}
	if p.dir != "" {
		_ = os.RemoveAll(p.dir)
	}
}

// copyProjectSchema copies the schema/config files the SPA needs (metamodel,
// data-entry config, acl, templates) into dst; entities are seeded separately.
func copyProjectSchema(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dst, ".rela"), 0o755); err != nil {
		return err
	}
	for _, name := range []string{
		"schema.yaml", "metamodel.yaml",
		"data-entry.yaml", "acl.yaml", "schedules.yaml", "realtime.yaml",
	} {
		if err := copyIfExists(filepath.Join(src, name), filepath.Join(dst, name)); err != nil {
			return err
		}
	}
	for _, d := range []string{"templates", "scripts", "lib", "actions", "apps", "documents"} {
		if err := copyDirIfExists(filepath.Join(src, d), filepath.Join(dst, d)); err != nil {
			return err
		}
	}
	return nil
}

// copyIfExists copies src to dst, treating a missing src as a no-op.
//
// Both paths are built by copyProjectSchema from a fixed set of literal
// filenames: dst under a temp dir this process just created, src under the
// operator's --project root. No caller- or manual-supplied string reaches
// either, so there is no traversal surface here.
func copyIfExists(src, dst string) error {
	data, err := os.ReadFile(src)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// #nosec G703 -- dst is filepath.Join(<os.MkdirTemp dir>, <literal name>);
	// the only non-constant part is a temp dir this process created.
	return os.WriteFile(dst, data, 0o644)
}

func copyDirIfExists(src, dst string) error {
	info, err := os.Stat(src)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return nil
	}
	cmd := exec.CommandContext(context.Background(), "cp", "-r", src, dst)
	cmd.Env = cmdexec.Environ()
	if out, cerr := cmd.CombinedOutput(); cerr != nil {
		return fmt.Errorf("copy %s: %w: %s", src, cerr, out)
	}
	return nil
}

// roleIndex returns the role→user index for the project's acl.yaml, so a caller
// can validate a requested role name. Empty when there is no policy, in which
// case no validation is possible and none is done.
func roleIndex(projectDir string) map[string]string {
	byRole := map[string]string{}
	pol, err := acl.LoadPolicy(filepath.Join(projectDir, "acl.yaml"))
	if err != nil {
		return byRole
	}
	for user, role := range pol.Assignments {
		if _, seen := byRole[role]; !seen {
			byRole[role] = user
		}
	}
	return byRole
}

// buildRoleAssignee returns a function mapping a requested role name to a
// principal assigned that role in acl.yaml. acl.yaml Assignments are User→role;
// we invert to role→a User holding it. When the requested role is empty or
// unknown, it falls back to any assigned user (so a real Declarative ACL admits
// the SPA's reads — an unstamped "unknown" principal is rejected). When there is
// no acl.yaml / no assignments, any stamped user is fine (NopACL admits all).
func buildRoleAssignee(projectDir string) func(role string) principal.Principal {
	byRole := map[string]string{}
	var defaultUser string
	if pol, err := acl.LoadPolicy(filepath.Join(projectDir, "acl.yaml")); err == nil {
		for user, role := range pol.Assignments {
			if _, seen := byRole[role]; !seen {
				byRole[role] = user
			}
		}
		defaultUser = pickDefaultUser(pol, byRole)
	}
	if defaultUser == "" {
		defaultUser = "docs-capture"
	}
	return func(role string) principal.Principal {
		p, _ := resolveRole(byRole, defaultUser, role)
		return p
	}
}

// pickDefaultUser chooses the principal an empty `as=` resolves to: a user
// holding the WIDEST update grant, chosen DETERMINISTICALLY.
//
// A narrow or arbitrarily chosen role renders a form read-only, or has a
// seeded `edit` refused, intermittently and without naming the cause.
// A grant of `*` wins over any explicit list; ties break on the role name.
// Returns "" when no assigned role can update, leaving the caller's fallback.
func pickDefaultUser(pol *acl.Policy, byRole map[string]string) string {
	var best string
	for _, name := range sortedRoleNames(pol.Roles) {
		role := pol.Roles[name].Widest()
		if len(role.Update) == 0 {
			continue
		}
		u, ok := byRole[name]
		if !ok {
			continue
		}
		if grantsAllTypes(role.Update) {
			return u
		}
		if best == "" {
			best = u
		}
	}
	if best != "" {
		return best
	}
	names := make([]string, 0, len(byRole))
	for r := range byRole {
		names = append(names, r)
	}
	slices.Sort(names)
	if len(names) > 0 {
		return byRole[names[0]]
	}
	return ""
}

// resolveRole maps a requested role to a principal and reports whether the role
// was KNOWN. The bool is the whole point: an unknown role silently resolves to
// defaultUser — a user chosen for having UPDATE grants — so `as="vewer"` runs as
// the editor and an assertion passes for entirely the wrong reason. Callers that
// know the role was explicitly named (api{}) refuse an unknown one; the empty
// `as=` default stays a legitimate fallback.
func resolveRole(byRole map[string]string, defaultUser, role string) (principal.Principal, bool) {
	user := defaultUser
	known := true
	if role != "" {
		u, ok := byRole[role]
		if ok {
			user = u
		} else {
			known = false
		}
	}
	return principal.Principal{User: user, Tool: principal.ToolDataEntry}, known
}

// errUnknownRole marks an `as=` that names no role in acl.yaml. It is a
// property of the document, so a capture must not retry it.
var errUnknownRole = errors.New("unknown role")

// requireKnownRole refuses an `as=` naming a role no principal in acl.yaml
// holds. The assignee resolves an unknown role to a privileged default user,
// so a typo'd role would run the island as the editor and its assertion would
// pass for the wrong reason — the vacuous-pass shape every island (api{},
// screenshot{}, page{}) must refuse alike. Only checked when the project HAS
// assignments to check against; an empty `as` is the default principal.
func (p *project) requireKnownRole(as string) error {
	if as == "" || len(p.byRole) == 0 {
		return nil
	}
	if _, ok := p.byRole[as]; ok {
		return nil
	}
	return fmt.Errorf(
		"%w: as=%q: no principal is assigned that role in acl.yaml, and an unknown role "+
			"falls back to a privileged default — so this request would run as someone "+
			"else. Known roles: %s", errUnknownRole, as, strings.Join(knownRoles(p.byRole), ", "))
}

// knownRoles lists the roles that have an assigned user, for a failure message.
func knownRoles(byRole map[string]string) []string {
	out := make([]string, 0, len(byRole))
	for r := range byRole {
		out = append(out, r)
	}
	slices.Sort(out)
	return out
}

// sortedRoleNames lists role names in a stable order, so the default-principal
// choice cannot vary between runs of the same build.
func sortedRoleNames(roles map[string]acl.RoleDef) []string {
	out := make([]string, 0, len(roles))
	for name := range roles {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// grantsAllTypes reports whether a grant list is the unrestricted `*`.
func grantsAllTypes(grants []string) bool {
	return slices.Contains(grants, "*")
}
