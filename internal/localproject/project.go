// Package localproject opens a rela project for a single local user, as the
// desktop app does: no read ACL, the desktop principal, ungated commands,
// secrets in the OS keychain, and documents (.rela files) on the sqlite
// build. Only pkg/relaapp imports it; a network server must never open a
// project this way.
package localproject

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/dataentrywire"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/scheduler"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/storage"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

// ErrInUse marks an open refused because another handle holds the
// project's database.
var ErrInUse = errors.New("the project is open in another window or process")

// DatabaseOp names one import or export on a project database.
type DatabaseOp int

// The database actions of [RunDatabaseOp].
const (
	ImportConfigOp DatabaseOp = iota + 1
	ExportConfigOp
	ImportDataOp
	ExportDataOp
)

// desktopAudit is the audit sink of every project the desktop opens: none.
// The audit log answers "who changed what" for the operators of a shared
// server; on the desktop there is one user, and the version history in the
// database already answers it. The CLI and rela-server keep their sinks.
var desktopAudit audit.Audit = audit.Nop{}

// Project is one opened local project: its services, and its data-entry app
// unless the project still needs a data-entry.yaml.
type Project struct {
	opened  string
	fsys    storage.FS
	paths   *project.Context
	svc     *appbuild.Services
	app     *httpapi.App
	secrets *keychainSecrets
}

// Open opens the project at path, a folder or a .rela document. kc holds
// the project's secrets and connector tokens.
//
// Nil: kc is accepted; secrets are then read from .rela only and the
// project has no settings.
func Open(path string, kc Keychain) (*Project, error) {
	if path == "" {
		return nil, errors.New("localproject: empty path")
	}
	canonical, err := canonicalPath(path)
	if err != nil {
		return nil, err
	}
	fsys, paths, err := discoverProject(canonical)
	if err != nil {
		return nil, err
	}
	var secrets *keychainSecrets
	if kc != nil {
		if secrets, err = newKeychainSecrets(kc); err != nil {
			return nil, err
		}
	}
	svc, err := appbuild.New(appbuild.Config{
		FS:           fsys,
		Paths:        paths,
		ScriptEngine: script.NewEngine(),
		Audit:        desktopAudit,
	}, projectOptions(paths.CacheDir, secrets)...)
	if err != nil {
		return nil, inUse(err)
	}
	p := &Project{opened: canonical, fsys: fsys, paths: paths, svc: svc, secrets: secrets}
	if err := p.build(); err != nil {
		_ = svc.Close()
		return nil, err
	}
	return p, nil
}

// build checks the backend and builds the app, unless data-entry.yaml is
// missing. data-entry.yaml is read through the project's loader, not looked
// up on disk: a project may carry it in its database.
func (p *Project) build() error {
	if err := appbuild.RequireSyncBackend(p.svc); err != nil {
		return err
	}
	_, err := p.svc.ProjectFiles().Load(context.Background(), httpapi.ConfigFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	app, err := newDesktopApp(p.fsys, p.paths, p.svc)
	if err != nil {
		return err
	}
	p.app = app
	return nil
}

// canonicalPath is path made absolute with its symlinks resolved, so the
// keychain place of a project is the same however it is reached.
func canonicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", path, err)
	}
	return resolved, nil
}

// NeedsSetup reports whether the project has no data-entry.yaml yet.
func (p *Project) NeedsSetup() bool { return p.app == nil }

// Root is the project root: for a document, its private workspace.
func (p *Project) Root() string { return p.paths.Root }

// Opened is what the project was opened from: its folder, or for a
// document its .rela file.
func (p *Project) Opened() string { return p.opened }

// Name is the project's display name: a document's file name, else the
// app name from data-entry.yaml, else the folder name.
func (p *Project) Name() string {
	switch {
	case p.paths.DatabaseFile != "":
		return DocumentName(p.paths.DatabaseFile)
	case p.app != nil:
		return p.app.ProjectName()
	}
	return filepath.Base(p.paths.Root)
}

