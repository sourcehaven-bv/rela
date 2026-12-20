// Package cli wires the kong-based CLI. Subcommand structs live in
// dedicated <name>.go files. Each subcommand declares a `Run` method
// whose parameters name the services it needs; kong's dispatcher
// matches them against the bindings registered in [Execute].
//
// Package-level globals (verbose, quiet, outputFormat, out) are set by
// [runKong] before any Run method executes and read by subcommands
// that need them (fmt --verbose, validate --quiet, etc.). They are
// invocation-scoped — kong constructs a fresh CLI per process, and
// there is exactly one process per CLI invocation.
package cli

import (
	"context"
	stderrors "errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"reflect"
	"strings"
	"syscall"

	"github.com/alecthomas/kong"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/cmdexec"
	relaerrors "github.com/Sourcehaven-BV/rela/internal/errors"
	"github.com/Sourcehaven-BV/rela/internal/output"
	"github.com/Sourcehaven-BV/rela/internal/scheduler"
)

// Version is set at build time.
var Version = "dev"

// The commands' workspace is bound at the wiring site below; kong.BindTo only
// verifies assignability at runtime, so pin it here.
var _ scheduler.WorkspaceProvider = (*appbuild.SchedulerWorkspace)(nil)

// Invocation-scoped globals populated by [runKong] before any Run
// method executes. Subcommands read them for behavior driven by the
// root persistent flags.
var (
	out          *output.Writer
	verbose      bool
	quiet        bool
	outputFormat string
	projectPath  string
)

// GlobalFlags are the flags every command accepts. kong embeds them in [CLI],
// so they parse as top-level flags and read as cli.Project, cli.RunAs and so
// on. Keeping them in one struct keeps [CLI] at one field per subcommand.
//
// `--run-as` and `--tenant` are global because they name the identity and the
// tenant of every command that acts, and a per-command flag would have to be
// repeated on each of them.
type GlobalFlags struct {
	Project string `help:"Project directory (default: auto-detect from cwd)." env:"RELA_PROJECT"`
	Output  string `help:"Output format (table, json)." short:"o" default:"table"`
	Verbose bool   `help:"Verbose output." short:"v"`
	Quiet   bool   `help:"Quiet output."   short:"q"`
	RunAs   string `name:"run-as" env:"RELA_RUN_AS" help:"Act as this job identity, a system: or integration: name (attribution, not authentication; the audit records your OS user as asserting it)."`
	Tenant  string `name:"tenant" env:"RELA_TENANT" help:"Org id of the tenant to act in, in tenant mode (RELA_TENANT_MODE=1; required there for every data command)."`
}

