package projectsetup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

const (
	manifestFile    = "rela-package.yaml"
	packageSchema   = "schema.yaml"
	packageLimit    = 1 << 20
	packageDirMode  = 0755
	packageFileMode = 0644
)

var (
	packageName    = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	packageVersion = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$`)
)

type packageManifest struct {
	Package string `yaml:"package"`
	Version string `yaml:"version"`
}

// PackageInfo lists the qualified names a standalone schema contributes.
type PackageInfo struct {
	Package   string   `json:"package"`
	Version   string   `json:"version"`
	Entities  []string `json:"entities"`
	Relations []string `json:"relations"`
	Types     []string `json:"types"`
}

// NewPackage creates a schema package in a new directory under a trusted parent.
func NewPackage(dir, name string) error {
	if !packageName.MatchString(name) {
		return errors.New("expected a lowercase package name starting with a letter")
	}
	manifest, err := yaml.Marshal(packageManifest{Package: name, Version: "0.1.0"})
	if err != nil {
		return err
	}
	schema := fmt.Sprintf(`namespace: "%s"
entities:
  item:
    label: Item
    id_type: manual
    properties:
      title: {type: string, required: true}
`, name)
	if mkErr := os.Mkdir(dir, packageDirMode); mkErr != nil {
		return mkErr
	}
	for file, data := range map[string][]byte{manifestFile: manifest, packageSchema: []byte(schema)} {
		if writeErr := createPackageFile(filepath.Join(dir, file), data); writeErr != nil {
			return writeErr
		}
	}
	return nil
}

func createPackageFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, packageFileMode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

// InspectPackage loads only the two regular files of a standalone schema package.
// The include resolver sees an in-memory filesystem containing no host files.
func InspectPackage(ctx context.Context, dir string) (PackageInfo, error) {
	p, err := loadPackage(ctx, dir)
	return p.info, err
}

type schemaPackage struct {
	info PackageInfo
	data []byte
}

func loadPackage(ctx context.Context, dir string) (schemaPackage, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return schemaPackage{}, err
	}
	defer root.Close()
	entries, err := root.Open(".")
	if err != nil {
		return schemaPackage{}, err
	}
	defer entries.Close()
	names, err := entries.Readdirnames(3)
	if err != nil && !errors.Is(err, io.EOF) {
		return schemaPackage{}, err
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{manifestFile, packageSchema}) {
		return schemaPackage{}, errors.New("expected only rela-package.yaml and schema.yaml")
	}
	var m packageManifest
	if _, readErr := readPackageFile(root, manifestFile, &m); readErr != nil {
		return schemaPackage{}, readErr
	}
	if !packageName.MatchString(m.Package) || !packageVersion.MatchString(m.Version) {
		return schemaPackage{}, errors.New("expected a lowercase package name and a major.minor.patch version")
	}
	var schema struct {
		Namespace string    `yaml:"namespace"`
		Entities  yaml.Node `yaml:"entities"`
		Types     yaml.Node `yaml:"types"`
		Relations yaml.Node `yaml:"relations"`
	}
	data, err := readPackageFile(root, packageSchema, &schema)
	if err != nil {
		return schemaPackage{}, err
	}
	if schema.Namespace != m.Package {
		return schemaPackage{}, errors.New("schema namespace must match package")
	}
	info, err := inspectSchema(ctx, m, data)
	return schemaPackage{info, data}, err
}

func readPackageFile(root *os.Root, name string, into any) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, packageLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > packageLimit {
		return nil, fmt.Errorf("%s exceeds 1 MiB", name)
	}
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if decodeErr := d.Decode(into); decodeErr != nil {
		return nil, fmt.Errorf("%s: %w", name, decodeErr)
	}
	if !errors.Is(d.Decode(new(yaml.Node)), io.EOF) {
		return nil, fmt.Errorf("%s must contain one document", name)
	}
	return data, nil
}

func inspectSchema(ctx context.Context, m packageManifest, data []byte) (PackageInfo, error) {
	fs := storage.NewMemFS()
	path, err := filepath.Abs("host.yaml")
	if err != nil {
		return PackageInfo{}, err
	}
	if mkErr := fs.MkdirAll(filepath.Dir(path), packageDirMode); mkErr != nil {
		return PackageInfo{}, mkErr
	}
	host := []byte("version: \"1.0\"\nincludes: [schema.yaml]\n")
	if writeErr := fs.WriteFile(path, host, packageFileMode); writeErr != nil {
		return PackageInfo{}, writeErr
	}
	schemaPath := filepath.Join(filepath.Dir(path), packageSchema)
	if writeErr := fs.WriteFile(schemaPath, data, packageFileMode); writeErr != nil {
		return PackageInfo{}, writeErr
	}
	model, _, err := metamodel.NewStrictFSLoader(fs, path).Load(ctx)
	if err != nil {
		return PackageInfo{}, err
	}
	if compileErr := checkLoadedSchema(model); compileErr != nil {
		return PackageInfo{}, compileErr
	}
	return PackageInfo{Package: m.Package, Version: m.Version, Entities: slices.Sorted(maps.Keys(model.Entities)),
		Types: slices.Sorted(maps.Keys(model.Types)), Relations: slices.Sorted(maps.Keys(model.Relations))}, nil
}
