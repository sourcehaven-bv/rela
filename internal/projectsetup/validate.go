package projectsetup

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/computed"
	"github.com/Sourcehaven-BV/rela/internal/conditionlint"
	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/mailtemplate"
	"github.com/Sourcehaven-BV/rela/internal/mapimport"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/migration"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/remotesync"
	"github.com/Sourcehaven-BV/rela/internal/rollup"
	"github.com/Sourcehaven-BV/rela/internal/scheduler"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/subscription"
	"github.com/Sourcehaven-BV/rela/internal/tokenstore"
	"github.com/Sourcehaven-BV/rela/internal/transform"
	"github.com/Sourcehaven-BV/rela/internal/validation"
	"github.com/Sourcehaven-BV/rela/internal/worlds"
)

// SchedulerBlocks records which checks stopped before reaching their input.
// Errors in independent checks leave both fields false.
type SchedulerBlocks struct {
	SchedulesBlockedByMail          bool
	SubscriptionsBlockedBySchedules bool
}

// ValidateResult contains the outcome of validating project configuration.
type ValidateResult struct {
	ProjectRoot          string
	MetamodelValid       bool
	MetamodelError       error
	Metamodel            *metamodel.Metamodel // nil if validation failed
	DataEntryValid       bool
	DataEntryError       error
	DataEntrySkipped     bool // true if file doesn't exist
	MailTemplatesError   error
	MailTemplatesPresent bool
	SchedulesError       error
	SchedulerBlocks      SchedulerBlocks
	// ConnectionsError is why connections.yaml does not parse or validate.
	// Nil when the file is valid or absent.
	ConnectionsError error
	// SubscriptionsError is why subscriptions.yaml does not parse or
	// validate. Nil when the file is valid or absent.
	SubscriptionsError error
	// RemotesError is why remotes.yaml does not parse or validate. Nil when
	// the file is valid or absent.
	RemotesError error
	// ImportsError lists the mapping files in imports/ that do not parse or
	// validate. Nil when all are valid or there are none.
	ImportsError error
	// TransformsError lists the transforms whose sandbox.read paths are
	// missing, pass through a symlink, or hold a dot-named file or a nested
	// project. Nil when all resolve or the schema did not load.
	TransformsError error
}

// HasErrors returns true if any validation failed.
func (r *ValidateResult) HasErrors() bool {
	return r.MetamodelError != nil || r.DataEntryError != nil || r.MailTemplatesError != nil ||
		r.SchedulesError != nil || r.ConnectionsError != nil || r.SubscriptionsError != nil ||
		r.RemotesError != nil || r.ImportsError != nil || r.TransformsError != nil
}

// Validate validates project configuration files (metamodel.yaml, app.yaml)
// without loading the full graph. Use this for the `rela validate` command.
// If startDir is empty, it uses the current working directory.
func Validate(ctx context.Context, startDir string) (*ValidateResult, error) {
	// coverage-ignore-start: main-or-wiring: constructs the real OS filesystem and delegates to ValidateWithFS, which
	// is the tested seam
	fs := storage.NewSafeFS(storage.NewOsFS())
	return ValidateWithFS(ctx, startDir, fs)
	// coverage-ignore-end
}

