// Package reladocs is the rela-docs program: it renders a Markdown manual
// with embedded rela Lua islands (field tables, enum meanings,
// lifecycle/relation diagrams, role matrices, api{} assertions and, with a UI
// linked, screenshot{} and page{}) to resolved Markdown.
//
// [Main] is the whole program; a binary only chooses what to link. It links
// a UI and a browser with [WithUI] and [WithCapturer]. Without them,
// screenshot{} and page{} fail with the reason.
//
// Usage:
//
//	rela-docs build <manual.md> [--out out.md] [--strict] [--project .]
package reladocs

import (
	"context"
	stderrors "errors"
	"fmt"
	"io"
	"os"

	"github.com/alecthomas/kong"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/docscli"
	relaerrors "github.com/Sourcehaven-BV/rela/internal/errors"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/tenant"
	"github.com/Sourcehaven-BV/rela/pkg/doccapture"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// Option configures [Main].
type Option func(*config)

type config struct {
	version    string
	ui         uihost.Builder
	newBrowser func() (doccapture.Capturer, error)
}

// WithVersion sets the version --version prints.
func WithVersion(v string) Option { return func(c *config) { c.version = v } }

// WithUI mounts ui next to the API on the manual's scratch server, so
// screenshot{} and page{} have a UI to render.
func WithUI(ui uihost.Builder) Option { return func(c *config) { c.ui = ui } }

// WithCapturer links the browser that renders screenshot{} and page{}. It is
// called once per manual; an error is reported by the first such island.
func WithCapturer(newBrowser func() (doccapture.Capturer, error)) Option {
	return func(c *config) { c.newBrowser = newBrowser }
}

// cli is the kong-parsed root: global flags plus the docs commands.
type cli struct {
	Version kong.VersionFlag `help:"Print version information and exit."`
	Project string           `help:"Project directory (default: auto-detect from cwd)." env:"RELA_PROJECT"`

	docscli.Root
}

// Main runs rela-docs with args (args[0] is the program name) and returns
// the exit code. Like any kong program it exits the process itself for
// --help, --version and a command-line parse error.
func Main(ctx context.Context, args []string, opts ...Option) int {
	cfg := config{version: "dev"}
	for _, o := range opts {
		o(&cfg)
	}
	var c cli
	c.Use(cfg.ui, cfg.newBrowser)
	parser, err := kong.New(&c,
		kong.Name("rela-docs"),
		kong.Description("Render Markdown manuals with rela Lua islands to resolved Markdown."),
		kong.UsageOnError(),
		kong.ConfigureHelp(kong.HelpOptions{Compact: true}),
		kong.Vars{"version": cfg.version},
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if len(args) == 0 {
		args = []string{"rela-docs"}
	}
	ktx, err := parser.Parse(args[1:])
	parser.FatalIfErrorf(err)
	return run(ctx, ktx, &c, os.Stderr)
}

func run(ctx context.Context, ktx *kong.Context, c *cli, stderr io.Writer) int {
	ctx = principal.With(ctx, principal.Principal{
		User: principal.SystemUser(),
		Tool: principal.ToolCLI,
	})

	if err := refuseTenantMode(ctx, c.Project); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	svc, err := appbuild.Discover(c.Project, script.NewEngine()) //nolint:contextcheck // Discover takes no context
	if err != nil {
		fmt.Fprintln(stderr, relaerrors.WrapDiscoverError(err))
		return 1
	}
	defer svc.Close()

	bind, err := appbuild.IdentityBinder(svc)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	ctx = appbuild.BindOrWarn(ctx, bind)

	ktx.BindTo(ctx, (*context.Context)(nil))
	ktx.BindTo(svc, (*docscli.Project)(nil))

	if err := ktx.Run(); err != nil {
		var exitErr *relaerrors.ExitError
		if stderrors.As(err, &exitErr) {
			return exitErr.Code
		}
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// errTenantProject is rela-docs' refusal of a tenant deployment
// (TKT-M3SHYE0). rela-docs opens one store from $RELA_DATABASE_URL, which in
// tenant mode is the base DSN and names no tenant, so building against it
// would read, and on first open migrate, a schema no tenant owns.
var errTenantProject = stderrors.New("this deployment serves several tenants: " +
	"rela-docs builds against one store and cannot act in a tenant")

// refuseTenantMode returns [errTenantProject] in tenant mode, for a project
// that still holds the old tenant map file, and for a database that serves
// tenants. A directory in no project passes: the open that follows reports
// it as before.
func refuseTenantMode(ctx context.Context, startDir string) error {
	if tenant.ModeEnabled(os.Getenv) {
		return errTenantProject
	}
	root, err := appbuild.DiscoverRoot(startDir)
	if err != nil || root == "" {
		return err
	}
	if err := tenant.RefuseLegacyMap(root); err != nil {
		return fmt.Errorf("%w: %w", errTenantProject, err)
	}
	if dsn := os.Getenv("RELA_DATABASE_URL"); dsn != "" {
		if err := tenant.RefuseTenantDatabase(ctx, dsn); err != nil {
			return fmt.Errorf("%w: %w", errTenantProject, err)
		}
	}
	return nil
}
