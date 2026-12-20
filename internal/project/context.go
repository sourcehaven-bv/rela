package project

import (
	stderrors "errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Sourcehaven-BV/rela/internal/errors"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

const (
	// SchemaFile is the canonical name of the project schema file.
	SchemaFile = "schema.yaml"
	// LegacySchemaFile is the pre-rename name, still accepted by Discover so
	// existing projects keep working. Deprecated: create SchemaFile instead;
	// `rela migrate` renames it. Support stays until a major version bump.
	LegacySchemaFile     = "metamodel.yaml"
	CacheDir             = ".rela"
	EntitiesDir          = "entities"
	RelationsDir         = "relations"
	TemplatesDir         = "templates"
	EntityTemplatesDir   = "entities"
	RelationTemplatesDir = "relations"
	// AttachmentsDir holds the file tier's attachment bytes. Not modeled
	// into Context: only the fsstore wiring and `rela gc` need it.
	AttachmentsDir = "attachments"
	// AppsDir holds custom data-entry apps (apps/<id>/index.html). Like
	// templates/, it lives on the filesystem in every storage backend and is
	// not modeled into Context (loaded traversal-resistant where needed).
	AppsDir = "apps"
	// CustomDir holds the operator's data-entry customisation: custom.css and
	// custom.js (injected into the SPA shell when present) plus any assets they
	// reference — fonts, logos, images. Served at /_custom/<path>. Same
	// convention as AppsDir: filesystem in every backend, loaded
	// traversal-resistant, not modeled into Context.
	CustomDir = "custom"
)

// Context holds the paths and state for a rela project
type Context struct {
	Root string // Project root directory
	// SchemaPath is the resolved path to the schema file that was actually
	// found — SchemaFile or LegacySchemaFile. In-place writers (rename-type,
	// migrate) must use this rather than rejoining SchemaFile, so that a
	// legacy project is rewritten under the name it already has instead of
	// sprouting a second file.
	//
	// When a project is discovered via the CacheDir marker with neither file
	// present, this points at the preferred (new) name so "missing schema"
	// errors name the file the user should create.
	SchemaPath string
	// SchemaIsLegacy reports whether SchemaPath resolved to LegacySchemaFile.
	// Entry points read this once at startup to emit the deprecation notice;
	// see the doc on Discover for why it is not warned about here.
	SchemaIsLegacy       bool
	CacheDir             string // Path to .rela directory
	EntitiesDir          string // Path to entities directory
	RelationsDir         string // Path to relations directory
	TemplatesDir         string // Path to templates directory
	EntityTemplatesDir   string // Path to templates/entities directory
	RelationTemplatesDir string // Path to templates/relations directory

	// DatabaseFile is the project's database when the project IS that file:
	// a desktop document such as Budget.rela, opened from wherever the user
	// keeps it. Root and CacheDir then point at a private workspace holding
	// what must not travel with the file (secrets, the search index, the
	// audit log). Empty means the database is CacheDir/rela.db.
	DatabaseFile string
}

// Discover finds the project root by searching for the schema file using the
// given filesystem. It starts from the given directory and walks up the tree.
//
// Both SchemaFile and LegacySchemaFile are accepted, checked in that order at
// each level before ascending — per-level rather than as two separate walks, so
// the nearest project root still wins when a legacy-named child sits inside a
// new-named parent. When both names exist in one directory the new name is
// preferred: a project with both is mid-migration, and SchemaFile is the file
// the user just wrote.
//
// Discover deliberately does NOT warn about a legacy name. It runs per-request
// in the data-entry and MCP servers, so a warning here would spam logs; entry
// points read Context.SchemaIsLegacy and warn once at startup instead.
func Discover(startDir string, fs storage.FS) (*Context, error) {
	if startDir == "" {
		var err error
		startDir, err = fs.Getwd()
		if err != nil {
			return nil, err
		}
	}

	// Convert to absolute path
	startDir, err := filepath.Abs(startDir)
	// coverage-ignore-start: os-fs: filepath.Abs fails only when the real os.Getwd fails (e.g. null-byte path on
	// Linux); not reachable via the
	// injected fs and platform-specific (test is Linux-only, skipped elsewhere)
	if err != nil {
		return nil, err
	}
	// coverage-ignore-end

	// Walk up the directory tree looking for a schema file
	dir := startDir
	for {
		// New name wins over the legacy one in the same directory.
		if path, isLegacy, found := SchemaFileAt(dir, fs); found {
			ctx := newContext(dir)
			ctx.SchemaPath = path
			ctx.SchemaIsLegacy = isLegacy
			return ctx, nil
		}

		// Also check for .rela directory (legacy/alternative marker).
		//
		// Note this matches BEFORE ascending, so a stray .rela/ in a
		// subdirectory shadows a real project further up: the walk stops here
		// and SchemaPath points at a file that does not exist. Preserved as-is
		// (changing discovery semantics is out of scope for the rename), but
		// the resulting "missing schema" error names the selected root so the
		// situation is diagnosable.
		relaDir := filepath.Join(dir, CacheDir)
		if info, err := fs.Stat(relaDir); err == nil && info.IsDir() {
			return newContext(dir), nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			// Reached filesystem root
			return nil, errors.ErrNoProject
		}
		dir = parent
	}
}

// At resolves dir AS the project root, without walking up (TKT-SK2QQW).
//
// # Why a second constructor rather than a flag on Discover
//
// [Discover] answers "which project am I in?", which is the right question for
// a CLI invoked from a working directory. It is the WRONG question for a caller
// that has just built a throwaway project in a temp dir: discovery would walk
// upward out of that directory and, if the temp path happens to sit under a
// real project, resolve to THAT — seeding fixture entities into a live database
// and taking its single-writer lock. The failure is silent and depends on where
// TMPDIR points.
//
// A caller that constructed the directory knows the root. This lets it say so,
// which makes the isolation structural rather than a property of where the
// temp dir happened to land.
//
// Both schema names are accepted, new preferred, exactly as one level of
// Discover's walk does — and the `.rela/` marker is honored for the same
// reason, so a project created by `rela init` but not yet given a schema still
// resolves.
//
// Nil: never returned with a nil error. Returns [errors.ErrNoProject] when dir
// holds neither a schema file nor a `.rela/` directory — deliberately the same
// sentinel Discover returns, so callers need no new error handling.
func At(dir string, fs storage.FS) (*Context, error) {
	if dir == "" {
		return nil, errors.ErrNoProject
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if path, isLegacy, found := SchemaFileAt(abs, fs); found {
		ctx := newContext(abs)
		ctx.SchemaPath = path
		ctx.SchemaIsLegacy = isLegacy
		return ctx, nil
	}
	if info, statErr := fs.Stat(filepath.Join(abs, CacheDir)); statErr == nil && info.IsDir() {
		return newContext(abs), nil
	}
	return nil, errors.ErrNoProject
}

// FindRoot finds the project from startDir, as [Discover] does, and returns
// its root directory. The root is "" with a nil error when startDir is in no
// project; any other discovery error is returned, so a failure to look is
// never read as "no project".
func FindRoot(startDir string, fs storage.FS) (string, error) {
	ctx, err := Discover(startDir, fs)
	if stderrors.Is(err, errors.ErrNoProject) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return ctx.Root, nil
}

// newContext creates a Context for the given project root
func newContext(root string) *Context {
	templatesDir := filepath.Join(root, TemplatesDir)
	return &Context{
		Root:                 root,
		SchemaPath:           filepath.Join(root, SchemaFile),
		CacheDir:             filepath.Join(root, CacheDir),
		EntitiesDir:          filepath.Join(root, EntitiesDir),
		RelationsDir:         filepath.Join(root, RelationsDir),
		TemplatesDir:         templatesDir,
		EntityTemplatesDir:   filepath.Join(templatesDir, EntityTemplatesDir),
		RelationTemplatesDir: filepath.Join(templatesDir, RelationTemplatesDir),
	}
}

// Initialize creates the project structure using the given filesystem.
func (c *Context) Initialize(fs storage.FS) error {
	// Create .rela directory
	if err := fs.MkdirAll(c.CacheDir, 0755); err != nil {
		return err
	}

	// Create entities directory
	if err := fs.MkdirAll(c.EntitiesDir, 0755); err != nil {
		return err
	}

	// Create relations directory
	return fs.MkdirAll(c.RelationsDir, 0755)
}

// EntityTypeDir returns the directory for a given entity type (pluralized)
//
// Deprecated: Use EntityTypeDirWithPlural when metamodel is available
func (c *Context) EntityTypeDir(entityType string) string {
	// Simple pluralization: just add 's'
	// The metamodel can provide proper plural names
	plural := entityType + "s"
	return filepath.Join(c.EntitiesDir, plural)
}

// EntityTypeDirWithPlural returns the directory for a given entity type using the provided plural form
func (c *Context) EntityTypeDirWithPlural(plural string) string {
	return filepath.Join(c.EntitiesDir, plural)
}

// EntityFilePath returns the file path for an entity
//
// Deprecated: Use EntityFilePathWithPlural when metamodel is available
func (c *Context) EntityFilePath(entityType, id string) string {
	return filepath.Join(c.EntityTypeDir(entityType), id+".md")
}

// EntityFilePathWithPlural returns the file path for an entity using the provided plural form
func (c *Context) EntityFilePathWithPlural(plural, id string) string {
	return filepath.Join(c.EntityTypeDirWithPlural(plural), id+".md")
}

// RelationFilePath returns the file path for a relation.
//
// Callers are responsible for validating from / relationType / to upstream:
//
//   - entity IDs go through entity.ValidateID at creation time
//   - relation types come from the metamodel and are checked by
//     metamodel.Validator.ValidateRelation before any write reaches this code path
//
// This function deliberately does NOT defensively reject malformed inputs:
// turning a programming-error panic into a returned error here would force
// every caller (sync, write, rename) to grow an error path for a condition
// that the validation gates above already make impossible. If those gates
// ever change, the test in IsSafeRelationComponent should be reused to
// reject untrusted input at the new entry point instead.
func (c *Context) RelationFilePath(from, relationType, to string) string {
	filename := from + "--" + relationType + "--" + to + ".md"
	return filepath.Join(c.RelationsDir, filename)
}

// Exists reports whether the project root already holds a schema file under
// EITHER name. Callers that are about to CREATE a project must consult this
// (or [SchemaFileAt] directly, when they need to know which name was found):
// checking only the new name would treat a legacy project as an empty
// directory and write a default schema.yaml over the top of it.
func (c *Context) Exists(fs storage.FS) bool {
	_, _, found := SchemaFileAt(c.Root, fs)
	return found
}

// warnedLegacyRoots records project roots already warned about, so the notice
// appears at most once PER PROJECT rather than once per process. A single Once
// would be wrong for long-lived multi-project hosts like the desktop app:
// after warning for one legacy project, every later one would be silent and
// the operator would conclude those projects were fine.
var warnedLegacyRoots sync.Map

// WarnIfLegacySchema writes a deprecation notice to stderr the first time a
// given legacy-named project is opened. It is a no-op otherwise.
//
// Call this from an entry point's startup path — every binary that opens a
// project, not just the CLI, or server-only and desktop-only operators would
// never learn the name is going away. It is deliberately NOT called from
// [Discover], which runs per-request in the data-entry and MCP servers.
func WarnIfLegacySchema(ctx *Context) {
	if ctx == nil || !ctx.SchemaIsLegacy {
		return
	}
	if _, seen := warnedLegacyRoots.LoadOrStore(ctx.Root, true); seen {
		return
	}
	fmt.Fprintf(os.Stderr,
		"warning: %s in %s is deprecated and will stop being read in a future "+
			"major version; run `rela migrate` to rename it to %s\n",
		LegacySchemaFile, ctx.Root, SchemaFile)
}

// SchemaFileAt reports which schema file exists directly in dir, without
// walking up the tree. It returns the resolved path, whether that path is the
// legacy name, and whether either was found. SchemaFile takes precedence.
//
// This is the shared guard for code that must not mistake a legacy project for
// an empty directory — notably project creation, which would otherwise write a
// default schema.yaml alongside a real metamodel.yaml. Because discovery
// prefers the new name, the project would then silently come up on the empty
// default with the operator's real schema ignored.
func SchemaFileAt(dir string, fs storage.FS) (path string, isLegacy, found bool) {
	for _, name := range []string{SchemaFile, LegacySchemaFile} {
		p := filepath.Join(dir, name)
		if info, err := fs.Stat(p); err == nil && !info.IsDir() {
			return p, name == LegacySchemaFile, true
		}
	}
	return "", false, false
}

// EntityTemplatePath returns the file path for an entity type template.
// The type name is checked by validateTemplateName first — see there for why
// that is a blocklist and what it rejects.
func (c *Context) EntityTemplatePath(entityType string) (string, error) {
	if err := validateTemplateName("entity type", entityType); err != nil {
		return "", err
	}
	return filepath.Join(c.EntityTemplatesDir, entityType+".md"), nil
}

// EntityTemplateVariantPath returns the file path for an entity template
// variant. Variant templates use the naming convention: <type>--<variant>.md
//
// Both segments are validated first: this function joins them into a path
// handed to a raw storage.FS, which performs no validation of its own, and a
// segment here is not reliably operator-authored — callers reach it from
// entitymanager.CreateOptions.Variant, and automation interpolates
// {{new.kind}} (an API-settable entity property) into the template name.
//
// The two halves are validated differently on purpose. The TYPE gets the same
// blocklist as EntityTemplatePath, because type names are metamodel names.
// The VARIANT gets an identifier allowlist that matches
// automation.isValidTemplateName character for character, so an automation
// that passes its own check cannot fail here; that check stays where it is
// because it produces the better error for a bad automation. This one exists
// so the invariant is local to the join rather than owned by a single caller
// in another package — a future caller that forgets gets an error, not a
// traversal.
func (c *Context) EntityTemplateVariantPath(entityType, variant string) (string, error) {
	if variant == "" {
		return c.EntityTemplatePath(entityType)
	}
	if err := validateTemplateName("entity type", entityType); err != nil {
		return "", err
	}
	if err := validateTemplateVariant(variant); err != nil {
		return "", err
	}
	return filepath.Join(c.EntityTemplatesDir, entityType+"--"+variant+".md"), nil
}

// RelationTemplatePath returns the file path for a relation type template.
// The type name is checked by validateTemplateName first.
func (c *Context) RelationTemplatePath(relationType string) (string, error) {
	if err := validateTemplateName("relation type", relationType); err != nil {
		return "", err
	}
	return filepath.Join(c.RelationTemplatesDir, relationType+".md"), nil
}

// validateTemplateName rejects a type name that cannot serve as a single path
// segment under the templates directory.
//
// It is a BLOCKLIST, deliberately, mirroring metamodel.ValidateSchemaName
// (which this package cannot import): shipped metamodels legitimately use
// dashes, dots, internal spaces and non-ASCII letters in type names, and an
// allowlist would reject existing valid schemas — and, because the default
// template is resolved through here too, would break templates for such a
// type entirely. What is rejected is exactly what could leave the directory
// or produce a different file than the name says: empty, the "." and ".."
// segments, both separator kinds, NUL and other control characters, and
// leading/trailing whitespace (a likely typo, and the metamodel rejects it
// too).
func validateTemplateName(what, name string) error {
	if name == "" {
		return fmt.Errorf("project: %s must not be empty", what)
	}
	if name == "." || name == ".." {
		return fmt.Errorf("project: %s %q is not a valid name", what, name)
	}
	if strings.TrimSpace(name) != name {
		return fmt.Errorf("project: %s %q must not have leading or trailing whitespace", what, name)
	}
	for _, ch := range name {
		if ch == '/' || ch == '\\' || ch < 0x20 || ch == 0x7f {
			return fmt.Errorf("project: %s %q contains a path separator or control character", what, name)
		}
	}
	return nil
}

// validateTemplateVariant is the identifier allowlist for a template variant:
// alphanumeric, hyphen and underscore only. Kept identical to
// automation.isValidTemplateName — widen both or neither.
func validateTemplateVariant(variant string) error {
	for _, ch := range variant {
		switch {
		case ch >= 'a' && ch <= 'z',
			ch >= 'A' && ch <= 'Z',
			ch >= '0' && ch <= '9',
			ch == '-', ch == '_':
		default:
			return fmt.Errorf("project: template variant %q contains invalid characters "+
				"(only alphanumeric, hyphen, underscore allowed)", variant)
		}
	}
	return nil
}