// ValidateWithFS validates using the provided filesystem.
func ValidateWithFS(ctx context.Context, startDir string, fs storage.FS) (*ValidateResult, error) {
	// Discover project
	proj, err := project.Discover(startDir, fs)
	if err != nil {
		return nil, errors.New("no project found: run 'rela init' to create one")
	}

	result := &ValidateResult{}
	result.ProjectRoot = proj.Root

	// Validate metamodel. The strict loader refuses deprecated syntax the server
	// would migrate in memory, so CI keeps flagging files that need
	// `rela migrate` (TKT-3JF7FSN).
	mm, _, err := metamodel.NewStrictFSLoader(fs, proj.SchemaPath).Load(ctx)
	if err == nil {
		err = checkLoadedSchema(mm)
	}
	result.MetamodelError = err
	if err == nil {
		result.MetamodelValid = true
		result.Metamodel = mm
	}

	// Validate app.yaml if it exists
	dataEntryPath := filepath.Join(proj.Root, dataentryconfig.ConfigFile)
	result.DataEntryError = checkRenamedConfig(proj.Root, fs)
	if result.DataEntryError == nil {
		result.DataEntryError = validateDataEntry(dataEntryPath, mm, fs)
	}
	if result.DataEntryError == nil {
		if _, statErr := fs.Stat(dataEntryPath); statErr != nil || mm == nil {
			result.DataEntrySkipped = true
		} else {
			result.DataEntryValid = true
		}
	}
	result.SchedulerBlocks.SchedulesBlockedByMail, result.MailTemplatesError, result.SchedulesError =
		validateScheduledMail(proj.Root, mm, fs)
	result.MailTemplatesPresent, _ = fileExists(filepath.Join(proj.Root, mailtemplate.ConfigFile), fs)
	result.ConnectionsError = validateConnections(proj.Root, fs)
	result.SchedulerBlocks.SubscriptionsBlockedBySchedules, result.SubscriptionsError =
		validateSubscriptions(ctx, proj.Root, mm, fs)
	result.RemotesError = validateRemotes(ctx, proj.Root, mm, fs)
	result.ImportsError = validateImports(ctx, proj.Root, mm, fs)
	result.TransformsError = validateTransformReadPaths(proj.Root, result.Metamodel)

	return result, nil
}

// checkRenamedConfig refuses a project whose app.yaml still has its old name:
// to every reader it would otherwise look like a project without one.
func checkRenamedConfig(root string, fs storage.FS) error {
	old, ok := config.RenamedFrom(dataentryconfig.ConfigFile)
	if !ok {
		return nil
	}
	if _, err := fs.Stat(filepath.Join(root, dataentryconfig.ConfigFile)); err == nil {
		return nil
	}
	if _, err := fs.Stat(filepath.Join(root, old)); err == nil {
		return config.RenamedError(old, dataentryconfig.ConfigFile)
	}
	return nil
}