// CLI is the kong-parsed root.
//
// 49 exported fields (4 global flags + 45 subcommands) — a documented
// structural exception to the 20-field load line, not a ratchet target
// (TKT-NS3XPE). The count is dictated by kong's one-field-per-subcommand
// binding convention: the subcommand fields are dispatched by kong and read
// by nothing else, and the 4 globals are read once, in runKong. The width is
// therefore not a coupling surface, and the pinned directive still prevents
// unmanaged growth. Same treatment AGENTS.md gives the store
// implementations' mandated interface.
//
// Raised 46 → 47 for `secrets` (TKT-RX7I97). Splitting was preferred per
// AGENTS.md and rejected: the field count is one-per-subcommand, so the only
// way to shed fields is to nest EXISTING commands (the history/restore/purge
// six are the obvious candidates), and that renames user-facing commands —
// out of scope for a secrets-hygiene change. `secrets` is itself a sub-struct
// holding its subcommand, so it adds one field rather than one per verb.
//
// Raised 47 → 48 for `dev` (TKT-1U8XYN), a sub-struct grouping developer
// tooling (`dev seed` today), so later developer commands nest under it
// rather than adding fields here.
//
// Raised 48 → 49 for `classification` (TKT-8UCV32), a sub-struct holding
// sync and lint, so later verbs (report) nest under it.
//
// Raised 49 → 50 for `history-tag` (TKT-VO6VG9). It sits beside history,
// restore and history-purge, which are top-level too; nesting one history
// verb under a sub-struct would split that family across two shapes.
//
// Raised 50 → 51 for `token` (TKT-01KZSO): a verb family of its own, like
// secrets, with no existing group to nest under.
//
// Raised 51 → 52 for `lease` (TKT-B610IP): a verb family of its own
// (claim, renew, release, list), like token, with no existing group to nest
// under.
//
// Raised 52 → 54 for `channel` and `--run-as` (TKT-76G6M7). `channel` is a
// verb family of its own (list, read, post, edit, remove, create, watch),
// like lease. `--run-as` is a global flag because it names the identity of
// every command that acts as one, and a per-command flag would have to be
// repeated on each of them.
//
// Raised 54 → 55 for `reconcile` (TKT-0Y566OJ), a verb family that compares
// this project with a remote rela.
//
// Lowered to 51 when the global flags moved into the embedded [GlobalFlags]
// (TKT-M3SHYE0), which made room for `--tenant` without raising the line.
//
// Raised 51 → 52 for `test` (TKT-UO8UIGO), which runs the project's Lua
// tests on in-memory worlds; it is a top-level verb like `validate`.
//
// Raised 52 → 53 for `audit` (TKT-USQBMG6), which verifies, prunes and
// imports the database audit log; a top-level verb like `history-purge`.
//
// Raised 53 → 54 for `records` (TKT-EV8U8T4), a verb family like `lease`.
//
// Raised 54 → 55 for `config` (TKT-I38VRBP), the read-only view of the config
// pipeline, a verb family like `acl`.
//
// Raised 55 → 56 for `proposals` (TKT-K5NDTA8), a verb family like `lease`.
//
//plimsoll:max-fields=56
type CLI struct {
	GlobalFlags `embed:""`

	// NO --world flag, deliberately (TKT-DN37J2 PR-C).
	//
	// The CLI's read paths reach the store through ~29 unscoped call sites
	// and `readServices` hands commands a raw store.Store. A `--world` flag
	// added before those are scoped would parse, print nothing unusual, and
	// serve the DEFAULT world — an operator asking for `--world published`
	// would get drafts, silently. That is the "plumbed-but-ungated" shape
	// this arc has refused twice (Q10, and the search refusal in Ruling 3):
	// a flag that appears to work is worse than an absent one.
	//
	// The HTTP API is world-capable because its reads funnel through two
	// seams that PR-C scoped end to end. The CLI has no equivalent
	// chokepoint yet. When it does, `--world` belongs here, wiring-bound
	// with no grant check — the operator's shell is the trust boundary, as
	// for `db migrate` and `history-purge`.

	// Subcommands.
	Version    VersionCmd    `cmd:"" help:"Print version information."`
	Init       InitCmd       `cmd:"" help:"Initialize a new rela project."`
	Apps       AppsCmd       `cmd:"" help:"Manage custom data-entry apps."`
	Migrate    MigrateCmd    `cmd:"" help:"Migrate project files to current schema."`
	Completion CompletionCmd `cmd:"" help:"Generate shell completion scripts."`
	Mcp        McpCmd        `cmd:"" name:"mcp" help:"Start the MCP server."`
	Db         DBCmd         `cmd:"" name:"db" help:"Manage the project database (postgres and sqlite builds)."`
	Dev        DevCmd        `cmd:"" help:"Developer tooling (seed generated data)."`
	Flow       FlowCmd       `cmd:"" help:"Run an interactive Lua flow, or check the flows in flows.yaml."`
	Validate   ValidateCmd   `cmd:"" help:"Validate project configuration files."`
	Test       TestCmd       `cmd:"" help:"Run the project's Lua tests (tests/*.test.lua) on in-memory worlds."`

	Classification ClassificationCmd `cmd:"" help:"Maintain classification.yaml, the data classification overlay."`

	Show      ShowCmd      `cmd:"" help:"Show entity details."`
	List      ListCmd      `cmd:"" help:"List entities."`
	Create    CreateCmd    `cmd:"" help:"Create a new entity."`
	Update    UpdateCmd    `cmd:"" help:"Update an entity."`
	Delete    DeleteCmd    `cmd:"" help:"Delete an entity."`
	Link      LinkCmd      `cmd:"" help:"Create a relation between entities."`
	Unlink    UnlinkCmd    `cmd:"" help:"Remove a relation between entities."`
	Trace     TraceCmd     `cmd:"" help:"Trace dependencies between entities."`
	Graph     GraphCmd     `cmd:"" help:"Export graph to Graphviz DOT format."`
	Export    ExportCmd    `cmd:"" help:"Export entities in JSON, CSV, or YAML format."`
	Render    RenderCmd    `cmd:"" help:"Render an entity to a file via a registered transform (e.g. pdf)."`
	Import    ImportCmd    `cmd:"" help:"Import entities and relations from JSON, YAML or CSV, or through a mapping in imports/."`
	Fmt       FmtCmd       `cmd:"" help:"Format entity and relation files."`
	Normalize NormalizeCmd `cmd:"" help:"Normalize markdown headers in entity files."`
	Schema    SchemaCmd    `cmd:"" help:"View the metamodel schema."`
	Template  TemplateCmd  `cmd:"" help:"Manage entity and relation templates."`
	Analyze   AnalyzeCmd   `cmd:"" help:"Analyze the entity graph."`
	ACL       ACLCmd       `cmd:"" name:"acl" help:"Audit the ACL policy (acl.yaml)."`
	Config    ConfigCmd    `cmd:"" help:"Show how the configuration is built from its steps (read-only)."`
	Rename    RenameCmd    `cmd:"" help:"Rename entities or relations."`
	History   HistoryCmd   `cmd:"" help:"Show an entity's version history (postgres build)."`
	Restore   RestoreCmd   `cmd:"" help:"Restore an entity to a past version (postgres build)."`

	RelationHistory RelationHistoryCmd `cmd:"" name:"relation-history" help:"Show a relation's version history (postgres build)."`
	RelationRestore RelationRestoreCmd `cmd:"" name:"relation-restore" help:"Restore a relation to a past version (postgres build)."`

	Token                TokenCmd                `cmd:"" help:"Manage the OAuth tokens connector scripts use (sqlite or postgres build)."`
	Audit                AuditCmd                `cmd:"" help:"Verify, prune or import the database audit log (sqlite or postgres build)."`
	HistoryTag           HistoryTagCmd           `cmd:"" name:"history-tag" help:"Set, move or delete a version tag on an entity (postgres or sqlite build)."`
	HistoryPurge         HistoryPurgeCmd         `cmd:"" name:"history-purge" help:"Hard-delete an entity's version history for compliance (postgres build; irreversible)."`
	RelationHistoryPurge RelationHistoryPurgeCmd `cmd:"" name:"relation-history-purge" help:"Hard-delete a relation's version history for compliance (postgres build; irreversible)."`
	Attach               AttachCmd               `cmd:"" help:"Attach file(s) to an entity."`
	Attachments          AttachmentsCmd          `cmd:"" help:"List attachments for an entity."`
	Detach               DetachCmd               `cmd:"" help:"Remove the attachment from an entity property."`
	Gc                   GcCmd                   `cmd:"" name:"gc" help:"Garbage collect orphaned files."`
	Script               ScriptCmd               `cmd:"" help:"Execute a Lua script against the graph."`
	Scheduler            SchedulerCmd            `cmd:"" help:"Run scheduled Lua tasks."`
	Renumber             RenumberCmd             `cmd:"" help:"Renumber managed order properties on orderable relations."`
	Secrets              SecretsCmd              `cmd:"" help:"Inspect how project secrets are supplied."`
	Records              RecordsCmd              `cmd:"" help:"Append, list and aggregate record rows, and expire them past retention."`
	Lease                LeaseCmd                `cmd:"" help:"Claim, renew, release and list advisory leases on entities."`
	Channel              ChannelCmd              `cmd:"" help:"List, read, post to and watch the realtime channels on an entity."`
	Reconcile            ReconcileCmd            `cmd:"" help:"Compare this project with a remote rela."`
	Proposals            ProposalsCmd            `cmd:"" help:"Maintain the changes that automated writers proposed."`
	Remote               RemoteCmd               `cmd:"" help:"Pull from the remotes in remotes.yaml."`
}

