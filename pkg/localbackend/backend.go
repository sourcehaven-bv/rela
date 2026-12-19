// Package localbackend is the desktop's composition root for a project: it
// builds the services and the data-entry app that pkg/relaapp runs, over the
// service-free parts in internal/localproject. It serves one local user with
// no read ACL and ungated commands, so only a desktop host may use it; a
// network server must never open a project this way.
package localbackend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/ai"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/dataentrywire"
	"github.com/Sourcehaven-BV/rela/internal/desktopnotify"
	"github.com/Sourcehaven-BV/rela/internal/hostconfig"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/keychainhost"
	"github.com/Sourcehaven-BV/rela/internal/localproject"
	"github.com/Sourcehaven-BV/rela/internal/mail"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/scheduler"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/state"
	"github.com/Sourcehaven-BV/rela/internal/storage"
	"github.com/Sourcehaven-BV/rela/internal/tokenstore"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp/document"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

// desktopAudit is the audit sink of every project the desktop opens: none.
// The audit log answers "who changed what" for the operators of a shared
// server; on the desktop there is one user, and the version history in the
// database already answers it. The CLI and rela-server keep their sinks.
var desktopAudit audit.Audit = audit.Nop{}

// Opener is the [relaapp.Opener] of the desktop.
type Opener struct{}

var _ relaapp.Opener = Opener{}

// Open opens the project at path, a canonical folder or .rela document.
//
// Nil: kc is accepted; secrets are then read from .rela only and the
// project has no settings.
func (Opener) Open(path string, kc relaapp.Keychain) (relaapp.Backend, error) {
	if err := httpapi.CheckRenamedEnv(os.Getenv); err != nil {
		return nil, err
	}
	return openBackend(path, kc)
}

// backend is one opened project: its services, and its data-entry
// app unless the project still needs an app.yaml.
type backend struct {
	preview bool
	opened  string
	fsys    storage.FS
	paths   *project.Context
	svc     *appbuild.Services
	app     *httpapi.App
	secrets *keychainhost.Secrets
}

// openBackend opens the project at path with kc holding its secrets.
func openBackend(path string, kc keychainhost.Keychain) (*backend, error) {
	if path == "" {
		return nil, errors.New("open project: empty path")
	}
	fsys, paths, err := localproject.DiscoverProject(path)
	if err != nil {
		return nil, err
	}
	preview := false
	if localproject.IsDocument(path) {
		info, inspectErr := document.Inspect(context.Background(), path)
		if inspectErr != nil {
			return nil, inspectErr
		}
		preview = info.Preview != nil
		if preview {
			kc = nil
		}
	}
	var secrets *keychainhost.Secrets
	if kc != nil {
		if secrets, err = keychainhost.NewSecrets(kc); err != nil {
			return nil, err
		}
	}
	opts := projectOptions(paths.CacheDir, secrets)
	if preview {
		opts = []appbuild.Option{appbuild.WithACL(acl.NopACL{})}
	}
	svc, err := appbuild.New(appbuild.Config{
		FS:           fsys,
		Paths:        paths,
		ScriptEngine: script.NewEngine(),
		Audit:        desktopAudit,
	}, opts...)
	if err != nil {
		return nil, localproject.InUse(err)
	}
	p := &backend{preview: preview, opened: path, fsys: fsys, paths: paths, svc: svc, secrets: secrets}
	if err := p.build(); err != nil {
		_ = svc.Close()
		return nil, err
	}
	return p, nil
}

// projectOptions are the appbuild options a desktop project opens with.
//
// No ACL: the desktop user owns the machine and the project files, so an
// acl.yaml could not restrict them anyway, and its roles are written for a
// server's users. It still applies when the project is served. Secrets come
// from the keychain when there is one.
func projectOptions(relaDir string, kc *keychainhost.Secrets) []appbuild.Option {
	opts := []appbuild.Option{appbuild.WithACL(acl.NopACL{}), appbuild.WithBackgroundAutomationJobs()}
	if kc != nil {
		opts = append(opts,
			appbuild.WithHostConfig(func(kv state.KV) (appbuild.HostConfig, error) {
				return keychainhost.NewHost(context.Background(), relaDir, kv, kc)
			}),
			appbuild.WithTokenStore(keychainTokens))
	}
	return opts
}