// Schema summarizes the project's metamodel.
func (p *Project) Schema() uihost.SchemaSummary { return httpapi.SchemaSummaryOf(p.svc.Meta()) }

// UIConfig is the loaded data-entry.yaml; nil while the project needs setup.
func (p *Project) UIConfig() *uiconf.Config {
	if p.app == nil {
		return nil
	}
	return p.app.Cfg()
}

// Handler builds the data-entry router with ui.
func (p *Project) Handler(ui uihost.Builder) http.Handler {
	return p.app.NewRouter(httpapi.WithUI(ui))
}

// Close closes the project's services.
func (p *Project) Close() error { return p.svc.Close() }

// WriteSetup closes the project and writes a data-entry.yaml generated from
// its schema: inside the document, or into the project root.
func (p *Project) WriteSetup(ctx context.Context, appName string) error {
	config := []byte(generateDataEntryConfig(appName, p.svc.Meta()))
	if err := p.svc.Close(); err != nil {
		return err
	}
	if IsDocument(p.opened) {
		return inUse(storeDocumentConfig(ctx, p.opened, httpapi.ConfigFile, config))
	}
	return os.WriteFile(filepath.Join(p.paths.Root, httpapi.ConfigFile), config, 0o644)
}

// IdentityBinder binds the identity of the principal on a context, for
// background work.
func (p *Project) IdentityBinder() (func(context.Context) (context.Context, error), error) {
	return appbuild.IdentityBinder(p.svc)
}

// StartBackground starts the scheduler, lease watcher, realtime worker,
// flow worker and channel hint follower. All stop with ctx; the returned
// channel closes once all have, and is awaited before the services close.
func (p *Project) StartBackground(ctx context.Context) (<-chan struct{}, error) {
	bind, err := appbuild.IdentityBinder(p.svc)
	if err != nil {
		return nil, err
	}
	cards, err := httpapi.CardFigures(p.app)
	if err != nil {
		return nil, err
	}
	return startBackground(ctx, p.svc, bind, cards), nil
}

// Principal is the principal the desktop acts as: $RELA_DATAENTRY_USER, else
// the logged-in OS user, with tool desktop.
func Principal() principal.Principal {
	if user := os.Getenv("RELA_DATAENTRY_USER"); user != "" {
		return principal.Principal{User: user, Tool: principal.ToolDesktop}
	}
	return principal.Principal{User: principal.SystemUser(), Tool: principal.ToolDesktop}
}

// IsProject checks if the directory looks like a rela project: it has a
// schema file under either name, or a project database that may carry the
// schema itself.
func IsProject(dir string) bool {
	_, _, found := project.SchemaFileAt(dir, storage.NewSafeFS(storage.NewOsFS()))
	return found || hasProjectDatabase(dir) || IsDocument(dir)
}

// FindProjects recursively finds directories containing a schema file under
// either name, listing each directory once. It skips hidden directories,
// node_modules and vendor.
func FindProjects(root string) []string {
	var projects []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil {
			return filepath.SkipDir
		}
		if info.IsDir() {
			name := info.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		switch info.Name() {
		case project.SchemaFile:
			projects = append(projects, filepath.Dir(path))
		case project.LegacySchemaFile:
			dir := filepath.Dir(path)
			if _, err := os.Stat(filepath.Join(dir, project.SchemaFile)); err != nil {
				projects = append(projects, dir)
			}
		}
		return nil
	})
	return projects
}

// minimalSchema is the schema.yaml [InitProject] writes.
const minimalSchema = `# Rela Project Configuration
# See https://github.com/Sourcehaven-BV/rela for documentation

entity_types: {}
relation_types: {}
`