// validateTransformReadPaths resolves every transform's sandbox.read paths
// on the host disk, bypassing fs: the sandbox binds them from the host, so
// an injected filesystem would answer the wrong question.
func validateTransformReadPaths(root string, mm *metamodel.Metamodel) error {
	if mm == nil {
		return nil
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(mm.Transforms)) {
		read := mm.Transforms[name].Sandbox.Read
		if len(read) == 0 {
			continue
		}
		if _, _, err := transform.ResolveReadPaths(root, read); err != nil {
			errs = append(errs, fmt.Errorf("transform %q: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// validateConnections parses connections.yaml the way assembly does. An
// absent file is valid: it declares no connections.
func validateConnections(root string, fs storage.FS) error {
	path := filepath.Join(root, tokenstore.ConnectionsFile)
	if exists, _ := fileExists(path, fs); !exists {
		return nil
	}
	data, err := fs.ReadFile(path)
	if err != nil {
		return err
	}
	_, err = tokenstore.ParseConnections(data)
	return err
}

// validateSubscriptions checks subscriptions.yaml through the loader the
// scheduler starts from, so a file that validates here also starts. An
// absent file is valid, and without a schema there is nothing to check it
// against (the schema error is reported on its own). An invalid
// schedules.yaml stops the loader before it reaches subscriptions; that error
// is reported as SchedulesError.
func validateSubscriptions(
	ctx context.Context, root string, mm *metamodel.Metamodel, fs storage.FS,
) (blocked bool, problem error) {
	if exists, _ := fileExists(filepath.Join(root, subscription.FileName), fs); !exists || mm == nil {
		return false, nil
	}
	cfg, err := scheduler.LoadConfig(ctx, config.NewFSLoader(fs, root), mm)
	if errors.Is(err, scheduler.ErrSubscriptions) {
		return false, err
	}
	return cfg == nil && err != nil, nil
}

// validateRemotes checks remotes.yaml with the scheduler's own remote loader. It
// reads remotes.yaml alone, so an error in schedules.yaml or
// subscriptions.yaml neither hides nor repeats on this line.
func validateRemotes(ctx context.Context, root string, mm *metamodel.Metamodel, fs storage.FS) error {
	if exists, _ := fileExists(filepath.Join(root, remotesync.FileName), fs); !exists || mm == nil {
		return nil
	}
	remotes, err := scheduler.LoadRemotes(ctx, config.NewFSLoader(fs, root), mm)
	if err != nil {
		return err
	}
	return scheduler.AddRemotes(&scheduler.Config{}, remotes)
}

// validateImports parses every mapping file in imports/ the way `rela import
// --mapping` does. Without a schema there is nothing to check them against.
func validateImports(ctx context.Context, root string, mm *metamodel.Metamodel, fs storage.FS) error {
	if mm == nil {
		return nil
	}
	loader := config.NewFSLoader(fs, root)
	names, err := loader.List(ctx, mapimport.Dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, file := range names {
		name, isYAML := strings.CutSuffix(file, ".yaml")
		if !isYAML {
			// --mapping only finds <name>.yaml, so a .yml file would never run.
			if strings.HasSuffix(file, ".yml") {
				errs = append(errs, fmt.Errorf("%s/%s: rename to .yaml; --mapping reads only .yaml files",
					mapimport.Dir, file))
			}
			continue
		}
		data, err := loader.Load(ctx, mapimport.FilePath(name))
		if err == nil {
			_, err = mapimport.Parse(name, data, mm)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func validateScheduledMail(
	root string, mm *metamodel.Metamodel, fs storage.FS,
) (blocked bool, mailErr, schedulesErr error) {
	if mm == nil {
		return false, nil, nil
	}
	var templates *mailtemplate.Config
	mailPath := filepath.Join(root, mailtemplate.ConfigFile)
	if exists, _ := fileExists(mailPath, fs); exists {
		data, err := fs.ReadFile(mailPath)
		if err != nil {
			return true, err, nil
		}
		templates, mailErr = mailtemplate.Parse(data, mm)
	}
	schedulePath := filepath.Join(root, scheduler.ConfigFile)
	if exists, _ := fileExists(schedulePath, fs); !exists {
		return false, mailErr, nil
	}
	data, err := fs.ReadFile(schedulePath)
	if err != nil {
		return false, mailErr, err
	}
	schedules, err := scheduler.ParseConfig(data)
	if err != nil {
		return false, mailErr, err
	}
	if err := schedules.ValidateMetamodel(mm); err != nil {
		return false, mailErr, err
	}
	if templates == nil {
		templates = &mailtemplate.Config{}
	}
	return false, mailErr, validateTemplateReferences(schedules, templates, mm)
}

func validateTemplateReferences(
	schedules *scheduler.Config, templates *mailtemplate.Config, mm *metamodel.Metamodel,
) error {
	for _, task := range schedules.Tasks {
		if task.Template == "" {
			continue
		}
		tmpl, ok := templates.Templates[task.Template]
		if !ok {
			return fmt.Errorf("task %q: unknown mail template %q", task.Name, task.Template)
		}
		def, _ := mm.GetEntityDef(task.ForEach.EntityType)
		addressDef, ok := def.Properties[tmpl.AddressProperty]
		if !ok || addressDef.List {
			return fmt.Errorf("task %q: recipient type %q has no address property %q",
				task.Name, task.ForEach.EntityType, tmpl.AddressProperty)
		}
	}
	return nil
}

// validateDataEntry validates the app.yaml file.
// Returns nil if file doesn't exist or metamodel is nil (validation skipped).
func validateDataEntry(path string, mm *metamodel.Metamodel, fs storage.FS) error {
	if mm == nil {
		return nil // Can't validate without metamodel
	}

	exists, _ := fileExists(path, fs)
	if !exists {
		return nil
	}

	data, err := fs.ReadFile(path)
	if err != nil {
		return fmt.Errorf("reading file: %w", err)
	}
	return CheckDataEntry(data, mm)
}

// MigrateDataEntry rewrites deprecated syntax in app.yaml content in
// memory, as the server does when it loads the file, and names the
// migrations it applied. Nothing is written.
func MigrateDataEntry(data []byte) (migrated []byte, applied []string, err error) {
	m, err := migration.MigrateBytes(dataentryconfig.ConfigFile, data, migration.FileTypeDataEntry, nil)
	if err != nil {
		return nil, nil, err
	}
	for _, d := range m.Applied {
		applied = append(applied, d.Migration.Name())
	}
	return m.Data, applied, nil
}

// CheckDataEntry validates app.yaml content against mm the way
// `rela validate` does: structure, references, and every condition the
// server compiles.
//
// Deprecated syntax is reported as a [*migration.Error]. This is stricter
// than the server, which reads it through an in-memory migration with a
// warning, so CI keeps flagging files that need `rela migrate`. It stops
// there, so other errors in the file show only after the migration.
func CheckDataEntry(data []byte, mm *metamodel.Metamodel) error {
	if detections := migration.DetectBytes(data, migration.FileTypeDataEntry); len(detections) > 0 {
		return &migration.Error{FilePath: dataentryconfig.ConfigFile, Detections: detections}
	}

	var cfg dataentryconfig.Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("parsing YAML: %w", err)
	}

	if err := dataentryconfig.ValidateConfig(data, &cfg, mm); err != nil {
		return err
	}

	// Author-time sanity check of wizard-form condition expressions
	// (visible_when / required_when) via the predicate grammar. Reported
	// together with structural validation so a typo'd condition surfaces at
	// `rela validate` time instead of silently misbehaving in the browser.
	if issues := conditionlint.Lint(&cfg, mm); len(issues) > 0 {
		return fmt.Errorf("condition errors:\n  %s", strings.Join(issues, "\n  "))
	}

	// Next-action `condition:` expressions are compiled here for real — they
	// are evaluated server-side by the same Env, so this is authoritative
	// rather than a sanity check. Failing at validate/startup is the point: a
	// condition that does not compile would otherwise suppress its suggestion
	// forever with no diagnostic.
	if _, issues := conditionlint.CompileNextActions(&cfg, mm); len(issues) > 0 {
		return fmt.Errorf("next-action condition errors:\n  %s", strings.Join(issues, "\n  "))
	}

	// List and kanban `condition:` expressions, for the same reason and with
	// the same authority: they are evaluated on the read path by this Env, so
	// a condition that does not compile would leave the view silently wrong
	// rather than merely unfiltered.
	if _, issues := conditionlint.CompileViewConditions(&cfg, mm); len(issues) > 0 {
		return fmt.Errorf("view condition errors:\n  %s", strings.Join(issues, "\n  "))
	}
	return nil
}

func fileExists(path string, fs storage.FS) (bool, error) {
	_, err := fs.Stat(path)
	if err == nil {
		return true, nil
	}
	return false, err
}

// CheckChannels checks app.yaml's `channels:` section, kanban
// `busy:` card fields and list `busy:` columns against the realtime
// configuration schema describes (nil: realtime off). A file that does not
// parse is left to [CheckDataEntry].
func CheckChannels(data []byte, schema dataentryconfig.ChannelSchema) (errs, warnings []string) {
	cfg, ok := realtimePresentation(data)
	if !ok {
		return nil, nil
	}
	return dataentryconfig.ValidateChannels(cfg, schema)
}

// HasRealtimePresentation reports whether app.yaml content says
// anything that must be checked against realtime.yaml: a non-empty
// `channels:` section, a kanban card field with `busy:` (TKT-21G6JS) or a
// list column with `busy:` (TKT-TU3XH4).
func HasRealtimePresentation(data []byte) bool {
	_, ok := realtimePresentation(data)
	return ok
}

// realtimePresentation parses data and returns it when it has something
// to check against realtime.yaml; see
// [dataentryconfig.HasRealtimePresentation].
func realtimePresentation(data []byte) (*dataentryconfig.Config, bool) {
	var cfg dataentryconfig.Config
	if err := yaml.Unmarshal(data, &cfg); err != nil || !dataentryconfig.HasRealtimePresentation(&cfg) {
		return nil, false
	}
	return &cfg, true
}

// checkLoadedSchema runs the compilers required at startup after structural validation.
func checkLoadedSchema(mm *metamodel.Metamodel) error {
	if _, err := worlds.Compile(mm); err != nil {
		return err
	}
	if _, err := computed.Compile(mm); err != nil {
		return err
	}
	if _, err := rollup.Compile(mm); err != nil {
		return err
	}
	if problems := validation.CheckRules(mm); len(problems) > 0 {
		return fmt.Errorf("validation rules: %s", strings.Join(problems, "; "))
	}
	return nil
}
