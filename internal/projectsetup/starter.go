package projectsetup

import (
	"bytes"
	"errors"

	"io/fs"
	"os"
	"path"
	"text/template"

	"github.com/Sourcehaven-BV/rela/internal/config"
)

type example struct {
	Kind, Title, Property, Value string
	Relation, Other, Name        string
	Multiple                     bool
}

var examples = map[string]example{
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

func (e example) render() ([]starterFile, error) {
	var files []starterFile
	for _, name := range []string{"app.yaml", "START_HERE.md", "tests/starter.test.lua"} {
		src, err := starters.ReadFile("starters/" + path.Base(name) + ".tmpl")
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