// InitProject writes a minimal schema.yaml and an entities directory into
// dir, which must exist. It refuses a dir with a schema under either name,
// because discovery would prefer the new default over a legacy schema.
func InitProject(dir string) error {
	if existing, _, found := project.SchemaFileAt(dir, storage.NewSafeFS(storage.NewOsFS())); found {
		return fmt.Errorf("directory is already a rela project (%s exists)", filepath.Base(existing))
	}
	schemaPath := filepath.Join(dir, project.SchemaFile)
	if err := os.WriteFile(schemaPath, []byte(minimalSchema), 0o644); err != nil {
		return fmt.Errorf("failed to create %s: %w", project.SchemaFile, err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "entities"), 0o755); err != nil {
		return fmt.Errorf("failed to create entities directory: %w", err)
	}
	return nil
}

// discoverProject returns the filesystem and project context for the
// project rooted at projectDir. It warns about a legacy schema name itself,
// since it does not go through appbuild.Discover.
func discoverProject(projectDir string) (storage.FS, *project.Context, error) {
	if IsDocument(projectDir) {
		paths, err := documentContext(projectDir)
		if err != nil {
			return nil, nil, err
		}
		return storage.NewSafeFS(storage.NewOsFS()), paths, nil
	}
	absDir, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, nil, err
	}
	fs := storage.NewSafeFS(storage.NewOsFS())
	projCtx, err := project.Discover(absDir, fs)
	if err != nil {
		return nil, nil, fmt.Errorf("discovering project: %w", err)
	}
	project.WarnIfLegacySchema(projCtx)
	return fs, projCtx, nil
}

// generateDataEntryConfig creates a minimal data-entry.yaml from the metamodel.
// Builds a typed structure and marshals via yaml.v3 so every string value is
// correctly escaped regardless of the characters a user's metamodel contains.
// It writes no field labels: a label is authored, never derived (DEC-6C1NAA).
// Titles use the type's label, or its name when the label is empty.
func generateDataEntryConfig(appName string, meta *metamodel.Metamodel) string {
	entityTypes := make([]string, 0, len(meta.Entities))
	for name := range meta.Entities {
		entityTypes = append(entityTypes, name)
	}
	slices.Sort(entityTypes)

	forms := yaml.Node{Kind: yaml.MappingNode}
	lists := yaml.Node{Kind: yaml.MappingNode}
	navigation := yaml.Node{Kind: yaml.SequenceNode}

	const maxColumns = 4
	for _, typeName := range entityTypes {
		entDef := meta.Entities[typeName]
		formID := strings.ReplaceAll(typeName, "-", "_")
		listID := formID + "s"

		propNames := make([]string, 0, len(entDef.Properties))
		for name := range entDef.Properties {
			propNames = append(propNames, name)
		}
		slices.Sort(propNames)

		typeLabel := entDef.Label
		if typeLabel == "" {
			typeLabel = typeName
		}
		typeLabelPlural := entDef.LabelPlural
		if typeLabelPlural == "" {
			typeLabelPlural = typeLabel + "s"
		}

		fields := make([]map[string]string, 0, len(propNames))
		for _, propName := range propNames {
			fields = append(fields, map[string]string{"property": propName})
		}
		appendMapEntry(&forms, formID, map[string]any{
			"entity_type": typeName,
			"title":       typeLabel,
			"fields":      fields,
		})

		columns := make([]map[string]string, 0, maxColumns)
		for i, propName := range propNames {
			if i >= maxColumns {
				break
			}
			columns = append(columns, map[string]string{"property": propName})
		}
		appendMapEntry(&lists, listID, map[string]any{
			"entity_type": typeName,
			"title":       typeLabelPlural,
			"columns":     columns,
			"create_form": formID,
			"edit_form":   formID,
		})

		navItem := yaml.Node{Kind: yaml.MappingNode}
		appendMapEntry(&navItem, "label", typeLabelPlural)
		appendMapEntry(&navItem, "list", listID)
		navigation.Content = append(navigation.Content, &navItem)
	}

	root := yaml.Node{Kind: yaml.MappingNode}
	appendMapEntry(&root, "version", "1")
	appendMapEntry(&root, "app", map[string]any{
		"name":        appName,
		"description": "Generated data entry configuration",
	})
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: "forms"}, &forms,
		&yaml.Node{Kind: yaml.ScalarNode, Value: "lists"}, &lists,
		&yaml.Node{Kind: yaml.ScalarNode, Value: "navigation"}, &navigation,
	)

	out, err := yaml.Marshal(&root)
	if err != nil {
		// coverage-ignore-start: defensive: yaml.Marshal cannot fail on this locally-built node graph of
		// scalar/mapping/sequence nodes
		// yaml.Marshal on a manually-built node graph shouldn't fail; surface
		// as a comment so the generated file is still valid YAML.
		return fmt.Sprintf("# failed to generate config: %v\n", err)
		// coverage-ignore-end
	}
	return string(out)
}

