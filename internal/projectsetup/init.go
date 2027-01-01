package projectsetup

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

// InitResult contains information about what was created during initialization.
type InitResult struct {
	Root            string
	SchemaPath      string
	GitignoreUpdate bool
}

// Initialize creates a new rela project in the given directory.
// If targetDir is empty, it uses the current working directory.
// It creates the directory structure, writes a default metamodel, and
// optionally updates .gitignore.
func Initialize(targetDir string) (*InitResult, error) {
	// coverage-ignore-start: main-or-wiring: constructs the real OS filesystem and delegates to InitializeWithFS, which
	// is the tested seam
	fs := storage.NewSafeFS(storage.NewOsFS())
	return InitializeWithFS(targetDir, fs)
	// coverage-ignore-end
}

//go:embed starters
var starters embed.FS

// InitializeStarter selects a bundled schema before creating any files.
func InitializeStarter(targetDir, name string) (*InitResult, error) {
	return initializeStarter(targetDir, name, false)
}

// Playground owns a fresh private directory until the sample writes succeed.
// It never discovers an existing project or reuses a caller-provided directory.
func Playground(name string, seed func(string, StarterExample) error) (string, error) {
	sample, ok := examples[name]
	if !ok {
		return "", fmt.Errorf("unknown playground template %q", name)
	}
	if seed == nil {
		return "", errors.New("playground needs a seed function")
	}
	dir, err := os.MkdirTemp("", "rela-playground-")
	if err != nil {
		return "", err
	}
	result, err := initializeStarter(dir, name, true)
	if err == nil {
		err = seed(result.Root, sample)
	}
	if err != nil {
		return "", errors.Join(err, os.RemoveAll(dir))
	}
	return result.Root, nil
}

func initializeStarter(targetDir, name string, seeded bool) (*InitResult, error) {
	switch name {
	case "", "architecture":
		return Initialize(targetDir)
	default:
		spec, ok := examples[name]
		if !ok {
			return nil, fmt.Errorf("unknown starter %q", name)
		}
		schema, err := starters.ReadFile("starters/" + name + ".yaml")
		if err != nil {
			return nil, err
		}
		files, err := spec.render(seeded)
		if err != nil {
			return nil, err
		}
		return initializeSchema(targetDir, storage.NewSafeFS(storage.NewOsFS()), schema, files...)
	}
}

// InitializeWithFS creates a new rela project using the provided filesystem.
// This is useful for testing.
func InitializeWithFS(targetDir string, fs storage.FS) (*InitResult, error) {
	return initializeSchema(targetDir, fs, []byte(metamodel.DefaultMetamodelYAML()))
}