// keychainTokens is the [appbuild.WithTokenStore] source: the tokens go in
// the keychain beside the secrets (TKT-01KZSO).
func keychainTokens(host appbuild.HostConfig) (tokenstore.Store, error) {
	h, ok := host.(*keychainhost.Host)
	if !ok {
		return nil, errors.New("desktop tokens: the project has no keychain host config")
	}
	return keychainhost.NewTokens(h)
}

// build checks the backend and builds the app, unless app.yaml is
// missing. app.yaml is read through the project's loader, not looked
// up on disk: a project may carry it in its database.
func (p *backend) build() error {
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
	app, err := newDesktopApp(p.fsys, p.paths, p.svc, p.preview)
	if err != nil {
		return err
	}
	p.app = app
	return nil
}

func (p *backend) NeedsSetup() bool { return p.app == nil }

func (p *backend) Root() string { return p.paths.Root }

func (p *backend) Opened() string { return p.opened }

// Name is a document's file name, else the app name from app.yaml,
// else the folder name.
func (p *backend) Name() string {
	switch {
	case p.paths.DatabaseFile != "":
		return localproject.DocumentName(p.paths.DatabaseFile)
	case p.app != nil:
		return p.app.ProjectName()
	}
	return filepath.Base(p.paths.Root)
}

func (p *backend) Schema() uihost.SchemaSummary { return httpapi.SchemaSummaryOf(p.svc.Meta()) }

func (p *backend) UIConfig() *uiconf.Config {
	if p.app == nil || p.app.Cfg() == nil {
		return nil
	}
	return uiconf.New(p.app.Cfg())
}

func (p *backend) Spaces(ctx context.Context) []relaapp.Space {
	in := localproject.Spaces(ctx, p.svc.ProjectFiles())
	out := make([]relaapp.Space, len(in))
	for i, s := range in {
		out[i] = relaapp.Space{ID: s.ID, Label: s.Label}
	}
	return out
}

func (p *backend) Handler(ui uihost.Builder) http.Handler {
	return p.app.NewRouter(httpapi.WithUI(ui))
}

func (p *backend) Close() error { return p.svc.Close() }

// WriteSetup closes the project and writes an app.yaml generated from
// its schema: inside the document, or into the project root.
func (p *backend) WriteSetup(ctx context.Context, appName string) error {
	config := []byte(localproject.GenerateDataEntryConfig(appName, p.svc.Meta()))
	if err := p.svc.Close(); err != nil {
		return err
	}
	if localproject.IsDocument(p.opened) {
		return localproject.InUse(storeDocumentConfig(ctx, p.opened, httpapi.ConfigFile, config))
	}
	return os.WriteFile(filepath.Join(p.paths.Root, httpapi.ConfigFile), config, 0o644)
}

// StartBackground starts file watching, the scheduler, lease watcher, realtime worker,
// flow worker and channel hint follower. All stop with ctx; the returned
// channel closes once all have, and is awaited before the services close.
func (p *backend) StartBackground(ctx context.Context) (<-chan struct{}, error) {
	if p.preview {
		return nil, errors.New("background work disabled in previews")
	}
	bind, err := appbuild.IdentityBinder(p.svc)
	if err != nil {
		return nil, err
	}
	cards, err := httpapi.CardFigures(p.app)
	if err != nil {
		return nil, err
	}
	if err := p.app.StartWatching(); err != nil { //nolint:contextcheck // StopWatching owns cancellation.
		p.app.StopWatching()
		return nil, err
	}
	workers := startBackground(ctx, p.svc, bind, cards)
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-workers
		p.app.StopWatching()
	}()
	return done, nil
}

