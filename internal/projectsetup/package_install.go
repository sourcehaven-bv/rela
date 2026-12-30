package projectsetup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

type PackageInstall struct {
	PackageInfo
	Include  string `json:"include"`
	Approval string `json:"approval"`
	Applied  bool   `json:"applied"`
}

// InstallPackage previews an offline package. Only the matching approval
// publishes the inspected bytes and the validated root inclusion.
func InstallPackage(ctx context.Context, start, dir, approval string) (PackageInstall, error) {
	pkg, err := loadPackage(ctx, dir)
	if err != nil {
		return PackageInstall{}, err
	}
	proj, err := project.Discover(start, storage.NewOsFS())
	if err != nil {
		return PackageInstall{}, err
	}
	root, err := os.OpenRoot(proj.Root)
	if err != nil {
		return PackageInstall{}, err
	}
	defer root.Close()
	if approval != "" {
		const lockMode = 0600
		lock, lockErr := root.OpenFile(".rela-package.lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, lockMode)
		if lockErr != nil {
			return PackageInstall{}, lockErr
		}
		defer func() { _ = root.Remove(".rela-package.lock") }()
		defer lock.Close()
	}
	return pkg.install(ctx, root, proj.Root, approval)
}

func (pkg schemaPackage) install(ctx context.Context, root *os.Root, dir, approval string) (PackageInstall, error) {
	plan := PackageInstall{PackageInfo: pkg.info, Include: fmt.Sprintf("rela-%s-%s-%x.yaml", pkg.info.Package, pkg.info.Version, sha256.Sum256(pkg.data))}
	info, err := root.Lstat(packageSchema)
	if err != nil {
		return PackageInstall{}, err
	}
	if !info.Mode().IsRegular() {
		return PackageInstall{}, errors.New("expected a regular schema.yaml")
	}
	if _, statErr := root.Lstat(plan.Include); !errors.Is(statErr, os.ErrNotExist) {
		return PackageInstall{}, fmt.Errorf("cannot install over %s", plan.Include)
	}
	original, err := root.ReadFile(packageSchema)
	if err != nil {
		return PackageInstall{}, err
	}
	proposed, err := withInclude(original, plan.Include)
	if err != nil {
		return PackageInstall{}, err
	}
	files := &packageOverlay{FS: storage.NewOsFS(), inputs: map[string][]byte{
		filepath.Join(dir, packageSchema): proposed, filepath.Join(dir, plan.Include): pkg.data,
	}}
	plan.Approval, err = files.validate(ctx, filepath.Join(dir, packageSchema), plan.Include)
	if err != nil {
		return PackageInstall{}, err
	}
	if approval == "" {
		return plan, nil
	}
	if approval != plan.Approval {
		return PackageInstall{}, errors.New("package or project changed, preview again before applying")
	}
	if err := ctx.Err(); err != nil {
		return PackageInstall{}, err
	}
	files.inputs[filepath.Join(dir, packageSchema)] = original
	if err := files.publish(root, plan.Include, pkg.data, proposed, info.Mode().Perm()); err != nil {
		return PackageInstall{}, err
	}
	plan.Applied = true
	return plan, nil
}

type packageOverlay struct {
	storage.FS
	inputs map[string][]byte
}

func (f *packageOverlay) ReadFile(name string) ([]byte, error) {
	if b, ok := f.inputs[name]; ok {
		return b, nil
	}
	b, err := f.FS.ReadFile(name)
	if err == nil {
		f.inputs[name] = b
	}
	return b, err
}

func (f *packageOverlay) validate(ctx context.Context, schema, include string) (string, error) {
	model, sources, err := metamodel.NewStrictFSLoader(f, schema).Load(ctx)
	if err != nil {
		return "", err
	}
	if !slices.Contains(sources, filepath.Join(filepath.Dir(schema), include)) {
		return "", errors.New("package include was not resolved")
	}
	if err := checkLoadedSchema(model); err != nil {
		return "", err
	}
	h := sha256.New()
	for _, key := range slices.Sorted(maps.Keys(f.inputs)) {
		fmt.Fprintf(h, "%q %x\n", key, sha256.Sum256(f.inputs[key]))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// withInclude adds one path without reformatting unrelated config or comments.
// Unusual YAML layouts must be made explicit before installing.
func withInclude(data []byte, name string) ([]byte, error) {
	d := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := d.Decode(&doc); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 || !errors.Is(d.Decode(new(yaml.Node)), io.EOF) {
		return nil, errors.New("expected one schema document")
	}
	node := doc.Content[0]
	invalid := errors.New("use a block mapping with an explicit includes list in schema.yaml")
	if node.Kind != yaml.MappingNode || node.Style != 0 || node.Column != 1 || len(node.Content) == 0 {
		return nil, invalid
	}
	line, insert := node.Line, "includes: ["+name+"]"
	for i := 0; i < len(node.Content); i += 2 {
		key, val := node.Content[i], node.Content[i+1]
		if key.Value == "<<" {
			return nil, invalid
		}
		if key.Value != "includes" {
			continue
		}
		if val.Kind != yaml.SequenceNode || val.Anchor != "" {
			return nil, invalid
		}
		line = val.Line
		if val.Style == yaml.FlowStyle {
			parts := bytes.Split(data, []byte("\n"))
			if line > len(parts) || val.Column > len(parts[line-1]) || parts[line-1][val.Column-1] != '[' {
				return nil, invalid
			}
			raw := string(parts[line-1])
			sep := ""
			if len(val.Content) > 0 {
				sep = ", "
			}
			parts[line-1] = []byte(raw[:val.Column] + name + sep + raw[val.Column:])
			return bytes.Join(parts, []byte("\n")), nil
		}
		insert = strings.Repeat(" ", val.Column-1) + "- " + name
	}
	newline := "\n"
	if bytes.Contains(data, []byte("\r\n")) {
		newline = "\r\n"
	}
	parts := bytes.Split(data, []byte("\n"))
	if line < 1 || line > len(parts) {
		return nil, invalid
	}
	parts[line-1] = append([]byte(insert+newline), parts[line-1]...)
	return bytes.Join(parts, []byte("\n")), nil
}

func writeExclusive(root *os.Root, name string, data []byte, mode os.FileMode) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
}

func (f *packageOverlay) publish(root *os.Root, name string, data, next []byte, mode os.FileMode) error {
	const temp = ".rela-package-schema.tmp"
	if err := writeExclusive(root, temp, next, mode); err != nil {
		return err
	}
	if err := writeExclusive(root, name, data, packageFileMode); err != nil {
		return errors.Join(err, root.Remove(temp))
	}
	err := f.checkStaged(root, name, temp, next)
	if err == nil {
		err = root.Rename(temp, packageSchema)
	}
	if err != nil {
		return errors.Join(err, root.Remove(name), root.Remove(temp))
	}
	return nil
}

func (f *packageOverlay) checkStaged(root *os.Root, name, temp string, next []byte) error {
	for _, path := range []string{name, temp, packageSchema} {
		info, err := root.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("expected a regular file at %s", path)
		}
	}
	staged, err := root.ReadFile(temp)
	if err != nil {
		return err
	}
	if !bytes.Equal(staged, next) {
		return errors.New("staged schema changed during installation")
	}
	for path, approved := range f.inputs {
		current, readErr := f.FS.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if !bytes.Equal(current, approved) {
			return fmt.Errorf("%s changed during installation", path)
		}
	}
	return nil
}
