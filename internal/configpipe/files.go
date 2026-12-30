package configpipe

import (
	"maps"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/configtree"
)

// Files is a set of config files by project-relative name. Files that no step
// has changed hold the bytes the host wrote, so loading them is unchanged.
type Files struct {
	byName   map[string][]byte
	includes map[string]bool
}

// NewFiles returns an empty file set.
func NewFiles() *Files {
	return &Files{byName: map[string][]byte{}, includes: map[string]bool{}}
}

// Get returns a file's bytes and whether the set holds it.
func (f *Files) Get(name string) ([]byte, bool) {
	data, ok := f.byName[name]
	return data, ok
}

// Set stores a copy of data under name.
func (f *Files) Set(name string, data []byte) {
	f.byName[name] = slices.Clone(data)
}

// SetSchemaInclude stores a copy of data under name and marks the file as a
// schema include, so its changes are classified as schema changes.
func (f *Files) SetSchemaInclude(name string, data []byte) {
	f.Set(name, data)
	f.includes[name] = true
}

// Delete removes name from the set.
func (f *Files) Delete(name string) {
	delete(f.byName, name)
	delete(f.includes, name)
}

// Names returns the names in the set, sorted.
func (f *Files) Names() []string {
	return slices.Sorted(maps.Keys(f.byName))
}

func (f *Files) clone() *Files {
	return &Files{byName: maps.Clone(f.byName), includes: maps.Clone(f.includes)}
}

// allowlistFile is the allowlist a file is classified with. Schema includes
// hold schema keys; a file with no allowlist classifies as locked.
func (f *Files) allowlistFile(name string) configtree.File {
	if f.includes[name] {
		return configtree.SchemaFile
	}
	return configtree.File(name)
}

func diffFile(file configtree.File, name string, before, after []byte) ([]configtree.Change, error) {
	old, err := tree(before)
	if err != nil {
		return nil, err
	}
	now, err := tree(after)
	if err != nil {
		return nil, err
	}
	changes := configtree.Diff(file, old, now)
	for i := range changes {
		changes[i].File = configtree.File(name)
	}
	return changes, nil
}

func tree(data []byte) (any, error) {
	if len(data) == 0 {
		return nil, nil //nolint:nilnil // an absent file is the empty tree
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return configtree.FromYAML(&doc)
}

// ChangesSince compares two complete file sets, including removed files.
// Parsing problems are reported separately from classified changes.
func (f *Files) ChangesSince(before *Files) (changes []configtree.Change, problems []string) {
	return diffFiles(before, f)
}