func initializeSchema(targetDir string, fs storage.FS, schema []byte, files ...starterFile) (*InitResult, error) {
	// Resolve target directory
	if targetDir == "" {
		cwd, err := fs.Getwd()
		if err != nil {
			return nil, fmt.Errorf("get working directory: %w", err)
		}
		targetDir = cwd
	}

	// Refuse if EITHER schema name is present. Checking only the new name
	// would treat a legacy project as an empty directory and write a default
	// schema.yaml next to the operator's real metamodel.yaml; since discovery
	// prefers the new name, the project would then come up on the empty
	// default with the real schema silently ignored.
	if existing, isLegacy, found := project.SchemaFileAt(targetDir, fs); found {
		if isLegacy {
			return nil, fmt.Errorf(
				"project already initialized (%s exists) — run `rela migrate` to rename it to %s",
				filepath.Base(existing), project.SchemaFile)
		}
		return nil, fmt.Errorf("project already initialized (%s exists)", project.SchemaFile)
	}

	schemaPath := filepath.Join(targetDir, project.SchemaFile)

	// Create project context with all paths
	ctx := &project.Context{
		Root:                 targetDir,
		SchemaPath:           schemaPath,
		CacheDir:             filepath.Join(targetDir, project.CacheDir),
		EntitiesDir:          filepath.Join(targetDir, project.EntitiesDir),
		RelationsDir:         filepath.Join(targetDir, project.RelationsDir),
		TemplatesDir:         filepath.Join(targetDir, project.TemplatesDir),
		EntityTemplatesDir:   filepath.Join(targetDir, project.TemplatesDir, project.EntityTemplatesDir),
		RelationTemplatesDir: filepath.Join(targetDir, project.TemplatesDir, project.RelationTemplatesDir),
	}

	// Create directories
	if err := ctx.Initialize(fs); err != nil {
		return nil, fmt.Errorf("create directories: %w", err)
	}

	// Write default metamodel
	if len(files) > 0 {
		if err := writeStarter(targetDir, append(files, starterFile{project.SchemaFile, schema})); err != nil {
			return nil, fmt.Errorf("write starter: %w", err)
		}
	} else if err := fs.WriteFile(schemaPath, schema, 0644); err != nil {
		return nil, fmt.Errorf("write metamodel: %w", err)
	}

	result := &InitResult{
		Root:       targetDir,
		SchemaPath: schemaPath,
	}

	// Add .rela to .gitignore if it exists
	gitignorePath := filepath.Join(targetDir, ".gitignore")
	if _, err := fs.Stat(gitignorePath); err == nil {
		content, err := fs.ReadFile(gitignorePath)
		if err == nil && !strings.Contains(string(content), ".rela") {
			content = append(content, []byte("\n# rela cache\n.rela/\n")...)
			if writeErr := fs.WriteFile(gitignorePath, content, 0644); writeErr == nil {
				result.GitignoreUpdate = true
			}
		}
	}

	return result, nil
}

// StarterExample supplies the same sample values to the starter guide, tests and playground.
type StarterExample struct {
	Kind, Title, Property, Value string
	Relation, Other, Name        string
	Multiple                     bool
}

var examples = map[string]StarterExample{
	"blank":          {Kind: "item", Title: "First item"},
	"tasks":          {"task", "Build the landing page", "due_date", "2027-01-10", "belongs-to", "project", "Website relaunch", false},
	"crm":            {"contact", "Sam Lee", "email", "sam@example.com", "works-at", "company", "Example Studio", false},
	"inventory":      {"asset", "Camera", "serial", "CAM-101", "stored-at", "location", "Studio", false},
	"knowledge-base": {"article", "Restore a backup", "summary", "Verify the restored records", "filed-under", "topic", "Operations", true},
	"isms":           {"risk", "Loss of equipment", "impact", "Service interruption", "mitigated-by", "control", "Equipment tracking", true},
}

type starterFile struct {
	name string
	data []byte
}

func (e StarterExample) render(seeded bool) ([]starterFile, error) {
	var files []starterFile
	for _, name := range []string{"app.yaml", "START_HERE.md", "tests/starter.test.lua"} {
		file := path.Base(name)
		if seeded && file == "START_HERE.md" {
			file = "PLAYGROUND.md"
		}
		src, err := starters.ReadFile("starters/" + file + ".tmpl")
		if err != nil {
			return nil, err
		}
		tmpl, err := template.New(name).Parse(string(src))
		if err != nil {
			return nil, err
		}
		var b bytes.Buffer
		if err := tmpl.Execute(&b, e); err != nil {
			return nil, err
		}
		files = append(files, starterFile{name, b.Bytes()})
	}
	return files, nil
}

// writeStarter publishes the schema last. Exclusive creation protects existing
// projects even when a file appears between discovery and initialization.
func writeStarter(dir string, files []starterFile) error {
	if err := config.CheckRenamed(dir, "app.yaml"); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err = root.Mkdir("tests", 0755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := root.Lstat("tests")
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("tests must be a directory")
	}
	for i, file := range files {
		f, openErr := root.OpenFile(file.name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
		if openErr != nil {
			return removeStarter(root, files[:i], openErr)
		}
		_, writeErr := f.Write(file.data)
		if err = errors.Join(writeErr, f.Close()); err != nil {
			return removeStarter(root, files[:i+1], err)
		}
	}
	return nil
}

func removeStarter(root *os.Root, files []starterFile, cause error) error {
	for _, file := range files {
		cause = errors.Join(cause, root.Remove(file.name))
	}
	return cause
}