// appendMapEntry adds a key/value pair to a yaml MappingNode. Value may be any
// Go value yaml.Marshal accepts (string, map, slice, etc.) or a pre-built
// *yaml.Node.
func appendMapEntry(m *yaml.Node, key string, value any) {
	keyNode := &yaml.Node{Kind: yaml.ScalarNode, Value: key}
	var valNode *yaml.Node
	if n, ok := value.(*yaml.Node); ok {
		valNode = n
	} else {
		valNode = &yaml.Node{}
		_ = valNode.Encode(value)
	}
	m.Content = append(m.Content, keyNode, valNode)
}

// desktopPrincipalResolver attributes every request to the logged-in OS user,
// so the audit log names who made an edit.
//
// The server's default stamps "unknown", which is right for a web server
// whose process owner is not its users, but here the process owner IS the
// only user. $RELA_DATAENTRY_USER still wins.
func desktopPrincipalResolver() httpapi.PrincipalResolver {
	return httpapi.ChainResolvers(
		httpapi.EnvPrincipalResolver(),
		func(*http.Request) principal.Principal {
			return principal.Principal{User: principal.SystemUser(), Tool: principal.ToolDesktop}
		},
	)
}

// newDesktopApp builds the data-entry app for svc, wired for the desktop.
// Commands run ungated: the app serves no network listener, so the server
// host is the user's own machine.
func newDesktopApp(fsys storage.FS, projCtx *project.Context, svc *appbuild.Services) (*httpapi.App, error) {
	fieldResolver, err := httpapi.ResolverFromServices(svc, appbuild.FlowEdits(svc))
	if err != nil {
		return nil, err
	}
	app, err := httpapi.NewApp(
		fsys, projCtx, svc.ProjectFiles(), svc.Templater(), svc.Meta(), svc.Store(), svc.Versions(),
		svc.EntityManager(), svc.Searcher(), svc.VisibleSearcher(), svc.ACL(),
		fieldResolver,
		svc.Audit(),
		svc.State(),
		httpapi.UngatedCommandAuthorizer(),
		appbuild.CompiledWorlds(svc),
	)
	if err != nil {
		return nil, err
	}
	if err := dataentrywire.Services(app, svc); err != nil {
		return nil, err
	}
	app.SetPrincipalResolver(desktopPrincipalResolver())
	return app, nil
}

// startBackground starts svc's scheduler, lease watcher, realtime worker,
// flow worker and channel hint follower.
// All stop with ctx; the returned channel closes once all have, and is
// awaited before svc closes.
//
// cards computes the dashboard card figures of capture tasks, from the app
// built over the same svc.
func startBackground(
	ctx context.Context, svc *appbuild.Services, bind func(context.Context) (context.Context, error),
	cards scheduler.CardEvaluator,
) <-chan struct{} {
	sched := scheduler.StartBackground(ctx, svc.Scheduler(), bind, slog.Default(), scheduler.WithCards(cards))
	leases := appbuild.WatchLeases(ctx, svc)
	worker := appbuild.RunRealtimeWorker(ctx, svc)
	flows := appbuild.RunFlowWorker(ctx, svc)
	follower := appbuild.FollowChannels(ctx, svc)
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-sched
		<-leases
		<-worker
		<-flows
		<-follower
	}()
	return done
}