// RunNotifier evaluates desktop.yaml for the project until ctx ends. It
// reads entities as the desktop principal through the visibility gate, so
// a row that principal may not read gives no notice and no badge.
func (p *backend) RunNotifier(ctx context.Context, notify func(relaapp.Notice), badge func(int)) error {
	bind, err := appbuild.IdentityBinder(p.svc)
	if err != nil {
		return err
	}
	ctx, err = bind(principal.With(ctx, localproject.Principal()))
	if err != nil {
		return err
	}
	tracker, err := desktopnotify.NewTracker(p.svc.State())
	if err != nil {
		return fmt.Errorf("desktop notifications: %w", err)
	}
	return localproject.RunNotifier(ctx, localproject.NotifierConfig{
		ProjectID: p.opened,
		Files:     p.svc.ProjectFiles(),
		Meta:      p.svc.Meta,
		Entities:  appbuild.GatedGraphQuery(p.svc),
		World:     appbuild.CompiledWorlds(p.svc).DefaultWorld(),
		Feed:      p.svc.Store(),
		Tracker:   tracker,
		Deliver: func(m desktopnotify.Match) {
			notify(relaapp.Notice{
				Rule: m.RuleID, EntityID: m.EntityID, EntityType: m.EntityType, Title: m.Title, Body: m.Body,
			})
		},
		Badge: badge,
	})
}

// Settings returns the settings of the project.
func (p *backend) Settings(ctx context.Context) (relaapp.SettingsBackend, error) {
	if p.secrets == nil {
		return nil, keychainhost.ErrNoKeychain
	}
	host, err := keychainhost.NewHost(ctx, p.paths.CacheDir, p.svc.State(), p.secrets)
	if err != nil {
		return nil, err
	}
	tokens, tokensErr := appbuild.Tokens(p.svc)
	s, err := keychainhost.NewSettings(host, tokens, tokensErr, checkHostFile)
	if err != nil {
		return nil, err
	}
	return settings{s}, nil
}

// settings is [keychainhost.Settings] as a [relaapp.SettingsBackend].
type settings struct{ *keychainhost.Settings }

func (s settings) Connections(ctx context.Context) (conns []relaapp.Connection, reason string) {
	rows, msg := s.Settings.Connections(ctx)
	out := make([]relaapp.Connection, len(rows))
	for i, c := range rows {
		out[i] = relaapp.Connection{Name: c.Name, State: c.State}
	}
	return out, msg
}

// checkHostFile parses content as the named file would be parsed on use.
// ai.yaml is decoded strictly, so a key typed in as api_key is refused
// rather than stored in the document, where it would travel with the file.
func checkHostFile(name string, content []byte) error {
	if name == hostconfig.AIFile {
		dec := yaml.NewDecoder(bytes.NewReader(content))
		dec.KnownFields(true)
		var cfg ai.Config
		if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("%s: %w (put the API key in the secret %s)", name, err, ai.SecretKey)
		}
		_, err := ai.ParseConfig(content, name)
		return err
	}
	_, err := mail.ParseConfig(content, name)
	return err
}

// desktopPrincipalResolver attributes every request to the logged-in OS user,
// so the audit log names who made an edit.
//
// The server's default stamps "unknown", which is right for a web server
// whose process owner is not its users, but here the process owner IS the
// only user. $RELA_DEV_USER still wins.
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
func newDesktopApp(
	fsys storage.FS, projCtx *project.Context, svc *appbuild.Services, preview bool,
) (*httpapi.App, error) {
	fieldResolver, err := httpapi.ResolverFromServices(svc, appbuild.FlowEdits(svc))
	if err != nil {
		return nil, err
	}
	auth := httpapi.UngatedCommandAuthorizer()
	if preview {
		auth = httpapi.TenantModeCommandAuthorizer()
	}
	app, err := httpapi.NewApp(
		fsys, projCtx, svc.ProjectFiles(), svc.Templater(), svc.Meta(), svc.Store(), svc.Versions(),
		svc.EntityManager(), svc.Searcher(), svc.VisibleSearcher(), svc.ACL(),
		fieldResolver,
		svc.Audit(),
		svc.State(),
		auth,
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
// flow worker and channel hint follower. cards computes the dashboard card
// figures of capture tasks, from the app built over the same svc.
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

// IsOldConfigInDatabase reports whether err refuses a project because its
// database stores a config file under its old name only, which
// [RenameOldConfig] fixes.
//
// Nil: accepted — no error is no refusal.
func IsOldConfigInDatabase(err error) bool {
	return errors.Is(err, appbuild.ErrRenamedStored)
}
