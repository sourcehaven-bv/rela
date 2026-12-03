// Package localproject holds the parts of opening a rela project for one
// local user that need no project services: discovery, documents, the
// keychain host config and token store, settings, spaces, the desktop
// notifier and the generated data-entry.yaml. The desktop's composition
// root builds the services and the data-entry app over these. A network
// server must never open a project this way.
package localproject

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/storage"
)

// ErrInUse marks an open refused because another handle holds the
// project's database.
var ErrInUse = errors.New("the project is open in another window or process")

// CanonicalPath is path made absolute with its symlinks resolved, so the
// keychain place of a project is the same however it is reached.
func CanonicalPath(path string) (string, error) {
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

// DiscoverProject returns the filesystem and project context for the
// project rooted at projectDir. It warns about a legacy schema name itself,
// since it does not go through appbuild.Discover.
func DiscoverProject(projectDir string) (storage.FS, *project.Context, error) {
	if IsDocument(projectDir) {
		paths, err := DocumentContext(projectDir)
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

// GenerateDataEntryConfig creates a minimal data-entry.yaml from the metamodel.
// Builds a typed structure and marshals via yaml.v3 so every string value is
// correctly escaped regardless of the characters a user's metamodel contains.
// It writes no field labels: a label is authored, never derived (DEC-6C1NAA).
// Titles use the type's label, or its name when the label is empty.
func GenerateDataEntryConfig(appName string, meta *metamodel.Metamodel) string {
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