// VersionCmd needs no services.
type VersionCmd struct{}

// Run prints the version and returns.
func (c *VersionCmd) Run() error {
	fmt.Printf("rela version %s\n", Version)
	return nil
}

// Execute is the process entry point.
//
// coverage-ignore-func: CLI entry point - tested via integration tests
func Execute() {
	// coverage-ignore: main-or-wiring: process entry point calling os.Exit; only reachable at process start
	os.Exit(runKong())
}

// coverage-ignore-func: CLI entry point - tested via integration tests
func runKong() int {
	// coverage-ignore-start: main-or-wiring: flag parsing + DI startup wiring exercised only at process start
	var cli CLI
	ktx := kong.Parse(&cli,
		kong.Name("rela"),
		kong.Description("rela is a schema-driven entity-graph platform for tracking entities and their relationships."),
		kong.UsageOnError(),
		kong.ConfigureHelp(kong.HelpOptions{Compact: true}),
		kong.Vars{"version": Version},
	)

	// Populate package globals before any Run executes.
	verbose = cli.Verbose
	quiet = cli.Quiet
	outputFormat = cli.Output
	projectPath = cli.Project
	tenantOrg = cli.Tenant

	configureKongLogging(verbose, quiet)

	// The tenant gate runs before anything opens a store, so a data command
	// in tenant mode without a served tenant opens nothing (TKT-M3SHYE0).
	if err := checkTenantMode(ktx.Command(), projectPath, tenantOrg, os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	// Host-level command settings, from the same env vars the server honors:
	// the confinement opt-out and the sandbox read paths. `rela render` shells
	// out to a converter, which must be confined exactly like an export through
	// rela-server. (A local CLI user can already run anything, so this is
	// convenience more than a security boundary — but one set of knobs avoids
	// surprising divergence from the server.) After logging, so a rejected
	// path's warning honors --quiet.
	cmdexec.ApplyHostEnv()
	out = output.New(output.Format(outputFormat))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// A tenant that stops being served ends the command the way a signal
	// does, so its deferred cleanup runs ([tenantRefused]).
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cancelCommand = cancel
	identity, err := commandIdentity(ktx.Command(), cli.RunAs, flagGiven(ktx, "run-as"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx = identity.stamp(ctx)
	if writesAsIdentity(ktx.Command()) && !quiet {
		identity.notice(os.Stderr)
	}

	var svc *appbuild.Services
	var bundles *cliBundles
	var bind func(context.Context) (context.Context, error)
	if requiresProject(ktx.Command()) {
		// The postgres build resolves its DSN inside Discover, from
		// $RELA_DATABASE_URL unless a caller supplies appbuild.WithDatabaseURL,
		// or from the tenant map in tenant mode. Neither is a flag, so the
		// credential never lands on a command line. The filesystem build
		// ignores it.
		var closer io.Closer
		svc, closer, err = openProjectForCommand(projectPath, tenantOrg, runsJobWorkers(ktx))
		if err != nil {
			fmt.Fprintln(os.Stderr, relaerrors.WrapDiscoverError(tokenLockHint(ktx.Command(), err)))
			return 1
		}
		defer closer.Close()
		bundles, err = newCLIBundles(svc)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		// Resolve entity display titles through the metamodel so the entity
		// table, detail, and trace-tree output honor display_property (bare
		// name or template), matching the data-entry app. Without a project
		// (no metamodel) the writer falls back to the literal `title` property.
		out.Titles = bundles.read.Meta

		// The CLI's request edge: resolve the stamped principal once into the
		// ACL request scope the command uses. A command that builds its own
		// services (flow, validate) binds again against those, because a
		// Request belongs to one Declarative.
		bind, err = appbuild.IdentityBinder(svc)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		ctx = appbuild.BindOrWarn(ctx, bind)
	}

	ktx.BindTo(ctx, (*context.Context)(nil))
	ktx.Bind(out, identity)
	if bundles != nil {
		ktx.Bind(bundles.read, bundles.write, bundles.attachment, bundles.renametype, bundles.analysis, bundles.leases,
			bundles.records, bundles.channels, bundles.flows, bundles.reconcile)
		// The scheduler and remote commands' workspace and request-edge step
		// are supplied here at the wiring site (consumer-side interface).
		// `rela scheduler` also takes svc itself, for the sync-backend check.
		ktx.BindTo(svc.Scheduler(), (*scheduler.WorkspaceProvider)(nil))
		ktx.Bind(svc)
		ktx.BindTo(bind, (*scheduler.IdentityBinder)(nil))
	}

	if err := ktx.Run(); err != nil {
		var exitErr *relaerrors.ExitError
		if stderrors.As(err, &exitErr) {
			return exitErr.Code
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
	// coverage-ignore-end
}

func configureKongLogging(verbose, quiet bool) {
	// coverage-ignore-start: main-or-wiring: installs the process-global slog default logger at CLI startup
	level := slog.LevelInfo
	switch {
	case verbose:
		level = slog.LevelDebug
	case quiet:
		level = slog.LevelWarn
	}
	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	slog.SetDefault(slog.New(handler))
	// coverage-ignore-end
}

// runsJobWorkers lets only the scheduler consume durable jobs. A command
// that merely takes "scheduler" as an argument must stay a producer.
func runsJobWorkers(ktx *kong.Context) bool {
	node := ktx.Selected()
	if node == nil {
		return false
	}
	_, ok := reflect.TypeAssert[SchedulerCmd](node.Target)
	return ok
}

// requiresProject reports whether the matched kong command needs
// project services constructed via [appbuild.Discover]. Subcommands
// not in this list don't need project services (version, init,
// completion, migrate) or do their own discovery (mcp, flow, validate).
func requiresProject(cmd string) bool {
	switch firstKongToken(cmd) {
	case "show", "list", "trace", "graph", "export", "render", "fmt", "schema",
		"template", "create", "update", "delete", "link", "unlink",
		"detach", "import", "normalize", "script", "scheduler",
		"rename", "analyze", "acl", "config", "attach", "attachments", "gc", "renumber",
		"sync", "history", "restore", "secrets",
		"relation-history", "relation-restore", "history-tag", "history-purge", "relation-history-purge",
		"dev", "token", "audit", "lease", "records", "channel", "reconcile", "remote",
		"proposals":
		return true
	case "migrate":
		// Bare `rela migrate` (config-file migration) deliberately gets NO
		// services: it must work on a project too broken to boot. The
		// data-migration subcommands need the store, so they are matched on
		// the full command path.
		switch firstTwoKongTokens(cmd) {
		case "migrate status", "migrate gen", "migrate diff", "migrate data", "migrate gc", "migrate adopt-face", "migrate baseline":
			return true
		}
		return false
	case "flow":
		// `rela flow <script>` discovers the project from the script's
		// directory; the flows.yaml commands read the current project.
		switch firstTwoKongTokens(cmd) {
		case "flow validate", "flow show", "flow start", "flow runs", "flow cancel":
			return true
		}
		return false
	}
	return false
}

// tenantFreeCommands need no tenant in tenant mode, because they read or
// write no tenant's data: the config they touch is shared by every tenant.
// Every other command is refused in tenant mode without a tenant, so a new
// command is gated until someone decides it belongs here.
//
// validate checks the shared config without a tenant; its steps that read
// data (scheduled mail recipients, --check) open the tenant themselves
// through [openProject] and so are gated there.
var tenantFreeCommands = map[string]bool{
	"version":    true,
	"init":       true,
	"completion": true,
	"apps":       true,
	"validate":   true,
}

// commandIsTenantFree reports whether cmd reads or writes no tenant's data.
// Bare `rela migrate` rewrites config files only; its data subcommands need
// the store, as [requiresProject] says.
func commandIsTenantFree(cmd string) bool {
	if firstKongToken(cmd) == "migrate" {
		return !requiresProject(cmd)
	}
	return tenantFreeCommands[firstKongToken(cmd)]
}

// checkTenantMode is the CLI's tenant gate, run once before a command is
// dispatched. In tenant mode it refuses a data command that names no
// tenant, or one the control table does not serve, before anything is
// opened. Without tenant mode it refuses only a named tenant.
//
// It judges the project startDir belongs to. A command that opens another
// project (`rela flow <script>`) is judged again by [openProject].
func checkTenantMode(cmd, startDir, org string, getenv func(string) string) error {
	if commandIsTenantFree(cmd) {
		return nil
	}
	_, err := selectTenant(startDir, org, getenv)
	return err
}

// flagGiven reports whether the command line set flag name. A value kong
// took from the flag's environment variable leaves no trace in the parse
// path, so this tells `--run-as X` from `RELA_RUN_AS=X` even when both
// name the same identity.
func flagGiven(ktx *kong.Context, name string) bool {
	for _, p := range ktx.Path {
		if p.Flag != nil && p.Flag.Name == name {
			return true
		}
	}
	return false
}

// firstKongToken returns the leading whitespace-delimited token of
// kong's Command() string (e.g. "show <id>" -> "show", "analyze
// orphans" -> "analyze").
func firstKongToken(s string) string {
	for i, r := range s {
		if r == ' ' {
			return s[:i]
		}
	}
	return s
}

// firstTwoKongTokens returns the first two whitespace-delimited tokens of
// kong's Command() string ("migrate data --apply" -> "migrate data"), for
// command families whose subcommands differ in service needs.
func firstTwoKongTokens(s string) string {
	first := firstKongToken(s)
	rest := strings.TrimPrefix(s, first)
	rest = strings.TrimLeft(rest, " ")
	second := firstKongToken(rest)
	if second == "" {
		return first
	}
	return first + " " + second
}
